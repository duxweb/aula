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
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula/internal/project"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/scope"
	"github.com/duxweb/runa/storage"
)

func TestPluginRejectsSQLiteBeforeStartingProcess(t *testing.T) {
	app := New().Plugins(PluginConfig{Database: setup.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"}})
	if err := app.plugins.Enable(context.Background(), "sample"); err == nil || !strings.Contains(err.Error(), "MySQL or PostgreSQL") {
		t.Fatalf("SQLite plugin error = %v", err)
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
	if response := serve("/api/admin/sample/echo", "valid"); response.Code != http.StatusNotFound {
		t.Fatalf("disabled route status=%d", response.Code)
	}
	if _, err := Request(ctx, app.Kit(), RequestOf[string, string]("sample.greet"), "reader"); !errors.Is(err, ErrNoHandler) {
		t.Fatalf("disabled request error=%v", err)
	}
	if err := app.plugins.Enable(ctx, "sample"); err != nil {
		t.Fatal(err)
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
}
