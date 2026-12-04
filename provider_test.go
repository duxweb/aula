package aula_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/config"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/openapi"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/storage"
)

func TestAulaProviderRunsInsideNativeRunaApp(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	app := runa.New(
		runa.BasePath(root),
		runa.ConfigPath("config"),
		runa.DataPath("storage"),
	)
	app.Install(
		runalog.Provider(runalog.Register(runalog.DefaultName, runalog.Discard())),
		auth.Provider(),
		event.Provider(),
		cache.Provider(cache.RegisterPool("shared", cache.Use(cache.DefaultDriver))),
		lock.Provider(),
		storage.Provider(),
		route.Provider(),
		openapi.Provider(aula.OpenAPIConfig()),
		aula.Provider(
			aula.WithFrontend(aula.FrontendConfig{ID: "native", Title: "Native Runa Aula"}),
		),
	)
	if err := app.Freeze(ctx); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	defer app.Shutdown(ctx)

	kit := runtime.MustInvoke[*aula.Kit](app)
	if kit.RouteRegistry() != runtime.MustInvoke[*route.Registry](app) {
		t.Fatal("kit route registry differs from Runa DI")
	}
	if kit.Auth() != runtime.MustInvoke[*auth.Registry](app) {
		t.Fatal("kit auth registry differs from Runa DI")
	}
	if kit.Storage() != runtime.MustInvoke[*storage.Registry](app) {
		t.Fatal("kit storage registry differs from Runa DI")
	}
	if kit.Config() != runtime.MustInvoke[*config.Store](app) {
		t.Fatal("kit config store differs from Runa DI")
	}
	seenEvent := false
	kit.Events().On("provider.ping", func(context.Context, *event.EventOf[string]) error {
		seenEvent = true
		return nil
	})
	if err := runtime.MustInvoke[*event.Registry](app).Emit(ctx, "provider.ping", "ok"); err != nil || !seenEvent {
		t.Fatalf("kit event registry differs from Runa DI: err=%v seen=%v", err, seenEvent)
	}
	if _, err := kit.Cache().Of[string]("shared"); err != nil {
		t.Fatalf("shared cache pool not visible on kit: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept", "application/json")
	rec := httptest.NewRecorder()
	kit.RouteRegistry().Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"admin":"/admin"`) || !strings.Contains(rec.Body.String(), `"docs":"/api/admin/docs"`) {
		t.Fatalf("welcome = %d %s", rec.Code, rec.Body.String())
	}
}
