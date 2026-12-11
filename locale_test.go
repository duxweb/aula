package aula

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

func TestFrontendUsesBrowserLanguageAndExplicitLocaleWins(t *testing.T) {
	for _, configured := range []string{"", "en-US"} {
		config := FrontendConfig{}
		if configured != "" {
			config.I18n = map[string]any{"locale": configured}
		}
		app := New().Frontend(config)
		if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
			"locales/en-US.json": {Data: []byte(`{"sample.title":"Sample"}`)},
			"locales/zh-CN.json": {Data: []byte(`{"sample.title":"Sample"}`)},
		}); err != nil {
			t.Fatal(err)
		}
		if err := app.Freeze(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
		for _, test := range []struct{ header, want string }{
			{"zh-CN,zh;q=0.9,en;q=0.5", "zh-CN"},
			{"fr-FR,zh-CN;q=0.8,en-US;q=0.4", "zh-CN"},
			{"zh-SG", "zh-CN"}, {"de-DE", "en-US"}, {"", "en-US"},
			{"zh-CN;q=0,en-US;q=1", "en-US"},
		} {
			r := httptest.NewRequest("GET", "/admin/config.json", nil)
			r.Header.Set("Accept-Language", test.header)
			w := httptest.NewRecorder()
			app.Kit().RouteRegistry().Handler().ServeHTTP(w, r)
			var document struct{ I18n struct{ Locale string } }
			if err := json.Unmarshal(w.Body.Bytes(), &document); err != nil {
				t.Fatal(err)
			}
			want := test.want
			if configured != "" {
				want = configured
			}
			if document.I18n.Locale != want {
				t.Errorf("header=%q explicit=%q locale=%q want=%q", test.header, configured, document.I18n.Locale, want)
			}
			if !strings.Contains(w.Header().Get("Vary"), "Accept-Language") {
				t.Fatal("missing language vary header")
			}
		}
	}
}

func TestRouteErrorAutoTranslation(t *testing.T) {
	app := New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.err.invalid":"Invalid {field}","sample.err.auth":"Invalid account or password"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.err.invalid":"无效的{field}","sample.err.auth":"账号或密码错误"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	var seenCtxLocale string
	app.Kit().RouteRegistry().Get("/test-i18n-err", func(ctx *route.Context) error {
		seenCtxLocale = LocaleFromContext(ctx.Context())
		if ctx.Request().URL.Query().Get("kind") == "param" {
			return ctx.Error(http.StatusBadRequest, "sample.err.invalid", core.Map{"field": "email"})
		}
		return ctx.Error(http.StatusUnauthorized, "sample.err.auth")
	}).Name("sample.i18n.err")
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })

	cases := []struct {
		name       string
		path       string
		header     string
		wantStatus int
		wantMsg    string
		wantLocale string
	}{
		{name: "zh header", path: "/test-i18n-err", header: "zh-CN,zh;q=0.9", wantStatus: http.StatusUnauthorized, wantMsg: "账号或密码错误", wantLocale: "zh-CN"},
		{name: "zh query", path: "/test-i18n-err?lang=zh-CN", header: "en-US", wantStatus: http.StatusUnauthorized, wantMsg: "账号或密码错误", wantLocale: "zh-CN"},
		{name: "en header", path: "/test-i18n-err", header: "en-US", wantStatus: http.StatusUnauthorized, wantMsg: "Invalid account or password", wantLocale: "en-US"},
		{name: "default en", path: "/test-i18n-err", header: "", wantStatus: http.StatusUnauthorized, wantMsg: "Invalid account or password", wantLocale: "en-US"},
		{name: "zh param", path: "/test-i18n-err?kind=param", header: "zh-CN", wantStatus: http.StatusBadRequest, wantMsg: "无效的email", wantLocale: "zh-CN"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			seenCtxLocale = ""
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.header != "" {
				req.Header.Set("Accept-Language", tc.header)
			}
			w := httptest.NewRecorder()
			app.Kit().RouteRegistry().Handler().ServeHTTP(w, req)
			if w.Code != tc.wantStatus {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
			var payload struct {
				Message string `json:"message"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatalf("unmarshal body=%s err=%v", w.Body.String(), err)
			}
			if payload.Message != tc.wantMsg {
				t.Fatalf("message=%q want=%q", payload.Message, tc.wantMsg)
			}
			if seenCtxLocale != tc.wantLocale {
				t.Fatalf("LocaleFromContext=%q want=%q", seenCtxLocale, tc.wantLocale)
			}
		})
	}
}

func TestKitTranslatorHonorsQueryAndCookieLang(t *testing.T) {
	app := New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.err.auth":"Invalid account or password"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.err.auth":"账号或密码错误"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	app.Kit().RouteRegistry().Get("/test-translator", func(ctx *route.Context) error {
		tr := app.Kit().Translator(ctx)
		return ctx.JSON(map[string]string{"msg": tr("sample.err.auth", "fallback")})
	}).Name("sample.i18n.translator")
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })

	for _, tc := range []struct {
		name   string
		path   string
		cookie string
		want   string
	}{
		{name: "query overrides Accept-Language", path: "/test-translator?lang=zh-CN", want: "账号或密码错误"},
		{name: "cookie overrides Accept-Language", path: "/test-translator", cookie: "lang=zh-CN", want: "账号或密码错误"},
		{name: "header fallback", path: "/test-translator", want: "Invalid account or password"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Accept-Language", "en-US")
			if tc.cookie != "" {
				req.Header.Set("Cookie", tc.cookie)
			}
			w := httptest.NewRecorder()
			app.Kit().RouteRegistry().Handler().ServeHTTP(w, req)
			var payload struct {
				Msg string `json:"msg"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Msg != tc.want {
				t.Fatalf("msg=%q want=%q", payload.Msg, tc.want)
			}
		})
	}
}

