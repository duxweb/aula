package aula_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/assets"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/runtime"
)

func BenchmarkLocaleHTTP(b *testing.B) {
	b.Setenv("AULA_DEV", "false")
	for _, size := range []int{64, 4096} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			app := aula.New().Frontend(aula.FrontendConfig{})
			table := make(map[string]string, size)
			for i := range size {
				table[fmt.Sprintf("sample.label.%d", i)] = "Sample label"
			}
			app.Kit().AssetRegistry().SetLanguages(assets.Languages{Overrides: map[string]map[string]string{"en-US": table}})
			if err := app.Freeze(context.Background()); err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
			runtime.MustInvoke[*runalog.Registry](app.Runa()).Set(runalog.HTTP, runalog.Discard())
			handler := app.Kit().RouteRegistry().Handler()
			request := httptest.NewRequest("GET", "/admin/i18n/en-US", nil)
			first := httptest.NewRecorder()
			handler.ServeHTTP(first, request)
			if first.Code != 200 || first.Header().Get("ETag") == "" {
				b.Fatal(first.Code)
			}
			for _, status := range []int{200, 304} {
				b.Run(fmt.Sprint(status), func(b *testing.B) {
					req := request.Clone(request.Context())
					if status == 304 {
						req.Header.Set("If-None-Match", first.Header().Get("ETag"))
					}
					for b.Loop() {
						response := httptest.NewRecorder()
						handler.ServeHTTP(response, req)
						if response.Code != status {
							b.Fatal(response.Code)
						}
					}
				})
			}
		})
	}
}

func BenchmarkMenuTrail(b *testing.B) {
	for _, size := range []int{16, 1024} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			registry := menu.NewRegistry()
			group := menu.Dir("group", "Group")
			for i := range size {
				group.Children(menu.Preset(fmt.Sprintf("page.%d", i)))
			}
			if err := registry.Add(group); err != nil {
				b.Fatal(err)
			}
			for _, i := range []int{0, size / 2, size - 1} {
				alias := group.ChildItems[i].Alias
				b.Run(alias, func(b *testing.B) {
					for b.Loop() {
						if len(registry.Trail(alias)) != 2 {
							b.Fatal(alias)
						}
					}
				})
			}
		})
	}
}

// BenchmarkAdminReadCycle measures four sequential handler requests with warm assets.
func BenchmarkAdminReadCycle(b *testing.B) {
	b.Setenv("AULA_DEV", "false")
	app := aula.New().Frontend(aula.FrontendConfig{})
	kit := app.Kit()
	kit.Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) { return &auth.Info{Data: core.Map{"id": "1"}}, nil }))
	dir := menu.Dir("catalog", "Catalog")
	for i := range 64 {
		name := fmt.Sprintf("catalog.page.%d", i)
		if err := kit.Pages().Add(aula.PageRoute{Name: name, Path: fmt.Sprintf("/catalog/%d", i), Page: "pages/list.json", Owner: "catalog"}); err != nil {
			b.Fatal(err)
		}
		dir.Children(menu.Preset(name))
	}
	if err := kit.Menus().Add(dir); err != nil {
		b.Fatal(err)
	}
	if err := kit.AssetRegistry().Register("catalog", fstest.MapFS{"pages/list.json": {Data: []byte(`{"type":"page"}`)}}); err != nil {
		b.Fatal(err)
	}
	texts := map[string]string{}
	for i := range 256 {
		texts[fmt.Sprintf("catalog.title.%d", i)] = "Title"
	}
	kit.AssetRegistry().SetLanguages(assets.Languages{Overrides: map[string]map[string]string{"en-US": texts}})
	if err := app.Freeze(context.Background()); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	runtime.MustInvoke[*runalog.Registry](app.Runa()).Set(runalog.HTTP, runalog.Discard())
	handler := kit.RouteRegistry().Handler()
	var requests []*http.Request
	for _, path := range []string{"/admin/config.json", "/admin/manifest.json", "/admin/i18n/en-US", "/admin/assets/catalog/pages/list.json"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer test")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code != http.StatusOK {
			b.Fatalf("%s returned %d", path, response.Code)
		}
		requests = append(requests, req)
	}
	for b.Loop() {
		for _, req := range requests {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != http.StatusOK {
				b.Fatal(response.Code)
			}
		}
	}
}

func BenchmarkI18nMatchAcceptLanguage(b *testing.B) {
	b.Setenv("AULA_DEV", "false")
	app := aula.New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.hello":"Hello {name}"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.hello":"你好 {name}"}`)},
	}); err != nil {
		b.Fatal(err)
	}
	kit := app.Kit()
	header := "zh-CN,zh;q=0.9,en-US;q=0.8,en;q=0.7"
	if got := kit.Locale(header); got != "zh-CN" {
		b.Fatalf("got %q", got)
	}
	for b.Loop() {
		if got := kit.Locale(header); got != "zh-CN" {
			b.Fatal(got)
		}
	}
}

func BenchmarkI18nTranslate(b *testing.B) {
	b.Setenv("AULA_DEV", "false")
	app := aula.New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.plain":"Account disabled","sample.one":"Invalid {field}","sample.two":"{field} must be >= {min}"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.plain":"账号已禁用","sample.one":"无效的{field}","sample.two":"{field}不能小于{min}"}`)},
	}); err != nil {
		b.Fatal(err)
	}
	kit := app.Kit()
	ctx := aula.WithLocale(context.Background(), "zh-CN")

	b.Run("no_params", func(b *testing.B) {
		for b.Loop() {
			if got := kit.T(ctx, "sample.plain"); got == "" {
				b.Fatal("empty")
			}
		}
	})
	b.Run("one_param", func(b *testing.B) {
		p := core.Map{"field": "email"}
		for b.Loop() {
			if got := kit.T(ctx, "sample.one", p); got == "" {
				b.Fatal("empty")
			}
		}
	})
	b.Run("two_params", func(b *testing.B) {
		p := core.Map{"field": "age", "min": 18}
		for b.Loop() {
			if got := kit.T(ctx, "sample.two", p); got == "" {
				b.Fatal("empty")
			}
		}
	})
}

func BenchmarkI18nRouteRequest(b *testing.B) {
	b.Setenv("AULA_DEV", "false")
	app := aula.New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.err.invalid":"Invalid {field}"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.err.invalid":"无效的{field}"}`)},
	}); err != nil {
		b.Fatal(err)
	}
	app.Kit().RouteRegistry().Get("/bench-i18n", func(ctx *route.Context) error {
		return ctx.JSON(map[string]string{
			"msg": app.Kit().T(ctx.Context(), "sample.err.invalid", core.Map{"field": "email"}),
		})
	}).Name("sample.bench.i18n")
	if err := app.Freeze(context.Background()); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	runtime.MustInvoke[*runalog.Registry](app.Runa()).Set(runalog.HTTP, runalog.Discard())
	handler := app.Kit().RouteRegistry().Handler()
	req := httptest.NewRequest(http.MethodGet, "/bench-i18n", nil)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Cookie", "session=s_0123456789abcdef; theme=dark; sidebar=expanded")
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, req)
	if first.Code != http.StatusOK {
		b.Fatalf("status=%d", first.Code)
	}
	for b.Loop() {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatal(w.Code)
		}
	}
}
