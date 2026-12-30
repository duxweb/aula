package aula_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/storage"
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
		if err := kit.Pages().Add(
			aula.PageRoute{Name: users.Permission("list"), Path: "/users", Page: "pages/users.json", Title: "Users"},
			aula.PageRoute{Name: users.Permission("create"), Path: "/users/create", Page: "pages/create.json", Title: "New user"},
			aula.PageRoute{Name: "system.health", Path: "/status", Page: "pages/status.json", Title: "Status"},
		); err != nil {
			return err
		}
		// App options reach the manifest by event, filtered by the reader's permissions.
		kit.AppConfig(func(_ context.Context, can func(string) bool) map[string]any {
			options := map[string]any{"widgets": map[string]any{"enabled": true}}
			if can("system.user.create") {
				options["creator"] = true
			}
			return options
		})
		kit.AppConfig(func(_ context.Context, can func(string) bool) map[string]any {
			if !can("system.user.list") {
				return nil
			}
			return map[string]any{"lister": "yes"}
		})
		if err := kit.Menus().Add(menu.Dir("system", "System").Children(
			menu.Dir("system.admin", "Administration").Children(
				menu.Preset(users.Permission("list")),
				menu.Preset("system.health"),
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
	cleanupTestApp(t, app)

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
	var options struct{ App map[string]any }
	if err := json.Unmarshal(response.Body.Bytes(), &options); err != nil {
		t.Fatal(err)
	}
	if options.App["widgets"] == nil || options.App["lister"] != "yes" || options.App["creator"] != nil {
		t.Fatalf("app options = %#v", options.App)
	}
	// Aula's own locales, which name the shared resource actions, are always present.
	if len(document.App.Locales) != 3 || document.App.Locales[0].Value != "en" {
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

func TestManifestRoutesDoNotDependOnTheStoredMenu(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test"})
	app.Module(&testModule{name: "reports", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Admin().Get("/reports", func(*route.Context) error { return nil }).Name("reports.report.list")
		if err := kit.Pages().Add(
			aula.PageRoute{Name: "reports.report.list", Path: "/reports", Page: "pages/reports.json", Title: "Reports", TitleKey: "reports.title", Icon: "chart"},
			aula.PageRoute{Name: "reports.report.edit", Path: "/reports/{id}/edit", Page: "pages/edit.json", Title: "Edit report"},
		); err != nil {
			return err
		}
		return kit.Menus().Add(menu.Dir("reports", "Reports").LabelKey("reports.group").Icon("folder").Children(menu.Preset("reports.report.list")))
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	config := aula.FrontendConfig{ID: "test", Title: "Test", App: map[string]any{"layout": "single"}}
	manifest := func(nodes []*menu.Node, can func(string) bool) ([]map[string]any, []map[string]any) {
		t.Helper()
		document, err := app.Kit().Manifest(config, nodes, can)
		if err != nil {
			t.Fatal(err)
		}
		return document["routes"].([]map[string]any), document["menu"].([]map[string]any)
	}

	// Without a stored tree the navigation is the preset declared in code.
	routes, navigation := manifest(nil, nil)
	if len(routes) != 3 || routes[0]["redirect"] != "/reports" || routes[1]["path"] != "/reports" || routes[2]["path"] != "/reports/:id/edit" {
		t.Fatalf("routes = %#v", routes)
	}
	group := navigation[0]
	page := group["children"].([]map[string]any)[0]
	if group["name"] != "reports" || group["labelKey"] != "reports.group" || group["icon"] != "folder" || page["labelKey"] != "reports.title" || page["icon"] != "chart" || page["path"] != "/reports" {
		t.Fatalf("preset navigation = %#v", navigation)
	}
	if _, custom := page["labels"]; custom {
		t.Fatal("an inherited title was sent as a custom one")
	}

	// A stored tree replaces the navigation and leaves every route in place.
	stored := []*menu.Node{
		{ID: 1, Kind: menu.Route, Route: "reports.report.list", Hidden: true},
		{ID: 2, Kind: menu.Group, Titles: map[string]string{"zh-CN": "常用"}, Sort: 2, Children: []*menu.Node{
			{ID: 3, Kind: menu.Link, URL: "https://example.com/docs", Titles: map[string]string{"en-US": "Docs", "zh-CN": " "}},
			{ID: 4, Kind: menu.Route, Route: "retired.page.list"},
		}},
		{ID: 5, Kind: menu.Group, PresetKey: "reports", Sort: 1, Children: []*menu.Node{{ID: 6, Kind: menu.Route, Route: "retired.page.list"}}},
	}
	storedRoutes, navigation := manifest(stored, nil)
	if !reflect.DeepEqual(storedRoutes, routes) {
		t.Fatalf("the stored menu changed the routes: %#v", storedRoutes)
	}
	// The hidden route, the route of an absent module and the group it empties are left out.
	if len(navigation) != 1 || navigation[0]["name"] != "menu.2" || navigation[0]["label"] != "常用" {
		t.Fatalf("stored navigation = %#v", navigation)
	}
	link := navigation[0]["children"].([]map[string]any)
	if len(link) != 1 || link[0]["label"] != "Docs" || !reflect.DeepEqual(link[0]["labels"], map[string]string{"en-US": "Docs"}) {
		t.Fatalf("custom link = %#v", link)
	}

	// A renamed route keeps its key, so other languages still translate it.
	_, navigation = manifest([]*menu.Node{{ID: 1, Kind: menu.Route, Route: "reports.report.list", Icon: "star", Titles: map[string]string{"zh-CN": "报表中心"}}}, nil)
	if navigation[0]["labelKey"] != "reports.title" || navigation[0]["label"] != "Reports" || navigation[0]["icon"] != "star" || !reflect.DeepEqual(navigation[0]["labels"], map[string]string{"zh-CN": "报表中心"}) {
		t.Fatalf("renamed route = %#v", navigation[0])
	}

	// Without the permission, the page and its menu both disappear, and no
	// parameterized fallback route becomes the root redirect.
	routes, navigation = manifest(nil, func(string) bool { return false })
	if len(navigation) != 0 || len(routes) != 1 || routes[0]["path"] != "/reports/:id/edit" {
		t.Fatalf("withheld page: routes = %#v, navigation = %#v", routes, navigation)
	}
}

func TestFrontendServesEmbeddedLumiBase(t *testing.T) {
	for _, baseURL := range []string{"", "/project-ui"} {
		t.Run(baseURL, func(t *testing.T) {
			app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test", BaseURL: baseURL})
			if err := app.Freeze(context.Background()); err != nil {
				t.Fatal(err)
			}
			cleanupTestApp(t, app)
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
	cleanupTestApp(t, app)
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

func TestAssetsServeWithoutDefaultAuthenticatorAndDegradeInvalidTokens(t *testing.T) {
	noAuthApp := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test"})
	noAuthApp.Module(&testModule{name: "sample", register: func(_ context.Context, kit *aula.Kit) error {
		return kit.Assets(fstest.MapFS{"pages/welcome.json": {Data: []byte(`{"root":"ok"}`)}})
	}})
	if err := noAuthApp.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, noAuthApp)
	res := httptest.NewRecorder()
	noAuthApp.Kit().RouteRegistry().Handler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/admin/assets/sample/pages/welcome.json", nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"ok"`) {
		t.Fatalf("asset without auth failed: %d %s", res.Code, res.Body.String())
	}

	transformedApp := aula.New().Frontend(aula.FrontendConfig{
		ID: "test", Title: "Test",
		Public: fstest.MapFS{"admin/assets/sample/pages/home.json": {Data: []byte(`{"source":"override"}`)}},
	})
	transformedApp.Module(&testModule{name: "sample", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
			if value.(auth.Context).Request().Header.Get("Authorization") != "Bearer good" {
				return nil, errors.New("expired token")
			}
			return &auth.Info{Data: core.Map{"permissions": []string{"secret.read"}}}, nil
		}))
		if err := kit.TransformPage("pages/home.json", func(_ context.Context, data []byte, can func(string) bool) ([]byte, error) {
			if can("secret.read") {
				return []byte(string(data) + ":authed"), nil
			}
			return []byte(string(data) + ":anon"), nil
		}); err != nil {
			return err
		}
		return kit.Assets(fstest.MapFS{"pages/home.json": {Data: []byte(`{"source":"embedded"}`)}})
	}})
	if err := transformedApp.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, transformedApp)
	req := httptest.NewRequest(http.MethodGet, "/admin/assets/sample/pages/home.json", nil)
	req.Header.Set("Authorization", "Bearer stale")
	res = httptest.NewRecorder()
	transformedApp.Kit().RouteRegistry().Handler().ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Body.String() != `{"source":"override"}:anon` {
		t.Fatalf("stale token asset = %d %q", res.Code, res.Body.String())
	}
	if !strings.Contains(res.Header().Get("Vary"), "Authorization") || !strings.Contains(res.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("missing Vary/Cache-Control headers: %#v", res.Header())
	}
}

func TestModuleAssetRangeAndDirectory(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{})
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"files/list.txt": {Data: []byte("0123456789")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	handler := app.Kit().RouteRegistry().Handler()
	for _, test := range []struct {
		path    string
		status  int
		content string
	}{
		{"files/list.txt", http.StatusPartialContent, "345"},
		{"files", http.StatusNotFound, ""},
	} {
		req := httptest.NewRequest(http.MethodGet, "/admin/assets/sample/"+test.path, nil)
		req.Header.Set("Range", "bytes=3-5")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != test.status || test.content != "" && (res.Body.String() != test.content || res.Header().Get("Content-Range") != "bytes 3-5/10") {
			t.Fatalf("%s: %d %q", test.path, res.Code, res.Body)
		}
	}
}

func TestUploadsStreamLargeFilesWithout10MiBLimit(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test"})
	diskDir := t.TempDir()
	app.Kit().Storage().RegisterDriver("local", storage.LocalDriver(storage.Root(diskDir)))
	app.Kit().Storage().Disk("public", storage.Use("local"))
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	disk, err := app.Kit().Storage().Of("public")
	if err != nil {
		t.Fatal(err)
	}
	large := bytes.Repeat([]byte("A"), 11<<20)
	if err := disk.PutBytes(context.Background(), "uploads/big.bin", large); err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	app.Kit().RouteRegistry().Handler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/admin/uploads/big.bin", nil))
	if res.Code != http.StatusOK || res.Body.Len() != len(large) {
		t.Fatalf("large upload response = %d len=%d want=%d", res.Code, res.Body.Len(), len(large))
	}
}

func TestManifestAvoidsParameterizedHomeRedirectAndIframeCollision(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "demo", register: func(_ context.Context, kit *aula.Kit) error {
		return kit.Pages().Add(
			aula.PageRoute{Name: "demo.item.show", Path: "/items/{id}", Page: "pages/show.json", Title: "Show"},
			aula.PageRoute{Name: "demo.home", Path: "/dashboard", Page: "pages/home.json", Title: "Home"},
		)
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	nodes := []*menu.Node{
		{ID: 0, Kind: menu.Iframe, URL: "https://a.example", Titles: map[string]string{"en-US": "A"}},
		{ID: 0, Kind: menu.Iframe, URL: "https://b.example", Titles: map[string]string{"en-US": "B"}},
	}
	manifest, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nodes, nil)
	if err != nil {
		t.Fatal(err)
	}
	routes := manifest["routes"].([]map[string]any)
	if routes[0]["path"] != "/" || routes[0]["redirect"] != "/dashboard" {
		t.Fatalf("root redirect = %#v", routes[0])
	}
	nav := manifest["menu"].([]map[string]any)
	if nav[0]["path"] == nav[1]["path"] {
		t.Fatalf("iframe nodes with ID 0 collided on path %q", nav[0]["path"])
	}
}

func TestManifestCustomHomeConfigAndSiteSettingOverride(t *testing.T) {
	savedHome := ""
	newTestApp := func(home string) *aula.App {
		app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test", Home: home})
		app.Module(&testModule{name: "system", register: func(_ context.Context, kit *aula.Kit) error {
			kit.Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
				return &auth.Info{Data: core.Map{"permissions": []string{"*"}}}, nil
			}))
			if err := aula.Handle(kit, aula.SettingsGet, func(_ context.Context, input aula.SettingValuesInput) (map[string]string, error) {
				values := map[string]string{}
				for _, key := range input.Keys {
					if key == "site.home" && savedHome != "" {
						values[key] = savedHome
					}
				}
				return values, nil
			}); err != nil {
				return err
			}
			if err := kit.Pages().Add(
				aula.PageRoute{Name: "system.dashboard", Path: "/", Page: "pages/dashboard.json", Title: "Dashboard"},
				aula.PageRoute{Name: "system.file.list", Path: "/system/files", Page: "pages/files.json", Title: "Files"},
				aula.PageRoute{Name: "system.user.list", Path: "/system/users", Page: "pages/users.json", Title: "Users"},
			); err != nil {
				return err
			}
			return kit.Menus().Add(
				menu.Preset("system.dashboard"),
				menu.Dir("system", "System").Children(
					menu.Preset("system.file.list"),
					menu.Preset("system.user.list"),
				),
			)
		}})
		if err := app.Freeze(context.Background()); err != nil {
			t.Fatal(err)
		}
		cleanupTestApp(t, app)
		return app
	}

	fetchManifest := func(app *aula.App) map[string]any {
		t.Helper()
		res := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/admin/manifest.json", nil))
		if res.Code != http.StatusOK {
			t.Fatalf("manifest status = %d body = %s", res.Code, res.Body.String())
		}
		var doc map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		return doc
	}

	// 1. Code-level FrontendConfig.Home by route name relocates "/" dashboard to /system/dashboard.
	app := newTestApp("system.file.list")
	doc := fetchManifest(app)
	appCfg := doc["app"].(map[string]any)
	if appCfg["home"] != "/system/files" {
		t.Fatalf("app.home = %v, want /system/files", appCfg["home"])
	}
	routes := doc["routes"].([]any)
	first := routes[0].(map[string]any)
	if first["path"] != "/" || first["redirect"] != "/system/files" {
		t.Fatalf("first route = %#v, want redirect to /system/files", first)
	}
	foundDashboard := false
	for _, raw := range routes {
		item := raw.(map[string]any)
		if item["name"] == "system.dashboard" {
			foundDashboard = true
			if item["path"] != "/system/dashboard" {
				t.Fatalf("relocated dashboard path = %v, want /system/dashboard", item["path"])
			}
		}
	}
	if !foundDashboard {
		t.Fatalf("expected system.dashboard route to remain registered")
	}
	nav := doc["menu"].([]any)
	if firstNav := nav[0].(map[string]any); firstNav["path"] != "/system/dashboard" {
		t.Fatalf("relocated dashboard menu path = %v, want /system/dashboard", firstNav["path"])
	}

	// 2. Saved site.home overrides FrontendConfig.Home at runtime.
	savedHome = "/system/users"
	app.Kit().InvalidateBranding()
	doc = fetchManifest(app)
	if doc["app"].(map[string]any)["home"] != "/system/users" {
		t.Fatalf("site.home override app.home = %v, want /system/users", doc["app"].(map[string]any)["home"])
	}
	if first := doc["routes"].([]any)[0].(map[string]any); first["redirect"] != "/system/users" {
		t.Fatalf("site.home override redirect = %#v", first)
	}

	// 3. Explicit site.home = "/" restores dashboard at "/" over FrontendConfig.Home.
	savedHome = "/"
	app.Kit().InvalidateBranding()
	doc = fetchManifest(app)
	if _, hasHome := doc["app"].(map[string]any)["home"]; hasHome {
		t.Fatalf("expected no app.home when site.home is /, got %v", doc["app"].(map[string]any)["home"])
	}
	if first := doc["routes"].([]any)[0].(map[string]any); first["path"] != "/" || first["name"] != "system.dashboard" {
		t.Fatalf("restored root route = %#v", first)
	}

	// 4. Missing/uninstalled site.home falls back cleanly to FrontendConfig.Home.
	savedHome = "/nonexistent/page"
	app.Kit().InvalidateBranding()
	doc = fetchManifest(app)
	if doc["app"].(map[string]any)["home"] != "/system/files" {
		t.Fatalf("fallback app.home = %v, want /system/files", doc["app"].(map[string]any)["home"])
	}
}

