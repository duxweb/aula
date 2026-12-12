package aula

import (
	"context"
	"errors"
	"testing"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/event"
)

func TestEmitAfterCommit(t *testing.T) {
	ctx := t.Context()
	db, err := OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "event.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	kit := New().Database(db).Kit()
	calls := 0
	kit.Events().On("saved", func(after context.Context, _ *event.EventOf[int]) error {
		calls++
		if err := db.TransactionContext(after, func(context.Context) error { return nil }); err != nil {
			t.Error(err)
		}
		return nil
	})
	rollback := errors.New("rollback")
	for _, end := range []error{rollback, nil} {
		err := db.TransactionContext(ctx, func(tx context.Context) error {
			if err := db.TransactionContext(tx, func(nested context.Context) error { return kit.EmitAfterCommit(nested, "saved", 42) }); err != nil {
				return err
			}
			if calls != 0 {
				t.Fatal("early delivery")
			}
			return end
		})
		if !errors.Is(err, end) {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("calls=%d", calls)
	}
	if err := kit.EmitAfterCommit(ctx, "saved", 42); err != nil || calls != 2 {
		t.Fatalf("immediate delivery: calls=%d err=%v", calls, err)
	}
}
