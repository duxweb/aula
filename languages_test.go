package aula_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/assets"
)

func TestLanguagesSetAtRuntimeReachTheFrontendAndTranslators(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test"})
	app.Module(&testModule{name: "sample", register: func(_ context.Context, kit *aula.Kit) error {
		return kit.Assets(fstest.MapFS{
			"locales/en-US.json": {Data: []byte(`{"sample.title":"Sample","sample.note":"Note"}`)},
			"locales/zh-CN.json": {Data: []byte(`{"sample.title":"示例"}`)},
		})
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	kit := app.Kit()
	get := func(path string, headers ...string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		for index := 0; index+1 < len(headers); index += 2 {
			request.Header.Set(headers[index], headers[index+1])
		}
		response := httptest.NewRecorder()
		kit.RouteRegistry().Handler().ServeHTTP(response, request)
		return response
	}
	messages := func(locale string) map[string]string {
		t.Helper()
		response := get("/admin/i18n/" + locale)
		if response.Code != http.StatusOK {
			t.Fatalf("%s messages: %d %s", locale, response.Code, response.Body)
		}
		var table map[string]string
		if err := json.Unmarshal(response.Body.Bytes(), &table); err != nil {
			t.Fatal(err)
		}
		return table
	}
	locales := func() map[string]string {
		t.Helper()
		document, err := kit.Manifest(aula.FrontendConfig{ID: "test"}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		labels := map[string]string{}
		for _, choice := range document["app"].(map[string]any)["locales"].([]map[string]string) {
			labels[choice["value"]] = choice["label"]
		}
		return labels
	}
	translations := func() map[string]any {
		t.Helper()
		var document struct {
			I18n struct{ Translations map[string]any }
		}
		if err := json.Unmarshal(get("/admin/config.json").Body.Bytes(), &document); err != nil {
			t.Fatal(err)
		}
		return document.I18n.Translations
	}

	// Module files alone: revalidated on every load, and unchanged content
	// answers 304.
	first := get("/admin/i18n/en-US")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || first.Header().Get("Cache-Control") != "no-cache" || tag == "" {
		t.Fatalf("locale response = %d, headers = %v", first.Code, first.Header())
	}
	for _, header := range []string{tag, "W/" + tag, `"other", ` + tag, "*"} {
		if response := get("/admin/i18n/en-US", "If-None-Match", header); response.Code != http.StatusNotModified || response.Body.Len() != 0 || response.Header().Get("ETag") != tag {
			t.Fatalf("If-None-Match %s: %d %s", header, response.Code, response.Body)
		}
	}
	if response := get("/admin/i18n/en-US", "If-None-Match", `"stale"`); response.Code != http.StatusOK {
		t.Fatalf("a stale tag answered %d", response.Code)
	}
	for _, locale := range []string{"fr-FR", "xx", "en-US.json"} {
		if response := get("/admin/i18n/" + locale); response.Code != http.StatusNotFound {
			t.Fatalf("unknown locale %s answered %d", locale, response.Code)
		}
	}
	if labels := locales(); !reflect.DeepEqual(labels, map[string]string{"en-US": "English", "zh-CN": "简体中文"}) {
		t.Fatalf("default locale labels = %#v", labels)
	}

	kit.AssetRegistry().SetLanguages(assets.Languages{
		Overrides: map[string]map[string]string{
			"en-US": {"sample.title": "Demo"},
			"fr-FR": {"sample.title": "Exemple"},
		},
		Added:    []string{"ja-JP"},
		Disabled: []string{"zh-CN", "en-US"},
		Names:    map[string]string{"fr-FR": "Français", "en-US": "English (US)"},
	})
	// A changed text changes the tag, so a reload shows it.
	changed := get("/admin/i18n/en-US", "If-None-Match", tag)
	if changed.Code != http.StatusOK || changed.Header().Get("ETag") == tag {
		t.Fatalf("changed text: %d, tag %s", changed.Code, changed.Header().Get("ETag"))
	}
	if english := messages("en-US"); english["sample.title"] != "Demo" || english["sample.note"] != "Note" {
		t.Fatalf("English messages = %#v", english)
	}
	// An added language serves its own texts only; Lumi falls back to English.
	if french := messages("fr-FR"); !reflect.DeepEqual(french, map[string]string{"sample.title": "Exemple"}) {
		t.Fatalf("French messages = %#v", french)
	}
	if japanese := messages("ja-JP"); len(japanese) != 0 {
		t.Fatalf("Japanese messages = %#v", japanese)
	}
	if response := get("/admin/i18n/zh-CN"); response.Code != http.StatusNotFound {
		t.Fatalf("a disabled locale answered %d", response.Code)
	}
	// The supplied name wins; a locale without one is named in its own language.
	if labels := locales(); !reflect.DeepEqual(labels, map[string]string{"en-US": "English (US)", "fr-FR": "Français", "ja-JP": "日本語"}) {
		t.Fatalf("locale labels = %#v", labels)
	}
	if got := translations(); len(got) != 3 || got["fr-FR"] != "/admin/i18n/fr-FR" || got["zh-CN"] != nil {
		t.Fatalf("config translations = %#v", got)
	}
	// Server-side text follows: an added language is matched, a missing key
	// falls back to the caller's English, a disabled language is not offered.
	if locale := kit.Locale("fr-CA,fr;q=0.9"); locale != "fr-FR" {
		t.Fatalf("matched locale = %s", locale)
	}
	if locale := kit.Locale("zh-CN"); locale != "en-US" {
		t.Fatalf("a disabled locale was matched: %s", locale)
	}
	french := kit.TranslatorFor("fr-FR")
	if french("sample.title", "Sample") != "Exemple" || french("sample.note", "Note") != "Note" {
		t.Fatalf("French translator = %q, %q", french("sample.title", "Sample"), french("sample.note", "Note"))
	}
	if text := kit.TranslatorFor("en-US")("sample.title", "Sample"); text != "Demo" {
		t.Fatalf("English translator = %q", text)
	}

	kit.AssetRegistry().SetLanguages(assets.Languages{})
	if response := get("/admin/i18n/en-US", "If-None-Match", tag); response.Code != http.StatusNotModified {
		t.Fatalf("restored text answered %d", response.Code)
	}
	if response := get("/admin/i18n/fr-FR"); response.Code != http.StatusNotFound {
		t.Fatalf("a removed language answered %d", response.Code)
	}
}
