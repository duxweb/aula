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
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/aula/setup"
	goplugin "github.com/hashicorp/go-plugin"
)

// Exercise the same swap and rollback path with the fault-injecting callbacks
// in plugin_install_test.go, without a host process or database.
func replacePlugin(ctx context.Context, stage, target, backup string, wasEnabled bool, stop, start func(context.Context) error) error {
	had, err := installDirExists(target)
	if err != nil {
		return err
	}
	return (installSwap{stage, target, backup, had}).run(ctx, stop, start, func(ctx context.Context) error {
		if had && wasEnabled {
			return start(ctx)
		}
		return nil
	})
}

// Real handshake and boot, but no business schema or external database. The
// host uses file-backed SQLite; the fixture never opens the plugin DB config.
func TestInstallRecoveryWireFixture(t *testing.T) {
	mode := os.Getenv("AULA_UPGRADE_FIXTURE")
	if mode == "" {
		t.Skip("subprocess plugin fixture")
	}
	goplugin.Serve(&goplugin.ServeConfig{HandshakeConfig: wire.Handshake, GRPCServer: goplugin.DefaultGRPCServer,
		Plugins: map[string]goplugin.Plugin{"module": &wire.RPCPlugin{NewService: func(*goplugin.GRPCBroker) wire.Service {
			return wire.ServiceFunc(func(ctx context.Context, r wire.Request) (json.RawMessage, error) {
				if r.Method != "boot" {
					return json.RawMessage(`null`), nil
				}
				var boot wire.BootConfig
				if err := json.Unmarshal(r.Data, &boot); err != nil {
					return nil, err
				}
				if !boot.PlanOnly {
					switch mode {
					case "fail":
						return nil, errors.New("candidate boot rejected")
					case "interrupt":
						if err := os.WriteFile(filepath.Join(os.Getenv("AULA_UPGRADE_ROOT"), "booting"), nil, 0600); err != nil {
							return nil, err
						}
						select {
						case <-ctx.Done():
							return nil, ctx.Err()
						case <-time.After(8 * time.Second):
							return nil, errors.New("missed host interruption")
						}
					}
				}
				reg := wire.Registration{Name: "sample", HTTPToken: "fixture", Network: "tcp", Pages: []PageRoute{{Name: "sample.page", Path: "/sample", Page: mode + ".json"}}}
				if !boot.PlanOnly {
					listener, err := net.Listen("tcp", "127.0.0.1:0")
					if err != nil {
						return nil, err
					}
					reg.Address = listener.Addr().String()
					reg.Routes = []wire.Route{{Method: http.MethodGet, Path: "/sample/status", Name: "sample.status", SkipAuth: true}}
					go http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, mode) }))
				}
				return json.Marshal(reg)
			})
		}}}})
}

