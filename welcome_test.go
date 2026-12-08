package aula_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/assets"
	"github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/openapi"
	"github.com/duxweb/runa/route"
)

func welcomeRequest(app *aula.App, method, path, accept string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Accept", accept)
	w := httptest.NewRecorder()
	app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
	return w
}

func TestWelcomeNegotiatesRootAndPreservesAPIDefinitions(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{Title: "Project <name>"}).OpenAPI(openapi.UI("/api/reference"))
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(context.Background())
	html := welcomeRequest(app, "GET", "/", "text/html")
	if html.Code != 200 || !strings.HasPrefix(html.Header().Get("Content-Type"), "text/html") || !strings.Contains(html.Body.String(), "Project &lt;name&gt;") {
		t.Fatalf("welcome=%d %s", html.Code, html.Body)
	}
	if !strings.Contains(html.Body.String(), `href="/admin"`) || !strings.Contains(html.Body.String(), `href="/api/reference"`) {
		t.Fatal("welcome did not use configured navigation")
	}
	jsonResponse := welcomeRequest(app, "GET", "/", "application/json")
	var payload struct {
		Data struct {
			Name   string
			Status string
		}
	}
	if err := json.Unmarshal(jsonResponse.Body.Bytes(), &payload); err != nil || payload.Data.Name != "Project <name>" || payload.Data.Status != "ready" {
		t.Fatalf("JSON welcome=%s error=%v", jsonResponse.Body, err)
	}
	for _, accept := range []string{"application/json", "text/html"} {
		missing := welcomeRequest(app, "GET", "/missing", accept)
		if missing.Code != 404 || !strings.HasPrefix(missing.Header().Get("Content-Type"), accept) {
			t.Fatalf("missing=%d %s", missing.Code, missing.Header().Get("Content-Type"))
		}
	}
	if w := welcomeRequest(app, "POST", "/", "application/json"); w.Code != 405 {
		t.Fatalf("root POST=%d", w.Code)
	}
	if w := welcomeRequest(app, "GET", "/", "image/png"); w.Code != 406 {
		t.Fatalf("unacceptable response=%d", w.Code)
	}
	for _, permission := range middleware.PermissionInfo(app.Kit().RouteRegistry().Routes()) {
		if permission.ID == "aula.welcome" {
			t.Fatal("public welcome page appeared in permissions")
		}
	}
	spec := welcomeRequest(app, "GET", "/api/admin/openapi.json", "application/json")
	if strings.Contains(spec.Body.String(), "aula.welcome") {
		t.Fatal("welcome appeared in Admin OpenAPI")
	}
}

func TestSourceModuleOwnsHomeInsteadOfDefaultWelcome(t *testing.T) {
	for _, pattern := range []string{"/{$}", "/", "/{page...}"} {
		t.Run(pattern, func(t *testing.T) {
			app := aula.New().Welcome().Use(&testModule{name: "cms", register: func(_ context.Context, kit *aula.Kit) error {
				kit.Web().Get(pattern, func(ctx *route.Context) error { return ctx.HTML("<h1>CMS home</h1>") }).Name("cms.home")
				return nil
			}})
			if err := app.Freeze(context.Background()); err != nil {
				t.Fatal(err)
			}
			defer app.Runa().Shutdown(context.Background())
			w := welcomeRequest(app, "GET", "/", "text/html")
			if w.Body.String() != "<h1>CMS home</h1>" {
				t.Fatalf("module homepage=%s", w.Body)
			}
		})
	}
}

func TestUnconfiguredWelcomeLinksToInstallation(t *testing.T) {
	app := aula.New().Setup(aula.SetupConfig{Root: t.TempDir()}).Frontend(aula.FrontendConfig{})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(context.Background())
	w := welcomeRequest(app, http.MethodGet, "/", "text/html")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Continue installation") {
		t.Fatalf("installation welcome=%d %s", w.Code, w.Body)
	}
}

func TestWelcomeDetectsAcceptLanguageHeader(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{Title: "Aula"}).OpenAPI()
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(context.Background())

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	w := httptest.NewRecorder()
	app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `lang="zh-CN"`) || !strings.Contains(w.Body.String(), "进入管理后台") {
		t.Fatalf("zh welcome=%d %s", w.Code, w.Body.String())
	}
}

func TestWelcomeUsesAssetLocalesAndOverrides(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{Title: "Aula"}).OpenAPI()
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(context.Background())

	app.Kit().AssetRegistry().SetLanguages(assets.Languages{
		Added: []string{"ja-JP"},
		Overrides: map[string]map[string]string{
			"ja-JP": {"aula.welcome.actionAdmin": "管理画面を開く"},
		},
	})

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Accept-Language", "ja-JP,ja;q=0.9")
	w := httptest.NewRecorder()
	app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `value="ja-JP"`) || !strings.Contains(body, "日本語") || !strings.Contains(body, "管理画面を開く") {
		t.Fatalf("ja welcome=%d %s", w.Code, body)
	}
}