func TestI18nSourcePriorityAndServiceT(t *testing.T) {
	app := New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.greet":"Hello {name}","sample.only_en":"English only"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.greet":"你好 {name}"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	// Register a custom user-preference source via X-User-Locale.
	app.Kit().AddLangSource(route.LangSourceFunc(func(r *http.Request) string {
		return r.Header.Get("X-User-Locale")
	}))
	// Verify configureRouteI18n is strictly idempotent.
	app.Kit().configureRouteI18n(app.Kit().RouteRegistry())

	app.Kit().RouteRegistry().Get("/test-service-t", func(ctx *route.Context) error {
		return ctx.JSON(map[string]string{
			"lang":    ctx.Lang(),
			"greet":   app.Kit().T(ctx.Context(), "sample.greet", core.Map{"name": "Aula"}),
			"only_en": app.Kit().T(ctx.Context(), "sample.only_en"),
		})
	}).Name("sample.i18n.service_t")
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })

	cases := []struct {
		name      string
		path      string
		headers   map[string]string
		wantLang  string
		wantGreet string
	}{
		{
			name:      "invalid query does not truncate Accept-Language",
			path:      "/test-service-t?lang=fr-FR",
			headers:   map[string]string{"Accept-Language": "zh-CN,zh;q=0.9"},
			wantLang:  "zh-CN",
			wantGreet: "你好 Aula",
		},
		{
			name:      "X-Lang overrides Accept-Language",
			path:      "/test-service-t",
			headers:   map[string]string{"X-Lang": "zh_CN", "Accept-Language": "en-US"},
			wantLang:  "zh-CN",
			wantGreet: "你好 Aula",
		},
		{
			name:      "query overrides X-Lang",
			path:      "/test-service-t?lang=en-US",
			headers:   map[string]string{"X-Lang": "zh-CN"},
			wantLang:  "en-US",
			wantGreet: "Hello Aula",
		},
		{
			name:      "custom source overrides cookie and Accept-Language",
			path:      "/test-service-t",
			headers:   map[string]string{"X-User-Locale": "zh-CN", "Cookie": "lang=en-US", "Accept-Language": "en-US"},
			wantLang:  "zh-CN",
			wantGreet: "你好 Aula",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			app.Kit().RouteRegistry().Handler().ServeHTTP(w, req)
			var payload struct {
				Lang   string `json:"lang"`
				Greet  string `json:"greet"`
				OnlyEn string `json:"only_en"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Lang != tc.wantLang || payload.Greet != tc.wantGreet || payload.OnlyEn != "English only" {
				t.Fatalf("got %+v, want lang=%q greet=%q", payload, tc.wantLang, tc.wantGreet)
			}
		})
	}

	// Dynamic SetDefaultLocale applies to requests with no locale preference and background kit.T.
	app.Kit().SetDefaultLocale("zh-CN")
	if got := app.Kit().T(context.Background(), "sample.greet", core.Map{"name": "Job"}); got != "你好 Job" {
		t.Fatalf("background kit.T with SetDefaultLocale(zh-CN) = %q", got)
	}
	req := httptest.NewRequest(http.MethodGet, "/test-service-t", nil)
	w := httptest.NewRecorder()
	app.Kit().RouteRegistry().Handler().ServeHTTP(w, req)
	var payload struct {
		Lang  string `json:"lang"`
		Greet string `json:"greet"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Lang != "zh-CN" || payload.Greet != "你好 Aula" {
		t.Fatalf("default locale zh-CN got %+v", payload)
	}
}
