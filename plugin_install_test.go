package aula

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/aula/setup"
	goplugin "github.com/hashicorp/go-plugin"
)

func TestReplacePluginRestoresAfterCancellation(t *testing.T) {
	for _, cancelDuring := range []string{"disable", "enable"} {
		t.Run(cancelDuring, func(t *testing.T) {
			stage, target, backup := replacementDirs(t)
			type contextKey struct{}
			request, cancel := context.WithCancel(context.WithValue(t.Context(), contextKey{}, "request-value"))
			defer cancel()
			var restarted bool
			err := replacePlugin(request, stage, target, backup, true, func(ctx context.Context) error {
				if cancelDuring == "disable" {
					cancel()
				}
				return ctx.Err()
			}, func(ctx context.Context) error {
				if ctx == request {
					requirePluginVersion(t, target, "new")
					cancel()
					return ctx.Err()
				}
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > pluginRecoveryTimeout || ctx.Err() != nil || ctx.Value(contextKey{}) != "request-value" {
					t.Fatalf("invalid recovery context: deadline=%v, err=%v, value=%v", deadline, ctx.Err(), ctx.Value(contextKey{}))
				}
				requirePluginVersion(t, target, "old")
				restarted = true
				return nil
			})
			if !errors.Is(err, context.Canceled) || !restarted {
				t.Fatalf("replacePlugin error = %v, restarted previous = %t", err, restarted)
			}
			requirePluginVersion(t, target, "old")
			if _, err := os.Lstat(backup); !os.IsNotExist(err) {
				t.Fatalf("already restored backup still exists: %v", err)
			}
		})
	}
}

func TestReplacePluginPreservesPreviousPackageOnRecoveryFailure(t *testing.T) {
	failedNew := errors.New("new plugin failed to start")
	failedOld := errors.New("old plugin failed to restart")
	t.Run("cannot move failed package", func(t *testing.T) {
		stage, target, backup := replacementDirs(t)
		err := replacePlugin(t.Context(), stage, target, backup, true, func(context.Context) error { return nil }, func(ctx context.Context) error {
			if ctx != t.Context() {
				t.Fatal("attempted to restart from an unrestored directory")
			}
			requirePluginVersion(t, target, "new")
			if err := os.Mkdir(stage, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(stage, "obstruction"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return failedNew
		})
		if !errors.Is(err, failedNew) || !strings.Contains(err.Error(), backup) || !strings.Contains(err.Error(), "back to staging") {
			t.Fatalf("replacePlugin did not report rollback failure and backup location: %v", err)
		}
		requirePluginVersion(t, backup, "old")
	})
	t.Run("cannot restart previous version", func(t *testing.T) {
		stage, target, backup := replacementDirs(t)
		err := replacePlugin(t.Context(), stage, target, backup, true, func(context.Context) error { return nil }, func(ctx context.Context) error {
			if ctx == t.Context() {
				return failedNew
			}
			requirePluginVersion(t, target, "old")
			return failedOld
		})
		if !errors.Is(err, failedNew) || !errors.Is(err, failedOld) {
			t.Fatalf("replacePlugin did not return both startup errors: %v", err)
		}
		requirePluginVersion(t, target, "old")
	})
}

func replacementDirs(t *testing.T) (stage, target, backup string) {
	t.Helper()
	root := t.TempDir()
	stage, target = filepath.Join(root, ".install-test"), filepath.Join(root, "sample")
	for directory, version := range map[string]string{stage: "new", target: "old"} {
		if err := os.Mkdir(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, "version"), []byte(version), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return stage, target, stage + "-previous"
}

func requirePluginVersion(t *testing.T, directory, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(directory, "version"))
	if err != nil || string(data) != want {
		t.Fatalf("plugin version in %s = %q, %v; want %q", directory, data, err, want)
	}
}

func TestPluginUpgradeRejectsMergedDependencyCycle(t *testing.T) {
	root := t.TempDir()
	app := New().Plugins(PluginConfig{Dir: root, Database: setup.DatabaseConfig{Driver: "postgres"}, AllowUnsigned: true})
	manager := app.plugins
	for _, manifest := range []wire.Manifest{
		{Name: "alpha", Version: "v0.1.0"},
		{Name: "beta", Depends: []string{"gamma"}},
		{Name: "gamma", Depends: []string{"alpha"}},
	} {
		data, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(root, manifest.Name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "plugin.yaml"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The existing direct check sees beta as enabled, even though beta reaches alpha.
	previous := &pluginProcess{client: goplugin.NewClient(&goplugin.ClientConfig{})}
	manager.running["alpha"] = previous
	manager.running["beta"] = &pluginProcess{client: goplugin.NewClient(&goplugin.ClientConfig{})}
	binary := []byte("unlaunched test binary")
	candidate := wire.Manifest{
		Name: "alpha", Depends: []string{"beta"}, Version: "v0.2.0", MinAula: wire.AulaVersion,
		Protocol: wire.ProtocolVersion, OS: runtime.GOOS, Arch: runtime.GOARCH, Binary: "alpha", SHA256: fmt.Sprintf("%x", sha256.Sum256(binary)),
	}
	if err := manager.checkDependencies(candidate); err != nil {
		t.Fatalf("direct check would not exercise cycle regression: %v", err)
	}
	manifestData, err := json.Marshal(candidate)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	w := tar.NewWriter(compressed)
	for name, data := range map[string][]byte{"alpha": binary, "plugin.yaml": manifestData} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o700, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), compressed.Close()); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.install(t.Context(), &archive); err == nil || !strings.Contains(err.Error(), "alpha -> beta -> gamma -> alpha") {
		t.Fatalf("upgrade did not reject merged dependency cycle: %v", err)
	}
	installed, err := wire.ReadManifest(filepath.Join(root, "alpha"))
	if err != nil || installed.Version != "v0.1.0" || manager.running["alpha"] != previous {
		t.Fatalf("cycle rejection changed the installed version or process: %+v, %v", installed, err)
	}
}
