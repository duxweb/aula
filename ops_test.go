package aula

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/host"
	"github.com/duxweb/runa/queue"
)

func TestScheduledTaskAndQueueContracts(t *testing.T) {
	ctx := context.Background()
	app := New()
	kit := app.Kit().forModule("demo")

	var ran atomic.Int32
	if err := kit.AddQueueWorker(WorkerDefinition{
		Name:        "reports",
		Label:       "Reports worker",
		Concurrency: 2,
	}); err != nil {
		t.Fatalf("AddQueueWorker: %v", err)
	}
	if err := kit.AddQueue(QueueDefinition{
		Name:    "reports",
		Label:   "Reports queue",
		Workers: []string{"reports"},
		Retry:   1,
	}); err != nil {
		t.Fatalf("AddQueue: %v", err)
	}
	if err := kit.AddScheduledTask(ScheduledTask{
		Key:          "demo.ping",
		Label:        "Demo ping",
		DefaultCron:  "*/5 * * * *",
		DefaultQueue: "reports",
		AIAllowed:    true,
	}, func(_ context.Context, params map[string]any) error {
		if params["mode"] == "ok" {
			ran.Add(1)
		}
		return nil
	}); err != nil {
		t.Fatalf("AddScheduledTask: %v", err)
	}

	if err := app.Freeze(ctx); err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	cleanupTestApp(t, app)

	tasks, err := kit.CollectScheduledTasks(ctx)
	if err != nil {
		t.Fatalf("CollectScheduledTasks: %v", err)
	}
	foundTask := false
	for _, item := range tasks {
		if item.Key == "demo.ping" && item.AIAllowed && item.DefaultQueue == "reports" {
			foundTask = true
		}
	}
	if !foundTask {
		t.Fatalf("expected demo.ping in collected tasks, got %+v", tasks)
	}

	defs, err := kit.CollectQueueDefinitions(ctx)
	if err != nil {
		t.Fatalf("CollectQueueDefinitions: %v", err)
	}
	foundQueue, foundWorker := false, false
	for _, q := range defs.Queues {
		if q.Name == "reports" && q.Label == "Reports queue" {
			foundQueue = true
		}
	}
	for _, w := range defs.Workers {
		if w.Name == "reports" && w.Concurrency == 2 {
			foundWorker = true
		}
	}
	if !foundQueue || !foundWorker {
		t.Fatalf("expected reports queue and worker in %+v", defs)
	}

	// Direct execution runs inline.
	if _, err := kit.DispatchScheduledTask(ctx, "demo.ping", map[string]any{"mode": "ok"}, "reports", "direct"); err != nil {
		t.Fatalf("DispatchScheduledTask direct: %v", err)
	}
	if ran.Load() != 1 {
		t.Fatalf("expected direct run count 1, got %d", ran.Load())
	}

	// Queued execution dispatches through runa/queue and executes via worker unit.
	unit := queue.NewUnit(kit.Queues(), "reports")
	if err := unit.Start(ctx); err != nil {
		t.Fatalf("worker Start: %v", err)
	}
	defer func() { _ = unit.Stop(context.Background()) }()

	jobID, err := kit.DispatchScheduledTask(ctx, "demo.ping", map[string]any{"mode": "ok"}, "reports", "queue")
	if err != nil || jobID == "" {
		t.Fatalf("DispatchScheduledTask queue: id=%q err=%v", jobID, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && ran.Load() < 2 {
		time.Sleep(20 * time.Millisecond)
	}
	if ran.Load() != 2 {
		t.Fatalf("expected queued run count 2, got %d", ran.Load())
	}
}

func TestEventOnlyScheduledTaskQueuesForWorker(t *testing.T) {
	ctx := t.Context()
	app := New()
	kit := app.Kit()
	const key = "sample.scheduled"
	const queueName = "reports"
	const eventName = ScheduleExecuteEventPrefix + key
	type execution struct {
		worker string
		value  string
	}
	executions := make(chan execution, 4)
	// The host sees process-plugin execute handlers as raw event listeners,
	// with no native task registered under the plugin's key.
	kit.Events().OnRaw(eventName, func(ctx context.Context, item *event.RawEvent) error {
		var params map[string]string
		if err := json.Unmarshal(item.Payload, &params); err != nil {
			return err
		}
		executions <- execution{worker: QueueWorkerFromContext(ctx), value: params["value"]}
		return nil
	}, event.ListenerName("sample.schedule.exec."+key))
	if _, err := kit.DispatchScheduledTask(ctx, key, nil, queueName, "queue"); err == nil || !strings.Contains(err.Error(), "queue dispatcher") || len(executions) != 0 {
		t.Fatalf("queue without a dispatcher returned %v after %d executions", err, len(executions))
	}
	if err := kit.AddQueueWorker(WorkerDefinition{Name: queueName}); err != nil {
		t.Fatal(err)
	}
	if err := kit.AddQueue(QueueDefinition{Name: queueName, Workers: []string{queueName}}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	if _, err := kit.DispatchScheduledTask(ctx, key, map[string]any{"value": "direct"}, queueName, "direct"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-executions:
		if got != (execution{value: "direct"}) {
			t.Fatalf("direct execution = %+v", got)
		}
	default:
		t.Fatal("direct execution did not run inline")
	}
	if _, err := kit.DispatchScheduledTask(ctx, "sample.missing", nil, queueName, "queue"); err == nil {
		t.Fatal("queued a task with no execution listener")
	}
	jobID, err := kit.DispatchScheduledTask(ctx, key, map[string]any{"value": "queued"}, queueName, "queue")
	if err != nil || jobID == "" || len(executions) != 0 {
		t.Fatalf("queue dispatch id=%q err=%v ran inline=%t", jobID, err, len(executions) != 0)
	}
	unit := queue.NewUnit(kit.Queues(), queueName)
	if err := unit.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unit.Stop(context.Background()) })
	select {
	case got := <-executions:
		if got != (execution{worker: queueName, value: "queued"}) {
			t.Fatalf("queued execution = %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not execute the queued event-only task")
	}
}

type blockingWorkerDriver struct {
	queue.Driver
	queue.WorkerState
	inspecting, resume    chan struct{}
	unregistering, finish chan struct{}
}

func (driver *blockingWorkerDriver) Instances(ctx context.Context, name string) ([]queue.WorkerInstance, error) {
	if driver.inspecting != nil {
		select {
		case driver.inspecting <- struct{}{}:
			select {
			case <-driver.resume:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		default:
		}
	}
	return driver.WorkerState.Instances(ctx, name)
}

func (driver *blockingWorkerDriver) Unregister(ctx context.Context, id string) error {
	if driver.unregistering != nil {
		select {
		case driver.unregistering <- struct{}{}:
			<-driver.finish
		default:
		}
	}
	return driver.WorkerState.Unregister(ctx, id)
}

func TestQueueHostSerializesStartAndStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	memory := queue.MemoryDriver()
	driver := &blockingWorkerDriver{Driver: memory, WorkerState: memory.(queue.WorkerState), inspecting: make(chan struct{}, 1), resume: make(chan struct{})}
	registry := queue.New()
	registry.RegisterDriver(queue.DefaultDriver, driver)
	h := newQueueHost(&Kit{queues: registry})
	started := make(chan error, 1)
	go func() { started <- h.Start(ctx) }()
	select {
	case <-driver.inspecting:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if h.Status() != host.Starting {
		t.Fatalf("status during inspection: %s", h.Status())
	}
	wait, done := context.WithTimeout(ctx, 25*time.Millisecond)
	defer done()
	if err := h.Drain(wait); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("drain waiting for start: %v", err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- h.Stop(ctx) }()
	close(driver.resume)
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	workers, err := driver.WorkerState.Instances(ctx, queue.DefaultWorker)
	if err != nil || len(workers) != 0 || len(h.units) != 0 || h.Status() != host.Stopped {
		t.Fatalf("after stop: workers=%v units=%d status=%s err=%v", workers, len(h.units), h.Status(), err)
	}
}

func TestQueueHostRetainsWorkerAfterStopTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	memory := queue.MemoryDriver()
	driver := &blockingWorkerDriver{Driver: memory, WorkerState: memory.(queue.WorkerState), unregistering: make(chan struct{}, 1), finish: make(chan struct{})}
	registry := queue.New()
	registry.RegisterDriver(queue.DefaultDriver, driver)
	h := newQueueHost(&Kit{queues: registry})
	defer func() { close(driver.finish); _ = h.Stop(context.Background()) }()
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	original := h.units[0]
	wait, done := context.WithTimeout(ctx, 30*time.Millisecond)
	defer done()
	if err := h.Stop(wait); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked worker stop: %v", err)
	}
	select {
	case <-driver.unregistering:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	wait, done = context.WithTimeout(ctx, 25*time.Millisecond)
	defer done()
	if err := h.Start(wait); !errors.Is(err, context.DeadlineExceeded) || len(h.units) != 1 || h.units[0] != original || h.Status() != host.Failed {
		t.Fatalf("replaced blocked worker: status=%s, err=%v", h.Status(), err)
	}
	driver.finish <- struct{}{}
	if err := h.Start(ctx); err != nil || len(h.units) != 1 || h.units[0] == original || original.Status() != host.Stopped {
		t.Fatalf("could not restart: old=%s err=%v", original.Status(), err)
	}
}

func cleanupTestApp(t *testing.T, app *App) {
	t.Helper()
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
}
