package aula

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula/internal/project"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/scope"
	"github.com/duxweb/runa/storage"
	goplugin "github.com/hashicorp/go-plugin"
)

func TestModulePluginRuntimeAndLoadedCallback(t *testing.T) {
	app := New().Plugins(PluginConfig{Database: setup.DatabaseConfig{Driver: "postgres"}})
	rt := app.Kit().forModule("extensions").Plugins()
	if rt == nil || rt.manager != app.plugins {
		t.Fatal("module lost configured plugin runtime")
	}
	if rows, supported, err := rt.List(t.Context()); err != nil || supported || len(rows) != 0 {
		t.Fatalf("pre-install list: %v, %t, %v", rows, supported, err)
	}
	manager := rt.manager
	manager.running["sample"] = &pluginProcess{client: goplugin.NewClient(&goplugin.ClientConfig{})}
	called := false
	app.Kit().Events().On(ModuleLoadedEvent, func(context.Context, *event.EventOf[string]) error {
		called = true
		if !manager.opMu.TryLock() {
			return errors.New("lifecycle lock held during notification")
		}
		manager.opMu.Unlock()
		return nil
	})
	if err := manager.Enable(t.Context(), "sample"); err != nil || !called {
		t.Fatalf("enable callback: called=%t, err=%v", called, err)
	}
}