func TestPageRouteExplicitPermissionGating(t *testing.T) {
	app := aula.New()
	if err := app.Kit().PageRegistry().Add(aula.PageRoute{
		Name:       "ai.usage.logs",
		Permission: "ai.usage.list",
		Path:       "/ai/usage-logs",
		Module:     "pages/usage-logs.js",
		Title:      "Call logs",
		Owner:      "ai",
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Kit().MenuRegistry().Add(menu.Preset("ai.usage.logs").Icon("activity-01").Sort(10)); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	denied, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if routes := denied["routes"].([]map[string]any); len(routes) != 0 {
		t.Fatalf("expected page with explicit Permission to be hidden when denied, got %#v", routes)
	}
	if nav := denied["menu"].([]map[string]any); len(nav) != 0 {
		t.Fatalf("expected menu with explicit Permission to be hidden when denied, got %#v", nav)
	}

	allowed, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(p string) bool { return p == "ai.usage.list" })
	if err != nil {
		t.Fatal(err)
	}
	routes := allowed["routes"].([]map[string]any)
	// First route is the root redirect to /ai/usage-logs, second is ai.usage.logs itself.
	var found map[string]any
	for _, r := range routes {
		if r["name"] == "ai.usage.logs" {
			found = r
			break
		}
	}
	if found == nil {
		t.Fatalf("expected ai.usage.logs route when ai.usage.list granted, got %#v", routes)
	}
	if got, _ := found["access"].(map[string]string); got["resource"] != "ai.usage" || got["action"] != "list" {
		t.Fatalf("unexpected access metadata: %#v", found["access"])
	}
}

func TestCapabilityIndexInvalidatesOnDynamicRouteRegistration(t *testing.T) {
	app := aula.New()
	if err := app.Kit().PageRegistry().Add(aula.PageRoute{
		Name:   "dynamic.items.list",
		Path:   "/dynamic/items",
		Module: "pages/items.js",
		Title:  "Dynamic Items",
		Owner:  "dynamic",
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	// Prime the capability cache before the permissioned route exists:
	// the page has no explicit Permission and no matching route yet, so it is public.
	before, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	foundBefore := false
	for _, r := range before["routes"].([]map[string]any) {
		if r["name"] == "dynamic.items.list" {
			foundBefore = true
			if _, hasAccess := r["access"]; hasAccess {
				t.Fatalf("expected no access metadata before route registration, got %#v", r["access"])
			}
		}
	}
	if !foundBefore {
		t.Fatalf("expected dynamic.items.list before permissioned route registration, got %#v", before["routes"])
	}
	if app.Kit().ToolRequiresApproval("admin.api.write", json.RawMessage(`{"method":"POST","path":"/api/admin/dynamic/items"}`)) {
		t.Fatal("expected approval=false before dynamic route registration")
	}

	// Dynamically register a permissioned GET route and an approval-gated POST route.
	app.Kit().Admin().Get("/dynamic/items", func(c *route.Context) error { return nil }).Name("dynamic.items.list")
	app.Kit().Admin().Post("/dynamic/items", func(c *route.Context) error { return nil }).Name("dynamic.items.create").Meta(aula.AdminAPIRequireApproval, true)

	// Capability cache must automatically invalidate: denied user no longer sees the page.
	denied, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range denied["routes"].([]map[string]any) {
		if r["name"] == "dynamic.items.list" {
			t.Fatalf("expected dynamic.items.list to be hidden after route registration, got %#v", r)
		}
	}

	// Granted user sees the page with access metadata populated.
	allowed, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(p string) bool { return p == "dynamic.items.list" })
	if err != nil {
		t.Fatal(err)
	}
	foundAfter := false
	for _, r := range allowed["routes"].([]map[string]any) {
		if r["name"] == "dynamic.items.list" {
			foundAfter = true
			if got, _ := r["access"].(map[string]string); got["resource"] != "dynamic.items" || got["action"] != "list" {
				t.Fatalf("unexpected access metadata after invalidation: %#v", r["access"])
			}
		}
	}
	if !foundAfter {
		t.Fatalf("expected dynamic.items.list when granted after invalidation, got %#v", allowed["routes"])
	}

	// Approval mux in the same capability index must also reflect the new POST route.
	if !app.Kit().ToolRequiresApproval("admin.api.write", json.RawMessage(`{"method":"POST","path":"/api/admin/dynamic/items"}`)) {
		t.Fatal("expected approval=true after dynamic route registration")
	}
}

func TestFrontendHostExtensionsAutoDiscoveryAndConfig(t *testing.T) {
	t.Run("auto-discovers public ext and deduplicates configured modules and styles", func(t *testing.T) {
		extJS := "export default () => ({ components: {} });"
		extCSS := ".custom-widget { color: red; }"
		app := aula.New().Frontend(aula.FrontendConfig{
			ID:    "test",
			Title: "Test Admin",
			Public: fstest.MapFS{
				"admin/ext/index.js":  {Data: []byte(extJS)},
				"admin/ext/index.css": {Data: []byte(extCSS)},
			},
			Modules: []string{" /admin/ext/index.js ", "/admin/ext/charts.js", "", "/admin/ext/charts.js"},
			Styles:  []string{"/admin/ext/index.css", "/admin/ext/charts.css", " ", "/admin/ext/charts.css"},
		})
		if err := app.Freeze(context.Background()); err != nil {
			t.Fatal(err)
		}
		cleanupTestApp(t, app)
		handler := app.Kit().RouteRegistry().Handler()

		// /admin/config.json includes auto-discovered and explicit modules in order without duplicates.
		cfgRes := httptest.NewRecorder()
		handler.ServeHTTP(cfgRes, httptest.NewRequest(http.MethodGet, "/admin/config.json", nil))
		if cfgRes.Code != http.StatusOK {
			t.Fatalf("config.json status = %d: %s", cfgRes.Code, cfgRes.Body.String())
		}
		var cfg struct {
			Modules []string `json:"modules"`
		}
		if err := json.Unmarshal(cfgRes.Body.Bytes(), &cfg); err != nil {
			t.Fatal(err)
		}
		wantModules := []string{"/admin/ext/index.js", "/admin/ext/charts.js"}
		if !reflect.DeepEqual(cfg.Modules, wantModules) {
			t.Fatalf("config.modules = %#v, want %#v", cfg.Modules, wantModules)
		}

		// Admin SPA HTML links lumi-admin.css followed by auto-discovered and explicit styles without duplicates.
		htmlRes := httptest.NewRecorder()
		handler.ServeHTTP(htmlRes, httptest.NewRequest(http.MethodGet, "/admin/dashboard", nil))
		if htmlRes.Code != http.StatusOK {
			t.Fatalf("dashboard HTML status = %d", htmlRes.Code)
		}
		htmlBody := htmlRes.Body.String()
		wantLinks := `<link rel="stylesheet" href="/admin/lumi/lumi-admin.css"><link rel="stylesheet" href="/admin/ext/index.css"><link rel="stylesheet" href="/admin/ext/charts.css">`
		if !strings.Contains(htmlBody, wantLinks) {
			t.Fatalf("unexpected stylesheet links in HTML: %s", htmlBody)
		}

		// Public host extension files are directly served at /admin/ext/*.
		jsRes := httptest.NewRecorder()
		handler.ServeHTTP(jsRes, httptest.NewRequest(http.MethodGet, "/admin/ext/index.js", nil))
		if jsRes.Code != http.StatusOK || jsRes.Body.String() != extJS {
			t.Fatalf("GET /admin/ext/index.js: status=%d body=%q", jsRes.Code, jsRes.Body.String())
		}
		cssRes := httptest.NewRecorder()
		handler.ServeHTTP(cssRes, httptest.NewRequest(http.MethodGet, "/admin/ext/index.css", nil))
		if cssRes.Code != http.StatusOK || cssRes.Body.String() != extCSS {
			t.Fatalf("GET /admin/ext/index.css: status=%d body=%q", cssRes.Code, cssRes.Body.String())
		}
	})

	t.Run("omits host extension entries when files are absent", func(t *testing.T) {
		app := aula.New().Frontend(aula.FrontendConfig{
			ID:     "test",
			Title:  "Test Admin",
			Public: fstest.MapFS{},
		})
		if err := app.Freeze(context.Background()); err != nil {
			t.Fatal(err)
		}
		cleanupTestApp(t, app)
		handler := app.Kit().RouteRegistry().Handler()

		cfgRes := httptest.NewRecorder()
		handler.ServeHTTP(cfgRes, httptest.NewRequest(http.MethodGet, "/admin/config.json", nil))
		if cfgRes.Code != http.StatusOK {
			t.Fatalf("config.json status = %d", cfgRes.Code)
		}
		var cfg struct {
			Modules []string `json:"modules"`
		}
		if err := json.Unmarshal(cfgRes.Body.Bytes(), &cfg); err != nil {
			t.Fatal(err)
		}
		if len(cfg.Modules) != 0 {
			t.Fatalf("expected empty modules when no ext files exist, got %#v", cfg.Modules)
		}

		htmlRes := httptest.NewRecorder()
		handler.ServeHTTP(htmlRes, httptest.NewRequest(http.MethodGet, "/admin/dashboard", nil))
		if htmlRes.Code != http.StatusOK {
			t.Fatalf("dashboard HTML status = %d", htmlRes.Code)
		}
		if strings.Contains(htmlRes.Body.String(), "/admin/ext/") {
			t.Fatalf("unexpected /admin/ext/ link in HTML when absent: %s", htmlRes.Body.String())
		}
	})
}
