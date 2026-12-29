package aula

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/host"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/task"
	"golang.org/x/sync/semaphore"
)

const (
	// ScheduleTasksEvent collects schedulable task definitions from modules and plugins.
	ScheduleTasksEvent = "aula.schedule.tasks"
	// ScheduleExecuteEventPrefix dispatches event-only scheduled tasks (e.g. plugin processes).
	ScheduleExecuteEventPrefix = "aula.schedule.execute."
	// QueueDefinitionsEvent collects queue and worker metadata from modules and plugins.
	QueueDefinitionsEvent = "aula.queue.definitions"

	scheduledEventTaskName     = "aula.internal.schedule.execute"
	scheduledExecutorErrorMeta = "aula.schedule.executor_error"
)

// ScheduledTaskParam describes one optional or required parameter accepted by a scheduled task.
type ScheduledTaskParam struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	LabelKey    string `json:"label_key,omitempty"`
	Description string `json:"description,omitempty"`
	Default     string `json:"default,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// ScheduledTask describes a registered task that administrators (and optionally AI) can schedule.
type ScheduledTask struct {
	Key                string               `json:"key"`
	Label              string               `json:"label"`
	LabelKey           string               `json:"label_key,omitempty"`
	Description        string               `json:"description,omitempty"`
	DefaultJobKey      string               `json:"default_job_key,omitempty"`
	DefaultCron        string               `json:"default_cron,omitempty"`
	DefaultQueue       string               `json:"default_queue,omitempty"`
	AllowConcurrent    bool                 `json:"allow_concurrent,omitempty"`
	AIAllowed          bool                 `json:"ai_allowed,omitempty"`
	RunAsAdministrator bool                 `json:"run_as_administrator,omitempty"`
	Params             []ScheduledTaskParam `json:"params,omitempty"`
	Module             string               `json:"module,omitempty"`
}

// ScheduledTasks is the collection payload for ScheduleTasksEvent.
type ScheduledTasks struct {
	Items []ScheduledTask `json:"items"`
}

// ManagedScheduledJob describes a scheduled job owned and synchronized by a module
// (for example, a scheduled report snapshot or a module maintenance task).
type ManagedScheduledJob struct {
	Key              string         `json:"key"`
	Name             string         `json:"name"`
	NameKey          string         `json:"name_key,omitempty"`
	TaskKey          string         `json:"task_key"`
	OwnerID          uint64         `json:"owner_id,omitempty"`
	CronExpr         string         `json:"cron_expr"`
	Timezone         string         `json:"timezone,omitempty"`
	Mode             string         `json:"mode,omitempty"`
	Queue            string         `json:"queue,omitempty"`
	Params           map[string]any `json:"params,omitempty"`
	AllowConcurrent  bool           `json:"allow_concurrent,omitempty"`
	Enabled          bool           `json:"enabled"`
	Description      string         `json:"description,omitempty"`
	PreserveSchedule bool           `json:"preserve_schedule,omitempty"`
}

// ScheduleUpsert creates or updates a module-managed scheduled job; the system module answers it.
var ScheduleUpsert = RequestOf[ManagedScheduledJob, bool]("aula.schedule.upsert")

// ScheduleDelete removes a module-managed scheduled job by key; the system module answers it.
var ScheduleDelete = RequestOf[string, bool]("aula.schedule.delete")

// UpsertScheduledJob creates or updates a module-managed scheduled job in the host scheduler.
// Without a scheduler module it does nothing.
func (kit *Kit) UpsertScheduledJob(ctx context.Context, job ManagedScheduledJob) error {
	job.Key = strings.TrimSpace(job.Key)
	if job.Key == "" {
		return errors.New("aula: managed scheduled job requires a key")
	}
	_, err := Request(ctx, kit, ScheduleUpsert, job)
	if errors.Is(err, ErrNoHandler) {
		return nil
	}
	return err
}

// DeleteScheduledJob removes a module-managed scheduled job by key.
// Without a scheduler module it does nothing.
func (kit *Kit) DeleteScheduledJob(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	_, err := Request(ctx, kit, ScheduleDelete, key)
	if errors.Is(err, ErrNoHandler) {
		return nil
	}
	return err
}

// TaskHandler executes a scheduled task with JSON-decoded parameters.
type TaskHandler func(ctx context.Context, params map[string]any) error

// QueueDefinition describes one named queue registered by a module.
type QueueDefinition struct {
	Name           string   `json:"name"`
	Label          string   `json:"label"`
	LabelKey       string   `json:"label_key,omitempty"`
	Description    string   `json:"description,omitempty"`
	Driver         string   `json:"driver,omitempty"`
	Workers        []string `json:"workers,omitempty"`
	Retry          int      `json:"retry,omitempty"`
	TimeoutSec     int      `json:"timeout_sec,omitempty"`
	RetentionHours int      `json:"retention_hours,omitempty"`
	Module         string   `json:"module,omitempty"`
}

// WorkerDefinition describes one named worker group registered by a module.
type WorkerDefinition struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	LabelKey    string   `json:"label_key,omitempty"`
	Description string   `json:"description,omitempty"`
	Queues      []string `json:"queues,omitempty"`
	Concurrency int      `json:"concurrency,omitempty"`
	Module      string   `json:"module,omitempty"`
}

// QueueDefinitions is the collection payload for QueueDefinitionsEvent.
type QueueDefinitions struct {
	Queues  []QueueDefinition  `json:"queues"`
	Workers []WorkerDefinition `json:"workers"`
}

// AddScheduledTask registers a task on Runa's unified task registry and exposes its metadata
// through ScheduleTasksEvent so both built-in modules and plugin processes share one contract.
func (kit *Kit) AddScheduledTask(spec ScheduledTask, handler TaskHandler) error {
	spec.Key = strings.TrimSpace(spec.Key)
	if spec.Key == "" {
		return errors.New("aula: scheduled task requires a key")
	}
	if handler == nil {
		return errors.New("aula: scheduled task requires a handler")
	}
	if strings.TrimSpace(spec.Label) == "" && strings.TrimSpace(spec.LabelKey) == "" {
		spec.Label = spec.Key
	}
	spec.Module = kit.module

	if kit.tasks != nil {
		kit.tasks.Register[map[string]any](spec.Key, func(ctx context.Context, item *task.TaskOf[map[string]any]) error {
			params := item.Payload
			if params == nil {
				params = map[string]any{}
			}
			return handler(ctx, params)
		})
	}
	kit.Events().On(ScheduleTasksEvent, func(_ context.Context, item *event.EventOf[*ScheduledTasks]) error {
		if item.Payload != nil {
			item.Payload.Items = append(item.Payload.Items, spec)
		}
		return nil
	}, event.ListenerName(kit.module+".schedule.task."+spec.Key))
	kit.Events().On(ScheduleExecuteEventPrefix+spec.Key, func(ctx context.Context, item *event.EventOf[map[string]any]) error {
		params := item.Payload
		if params == nil {
			params = map[string]any{}
		}
		return handler(ctx, params)
	}, event.ListenerName(kit.module+".schedule.exec."+spec.Key))
	return nil
}

// CollectScheduledTasks gathers all event-registered tasks and merges any raw runa/task registrations.
func (kit *Kit) CollectScheduledTasks(ctx context.Context) ([]ScheduledTask, error) {
	payload := &ScheduledTasks{}
	if err := kit.Events().Emit(ctx, ScheduleTasksEvent, payload); err != nil {
		return nil, err
	}
	byKey := make(map[string]ScheduledTask, len(payload.Items))
	for _, entry := range payload.Items {
		entry.Key = strings.TrimSpace(entry.Key)
		if entry.Key == "" {
			continue
		}
		byKey[entry.Key] = entry
	}
	if kit.tasks != nil {
		for _, info := range kit.tasks.Info() {
			if info.Meta["aula.internal"] == true {
				continue
			}
			if _, exists := byKey[info.Name]; exists {
				continue
			}
			byKey[info.Name] = ScheduledTask{Key: info.Name, Label: info.Name}
		}
	}
	items := make([]ScheduledTask, 0, len(byKey))
	for _, item := range byKey {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Key < items[j].Key })
	return items, nil
}

// DispatchScheduledTask executes a registered task directly or through Runa's unified queue dispatcher.
func (kit *Kit) DispatchScheduledTask(ctx context.Context, taskKey string, params map[string]any, queueName string, mode string) (string, error) {
	taskKey = strings.TrimSpace(taskKey)
	if taskKey == "" {
		return "", errors.New("aula: task key is required")
	}
	if params == nil {
		params = map[string]any{}
	}
	queued := strings.EqualFold(strings.TrimSpace(mode), "queue")
	var options []task.DispatchOption
	if queued {
		if kit.tasks == nil || !kit.tasks.HasQueueDispatcher() {
			return "", errors.New("aula: scheduled task queue dispatcher is not configured")
		}
		queueName = strings.TrimSpace(queueName)
		if queueName == "" {
			queueName = queue.DefaultQueue
		}
		options = append(options, task.Queue(queueName))
	}
	if kit.tasks != nil {
		if _, ok := kit.tasks.PayloadType(taskKey); ok {
			return kit.tasks.Dispatch(ctx, taskKey, params, options...)
		}
	}
	// A direct call from a process plugin is forwarded to the host; the
	// plugin's local registry cannot tell us which host listeners exist.
	if queued || kit.eventTransport == nil {
		if _, err := kit.scheduledEventListeners(taskKey); err != nil {
			return "", err
		}
	}
	if queued {
		return kit.tasks.Dispatch(ctx, scheduledEventTaskName, scheduledEventTask{Key: taskKey, Params: params}, options...)
	}
	if err := kit.Events().Emit(ctx, ScheduleExecuteEventPrefix+taskKey, params); err != nil {
		return "", err
	}
	return "", nil
}

type scheduledEventTask struct {
	Key    string         `json:"key"`
	Params map[string]any `json:"params"`
}

func (kit *Kit) scheduledEventListeners(key string) ([]event.Info, error) {
	name := ScheduleExecuteEventPrefix + key
	listeners := slices.DeleteFunc(kit.Events().Info(), func(info event.Info) bool { return info.Name != name })
	if len(listeners) == 0 {
		return nil, fmt.Errorf("aula: scheduled task %s has no execution listener", key)
	}
	for _, listener := range listeners {
		if message, _ := listener.Meta[scheduledExecutorErrorMeta].(string); message != "" {
			return nil, errors.New(message)
		}
	}
	return listeners, nil
}

func (kit *Kit) invokeScheduledEvent(ctx context.Context, key string, data *json.RawMessage, meta map[string]any) error {
	listeners, err := kit.scheduledEventListeners(key)
	if err != nil {
		return err
	}
	for _, listener := range listeners {
		if err := kit.events.InvokeRawListener(ctx, listener.Name, listener.Listener, data, meta); err != nil {
			return err
		}
	}
	return nil
}

// One host task bridges the queue to event-only tasks. The worker resolves the
// current listeners at execution time, including after plugin restarts.
func (kit *Kit) registerScheduledEventTask() {
	if kit.tasks == nil {
		return
	}
	kit.tasks.Register[scheduledEventTask](scheduledEventTaskName, func(ctx context.Context, item *task.TaskOf[scheduledEventTask]) error {
		payload, err := json.Marshal(item.Payload.Params)
		if err != nil {
			return err
		}
		data := json.RawMessage(payload)
		return kit.invokeScheduledEvent(ctx, item.Payload.Key, &data, nil)
	}, task.Meta("aula.internal", true))
}

// AddQueue registers a queue on Runa's queue registry and declares its metadata via QueueDefinitionsEvent.
func (kit *Kit) AddQueue(def QueueDefinition, opts ...queue.QueueOption) error {
	def.Name = strings.TrimSpace(def.Name)
	if def.Name == "" {
		return errors.New("aula: queue requires a name")
	}
	if strings.TrimSpace(def.Label) == "" && strings.TrimSpace(def.LabelKey) == "" {
		def.Label = def.Name
	}
	def.Module = kit.module

	if kit.queues != nil {
		qOpts := make([]queue.QueueOption, 0, len(opts)+5)
		if def.Driver != "" {
			qOpts = append(qOpts, queue.Use(def.Driver))
		}
		if len(def.Workers) > 0 {
			qOpts = append(qOpts, queue.Workers(def.Workers...))
		}
		if def.Retry > 0 {
			qOpts = append(qOpts, queue.Retry(def.Retry))
		}
		if def.TimeoutSec > 0 {
			qOpts = append(qOpts, queue.Timeout(time.Duration(def.TimeoutSec)*time.Second))
		}
		if def.RetentionHours > 0 {
			qOpts = append(qOpts, queue.Retention(time.Duration(def.RetentionHours)*time.Hour))
		}
		qOpts = append(qOpts, opts...)
		kit.queues.Queue(def.Name, qOpts...)
	}
	kit.Events().On(QueueDefinitionsEvent, func(_ context.Context, item *event.EventOf[*QueueDefinitions]) error {
		if item.Payload != nil {
			item.Payload.Queues = append(item.Payload.Queues, def)
		}
		return nil
	}, event.ListenerName(kit.module+".queue.def."+def.Name))
	return nil
}

// AddQueueWorker registers a worker group on Runa's queue registry and declares its metadata via QueueDefinitionsEvent.
func (kit *Kit) AddQueueWorker(def WorkerDefinition, opts ...queue.WorkerOption) error {
	def.Name = strings.TrimSpace(def.Name)
	if def.Name == "" {
		return errors.New("aula: worker requires a name")
	}
	if strings.TrimSpace(def.Label) == "" && strings.TrimSpace(def.LabelKey) == "" {
		def.Label = def.Name
	}
	def.Module = kit.module

	if kit.queues != nil {
		wOpts := make([]queue.WorkerOption, 0, len(opts)+1)
		if def.Concurrency > 0 {
			wOpts = append(wOpts, queue.Concurrency(def.Concurrency))
		}
		wOpts = append(wOpts, opts...)
		kit.queues.Worker(def.Name, wOpts...)
	}
	kit.Events().On(QueueDefinitionsEvent, func(_ context.Context, item *event.EventOf[*QueueDefinitions]) error {
		if item.Payload != nil {
			item.Payload.Workers = append(item.Payload.Workers, def)
		}
		return nil
	}, event.ListenerName(kit.module+".queue.worker."+def.Name))
	return nil
}

// CollectQueueDefinitions gathers queue and worker metadata declared via QueueDefinitionsEvent
// and merges live entries from Runa's queue registry.
func (kit *Kit) CollectQueueDefinitions(ctx context.Context) (*QueueDefinitions, error) {
	payload := &QueueDefinitions{}
	if err := kit.Events().Emit(ctx, QueueDefinitionsEvent, payload); err != nil {
		return nil, err
	}
	queuesByName := make(map[string]QueueDefinition, len(payload.Queues))
	for _, entry := range payload.Queues {
		if name := strings.TrimSpace(entry.Name); name != "" {
			queuesByName[name] = entry
		}
	}
	workersByName := make(map[string]WorkerDefinition, len(payload.Workers))
	for _, entry := range payload.Workers {
		if name := strings.TrimSpace(entry.Name); name != "" {
			workersByName[name] = entry
		}
	}
	if kit.queues != nil {
		for _, info := range kit.queues.QueueInfo(ctx) {
			def, exists := queuesByName[info.Name]
			if !exists {
				def = QueueDefinition{Name: info.Name, Label: info.Name}
			}
			def.Driver = info.Driver
			def.Workers = append([]string(nil), info.Workers...)
			queuesByName[info.Name] = def
		}
		for _, info := range kit.queues.WorkerInfo(ctx) {
			def, exists := workersByName[info.Name]
			if !exists {
				def = WorkerDefinition{Name: info.Name, Label: info.Name}
			}
			def.Queues = append([]string(nil), info.Queues...)
			def.Concurrency = info.Concurrency
			workersByName[info.Name] = def
		}
	}
	result := &QueueDefinitions{
		Queues:  make([]QueueDefinition, 0, len(queuesByName)),
		Workers: make([]WorkerDefinition, 0, len(workersByName)),
	}
	for _, q := range queuesByName {
		result.Queues = append(result.Queues, q)
	}
	for _, w := range workersByName {
		result.Workers = append(result.Workers, w)
	}
	sort.Slice(result.Queues, func(i, j int) bool { return result.Queues[i].Name < result.Queues[j].Name })
	sort.Slice(result.Workers, func(i, j int) bool { return result.Workers[i].Name < result.Workers[j].Name })
	return result, nil
}

type queueWorkerContextKey struct{}

// QueueWorkerFromContext returns the worker group name executing the current queue job.
func QueueWorkerFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if name, ok := ctx.Value(queueWorkerContextKey{}).(string); ok {
		return name
	}
	return ""
}

func (kit *Kit) installQueueWorkerTags() {
	if kit == nil || kit.queues == nil {
		return
	}
	for _, info := range kit.queues.WorkerInfo(context.Background()) {
		workerName := info.Name
		kit.queues.Use(workerName, func(next queue.HandlerFunc) queue.HandlerFunc {
			return func(ctx context.Context, message *queue.JobMessage) error {
				return next(context.WithValue(ctx, queueWorkerContextKey{}, workerName), message)
			}
		})
	}
}

type kitTaskQueueDispatcher struct {
	queues *queue.Registry
}

func (d kitTaskQueueDispatcher) Dispatch(ctx context.Context, message task.Message) (string, error) {
	body, err := json.Marshal(message)
	if err != nil {
		return "", err
	}
	return d.queues.PushMessage(ctx, message.Queue, queue.InternalTaskJob, body, queue.PushOptions{
		Delay:          message.Delay,
		Timeout:        message.Timeout,
		Retry:          message.Retry,
		Unique:         message.Unique,
		UniqueStrategy: message.UniqueStrategy,
		UniqueTTL:      message.UniqueTTL,
		Meta:           message.Meta,
	})
}

func (d kitTaskQueueDispatcher) DispatchEvent(ctx context.Context, message task.Message) (string, error) {
	body, err := json.Marshal(message)
	if err != nil {
		return "", err
	}
	return d.queues.PushMessage(ctx, message.Queue, queue.InternalEventJob, body, queue.PushOptions{
		Delay:   message.Delay,
		Timeout: message.Timeout,
		Retry:   message.Retry,
		Meta:    message.Meta,
	})
}

func (kit *Kit) wireTaskQueueFallback() {
	if kit == nil || kit.queues == nil {
		return
	}
	dispatcher := kitTaskQueueDispatcher{queues: kit.queues}
	if kit.tasks != nil && !kit.tasks.HasQueueDispatcher() {
		kit.queues.Job[task.Message](queue.InternalTaskJob, func(ctx context.Context, job *queue.Job[task.Message]) error {
			message := job.Payload
			message.ID = job.ID
			message.Attempt = job.Attempt
			message.Queue = ""
			message.Delay = 0
			_, err := kit.tasks.DispatchRaw(ctx, message)
			return err
		})
		kit.tasks.QueueDispatcher(dispatcher)
	}
	if kit.events != nil && !kit.events.HasDispatcher() {
		kit.queues.Job[task.Message](queue.InternalEventJob, func(ctx context.Context, job *queue.Job[task.Message]) error {
			message := job.Payload
			message.ID = job.ID
			message.Attempt = job.Attempt
			return kit.events.DispatchMessage(ctx, message)
		})
		kit.events.Dispatcher(dispatcher)
	}
}

// queueHost starts one runa/queue.Unit per registered worker group during serve.
type queueHost struct {
	kit       *Kit
	lifecycle *semaphore.Weighted // owns units throughout Start, Drain, and Stop
	mu        sync.Mutex          // status remains observable while workers drain
	status    host.Status
	units     []*queue.Unit
}

func newQueueHost(kit *Kit) *queueHost {
	return &queueHost{kit: kit, lifecycle: semaphore.NewWeighted(1)}
}

func (h *queueHost) Name() string { return "queue" }

func (h *queueHost) Status() host.Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.status == "" {
		return host.Created
	}
	return h.status
}

func (h *queueHost) setStatus(status host.Status) {
	h.mu.Lock()
	h.status = status
	h.mu.Unlock()
}

func (h *queueHost) Start(ctx context.Context) error {
	if err := h.lifecycle.Acquire(ctx, 1); err != nil {
		return err
	}
	defer h.lifecycle.Release(1)
	if h.Status() == host.Running {
		return nil
	}
	// A timed-out Stop retains its workers. Finish stopping before replacing them.
	if len(h.units) > 0 {
		if err := h.stop(ctx); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	h.setStatus(host.Starting)
	if h.kit != nil && h.kit.queues != nil {
		for _, info := range h.kit.queues.WorkerInfo(ctx) {
			unit := queue.NewUnit(h.kit.queues, info.Name)
			if err := ctx.Err(); err != nil {
				stopErr := h.stop(ctx)
				return errors.Join(err, stopErr)
			}
			if err := unit.Start(ctx); err != nil {
				stopErr := h.stop(ctx)
				h.setStatus(host.Failed)
				return errors.Join(err, stopErr)
			}
			h.units = append(h.units, unit)
		}
	}
	h.setStatus(host.Running)
	return nil
}

func (h *queueHost) Drain(ctx context.Context) error {
	if err := h.lifecycle.Acquire(ctx, 1); err != nil {
		return err
	}
	defer h.lifecycle.Release(1)
	var err error
	for _, unit := range h.units {
		err = errors.Join(err, unit.Drain(ctx))
	}
	return err
}

func (h *queueHost) Stop(ctx context.Context) error {
	if err := h.lifecycle.Acquire(ctx, 1); err != nil {
		return err
	}
	defer h.lifecycle.Release(1)
	return h.stop(ctx)
}

func (h *queueHost) stop(ctx context.Context) error {
	h.setStatus(host.Stopping)
	var failures error
	h.units = slices.DeleteFunc(h.units, func(unit *queue.Unit) bool {
		err := unit.Stop(ctx)
		failures = errors.Join(failures, err)
		return err == nil
	})
	if failures != nil {
		h.setStatus(host.Failed)
	} else {
		h.setStatus(host.Stopped)
	}
	return failures
}
