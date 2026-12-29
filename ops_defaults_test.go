package aula

import (
	"context"
	"testing"
)

func TestDedicatedWorkerAndScheduleDefaults(t *testing.T) {
	kit := New().Kit().forModule("reports")
	ctx := t.Context()
	worker := WorkerDefinition{Name: " report-worker ", Concurrency: 2}
	if err := kit.AddWorkerQueue(QueueDefinition{}, worker); err == nil {
		t.Fatal("accepted empty queue name")
	}
	if err := kit.AddWorkerQueue(QueueDefinition{Name: " reports ", Retry: 2}, worker); err != nil {
		t.Fatal(err)
	}
	defs, err := kit.CollectQueueDefinitions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var workers, queues int
	for _, w := range defs.Workers {
		if w.Name == "report-worker" {
			workers++
			if len(w.Queues) != 1 || w.Queues[0] != "reports" {
				t.Fatalf("worker: %+v", w)
			}
		}
	}
	for _, q := range defs.Queues {
		if q.Name == "reports" {
			queues++
			if len(q.Workers) != 1 || q.Workers[0] != "report-worker" || q.Retry != 2 {
				t.Fatalf("queue: %+v", q)
			}
		}
	}
	if workers != 1 || queues != 1 {
		t.Fatalf("workers=%d queues=%d", workers, queues)
	}
	spec := ScheduledTask{Key: "reports.refresh", DefaultCron: "0 3 * * *", DefaultQueue: "reports", Label: "Refresh", LabelKey: " reports.task.refresh "}
	if err := kit.EnsureScheduledJob(ctx, spec); err != nil {
		t.Fatal(err)
	}
	var job ManagedScheduledJob
	if err := Handle(kit, ScheduleUpsert, func(_ context.Context, j ManagedScheduledJob) (bool, error) { job = j; return true, nil }); err != nil {
		t.Fatal(err)
	}
	if err := kit.EnsureScheduledJob(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if job.Key != spec.Key || job.TaskKey != spec.Key || job.NameKey != "reports.task.refresh" || job.Mode != "queue" || job.Queue != "reports" || job.CronExpr != spec.DefaultCron || !job.PreserveSchedule || !job.Enabled {
		t.Fatalf("job: %+v", job)
	}
}

func TestDefaultJobKeyPreservesLegacySchedule(t *testing.T) {
	kit := New().Kit()
	var job ManagedScheduledJob
	if err := Handle(kit, ScheduleUpsert, func(_ context.Context, j ManagedScheduledJob) (bool, error) { job = j; return true, nil }); err != nil {
		t.Fatal(err)
	}
	spec := ScheduledTask{Key: "reports.refresh", DefaultJobKey: "legacy:refresh", DefaultCron: "0 3 * * *"}
	if err := kit.EnsureScheduledJob(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	if job.Key != spec.DefaultJobKey || job.TaskKey != spec.Key {
		t.Fatalf("job: %+v", job)
	}
}
