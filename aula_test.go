package aula_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa"
	"github.com/duxweb/runa/event"
	runaopenapi "github.com/duxweb/runa/openapi"
	"github.com/duxweb/runa/route"
)

type testModule struct {
	name     string
	depends  []string
	register func(context.Context, *aula.Kit) error
}

func (module *testModule) Name() string { return module.name }

func (module *testModule) Depends() []string { return module.depends }

func (module *testModule) Register(ctx context.Context, kit *aula.Kit) error {
	if module.register != nil {
		return module.register(ctx, kit)
	}
	return nil
}

func TestDefaultTestDataPath(t *testing.T) {
	t.Chdir(t.TempDir())
	first, second := aula.New(), aula.New()
	if first.Runa().DataPath() == second.Runa().DataPath() {
		t.Fatal("default test apps share a data directory")
	}
	for _, app := range []*aula.App{first, second} {
		path := app.Runa().DataPath()
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("constructing an app should not create %s: %v", path, err)
		}
		if err := app.Freeze(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"cache", "logs", "tmp", "uploads"} {
			if info, err := os.Stat(filepath.Join(path, name)); err != nil || !info.IsDir() {
				t.Errorf("missing runtime directory %s: %v", name, err)
			}
		}
		if err := app.Runa().Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("temporary data survived shutdown: %v", err)
		}
	}
	if _, err := os.Stat("data"); !os.IsNotExist(err) {
		t.Fatalf("package data directory created: %v", err)
	}
}

func TestExplicitDataPathSurvivesShutdown(t *testing.T) {
	root := t.TempDir()
	for _, value := range []string{"data", "custom", t.TempDir()} {
		app := aula.New(runa.BasePath(root), runa.DataPath(value))
		want := value
		if !filepath.IsAbs(value) {
			want = filepath.Join(root, value)
		}
		if got := app.Runa().DataPath(); got != want {
			t.Fatalf("explicit path = %s, want %s", got, want)
		}
		if err := app.Freeze(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := app.Runa().Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(want, "logs")); err != nil {
			t.Fatalf("caller-owned path removed: %v", err)
		}
	}
}

func TestDefaultTestDataRollback(t *testing.T) {
	t.Chdir(t.TempDir())
	app := aula.New().Module(&testModule{name: "broken", register: func(context.Context, *aula.Kit) error {
		return errors.New("registration failed")
	}})
	if err := app.Freeze(t.Context()); err == nil || !strings.Contains(err.Error(), "registration failed") {
		t.Fatalf("unexpected freeze result: %v", err)
	}
	if _, err := os.Stat(app.Runa().DataPath()); !os.IsNotExist(err) {
		t.Fatalf("temporary data survived rollback: %v", err)
	}
}

func TestModuleDependencyOrderAndModuleKit(t *testing.T) {
	var order []string
	app := aula.New()
	app.Module(
		&testModule{name: "shop", depends: []string{"system"}, register: func(_ context.Context, kit *aula.Kit) error {
			order = append(order, "shop:"+kit.ModuleName())
			return nil
		}},
		&testModule{name: "system", register: func(_ context.Context, kit *aula.Kit) error {
			order = append(order, "system:"+kit.ModuleName())
			return nil
		}},
	)

	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	if want := []string{"system:system", "shop:shop"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("registration order = %v, want %v", order, want)
	}
}

func TestFreezeRejectsMissingModuleDependency(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "shop", depends: []string{"system"}})

	err := app.Freeze(context.Background())
	if err == nil || !strings.Contains(err.Error(), "depends on missing module system") {
		t.Fatalf("Freeze error = %v, want missing dependency", err)
	}
}

func TestFreezeRejectsCorruptInstallationState(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "storage"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "storage", "install.lock"), []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := aula.New().Setup(aula.SetupConfig{Root: root}).Module(&testModule{name: "system"})
	err := app.Freeze(context.Background())
	if err == nil || !strings.Contains(err.Error(), "installation lock exists without database configuration") {
		t.Fatalf("Freeze error = %v, want invalid installation state", err)
	}
}

