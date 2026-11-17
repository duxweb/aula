package aula

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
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
