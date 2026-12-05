package aula

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/queue"
)

func TestLegacyPluginScheduledExecutorFailsClosed(t *testing.T) {
	ctx := t.Context()
	app := New()
	kit := app.Kit()
	driver := queue.MemoryDriver()
	kit.Queues().RegisterDriver("schedule-test", driver)
	if err := kit.AddQueueWorker(WorkerDefinition{Name: "reports"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.AddQueue(QueueDefinition{Name: "reports", Workers: []string{"reports"}, Driver: "schedule-test"}); err != nil {
		t.Fatal(err)
	}
	const key = "isolated"
	kit.Events().OnRaw(ScheduleExecuteEventPrefix+key, func(context.Context, *event.RawEvent) error { return nil }, event.ListenerName("before-replacement"))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	id, err := kit.DispatchScheduledTask(ctx, key, nil, "reports", "queue")
	if err != nil || id == "" {
		t.Fatalf("queue admission before replacement: id=%q err=%v", id, err)
	}
	kit.Events().Off(ScheduleExecuteEventPrefix+key, "before-replacement")

	manager := &pluginManager{app: app}
	process := &pluginProcess{}
	registration := wire.Registration{Network: "tcp", Address: "127.0.0.1:1", Pages: []PageRoute{{Name: "old.page", Path: "/old", Page: "still-available.json"}}, Listeners: []event.Info{
		{Name: ScheduleExecuteEventPrefix + key, Listener: "first", Isolated: true},
		{Name: ScheduleExecuteEventPrefix + "async", Listener: "second", Async: true, Queue: "legacy-queue"},
	}}
	if err := manager.register(ctx, "old", process, registration); err != nil {
		t.Fatal(err)
	}
	defer manager.unregister("old", process)
	if page, ok := kit.PageRegistry().Get("old.page"); !ok || page.Page != "still-available.json" {
		t.Fatal("incompatible executor disabled an unrelated page")
	}
	for _, k := range []string{key, "async"} {
		for _, mode := range []string{"direct", "queue"} {
			if id, err := kit.DispatchScheduledTask(ctx, k, nil, "reports", mode); id != "" || err == nil || !strings.Contains(err.Error(), "rebuild plugin old") {
				t.Fatalf("%s %s: id=%q err=%v", k, mode, id, err)
			}
		}
		if err := kit.Events().Emit(ctx, ScheduleExecuteEventPrefix+k, map[string]any{}); err == nil || !strings.Contains(err.Error(), "rebuild plugin old") {
			t.Fatalf("ordinary emit bypassed legacy guard for %s: %v", k, err)
		}
	}
	worker := queue.NewUnit(kit.Queues(), "reports")
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer worker.Stop(context.Background())
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		jobs, err := driver.List(ctx, "reports", queue.JobQuery{State: queue.StateFailed})
		if err != nil {
			t.Fatal(err)
		}
		if len(jobs) == 1 && jobs[0].ID == id && strings.Contains(jobs[0].LastError, "rebuild plugin old") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("already queued job %s did not fail with the replacement executor diagnostic", id)
}

func TestPluginForwardedScheduleRequiresHostExecutor(t *testing.T) {
	app := New()
	manager := &pluginManager{app: app}
	process := &pluginProcess{}
	client := New().Kit()
	client.SetEventTransport(func(ctx context.Context, name string, raw *json.RawMessage, _ ...event.EmitOption) error {
		data, err := json.Marshal(wire.EventCall{Name: name, Payload: *raw})
		if err != nil {
			return err
		}
		*raw, err = manager.callback(ctx, process, wire.Request{Method: "event", Data: data})
		return err
	})
	if _, err := client.DispatchScheduledTask(t.Context(), "absent", nil, "", "direct"); err == nil || !strings.Contains(err.Error(), "has no execution listener") {
		t.Fatalf("missing host executor: %v", err)
	}
	app.Kit().Events().OnRaw(ScheduleExecuteEventPrefix+"host", func(_ context.Context, item *event.RawEvent) error {
		if item.Meta["plugin"] != true {
			t.Fatal("missing callback metadata")
		}
		item.Payload = json.RawMessage(`{"ok":true}`)
		return nil
	})
	raw := json.RawMessage(`{}`)
	if err := client.Events().EmitRaw(t.Context(), ScheduleExecuteEventPrefix+"host", &raw); err != nil || string(raw) != `{"ok":true}` {
		t.Fatalf("forward to host: payload=%s err=%v", raw, err)
	}
	if err := client.Events().Emit(t.Context(), "ordinary.empty", "ignored"); err != nil {
		t.Fatalf("ordinary forwarded events do not require an executor: %v", err)
	}
}