func TestPluginRejectsSQLiteBeforeStartingProcess(t *testing.T) {
	app := New().Plugins(PluginConfig{Database: setup.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"}})
	if err := app.plugins.Enable(context.Background(), "sample"); err == nil || !strings.Contains(err.Error(), "MySQL or PostgreSQL") {
		t.Fatalf("SQLite plugin error = %v", err)
	}
}

func TestPluginCrashCleanupSerializesWithReplacement(t *testing.T) {
	ctx := t.Context()
	db, err := OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	app := New().Database(db).Plugins(PluginConfig{Dir: t.TempDir()})
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	manager := app.plugins
	const name = "sample"
	const pageName = name + ".page"
	registration := wire.Registration{
		Network: "tcp", Address: "127.0.0.1:1",
		Pages: []PageRoute{{Name: pageName, Path: "/sample", Page: "old.json"}},
	}
	old := &pluginProcess{done: make(chan struct{})}
	if err := manager.register(ctx, name, old, registration); err != nil {
		t.Fatal(err)
	}
	manager.running[name] = old
	if _, err := db.Use[pluginRecord]().Create(ctx, &pluginRecord{Name: name, Version: "v1.0.0", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	replacement := &pluginProcess{done: make(chan struct{})}
	started, finished := make(chan struct{}), make(chan struct{})
	func() {
		manager.opMu.Lock()
		defer manager.opMu.Unlock()
		go func() {
			defer close(finished)
			close(started)
			manager.cleanupExited(name, old)
		}()
		<-started
		select {
		case <-finished:
			t.Fatal("crash cleanup ran during a same-name lifecycle operation")
		case <-time.After(50 * time.Millisecond):
		}
		// Install the replacement while holding the same lock as Enable.
		manager.unregister(name, old)
		old.stop(ctx)
		registration.Pages[0].Page = "new.json"
		if err := manager.register(ctx, name, replacement, registration); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Use[pluginRecord]().Where("Name", name).Update(ctx, oro.Map{"Version": "v2.0.0", "LastError": ""}); err != nil {
			t.Fatal(err)
		}
		manager.mu.Lock()
		manager.running[name] = replacement
		manager.mu.Unlock()
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("crash cleanup did not exit after the replacement was installed")
	}
	if page, ok := app.Kit().PageRegistry().Get(pageName); !ok || page.Page != "new.json" || manager.running[name] != replacement {
		t.Fatalf("old cleanup affected the replacement: page=%+v, found=%t", page, ok)
	}
	if current, err := db.Use[pluginRecord]().Where("Name", name).First(ctx); err != nil || current == nil || current.Version != "v2.0.0" || current.LastError != "" {
		t.Fatalf("old cleanup wrote to the replacement record: %+v, %v", current, err)
	}

	manager.cleanupExited(name, replacement)
	if _, ok := app.Kit().PageRegistry().Get(pageName); ok || manager.running[name] != nil {
		t.Fatal("cleanup did not remove the currently crashed instance")
	}
	if current, err := db.Use[pluginRecord]().Where("Name", name).First(ctx); err != nil || current == nil || current.LastError == "" {
		t.Fatalf("current crash was not recorded: %+v, %v", current, err)
	}
}

func TestSignedPluginLifecycleAcrossProcesses(t *testing.T) {
	dsn := os.Getenv("AULA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set AULA_TEST_POSTGRES_DSN to a disposable PostgreSQL database")
	}
	ctx := context.Background()
	p, err := project.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	key := filepath.Join(root, "author.key")
	if err := project.GenerateSigningKey(key); err != nil {
		t.Fatal(err)
	}
	dir, err := p.BuildPlugin(ctx, project.PluginBuildOptions{Directory: "testdata/plugin", Output: filepath.Join(root, "plugins", "sample"), Version: "v0.1.0", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(key + ".pub.json")
	if err != nil {
		t.Fatal(err)
	}
	var encoded map[string]string
	if err := json.Unmarshal(data, &encoded); err != nil {
		t.Fatal(err)
	}
	keys := make(map[string]ed25519.PublicKey)
	for name, value := range encoded {
		public, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			t.Fatal(err)
		}
		keys[name] = public
	}
	database := setup.DatabaseConfig{Driver: "postgres", DSN: dsn, TablePrefix: fmt.Sprintf("p%d_", time.Now().UnixNano())}
	db, err := OpenDatabase(ctx, "", database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := New().Database(db).Frontend(FrontendConfig{}).Plugins(PluginConfig{Dir: filepath.Dir(dir), Database: database, TrustedKeys: keys})
	if err := app.Kit().SetDataScopeResolver(func(ctx context.Context, resource string) (DataScopeGrant, error) {
		info := auth.InfoFromContext(ctx)
		if info == nil || resource != "sample.records" || core.Cast[uint64](info.Data["id"]) != 1 {
			return DataScopeGrant{}, ErrDataScopeDenied
		}
		return DataScopeGrant{ActorID: 1, DepartmentID: 10, Read: ScopeDepartment, Write: ScopeNone}, nil
	}); err != nil {
		t.Fatal(err)
	}
	app.Kit().ContextKeys("sample_custom")
	_ = app.Kit().Config().Set("sample_config", "host configuration")
	app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(filepath.Join(root, "storage"))))
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		request := value.(auth.Context).Request()
		if request.Header.Get("Authorization") != "Bearer valid" {
			return nil, auth.ErrNoCredentials{}
		}
		return &auth.Info{Data: core.Map{"id": 1, "permissions": []string{"*"}}}, nil
	}))
	if err := Handle(app.Kit(), RequestOf[string, string]("host.prefix"), func(ctx context.Context, input string) (string, error) {
		if auth.InfoFromContext(ctx) == nil {
			return "", errors.New("identity was not forwarded")
		}
		return "host:" + input, nil
	}); err != nil {
		t.Fatal(err)
	}
	app.Kit().Events().On("sample.collect", func(_ context.Context, item *event.EventOf[*[]string]) error {
		*item.Payload = append(*item.Payload, "host")
		return nil
	}, event.Priority(100), event.ListenerName("host"))
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	if app.plugins.running["sample"] == nil {
		t.Fatal("plugin was not started")
	}
	serve := func(path, token string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		current := scope.New(ctx, scope.HTTP)
		current.Set("sample_custom", "host scope")
		request = request.WithContext(scope.WithContext(request.Context(), current))
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(response, request)
		return response
	}
	if response := serve("/api/admin/sample/echo", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status=%d body=%s", response.Code, response.Body.String())
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "host:value") {
		t.Fatalf("proxy status=%d body=%s", response.Code, response.Body.String())
	}
	if response := serve("/api/admin/sample/stream", "valid"); response.Code != http.StatusOK || response.Body.String() != "data: first\n\ndata: second\n\n" || !response.Flushed {
		t.Fatalf("stream status=%d body=%s", response.Code, response.Body.String())
	}
	if response := serve("/admin/assets/sample/pages/index.json", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Page") {
		t.Fatalf("asset status=%d body=%s", response.Code, response.Body.String())
	}
	if response := serve("/sample/public", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "public plugin route") {
		t.Fatalf("public route=%d %s", response.Code, response.Body)
	}
	if response := serve("/api/admin/sample/services", "valid"); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "host configuration") || !strings.Contains(response.Body.String(), "host scope") {
		t.Fatalf("host services=%d %s", response.Code, response.Body)
	}
	if value, found, err := app.Kit().Cache().MustOf[string]("default").Get(ctx, "sample:value"); err != nil || !found || value != "stored by plugin" {
		t.Fatalf("host cache=%q,%v,%v", value, found, err)
	}
	if messages, err := app.Kit().AssetRegistry().Messages("en-US"); err != nil || messages["sample.title"] != "Sample" {
		t.Fatalf("translations=%v error=%v", messages, err)
	}
	collected := []string{}
	if err := app.Kit().Events().Emit(ctx, "sample.collect", &collected); err != nil {
		t.Fatal(err)
	}
	if strings.Join(collected, ",") != "host,first,second" {
		t.Fatalf("listener order=%v", collected)
	}
	greeting, err := Request(ctx, app.Kit(), RequestOf[string, string]("sample.greet"), "reader")
	if err != nil || greeting != "hello reader" {
		t.Fatalf("plugin request=%q error=%v", greeting, err)
	}
	reader := auth.WithInfo(ctx, &auth.Info{Data: core.Map{"id": 1, "permissions": []string{"sample.echo"}}})
	restricted := auth.WithInfo(ctx, &auth.Info{Data: core.Map{"id": 2, "permissions": []string{}}})
	checkDatasets := func(ctx context.Context, wantSample bool) {
		t.Helper()
		datasets, err := app.Kit().CollectReportDatasets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, dataset := range datasets {
			if dataset.Key == "sample.records" {
				if !wantSample || dataset.Module != "sample" || len(dataset.Fields) != 1 || dataset.Fields[0].Name != "value" {
					t.Fatalf("unexpected plugin dataset: %+v", dataset)
				}
				return
			}
		}
		if wantSample {
			t.Fatalf("plugin dataset missing: %+v", datasets)
		}
	}
	checkDatasets(reader, true)
	checkDatasets(restricted, false)
	if fields, ok := app.Kit().DataScopeFields("sample.records"); !ok || fields != (DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}) {
		t.Fatalf("plugin data scope fields = %+v, registered = %v", fields, ok)
	}
	query := ReportQuery{DatasetKey: "sample.records", Fields: []string{"value"}}
	result, err := app.Kit().QueryReportDataset(reader, query)
	if err != nil || result == nil || result.Total != 1 || len(result.Rows) != 1 || result.Rows[0]["value"] != "seeded" {
		t.Fatalf("signed plugin query returned %+v, error %v", result, err)
	}
	if result, err := app.Kit().QueryReportDataset(restricted, query); err == nil || result != nil {
		t.Fatalf("restricted administrator received plugin data: %+v, %v", result, err)
	}
	summary := ReportQuery{DatasetKey: "sample.records", Mode: "summary", GroupBy: []string{"value"},
		Metrics: []ReportMetricSpec{{Alias: "records", Field: "*", Op: "count"}}, WithTotals: true}
	result, err = app.Kit().QueryReportDataset(reader, summary)
	if err != nil || result == nil || result.Total != 1 || len(result.Rows) != 1 || result.Rows[0]["value"] != "seeded" ||
		core.Cast[int](result.Rows[0]["records"]) != 1 || core.Cast[int](result.Totals["records"]) != 1 {
		t.Fatalf("scoped plugin groups and totals = %+v, error = %v", result, err)
	}
	selected, err := app.Kit().Tools().Get("sample.greet")
	if err != nil {
		t.Fatal(err)
	}
	identity := &auth.Info{Data: core.Map{"permissions": []string{"sample.echo"}}}
	output, err := selected.Invoke(auth.WithInfo(ctx, identity), json.RawMessage("{\"name\":\"reader\"}"))
	if err != nil || string(output) != "\"hello reader\"" {
		t.Fatalf("plugin tool=%s error=%v", output, err)
	}
	if _, err := selected.Invoke(ctx, json.RawMessage("{\"name\":\"reader\"}")); err == nil {
		t.Fatal("tool ran without permission")
	}
	if err := app.plugins.Disable(ctx, "sample"); err != nil {
		t.Fatal(err)
	}
	checkDatasets(reader, false)
	if _, ok := app.Kit().DataScopeFields("sample.records"); ok {
		t.Fatal("disabled plugin retained its data scope")
	}
	if result, err := app.Kit().QueryReportDataset(reader, query); err == nil || result != nil {
		t.Fatalf("disabled plugin answered dataset query: %+v, %v", result, err)
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusNotFound {
		t.Fatalf("disabled route status=%d", response.Code)
	}
	if _, err := Request(ctx, app.Kit(), RequestOf[string, string]("sample.greet"), "reader"); !errors.Is(err, ErrNoHandler) {
		t.Fatalf("disabled request error=%v", err)
	}
	if err := app.plugins.Enable(ctx, "sample"); err != nil {
		t.Fatal(err)
	}
	checkDatasets(reader, true)
	if _, ok := app.Kit().DataScopeFields("sample.records"); !ok {
		t.Fatal("re-enabled plugin lost its data scope")
	}
	manifest, err := wire.ReadManifest(dir)
	if err != nil || manifest.Name != "sample" {
		t.Fatalf("manifest=%v error=%v", manifest, err)
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusOK {
		t.Fatalf("re-enabled status=%d body=%s", response.Code, response.Body.String())
	}
	archive, err := os.ReadFile(dir + ".tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	unsafeDir, err := p.BuildPlugin(ctx, project.PluginBuildOptions{Directory: "testdata/pluginunsafe", Output: filepath.Join(root, "unsafe", "sample"), Version: "v0.2.0", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	unsafeArchive, err := os.ReadFile(unsafeDir + ".tar.gz")
	if err != nil {
		t.Fatal(err)
	}
	current := app.plugins.running["sample"]
	if _, err := app.plugins.install(ctx, bytes.NewReader(unsafeArchive)); err == nil || !strings.Contains(err.Error(), "unsafe schema change") {
		t.Fatalf("unsafe schema preview error=%v", err)
	}
	if app.plugins.running["sample"] != current || current.client.Exited() {
		t.Fatal("schema preview stopped the current version")
	}
	if _, err := app.plugins.installExpected(ctx, bytes.NewReader(archive), "wrong", "v0.1.0"); err == nil {
		t.Fatal("market identity mismatch was accepted")
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusOK {
		t.Fatal("failed validation stopped the current plugin")
	}
	if _, err := app.plugins.install(ctx, bytes.NewReader(archive)); err != nil {
		t.Fatal(err)
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusOK {
		t.Fatalf("upgrade=%d %s", response.Code, response.Body)
	}
	app.plugins.running["sample"].client.Kill()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		app.plugins.mu.Lock()
		stopped := app.plugins.running["sample"] == nil
		app.plugins.mu.Unlock()
		if stopped {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusNotFound {
		t.Fatalf("crashed route remained: %d", response.Code)
	}
	if err := app.plugins.Enable(ctx, "sample"); err != nil {
		t.Fatal(err)
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusOK {
		t.Fatal("plugin did not recover")
	}
	rt := app.Kit().Plugins()
	failNotification := true
	app.Kit().Events().On(ModuleUninstalledEvent, func(context.Context, *event.EventOf[string]) error {
		if failNotification {
			return errors.New("listener unavailable")
		}
		return nil
	}, event.Isolate(false))
	if result, err := rt.Remove(ctx, "sample"); err != nil || !result.OK || !result.Pending {
		t.Fatalf("pending removal: %+v, %v", result, err)
	}
	if _, err := rt.Install(ctx, bytes.NewReader(archive)); err == nil || !strings.Contains(err.Error(), "removal") {
		t.Fatalf("reinstall while removal pending: %v", err)
	}
	failNotification = false
	if result, err := rt.Remove(ctx, "sample"); err != nil || !result.OK || result.Pending {
		t.Fatalf("retried removal: %+v, %v", result, err)
	}
	if _, err := rt.Install(ctx, bytes.NewReader(archive)); err != nil {
		t.Fatal(err)
	}
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusOK {
		t.Fatalf("reinstalled route: %d", response.Code)
	}
}

func TestPluginRemovalSurvivesHostExit(t *testing.T) {
	const rootKey = "AULA_TEST_REMOVAL_ROOT"
	const phaseKey = "AULA_TEST_REMOVAL_PHASE"
	const name = "sample"
	open := func(t *testing.T, root string) *App {
		db, err := OpenDatabase(t.Context(), root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "host.db")})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close(context.Background()) })
		// The child exits without running cleanup, so the parent owns its data.
		app := New(runtime.DataPath(filepath.Join(root, "data"))).Database(db).Plugins(PluginConfig{Dir: filepath.Join(root, "plugins")})
		t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
		return app
	}
	if root := os.Getenv(rootKey); root != "" {
		phase := os.Getenv(phaseKey)
		app := open(t, root)
		if err := app.Freeze(t.Context()); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(app.plugins.directory(), name)
		if err := os.Mkdir(target, 0700); err != nil {
			t.Fatal(err)
		}
		if phase == removeFiles {
			// Interrupt the checkpoint after package deletion.
			raw, err := app.Kit().DB().SQLDB()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := raw.ExecContext(t.Context(), "CREATE TRIGGER interrupt_checkpoint BEFORE UPDATE ON aula_plugins WHEN NEW.removal = 'unloaded' BEGIN SELECT RAISE(ABORT, 'checkpoint interrupted'); END"); err != nil {
				t.Fatal(err)
			}
		} else {
			eventName := ModuleUnloadedEvent
			if phase == notifyUninstall {
				eventName = ModuleUninstalledEvent
			}
			app.Kit().Events().On(eventName, func(context.Context, *event.EventOf[string]) error { os.Exit(23); return nil })
		}
		_, err := app.Kit().Plugins().Remove(t.Context(), name)
		if phase != removeFiles || err == nil || !strings.Contains(err.Error(), "checkpoint interrupted") {
			t.Fatalf("missed interruption: %s, %v", phase, err)
		}
		os.Exit(23)
	}
	for _, phase := range []string{removeFiles, notifyUnload, notifyUninstall} {
		t.Run(phase, func(t *testing.T) {
			root := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPluginRemovalSurvivesHostExit$")
			child.Env = append(os.Environ(), rootKey+"="+root, phaseKey+"="+phase)
			out, err := child.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 {
				t.Fatalf("child exit: %v\n%s", err, out)
			}
			app := open(t, root)
			db := app.Kit().DB()
			if phase == removeFiles {
				raw, err := db.SQLDB()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := raw.ExecContext(ctx, "DROP TRIGGER interrupt_checkpoint"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := os.Stat(filepath.Join(app.plugins.directory(), name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("package still present: %v", err)
			}
			var unloaded, uninstalled int
			rt := app.Kit().Plugins()
			app.Kit().Events().On(ModuleUnloadedEvent, func(context.Context, *event.EventOf[string]) error { unloaded++; return nil })
			app.Kit().Events().On(ModuleUninstalledEvent, func(ctx context.Context, _ *event.EventOf[string]) error {
				uninstalled++
				if _, err := rt.Remove(ctx, name); err == nil {
					t.Error("same-name removal reentered")
				}
				if _, err := rt.Disable(ctx, name); err == nil {
					t.Error("pending plugin could be disabled")
				}
				return nil
			})
			if err := app.Freeze(ctx); err != nil {
				t.Fatal(err)
			}
			if result, err := rt.Remove(ctx, name); err != nil || !result.OK || result.Pending {
				t.Fatalf("repeat remove: %+v, %v", result, err)
			}
			wantUnload := 1
			if phase == notifyUninstall {
				wantUnload = 0
			}
			if unloaded != wantUnload || uninstalled != 1 {
				t.Fatalf("events after restart: unload=%d, uninstall=%d", unloaded, uninstalled)
			}
			if record, err := db.Use[pluginRecord]().Where("Name", name).First(ctx); err != nil || record != nil {
				t.Fatalf("remaining record: %+v, %v", record, err)
			}
		})
	}
}

func TestLegacyPluginRecordsSurviveRemovalMigration(t *testing.T) {
	ctx := t.Context()
	db, err := OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	if err := db.Register(pluginRecord{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Use[pluginRecord]().Create(ctx, &pluginRecord{Name: "legacy", Version: "v1", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	raw, err := db.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx, "ALTER TABLE aula_plugins DROP COLUMN removal"); err != nil {
		t.Fatal(err)
	}
	app := New().Database(db).Plugins(PluginConfig{Dir: t.TempDir()})
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	record, err := db.Use[pluginRecord]().Where("Name", "legacy").First(ctx)
	if err != nil || record == nil || record.Removal != "" || record.Version != "v1" || !record.Enabled {
		t.Fatalf("migrated record: %+v, %v", record, err)
	}
}
