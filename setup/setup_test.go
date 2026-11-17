package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallationStatesAndOneTimeCompletion(t *testing.T) {
	manager := New(t.TempDir())
	ctx := context.Background()
	if state, err := manager.State(); err != nil || state != Unconfigured {
		t.Fatalf("initial state = %q, %v", state, err)
	}
	config := DatabaseConfig{Driver: "sqlite", DSN: "storage/aula.sqlite"}
	tested := false
	if err := manager.Configure(ctx, config, func(context.Context, DatabaseConfig) error {
		tested = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !tested {
		t.Fatal("database configuration was not tested")
	}
	if state, err := manager.State(); err != nil || state != Installing {
		t.Fatalf("configured state = %q, %v", state, err)
	}
	created := 0
	if err := manager.Complete(ctx, func(context.Context) error { created++; return nil }); err != nil {
		t.Fatal(err)
	}
	if state, err := manager.State(); err != nil || state != Ready {
		t.Fatalf("installed state = %q, %v", state, err)
	}
	if err := manager.Complete(ctx, func(context.Context) error { created++; return nil }); err == nil {
		t.Fatal("second completion was accepted")
	}
	if created != 1 {
		t.Fatalf("administrator created %d times", created)
	}
}

func TestFailedDatabaseTestDoesNotWriteConfiguration(t *testing.T) {
	manager := New(t.TempDir())
	want := errors.New("connection failed")
	err := manager.Configure(context.Background(), DatabaseConfig{Driver: "mysql", DSN: "invalid"}, func(context.Context, DatabaseConfig) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("configure error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(manager.Root(), "config", "database.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("configuration was written after failed test: %v", err)
	}
}
