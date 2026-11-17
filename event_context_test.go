package aula

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/scope"
	"github.com/duxweb/runa/task"
)

type recordedDispatcher struct{ message task.Message }

func (dispatcher *recordedDispatcher) Dispatch(_ context.Context, message task.Message) (string, error) {
	dispatcher.message = message
	return "job", nil
}

func TestQueuedEventsRestoreDeclaredContext(t *testing.T) {
	kit := New().Kit()
	kit.ContextKeys("project_key")
	dispatcher := &recordedDispatcher{}
	kit.Events().Dispatcher(dispatcher)
	called := false
	kit.Events().On("queued", func(ctx context.Context, item *event.EventOf[string]) error {
		called = true
		if auth.InfoFromContext(ctx) == nil || scope.FromContext(ctx).Get("project_key") != "project" || item.Meta["trace"] != "trace" {
			t.Error("queued request context was lost")
		}
		if scope.FromContext(ctx).Get("private_object") != nil {
			t.Error("undeclared scope key was transmitted")
		}
		return nil
	}, event.ListenerName("consumer"), event.Queue("external"), event.Isolate(false))
	current := scope.New(context.Background(), scope.HTTP)
	current.Set("project_key", "project")
	current.Set("private_object", "local")
	ctx := scope.WithContext(auth.WithInfo(context.Background(), &auth.Info{Data: map[string]any{"id": 7}}), current)
	if err := kit.Events().Emit(ctx, "queued", "payload", event.Meta("trace", "trace")); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(dispatcher.message)
	if err != nil {
		t.Fatal(err)
	}
	var transported task.Message
	if err := json.Unmarshal(data, &transported); err != nil {
		t.Fatal(err)
	}
	if err := kit.events.DispatchMessage(context.Background(), transported); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("queue listener did not run")
	}
}
