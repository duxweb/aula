package setup

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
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

func TestConfigureRejectsInvalidTablePrefixAndCompleteRecoversStalePending(t *testing.T) {
	root := t.TempDir()
	manager := New(root)
	if err := manager.Configure(context.Background(), DatabaseConfig{Driver: "sqlite", DSN: "storage/aula.sqlite", TablePrefix: "bad;prefix"}, func(context.Context, DatabaseConfig) error {
		return nil
	}); err == nil {
		t.Fatal("invalid table prefix was accepted")
	}
	if err := manager.Configure(context.Background(), DatabaseConfig{Driver: "sqlite", DSN: "storage/aula.sqlite", TablePrefix: "app_"}, func(context.Context, DatabaseConfig) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	pendingPath := filepath.Join(root, "storage", "install.pending")
	if err := os.MkdirAll(filepath.Dir(pendingPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pendingPath, []byte("stale\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := manager.Complete(context.Background(), func(context.Context) error { return nil }); err == nil {
		t.Fatal("fresh install.pending did not block concurrent installation")
	}
	staleAt := time.Now().Add(-15 * time.Minute)
	if err := os.Chtimes(pendingPath, staleAt, staleAt); err != nil {
		t.Fatal(err)
	}
	if err := manager.Complete(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatalf("stale install.pending was not recovered: %v", err)
	}
}

func TestCompleteRecoversAfterProcessExit(t *testing.T) {
	const childRoot = "AULA_INSTALL_LOCK_TEST_ROOT"
	if root := os.Getenv(childRoot); root != "" {
		err := New(root).Complete(t.Context(), func(context.Context) error {
			if _, err := os.Stdout.Write([]byte{'!'}); err != nil {
				return err
			}
			time.Sleep(time.Minute)
			return errors.New("test process was not stopped")
		})
		t.Fatal(err)
	}
	manager := New(t.TempDir())
	if err := manager.Configure(t.Context(), DatabaseConfig{Driver: "sqlite", DSN: "test.db"}, func(context.Context, DatabaseConfig) error { return nil }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCompleteRecoversAfterProcessExit$")
	child.Env = append(os.Environ(), childRoot+"="+manager.Root())
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	}()
	ready := make([]byte, 1)
	if _, err := io.ReadFull(stdout, ready); err != nil || ready[0] != '!' {
		t.Fatalf("child readiness %q: %v", ready, err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(manager.Root(), "storage", "install.guard"), old, old); err != nil {
		t.Fatal(err)
	}
	calls := 0
	create := func(context.Context) error { calls++; return nil }
	if err := manager.Complete(ctx, create); err == nil || calls != 0 {
		t.Fatalf("live installer lost its lock: %v, calls=%d", err, calls)
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("child unexpectedly completed")
	}
	if err := manager.Complete(ctx, create); err != nil || calls != 1 {
		t.Fatalf("restart: %v, calls=%d", err, calls)
	}
}

func TestCompleteResumesReceiptAfterPublishFailure(t *testing.T) {
	manager := New(t.TempDir())
	if err := manager.Configure(t.Context(), DatabaseConfig{Driver: "sqlite", DSN: "test.db"}, func(context.Context, DatabaseConfig) error { return nil }); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(manager.Root(), "storage", "install.lock")
	err := manager.Complete(t.Context(), func(context.Context) error { return os.Mkdir(target, 0700) })
	if err == nil {
		t.Fatal("published a file over a directory")
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := New(manager.Root()).Complete(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if state, err := manager.State(); state != Ready || err != nil {
		t.Fatalf("state=%q, err=%v", state, err)
	}
}
