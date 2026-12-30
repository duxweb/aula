package aula

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/duxweb/runa"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/schedule"
	"github.com/duxweb/runa/storage"
	"github.com/duxweb/runa/task"
	"github.com/samber/do/v2"
)

func newAccessLogTestServer(t *testing.T, opts ...Option) (http.Handler, *Kit, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	out := runalog.Handler(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	app := runa.New(runa.DataPath(t.TempDir()))
	app.Install(
		runalog.Provider(
			runalog.Register(runalog.DefaultName, out),
			runalog.Register(runalog.HTTP, out),
		),
		auth.Provider(),
		event.Provider(),
		cache.Provider(),
		lock.Provider(),
		storage.Provider(),
		task.Provider(),
		queue.Provider(),
		schedule.Provider(),
		route.Provider(),
		Provider(opts...),
	)
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatalf("freeze app: %v", err)
	}
	routes := do.MustInvoke[*route.Registry](app.Injector())
	kit := do.MustInvoke[*Kit](app.Injector())
	routes.Get("/public/{file...}", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/public", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Post("/public/hook", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/assets/{file...}", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/static/{file...}", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/uploads/{file...}", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/themes/{file...}", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/favicon.ico", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/robots.txt", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/health", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/media/{file...}", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Get("/api/orders", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	routes.Post("/api/orders", func(ctx *route.Context) error { return ctx.Text("ok") }).SkipDoc()
	return routes.Handler(), kit, &buf
}

func TestAccessLogSkipsStaticAndPublicAssetsByDefault(t *testing.T) {
	baseFS := fstest.MapFS{
		"lumi-admin.js":           {Data: []byte("console.log('ok')")},
		"lumi-admin.css":          {Data: []byte("body{}")},
		"chunks/agent-mention.js": {Data: []byte("export default 1")},
	}
	handler, _, buf := newAccessLogTestServer(t, WithFrontend(FrontendConfig{
		Base:    baseFS,
		BaseURL: "/custom-lumi",
	}))

	skipped := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/custom-lumi/lumi-admin.js"},
		{http.MethodGet, "/custom-lumi/chunks/agent-mention.js"},
		{http.MethodHead, "/custom-lumi/lumi-admin.css"},
		{http.MethodGet, "/admin/lumi/chunks/chunk.js"},
		{http.MethodGet, "/admin/assets/template/pages/items.json"},
		{http.MethodGet, "/admin/i18n/zh-CN"},
		{http.MethodGet, "/admin/uploads/avatar.png"},
		{http.MethodGet, "/public"},
		{http.MethodGet, "/public/logo.png"},
		{http.MethodHead, "/public/docs/guide.pdf"},
		{http.MethodGet, "/assets/app.css"},
		{http.MethodGet, "/static/vendor.js"},
		{http.MethodGet, "/uploads/photo.jpg"},
		{http.MethodGet, "/favicon.ico"},
		{http.MethodGet, "/robots.txt"},
	}
	for _, item := range skipped {
		req := httptest.NewRequest(item.method, item.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
	}
	if got := buf.String(); got != "" {
		t.Fatalf("expected static/public GET/HEAD requests to be skipped from access log, got:\n%s", got)
	}

	logged := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/orders"},
		{http.MethodPost, "/api/orders"},
		{http.MethodPost, "/public/hook"},
	}
	for _, item := range logged {
		buf.Reset()
		req := httptest.NewRequest(item.method, item.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if !strings.Contains(buf.String(), item.path) {
			t.Fatalf("expected %s %s to be logged, got %q", item.method, item.path, buf.String())
		}
	}
}

func TestAccessLogCustomSkipPathsAndDisable(t *testing.T) {
	handler, kit, buf := newAccessLogTestServer(t, WithAccessLogSkipPaths("/health", "/media/*"))
	kit.AccessLogSkipPaths("/themes/")
	for _, path := range []string{"/health", "/media/video.mp4", "/themes/site.css"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	if got := buf.String(); got != "" {
		t.Fatalf("expected custom skip paths to produce no access logs, got:\n%s", got)
	}

	disabledHandler, _, disabledBuf := newAccessLogTestServer(t, WithAccessLog(false))
	disabledHandler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	if got := disabledBuf.String(); got != "" {
		t.Fatalf("expected WithAccessLog(false) to disable access logging, got:\n%s", got)
	}
}
