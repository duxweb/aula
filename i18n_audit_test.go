package aula

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula/assets"
	"github.com/duxweb/runa/route"
)

func TestHostLanguageOverridesAndFallback(t *testing.T) {
	app := New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.err.auth":"Invalid credentials","sample.err.disabled":"Account disabled"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.err.auth":"账号或密码错误"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	app.Kit().RouteRegistry().Get("/test-fallback", func(ctx *route.Context) error {
		key := ctx.Request().URL.Query().Get("k")
		return ctx.Error(http.StatusUnauthorized, key)
	}).Name("sample.test.fallback")
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })

	// 1. Before host overrides, ja-JP falls back to en-US.
	if got := app.Kit().Locale("ja-JP"); got != "en-US" {
		t.Fatalf("expected ja-JP -> en-US before SetLanguages, got %q", got)
	}

	// 2. Simulate System Language Management adding ja-JP with one override.
	app.Kit().AssetRegistry().SetLanguages(assets.Languages{
		Added: []string{"ja-JP"},
		Names: map[string]string{"ja-JP": "日本語"},
		Overrides: map[string]map[string]string{
			"ja-JP": {"sample.err.auth": "認証情報が無効です"},
		},
	})

	// Cached matcher must automatically invalidate and match ja-JP now.
	if got := app.Kit().Locale("ja-JP,ja;q=0.9"); got != "ja-JP" {
		t.Fatalf("expected ja-JP after SetLanguages, got %q", got)
	}

	// Overridden key returns Japanese; untranslated key falls back to en-US (NOT raw key!).
	for _, tc := range []struct {
		key, want string
	}{
		{"sample.err.auth", "認証情報が無効です"},
		{"sample.err.disabled", "Account disabled"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/test-fallback?k="+tc.key, nil)
		req.Header.Set("Accept-Language", "ja-JP")
		w := httptest.NewRecorder()
		app.Kit().RouteRegistry().Handler().ServeHTTP(w, req)
		var payload struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Message != tc.want {
			t.Fatalf("key=%s got=%q want=%q", tc.key, payload.Message, tc.want)
		}
	}

	// 3. AuditI18n should report en-US (100%), zh-CN (50%, missing sample.err.disabled), ja-JP (50%, overridden=1, missing sample.err.disabled).
	report, err := app.Kit().AuditI18n(context.Background(), I18nAuditOptions{Module: "sample"})
	if err != nil {
		t.Fatal(err)
	}
	if report.TotalModules != 1 || report.TotalKeys != 2 {
		t.Fatalf("unexpected totals: modules=%d keys=%d", report.TotalModules, report.TotalKeys)
	}
	byLoc := map[string]LocaleCoverage{}
	for _, l := range report.Locales {
		byLoc[l.Locale] = l
	}
	if byLoc["en-US"].CoveragePct != 100 || byLoc["zh-CN"].Missing != 1 || byLoc["ja-JP"].Overridden != 1 || byLoc["ja-JP"].Missing != 1 {
		t.Fatalf("unexpected locale coverage: %+v", byLoc)
	}
}

func TestAuditI18nScansGoHandlers(t *testing.T) {
	app := New()
	if err := app.Kit().AssetRegistry().Register("demo", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"demo.err.ok":"OK"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"demo.err.ok":"正常"}`)},
	}); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	apiDir := filepath.Join(dir, "app", "demo", "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package api
import "net/http"
func handle(ctx any, slog any, logger any, err error) {
	_ = ctx.Error(http.StatusOK, "demo.err.ok")
	_ = ctx.Error(http.StatusBadRequest, "demo.err.undefined")
	_ = ctx.Error(http.StatusNotFound, "Item not found")
	_ = ctx.Error(400, err.Error())
	slog.Error("database query failed", "err", err)
	logger.Error(ctx, "internal debug message")
}
`
	if err := os.WriteFile(filepath.Join(apiDir, "register.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := app.Kit().AuditI18n(context.Background(), I18nAuditOptions{ScanDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, iss := range report.CodeIssues {
		kinds[iss.Kind]++
	}
	if kinds["missing_key"] != 1 || kinds["raw_error_string"] != 1 || kinds["raw_err_error"] != 1 {
		t.Fatalf("expected 1 each of missing_key/raw_error_string/raw_err_error, got %+v (%+v)", kinds, report.CodeIssues)
	}
}

func TestAuditI18nModuleFilterIsolatesCoverage(t *testing.T) {
	app := New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"shared.key":"Hello"}`)},
		"locales/zh-CN.json": {Data: []byte(`{}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Kit().AssetRegistry().Register("other", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"shared.key":"Hello"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"shared.key":"你好"}`)},
	}); err != nil {
		t.Fatal(err)
	}

	report, err := app.Kit().AuditI18n(context.Background(), I18nAuditOptions{Module: "sample", Locale: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Locales) != 1 || report.Locales[0].Missing != 1 || report.Locales[0].Translated != 0 {
		t.Fatalf("expected sample zh-CN to have Missing=1 Translated=0 (not masked by other module), got %+v", report.Locales)
	}
}

func TestAuditI18nUsesGenericOnLoadLanguagesHook(t *testing.T) {
	app := New()
	if err := app.Kit().AssetRegistry().Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.hello":"Hello"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	app.Kit().OnLoadLanguages(func(context.Context) error {
		app.Kit().AssetRegistry().SetLanguages(assets.Languages{
			Added:     []string{"ja-JP"},
			Names:     map[string]string{"ja-JP": "日本語"},
			Overrides: map[string]map[string]string{"ja-JP": {"sample.hello": "こんにちは"}},
		})
		return nil
	})
	report, err := app.Kit().AuditI18n(context.Background(), I18nAuditOptions{Module: "sample", Locale: "ja-JP"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.HostOverridesLoaded || len(report.Locales) != 1 || report.Locales[0].Translated != 1 || report.Locales[0].Overridden != 1 {
		t.Fatalf("expected OnLoadLanguages hook to populate ja-JP override, got %+v", report)
	}
}
