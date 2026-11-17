package aula_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/route"
)

func TestFrontendManifestUsesSharedAuthenticationAndPermissions(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{
		ID: "test", Title: "Test Admin",
		Public: fstest.MapFS{"admin/assets/system/pages/users.json": {Data: []byte(`{"root":"override","elements":{}}`)}},
	})
	app.Module(&testModule{name: "system", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
			ctx := value.(auth.Context)
			if ctx.Request().Header.Get("Authorization") != "Bearer valid" {
				return nil, auth.ErrNoCredentials{}
			}
			return &auth.Info{Data: core.Map{"permissions": []string{"system.user.list"}}}, nil
		}))
		users := kit.Admin().Resource("/users").Name("system.user")
		users.List(func(ctx *route.Context) error { return ctx.JSON(map[string]any{"data": []any{}}) })
		users.Post("create", "", func(ctx *route.Context) error { return ctx.JSON(map[string]bool{"ok": true}) })
		kit.Admin().Get("/health", func(ctx *route.Context) error { return ctx.JSON(map[string]bool{"ok": true}) }).Name("system.health").SkipPermission()
		if err := kit.Menus().Add(menu.Dir("system", "System").Children(
			menu.Dir("system.admin", "Administration").Children(
				menu.Page(users.Permission("list"), "Users").Path("/users").Page("pages/users.json"),
				menu.Page(users.Permission("create"), "New user").Path("/users/create").Page("pages/create.json"),
				menu.Page("system.health", "Status").Path("/status").Page("pages/status.json"),
			),
		)); err != nil {
			return err
		}
		return kit.Assets(fstest.MapFS{
			"pages/users.json": {Data: []byte(`{"root":"page","elements":{}}`)},
			"locales/en.json":  {Data: []byte(`{"system.health":"Status"}`)},
		})
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}

	request := func(method, path, token string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, nil)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		app.Kit().RouteRegistry().Handler().ServeHTTP(recorder, request)
		return recorder
	}
	if response := request(http.MethodGet, "/admin/manifest.json", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous manifest status = %d, body = %s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPost, "/api/admin/users", "valid"); response.Code != http.StatusForbidden {
		t.Fatalf("forbidden API status = %d", response.Code)
	}
	response := request(http.MethodGet, "/admin/manifest.json", "valid")
	if response.Code != http.StatusOK {
		t.Fatalf("manifest status = %d, body = %s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "system.user.create") || !strings.Contains(response.Body.String(), "system.user.list") {
		t.Fatalf("manifest permission filtering failed: %s", response.Body.String())
	}
	var document struct {
		App struct {
			Locales []struct {
				Value string `json:"value"`
				Label string `json:"label"`
			} `json:"locales"`
		} `json:"app"`
		Routes []struct {
			Path     string `json:"path"`
			Redirect string `json:"redirect"`
			Page     struct {
				Source string `json:"src"`
			} `json:"page"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if len(document.App.Locales) != 1 || document.App.Locales[0].Value != "en" {
		t.Fatalf("manifest locales = %#v", document.App.Locales)
	}
	if len(document.Routes) != 3 || document.Routes[0].Path != "/" || document.Routes[0].Redirect != "/users" || document.Routes[1].Path != "/users" || document.Routes[1].Page.Source != "/admin/assets/system/pages/users.json" {
		t.Fatalf("manifest route = %#v", document.Routes)
	}
	if response := request(http.MethodGet, "/admin/i18n/en", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Status") {
		t.Fatalf("locale response = %d, %s", response.Code, response.Body.String())
	}
	if response := request(http.MethodGet, "/admin/assets/system/pages/users.json", ""); !strings.Contains(response.Body.String(), `"override"`) {
		t.Fatalf("public asset override = %d, %s", response.Code, response.Body.String())
	}
	if response := request(http.MethodGet, "/admin/users", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "data-config") {
		t.Fatalf("SPA fallback = %d, %s", response.Code, response.Body.String())
	}
}

func TestManifestHidesNavigationWithoutRemovingPageRoute(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test"})
	app.Module(&testModule{name: "reports", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Admin().Get("/reports", func(*route.Context) error { return nil }).Name("reports.list")
		return kit.Menus().Add(menu.Page("reports.list", "Reports").Path("/reports").Page("pages/reports.json"))
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	hidden := true
	document, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, []menu.Override{{Alias: "reports.list", Hidden: &hidden}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	routes := document["routes"].([]map[string]any)
	navigation := document["menu"].([]map[string]any)
	if len(routes) != 2 || routes[0]["path"] != "/" || routes[0]["redirect"] != "/reports" || routes[1]["path"] != "/reports" {
		t.Fatalf("hidden page route = %#v", routes)
	}
	if len(navigation) != 0 {
		t.Fatalf("hidden page remains in navigation: %#v", navigation)
	}
}

func TestFrontendServesEmbeddedLumiBase(t *testing.T) {
	for _, baseURL := range []string{"", "/project-ui"} {
		t.Run(baseURL, func(t *testing.T) {
			app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test", BaseURL: baseURL})
			if err := app.Freeze(context.Background()); err != nil {
				t.Fatal(err)
			}
			prefix := baseURL
			if prefix == "" {
				prefix = "/admin/lumi"
			}
			for _, item := range []struct {
				file        string
				contentType string
				minSize     int
			}{
				{file: "lumi-admin.js", contentType: "javascript", minSize: 1_000_000},
				{file: "lumi-admin.css", contentType: "text/css", minSize: 100_000},
			} {
				response := httptest.NewRecorder()
				request := httptest.NewRequest(http.MethodGet, prefix+"/"+item.file, nil)
				app.Kit().RouteRegistry().Handler().ServeHTTP(response, request)
				if response.Code != http.StatusOK || response.Body.Len() < item.minSize || !strings.Contains(response.Header().Get("Content-Type"), item.contentType) {
					t.Fatalf("embedded asset %s: status=%d type=%q bytes=%d", item.file, response.Code, response.Header().Get("Content-Type"), response.Body.Len())
				}
			}
		})
	}
}

func TestRequestCanBeHandledByJSONListener(t *testing.T) {
	app := aula.New()
	contract := aula.RequestOf[int, string]("test.raw-request")
	app.Kit().Events().OnRaw(contract.Name(), func(_ context.Context, item *event.RawEvent) error {
		item.Payload = json.RawMessage(`{"input":7,"output":"raw-result","handled":true}`)
		return nil
	}, event.ListenerName("plugin.handler"))
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := aula.Request(context.Background(), app.Kit(), contract, 7)
	if err != nil || got != "raw-result" {
		t.Fatalf("raw request = %q, %v", got, err)
	}
	if app.Kit().Events().Off(contract.Name(), "plugin.handler") != true {
		t.Fatal("raw handler was not removed")
	}
	_, err = aula.Request(context.Background(), app.Kit(), contract, 7)
	if !errors.Is(err, aula.ErrNoHandler) {
		t.Fatalf("request after handler removal = %v", err)
	}
}
