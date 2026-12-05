package aula_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/queue"
)

func TestScheduledEventErrorsReachCallerAndWorker(t *testing.T) {
	ctx := t.Context()
	app := aula.New()
	kit := app.Kit()
	failure := errors.New("scheduled listener failed")
	// A process plugin exports this listener info; neither isolation nor a
	// second, listener-owned queue may hide the result from the scheduler.
	opts := []event.ListenerOption{event.Isolate(), event.Queue("unrelated")}
	kit.Events().On(aula.ScheduleExecuteEventPrefix+"typed", func(context.Context, *event.EventOf[map[string]any]) error { return failure }, opts...)
	kit.Events().OnRaw(aula.ScheduleExecuteEventPrefix+"raw", func(context.Context, *event.RawEvent) error { return failure }, opts...)
	kit.Events().OnRaw("ordinary", func(context.Context, *event.RawEvent) error { return failure })

	driver := queue.MemoryDriver()
	kit.Queues().RegisterDriver("schedule-test", driver)
	if err := kit.AddQueueWorker(aula.WorkerDefinition{Name: "reports"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.AddQueue(aula.QueueDefinition{Name: "reports", Workers: []string{"reports"}, Driver: "schedule-test"}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	if err := kit.Events().Emit(ctx, "ordinary", "payload"); err != nil {
		t.Fatalf("ordinary listener was not isolated: %v", err)
	}
	for _, key := range []string{"typed", "raw"} {
		if _, err := kit.DispatchScheduledTask(ctx, key, nil, "reports", "direct"); !errors.Is(err, failure) {
			t.Fatalf("direct %s returned %v, want listener failure", key, err)
		}
	}
	if _, err := kit.DispatchScheduledTask(ctx, "missing", nil, "", "direct"); err == nil {
		t.Fatal("direct dispatch reported success without a listener")
	}
	id, err := kit.DispatchScheduledTask(ctx, "raw", nil, "reports", "queue")
	if err != nil || id == "" {
		t.Fatalf("queue admission: id=%q err=%v", id, err)
	}
	worker := queue.NewUnit(kit.Queues(), "reports")
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		jobs, err := driver.List(ctx, "reports", queue.JobQuery{State: queue.StateFailed})
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) == 1 {
			if jobs[0].ID != id || jobs[0].LastError != failure.Error() {
				t.Fatalf("failed job: %+v", jobs[0])
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("worker did not record job %q as failed", id)
}

func TestDirectScheduledEventUsesHostTransport(t *testing.T) {
	kit := aula.New().Kit()
	failure := errors.New("host execution failed")
	kit.SetEventTransport(func(_ context.Context, name string, _ *json.RawMessage, _ ...event.EmitOption) error {
		if name != aula.ScheduleExecuteEventPrefix+"remote" {
			t.Fatalf("unexpected host event: %s", name)
		}
		return failure
	})
	if _, err := kit.DispatchScheduledTask(t.Context(), "remote", nil, "", "direct"); !errors.Is(err, failure) {
		t.Fatalf("remote dispatch returned %v, want host failure", err)
	}
}
