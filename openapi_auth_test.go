package aula

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duxweb/runa"
	runaopenapi "github.com/duxweb/runa/openapi"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/runtime"
)

func TestOpenAPIAuthCodeBasicAuthUsers(t *testing.T) {
	app := New().OpenAPI(runaopenapi.BasicAuthUsers(map[string]string{
		"dev": "dev-pass",
		"ops": "ops-pass",
	}, "Aula Admin Docs"))

	if err := app.Freeze(context.Background()); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	cleanupTestApp(t, app)
	handler := app.Kit().RouteRegistry().Handler()

	// Unauthenticated -> 401 with WWW-Authenticate
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/docs", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/admin/docs without creds = %d, want 401", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); got != `Basic realm="Aula Admin Docs"` {
		t.Fatalf("WWW-Authenticate = %q", got)
	}

	// Both configured users can access both UI and JSON
	for _, pair := range [][2]string{{"dev", "dev-pass"}, {"ops", "ops-pass"}} {
		for _, path := range []string{"/api/admin/docs", "/api/admin/openapi.json"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.SetBasicAuth(pair[0], pair[1])
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s as %s = %d, want 200", path, pair[0], rec.Code)
			}
		}
	}
}

func TestOpenAPIAuthConfigFileMultiAccount(t *testing.T) {
	root := t.TempDir()
	cfgDir := filepath.Join(root, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	tomlContent := `
[admin.basic_auth]
realm = "Aula Docs"

[[admin.basic_auth.users]]
username = "alice"
password = "alice-password"

[[admin.basic_auth.users]]
username = "bob"
password = "bob-password"

[api]
enabled = false
`
	if err := os.WriteFile(filepath.Join(cfgDir, "openapi.toml"), []byte(strings.TrimSpace(tomlContent)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	runaApp := runa.New(
		runa.BasePath(root),
		runa.ConfigPath("config"),
		runa.DataPath("storage"),
	)
	runaApp.Install(
		route.Provider(),
		runaopenapi.Provider(OpenAPIConfig(), APIOpenAPIConfig()),
		Provider(),
	)
	ctx := context.Background()
	if err := runaApp.Freeze(ctx); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	defer runaApp.Shutdown(ctx)

	routes := runtime.MustInvoke[*route.Registry](runaApp)
	handler := routes.Handler()

	// Missing creds -> 401
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/openapi.json", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("/api/admin/openapi.json without creds = %d, want 401", rec.Code)
	}

	// Both alice and bob succeed
	for _, pair := range [][2]string{{"alice", "alice-password"}, {"bob", "bob-password"}} {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/docs", nil)
		req.SetBasicAuth(pair[0], pair[1])
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("/api/admin/docs as %s = %d, want 200", pair[0], rec.Code)
		}
	}

	// Disabled api domain is not mounted (404, or 405 due to Aula's OPTIONS /api/{path...} CORS preflight route)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/docs", nil))
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("disabled /api/docs = %d, want 404 or 405", rec.Code)
	}
}