func TestRouteNamesArePermissionIdentifiers(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "shop", register: func(_ context.Context, kit *aula.Kit) error {
		orders := kit.Admin().Resource("/shop/orders").Name("shop.order")
		orders.Get("list", "", func(*route.Context) error { return nil })
		orders.Post("refund", "/{id}/refund", func(*route.Context) error { return nil })
		return nil
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	// Aula's own routes, such as the dictionary options, are not the module's.
	var routes []*route.Route
	for _, item := range app.Kit().RouteRegistry().Routes() {
		if item.MetaAs[string]("module") == "shop" {
			routes = append(routes, item)
		}
	}
	if len(routes) != 2 {
		t.Fatalf("registered %d routes, want 2", len(routes))
	}
	if routes[0].FullPath != "/api/admin/shop/orders" || routes[0].RouteName != "shop.order.list" {
		t.Fatalf("list route = %#v", routes[0])
	}
	if routes[1].FullPath != "/api/admin/shop/orders/{id}/refund" || routes[1].RouteName != "shop.order.refund" {
		t.Fatalf("refund route = %#v", routes[1])
	}
	if routes[0].MetaAs[string]("module") != "shop" {
		t.Fatalf("route module metadata = %q, want shop", routes[0].MetaAs[string]("module"))
	}
}

func TestKitScopesMenusAndAssetsToModule(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "system", register: func(_ context.Context, kit *aula.Kit) error {
		users := kit.Admin().Resource("/users").Name("system.user")
		users.Get("list", "", func(*route.Context) error { return nil })
		if err := kit.Pages().Add(aula.PageRoute{Name: "system.user.list", Path: "/users", Page: "pages/users.json", Title: "Users"}); err != nil {
			return err
		}
		if err := kit.Menus().Add(menu.Dir("system", "System").Children(
			menu.Preset("system.user.list"),
		)); err != nil {
			return err
		}
		return kit.Assets(fstest.MapFS{"pages/users.json": {Data: []byte(`{"type":"page"}`)}})
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	items := app.Kit().MenuRegistry().Items()
	if len(items) != 1 || items[0].ModuleName != "system" || items[0].ChildItems[0].ModuleName != "system" {
		t.Fatalf("module menu ownership = %#v", items)
	}
	if page, ok := app.Kit().PageRegistry().Get("system.user.list"); !ok || page.Owner != "system" {
		t.Fatalf("module page ownership = %#v", page)
	}
	file, err := app.Kit().AssetRegistry().Open("system", "pages/users.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPageNameMatchingRouteNameSuppliesPermission(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "system", register: func(_ context.Context, kit *aula.Kit) error {
		users := kit.Admin().Resource("/users").Name("system.user")
		users.Get("list", "", func(*route.Context) error { return nil })
		if err := kit.Pages().Add(
			aula.PageRoute{Name: "system.user.list", Path: "/users", Page: "pages/users.json", Title: "Users"},
			aula.PageRoute{Name: "system.about", Path: "/about", Page: "pages/about.json", Title: "About"},
		); err != nil {
			return err
		}
		return kit.Menus().Add(menu.Preset("system.user.list"), menu.Preset("system.about"))
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	var checked []string
	document, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test", App: map[string]any{"layout": "single"}}, nil, func(permission string) bool {
		checked = append(checked, permission)
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	// Only the page named after a permissioned route is checked, and withheld.
	navigation := document["menu"].([]map[string]any)
	if len(navigation) != 1 || navigation[0]["name"] != "system.about" || navigation[0]["path"] != "/about" {
		t.Fatalf("visible navigation = %#v", navigation)
	}
	if !reflect.DeepEqual(checked, []string{"system.user.list"}) {
		t.Fatalf("permission checks = %v", checked)
	}
}

type openAPITestInput struct {
	Page int `json:"page"`
}

type openAPITestOutput struct {
	Count int `json:"count"`
}

type testCommitRegistrar struct {
	callbacks []func()
}

func (registrar *testCommitRegistrar) OnCommit(callback func()) error {
	registrar.callbacks = append(registrar.callbacks, callback)
	return nil
}

func (registrar *testCommitRegistrar) Commit() {
	for _, callback := range registrar.callbacks {
		callback()
	}
}

func TestOpenAPIEndpointIncludesTypedAdminRoutes(t *testing.T) {
	app := aula.New().OpenAPI(runaopenapi.JSON("/api/admin/openapi.json"), runaopenapi.UI(""))
	app.Module(&testModule{name: "orders", register: func(_ context.Context, kit *aula.Kit) error {
		orders := kit.Admin().Resource("/orders").Name("shop.order")
		aula.TypedList[openAPITestInput, openAPITestOutput](orders, func(_ *route.Context, input *openAPITestInput) (*openAPITestOutput, error) {
			return &openAPITestOutput{Count: input.Page}, nil
		})
		return nil
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/admin/openapi.json", nil)
	app.Kit().RouteRegistry().Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("OpenAPI status = %d, body = %s", response.Code, response.Body.String())
	}

	var document map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document["openapi"] != "3.1.0" {
		t.Fatalf("OpenAPI version = %v", document["openapi"])
	}
	paths, ok := document["paths"].(map[string]any)
	if !ok {
		t.Fatalf("paths missing from document: %#v", document)
	}
	path, ok := paths["/api/admin/orders"].(map[string]any)
	if !ok {
		t.Fatalf("admin route missing from document: %#v", paths)
	}
	operation, ok := path["get"].(map[string]any)
	if !ok || operation["operationId"] != "shop.order.list" {
		t.Fatalf("admin operation = %#v", path)
	}
	if !strings.Contains(response.Body.String(), `"count"`) {
		t.Fatalf("typed response schema missing: %s", response.Body.String())
	}
}

func TestOpenAPIDefaultEndpointsExcludeDocumentationRoutes(t *testing.T) {
	app := aula.New().OpenAPI()
	app.Module(&testModule{name: "orders", register: func(_ context.Context, kit *aula.Kit) error {
		orders := kit.Admin().Resource("/orders").Name("shop.order")
		aula.TypedList[openAPITestInput, openAPITestOutput](orders, func(_ *route.Context, input *openAPITestInput) (*openAPITestOutput, error) {
			return &openAPITestOutput{Count: input.Page}, nil
		})
		return nil
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	registry := app.Kit().RouteRegistry()
	response := httptest.NewRecorder()
	registry.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/admin/openapi.json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("OpenAPI status = %d, body = %s", response.Code, response.Body.String())
	}
	var document map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	paths, ok := document["paths"].(map[string]any)
	if !ok {
		t.Fatalf("paths missing from document: %#v", document)
	}
	if _, ok := paths["/api/admin/openapi.json"]; ok {
		t.Fatal("OpenAPI JSON endpoint is listed in its own document")
	}
	if _, ok := paths["/api/admin/docs"]; ok {
		t.Fatal("Scalar UI endpoint is listed in the OpenAPI document")
	}
	if _, ok := paths["/api/admin/orders"]; !ok {
		t.Fatalf("typed admin route missing from document: %#v", paths)
	}

	response = httptest.NewRecorder()
	registry.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/admin/docs", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "/api/admin/openapi.json") {
		t.Fatalf("Scalar UI response = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestRequestUsesFirstSuccessfulHandlerByPriority(t *testing.T) {
	request := aula.RequestOf[int, string]("test.value")
	var called []string
	app := aula.New()
	app.Module(&testModule{name: "handlers", register: func(_ context.Context, kit *aula.Kit) error {
		if err := aula.Handle(kit, request, func(_ context.Context, input int) (string, error) {
			called = append(called, "low")
			return "low", nil
		}); err != nil {
			return err
		}
		return aula.Handle(kit, request, func(_ context.Context, input int) (string, error) {
			called = append(called, "high")
			return "high", nil
		}, event.Priority(20))
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	got, err := aula.Request(context.Background(), app.Kit(), request, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got != "high" {
		t.Fatalf("Request() = %q, want high", got)
	}
	if want := []string{"high"}; !reflect.DeepEqual(called, want) {
		t.Fatalf("handlers called = %v, want %v", called, want)
	}
}

func TestRequestReportsMissingHandler(t *testing.T) {
	app := aula.New()
	request := aula.RequestOf[string, int]("test.missing")
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	_, err := aula.Request(context.Background(), app.Kit(), request, "value")
	if !errors.Is(err, aula.ErrNoHandler) {
		t.Fatalf("Request() error = %v, want ErrNoHandler", err)
	}
}

func TestRequestHandlerErrorIsReturned(t *testing.T) {
	wantErr := errors.New("handler failed")
	request := aula.RequestOf[int, string]("test.error")
	app := aula.New()
	app.Module(&testModule{name: "handler", register: func(_ context.Context, kit *aula.Kit) error {
		return aula.Handle(kit, request, func(context.Context, int) (string, error) {
			return "", wantErr
		})
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	_, err := aula.Request(context.Background(), app.Kit(), request, 1)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Request() error = %v, want handler error", err)
	}
}

func TestEmitOnCommitPublishesOnlyAfterCommit(t *testing.T) {
	var received []int
	app := aula.New()
	app.Module(&testModule{name: "events", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Events().On("order.created", func(_ context.Context, item *event.EventOf[int]) error {
			received = append(received, item.Payload)
			return nil
		}, event.ListenerName("orders.listener"))
		return nil
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	transaction := &testCommitRegistrar{}
	if err := app.Kit().Events().EmitOnCommit(transaction, "order.created", 42); err != nil {
		t.Fatal(err)
	}
	if len(received) != 0 {
		t.Fatalf("event emitted before commit: %v", received)
	}
	transaction.Commit()
	if !reflect.DeepEqual(received, []int{42}) {
		t.Fatalf("received events = %v", received)
	}
}

func TestOpenAPIRouteGroupTagsSecurityAndIsolation(t *testing.T) {
	app := aula.New().OpenAPI().APIOpenAPI()
	app.Module(&testModule{name: "orders", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Admin().Get("/orders/summary", func(ctx *route.Context) error {
			return ctx.JSON(map[string]any{"ok": true})
		}).Name("orders.summary").Summary("Order summary")
		kit.API().Get("/orders/public", func(ctx *route.Context) error {
			return ctx.JSON(map[string]any{"ok": true})
		}).Name("orders.api.public").Summary("Public orders")
		aula.SkipAPIAuth(kit.API().Post("/orders/webhook", func(ctx *route.Context) error {
			return ctx.JSON(map[string]any{"ok": true})
		}).Name("orders.api.webhook").Summary("Order webhook"))
		kit.Web().Get("/orders/landing", func(ctx *route.Context) error {
			return ctx.JSON(map[string]any{"ok": true})
		}).Name("orders.web.landing").Summary("Order landing page")
		return nil
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	fetchDoc := func(path string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, body = %s", path, rec.Code, rec.Body.String())
		}
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("GET %s unmarshal error: %v", path, err)
		}
		return doc
	}

	adminDoc := fetchDoc("/api/admin/openapi.json")
	adminPaths := adminDoc["paths"].(map[string]any)
	if _, ok := adminPaths["/api/orders/public"]; ok {
		t.Fatal("API route leaked into admin OpenAPI doc")
	}
	if _, ok := adminPaths["/orders/landing"]; ok {
		t.Fatal("Web route leaked into admin OpenAPI doc")
	}
	adminOrderOp := adminPaths["/api/admin/orders/summary"].(map[string]any)["get"].(map[string]any)
	if tags, ok := adminOrderOp["tags"].([]any); !ok || len(tags) != 1 || tags[0] != "orders" {
		t.Fatalf("admin module tags = %#v, want [orders]", adminOrderOp["tags"])
	}
	if sec, ok := adminOrderOp["security"].([]any); !ok || len(sec) == 0 {
		t.Fatalf("admin module security = %#v, want adminBearer", adminOrderOp["security"])
	}
	adminSchemes := adminDoc["components"].(map[string]any)["securitySchemes"].(map[string]any)
	if _, ok := adminSchemes["adminBearer"]; !ok {
		t.Fatalf("admin securitySchemes = %#v, want adminBearer", adminSchemes)
	}

	apiDoc := fetchDoc("/api/openapi.json")
	apiPaths := apiDoc["paths"].(map[string]any)
	if _, ok := apiPaths["/api/admin/orders/summary"]; ok {
		t.Fatal("Admin route leaked into API OpenAPI doc")
	}
	if _, ok := apiPaths["/orders/landing"]; ok {
		t.Fatal("Web route leaked into API OpenAPI doc")
	}
	apiPubOp := apiPaths["/api/orders/public"].(map[string]any)["get"].(map[string]any)
	if tags, ok := apiPubOp["tags"].([]any); !ok || len(tags) != 1 || tags[0] != "orders" {
		t.Fatalf("api module tags = %#v, want [orders]", apiPubOp["tags"])
	}
	if sec, ok := apiPubOp["security"].([]any); !ok || len(sec) == 0 {
		t.Fatalf("api module security = %#v, want appKey", apiPubOp["security"])
	}
	apiWebhookOp := apiPaths["/api/orders/webhook"].(map[string]any)["post"].(map[string]any)
	if sec, ok := apiWebhookOp["security"]; ok && sec != nil {
		t.Fatalf("SkipAPIAuth route security = %#v, want empty", sec)
	}
	apiSchemes := apiDoc["components"].(map[string]any)["securitySchemes"].(map[string]any)
	if _, ok := apiSchemes["appKey"]; !ok {
		t.Fatalf("api securitySchemes = %#v, want appKey", apiSchemes)
	}
}

func cleanupTestApp(t *testing.T, app *aula.App) {
	t.Helper()
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
}
