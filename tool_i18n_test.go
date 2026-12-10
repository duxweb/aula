package aula_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/ai/tool"
)

type toolI18nModule struct{}

func (toolI18nModule) Name() string { return "sample" }

func (toolI18nModule) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Assets(fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"sample.tool.search":"Search records","lumi.agent.tool.sample.override":"Explicit override"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"sample.tool.search":"Search records (ZH)","lumi.agent.tool.sample.override":"Explicit override (ZH)"}`)},
	}); err != nil {
		return err
	}
	if err := kit.RegisterTool(tool.Define[struct{}, string]{
		Name:        "sample.search",
		Description: "Search records",
		Permission:  "sample.search",
		Handler:     func(context.Context, struct{}) (string, error) { return "", nil },
	}, aula.ToolMeta{Label: "Fallback search", LabelKey: "sample.tool.search"}); err != nil {
		return err
	}
	if err := kit.RegisterTool(tool.Define[struct{}, string]{
		Name:        "sample.label_only",
		Description: "Label-only tool",
		Permission:  "sample.label_only",
		Handler:     func(context.Context, struct{}) (string, error) { return "", nil },
	}, aula.ToolMeta{Label: "Export report"}); err != nil {
		return err
	}
	return kit.RegisterTool(tool.Define[struct{}, string]{
		Name:        "sample.override",
		Description: "Overridden tool",
		Permission:  "sample.override",
		Handler:     func(context.Context, struct{}) (string, error) { return "", nil },
	}, aula.ToolMeta{Label: "Should not win"})
}

func TestToolI18nLocaleAugmentation(t *testing.T) {
	app := aula.New().Frontend(aula.FrontendConfig{ID: "test", Title: "Test"})
	app.Module(toolI18nModule{})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })

	getLocale := func(locale string) map[string]string {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/admin/i18n/"+locale, nil)
		app.Kit().RouteRegistry().Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/i18n/%s status=%d body=%s", locale, rec.Code, rec.Body.String())
		}
		var out map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v", locale, err)
		}
		return out
	}

	en := getLocale("en-US")
	if en["lumi.agent.tool.sample.search"] != "Search records" {
		t.Fatalf("expected LabelKey translation in en-US, got %q", en["lumi.agent.tool.sample.search"])
	}
	if en["lumi.agent.tool.sample.label_only"] != "Export report" {
		t.Fatalf("expected Label fallback in en-US, got %q", en["lumi.agent.tool.sample.label_only"])
	}
	if en["lumi.agent.tool.sample.override"] != "Explicit override" {
		t.Fatalf("expected explicit locale entry to win in en-US, got %q", en["lumi.agent.tool.sample.override"])
	}

	zh := getLocale("zh-CN")
	if zh["lumi.agent.tool.sample.search"] != "Search records (ZH)" {
		t.Fatalf("expected LabelKey translation in zh-CN, got %q", zh["lumi.agent.tool.sample.search"])
	}
	if zh["lumi.agent.tool.sample.override"] != "Explicit override (ZH)" {
		t.Fatalf("expected explicit locale entry to win in zh-CN, got %q", zh["lumi.agent.tool.sample.override"])
	}
	if _, leaked := zh["lumi.agent.tool.sample.label_only"]; leaked {
		t.Fatalf("non-fallback locale zh-CN must not receive English Label fallback")
	}

	rawEn, err := app.Kit().AssetRegistry().Messages("en-US")
	if err != nil {
		t.Fatalf("Messages(en-US): %v", err)
	}
	if _, leaked := rawEn["lumi.agent.tool.sample.search"]; leaked {
		t.Fatalf("Messages() export table must not include synthesized tool keys")
	}
}
