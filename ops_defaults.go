package aula

import (
	"context"
	"errors"
	"strings"
)

// AddWorkerQueue registers a queue with one dedicated worker group. For
// shared groups use AddQueueWorker and AddQueue separately.
func (kit *Kit) AddWorkerQueue(def QueueDefinition, worker WorkerDefinition) error {
	def.Name = strings.TrimSpace(def.Name)
	worker.Name = strings.TrimSpace(worker.Name)
	if def.Name == "" || worker.Name == "" {
		return errors.New("aula: queue and worker names are required")
	}
	if len(def.Workers) != 0 || len(worker.Queues) != 0 {
		return errors.New("aula: dedicated queue and worker bindings must be implicit")
	}
	def.Workers = []string{worker.Name}
	worker.Queues = []string{def.Name}
	if err := kit.AddQueueWorker(worker); err != nil {
		return err
	}
	return kit.AddQueue(def)
}

// EnsureScheduledJob seeds a task's default job during Boot. Register the same
// spec with AddScheduledTask during Register. Existing schedules are preserved.
// Use UpsertScheduledJob for multiple jobs per task or custom settings.
func (kit *Kit) EnsureScheduledJob(ctx context.Context, spec ScheduledTask) error {
	key := strings.TrimSpace(spec.Key)
	cron := strings.TrimSpace(spec.DefaultCron)
	if key == "" || cron == "" {
		return errors.New("aula: default scheduled job requires a task key and cron expression")
	}
	name := strings.TrimSpace(spec.Label)
	if name == "" {
		name = key
	}
	jobKey := strings.TrimSpace(spec.DefaultJobKey)
	if jobKey == "" {
		jobKey = key
	}
	job := ManagedScheduledJob{
		Key:              jobKey,
		TaskKey:          key,
		Name:             name,
		NameKey:          strings.TrimSpace(spec.LabelKey),
		CronExpr:         cron,
		Enabled:          true,
		PreserveSchedule: true,
		Description:      spec.Description,
		AllowConcurrent:  spec.AllowConcurrent,
	}
	if q := strings.TrimSpace(spec.DefaultQueue); q != "" {
		job.Queue = q
		job.Mode = "queue"
	}
	return kit.UpsertScheduledJob(ctx, job)
}