func fixtureArchive(t *testing.T, mode, version string) *bytes.Buffer {
	t.Helper()
	script := []byte("#!/bin/sh\nexport AULA_UPGRADE_FIXTURE=" + mode + "\nexec \"$AULA_UPGRADE_EXE\" -test.run='^TestInstallRecoveryWireFixture$'\n")
	manifest, err := json.Marshal(wire.Manifest{Name: "sample", Version: version, Protocol: wire.ProtocolVersion, MinAula: wire.AulaVersion, OS: runtime.GOOS, Arch: runtime.GOARCH, Binary: "runner", SHA256: fmt.Sprintf("%x", sha256.Sum256(script))})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	w := tar.NewWriter(gz)
	for name, data := range map[string][]byte{"plugin.yaml": manifest, "runner": script} {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0700, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return &buf
}

func upgradeHost(t *testing.T, root string) *App {
	t.Helper()
	db, err := OpenDatabase(t.Context(), root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "host.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	app := New().Database(db).Plugins(PluginConfig{Dir: filepath.Join(root, "plugins"), AllowUnsigned: true, Database: setup.DatabaseConfig{Driver: "postgres"}})
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	return app
}

func checkUpgrade(t *testing.T, app *App, version, mode string, enabled bool) {
	t.Helper()
	rows, _, err := app.Kit().Plugins().List(t.Context())
	if err != nil || len(rows) != 1 || rows[0].Version != version || rows[0].Enabled != enabled || rows[0].Running != enabled {
		t.Fatalf("status = %+v, %v", rows, err)
	}
	manifest, err := wire.ReadManifest(filepath.Join(app.plugins.directory(), "sample"))
	if err != nil || manifest.Version != version {
		t.Fatalf("installed manifest = %+v, %v", manifest, err)
	}
	response := httptest.NewRecorder()
	app.Kit().RouteRegistry().Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/sample/status", nil))
	if enabled && (response.Code != http.StatusOK || response.Body.String() != mode) || !enabled && response.Code != http.StatusNotFound {
		t.Fatalf("plugin response = %d %q", response.Code, response.Body.String())
	}
	page, ok := app.Kit().PageRegistry().Get("sample.page")
	if ok != enabled || ok && page.Page != mode+".json" {
		t.Fatalf("page = %+v, found=%v", page, ok)
	}
}

func TestInstallRecoveryRuntime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AULA_UPGRADE_EXE", exe)
	app := upgradeHost(t, t.TempDir())
	rt := app.Kit().Plugins()
	ctx := t.Context()
	if _, err := rt.Install(ctx, fixtureArchive(t, "fail", "v1.0.0")); err == nil || !strings.Contains(err.Error(), "candidate boot rejected") {
		t.Fatalf("failed fresh install: %v", err)
	}
	if rows, _, err := rt.List(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("failed fresh install left row: %+v, %v", rows, err)
	}
	if _, err := os.Lstat(filepath.Join(app.plugins.directory(), "sample")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed fresh install left package: %v", err)
	}
	if _, err := rt.Install(ctx, fixtureArchive(t, "old", "v1.0.0")); err != nil {
		t.Fatal(err)
	}
	raw, err := app.Kit().DB().SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "CREATE TRIGGER refuse_disable BEFORE UPDATE ON aula_plugins WHEN NEW.enabled = 0 BEGIN SELECT RAISE(ABORT,'disable refused'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Disable(ctx, "sample"); err == nil || !strings.Contains(err.Error(), "disable refused") {
		t.Fatalf("disable error = %v", err)
	}
	checkUpgrade(t, app, "v1.0.0", "old", true)
	if _, err := raw.ExecContext(ctx, "DROP TRIGGER refuse_disable"); err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{true, false} {
		if !enabled {
			if _, err := rt.Disable(ctx, "sample"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := rt.Install(ctx, fixtureArchive(t, "fail", "v2.0.0")); err == nil || !strings.Contains(err.Error(), "candidate boot rejected") {
			t.Fatalf("failed candidate error = %v", err)
		}
		checkUpgrade(t, app, "v1.0.0", "old", enabled)
	}
	if _, err := rt.Install(ctx, fixtureArchive(t, "new", "v2.0.0")); err != nil {
		t.Fatal(err)
	}
	checkUpgrade(t, app, "v2.0.0", "new", true)
}

func TestInstallRecoveryHostExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AULA_UPGRADE_EXE", exe)
	if root := os.Getenv("AULA_UPGRADE_ROOT"); root != "" {
		app := upgradeHost(t, root)
		rt := app.Kit().Plugins()
		ctx := t.Context()
		state := os.Getenv("AULA_UPGRADE_STATE")
		if state != "fresh" {
			if _, err := rt.Install(ctx, fixtureArchive(t, "old", "v1.0.0")); err != nil {
				t.Fatal(err)
			}
			if state == "disabled" {
				if _, err := rt.Disable(ctx, "sample"); err != nil {
					t.Fatal(err)
				}
			}
		}
		// Exit while the promoted candidate is in live boot, before it can commit.
		go func() {
			for {
				if _, err := os.Stat(filepath.Join(root, "booting")); err == nil {
					os.Exit(23)
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		_, err := rt.Install(ctx, fixtureArchive(t, "interrupt", "v2.0.0"))
		t.Fatalf("missed interruption: %v", err)
	}
	for _, state := range []string{"enabled", "disabled", "fresh"} {
		t.Run(state, func(t *testing.T) {
			root := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, exe, "-test.run=^TestInstallRecoveryHostExit$")
			child.Env = append(os.Environ(), "AULA_UPGRADE_ROOT="+root, "AULA_UPGRADE_STATE="+state)
			out, err := child.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 23 {
				t.Fatalf("child exit: %v\n%s", err, out)
			}
			for i := 0; i < 2; i++ {
				t.Run(fmt.Sprintf("restart%d", i), func(t *testing.T) {
					app := upgradeHost(t, root)
					if state != "fresh" {
						checkUpgrade(t, app, "v1.0.0", "old", state == "enabled")
					} else {
						rows, _, err := app.Kit().Plugins().List(t.Context())
						if err != nil || len(rows) != 0 {
							t.Fatalf("fresh install left record: %+v, %v", rows, err)
						}
						if _, err := os.Lstat(filepath.Join(app.plugins.directory(), "sample")); !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("fresh install still on disk: %v", err)
						}
					}
				})
			}
		})
	}
}

func TestPendingUpgradeBlocksLifecycleOps(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AULA_UPGRADE_EXE", exe)
	app := upgradeHost(t, t.TempDir())
	rt := app.Kit().Plugins()
	ctx := t.Context()
	if _, err := rt.Install(ctx, fixtureArchive(t, "old", "v1.0.0")); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(app.plugins.directory(), activeInstall+"sample")
	if err := os.MkdirAll(active, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(active) })

	if _, err := rt.Enable(ctx, "sample"); err == nil || !strings.Contains(err.Error(), "upgrade recovery pending") {
		t.Fatalf("expected Enable to block on pending upgrade, got %v", err)
	}
	if _, err := rt.Disable(ctx, "sample"); err == nil || !strings.Contains(err.Error(), "upgrade recovery pending") {
		t.Fatalf("expected Disable to block on pending upgrade, got %v", err)
	}
	if _, err := rt.Remove(ctx, "sample"); err == nil || !strings.Contains(err.Error(), "upgrade recovery pending") {
		t.Fatalf("expected Remove to block on pending upgrade, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(app.plugins.directory(), "sample")); err != nil {
		t.Fatalf("expected installed target dir to remain intact, got %v", err)
	}
}
