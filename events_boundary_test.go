package aula

import (
	"context"
	"errors"
	"github.com/duxweb/runa/event"
	"testing"
)

func TestSourceEventsWithAndWithoutListeners(t *testing.T) {
	kit := New().Kit()
	scoped := kit.forModule("widgets")
	scoped.DeclareSourceEvents("widgets.drivers")
	if !kit.sourceEvent("widgets.drivers") || kit.sourceEvent("widgets.changed") {
		t.Fatal("incorrect source event scope")
	}
	failure := errors.New("driver already registered")
	kit.Events().OnSource("widgets.hooks", func(context.Context, *event.EventOf[int]) error { return failure }, event.Queue("jobs"), event.Isolate())
	if !scoped.sourceEvent("widgets.hooks") {
		t.Fatal("missing source metadata")
	}
	if err := kit.Events().Emit(t.Context(), "widgets.hooks", 1); !errors.Is(err, failure) {
		t.Fatalf("source listener returned %v", err)
	}
}

func TestRequestCannotLoseHandlerErrorToQueueOrIsolation(t *testing.T) {
	kit := New().Kit()
	op := RequestOf[int, int]("widgets.find")
	failure := errors.New("storage unavailable")
	if err := Handle(kit, op, func(context.Context, int) (int, error) { return 0, failure }, event.Queue("jobs"), event.Isolate()); err != nil {
		t.Fatal(err)
	}
	if _, err := Request(t.Context(), kit, op, 1); !errors.Is(err, failure) {
		t.Fatalf("request returned %v", err)
	}
}
