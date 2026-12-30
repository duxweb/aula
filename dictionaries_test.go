package aula_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestDictionaryRegisterRejectsBadDeclarations(t *testing.T) {
	kit := aula.New().Kit()
	for _, definition := range []aula.DictionaryDefinition{
		{Code: "Bad Code"},
		{Code: "crm.source", Entries: []aula.DictionaryEntry{{Value: "a b"}}},
		{Code: "crm.source", Entries: []aula.DictionaryEntry{{Value: "a"}, {Value: "a"}}},
		{Code: "crm.source", Entries: []aula.DictionaryEntry{{Value: "a", Tone: "pink"}}},
	} {
		if err := kit.Dictionaries().Register(definition); err == nil {
			t.Errorf("accepted %+v", definition)
		}
	}
	if err := kit.Dictionaries().Register(aula.DictionaryDefinition{Code: "crm.source"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.Dictionaries().Register(aula.DictionaryDefinition{Code: "crm.source"}); err == nil {
		t.Fatal("a dictionary was declared twice")
	}
}

// Stored entries change declared ones by value and add their own; the order
// follows Sort, and a disabled entry is kept so stored records still read.
func TestMergeDictionary(t *testing.T) {
	declared := []aula.DictionaryEntry{
		{Value: "web", Label: "Web", Tone: "info", Sort: 1},
		{Value: "ads", Label: "Ads", Sort: 2},
	}
	stored := []aula.DictionaryEntry{
		{Value: "ads", Labels: map[string]string{"zh-CN": "广告"}, Sort: 0, Disabled: true},
		{Value: "fair", Labels: map[string]string{"en-US": "Trade fair"}, Tone: "success", Sort: 3},
	}
	got := aula.MergeDictionary(declared, stored)
	if len(got) != 3 || got[0].Value != "ads" || got[1].Value != "web" || got[2].Value != "fair" {
		t.Fatalf("order = %+v", got)
	}
	if !got[0].Disabled || got[0].Label != "Ads" || got[0].Labels["zh-CN"] != "广告" || got[1].Tone != "info" {
		t.Fatalf("merged = %+v", got)
	}
	translate := func(_, fallback string) string { return fallback }
	if got[0].Text("zh-CN", translate) != "广告" || got[0].Text("en-US", translate) != "Ads" || got[2].Text("zh-CN", translate) != "Trade fair" {
		t.Fatal("labels do not follow the locale")
	}
	if (aula.DictionaryEntry{Value: "x"}).Text("en-US", translate) != "x" {
		t.Fatal("an entry without labels does not show its value")
	}
}

// Every signed-in administrator reads the options; the labels follow the
// request language and disabled entries are marked, not dropped.
func TestDictionaryOptionsEndpoint(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "crm", register: func(ctx context.Context, kit *aula.Kit) error {
		kit.Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
			if value.(auth.Context).Request().Header.Get("Authorization") != "Bearer valid" {
				return nil, auth.ErrNoCredentials{}
			}
			return &auth.Info{Data: core.Map{"permissions": []string{}}}, nil
		}))
		if err := kit.Dictionaries().Register(aula.DictionaryDefinition{Code: "crm.source", Label: "Source", Entries: []aula.DictionaryEntry{
			{Value: "web", Label: "Web", LabelKey: "crm.source.web", Tone: "info", Sort: 1},
			{Value: "ads", Label: "Ads", Sort: 2},
		}}); err != nil {
			return err
		}
		if err := aula.Handle(kit, aula.DictionariesGet, func(_ context.Context, code string) ([]aula.DictionaryEntry, error) {
			return []aula.DictionaryEntry{{Value: "ads", Sort: 2, Disabled: true}}, nil
		}); err != nil {
			return err
		}
		return kit.Assets(fstest.MapFS{
			"locales/en-US.json": {Data: []byte(`{"crm.source.web":"Website"}`)},
			"locales/zh-CN.json": {Data: []byte(`{"crm.source.web":"官网"}`)},
		})
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	get := func(path, token, language string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		request.Header.Set("Accept-Language", language)
		app.Kit().RouteRegistry().Handler().ServeHTTP(recorder, request)
		return recorder
	}
	if response := get("/api/admin/dictionaries/crm.source", "", "en-US"); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d", response.Code)
	}
	response := get("/api/admin/dictionaries/crm.source", "valid", "zh-CN")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body struct {
		Data []struct {
			Value    string `json:"value"`
			Label    string `json:"label"`
			Tone     string `json:"tone"`
			Disabled bool   `json:"disabled"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data) != 2 || body.Data[0].Label != "官网" || body.Data[0].Tone != "info" || body.Data[1].Tone != "neutral" || !body.Data[1].Disabled {
		t.Fatalf("options = %+v", body.Data)
	}
	if response := get("/api/admin/dictionaries/Bad..code", "valid", "en-US"); response.Code != http.StatusNotFound {
		t.Fatalf("bad code status = %d", response.Code)
	}
	if ok, _ := app.Kit().Dictionaries().Has(context.Background(), "crm.source", "ads"); ok {
		t.Fatal("a disabled entry passes Has")
	}
	if ok, _ := app.Kit().Dictionaries().Has(context.Background(), "crm.source", "web"); !ok {
		t.Fatal("an enabled entry fails Has")
	}
}

func TestDictionaryLabelsAreClonedOnReadAndMerge(t *testing.T) {
	kit := aula.New().Kit()
	declared := []aula.DictionaryEntry{{Value: "v", Labels: map[string]string{"en-US": "Initial"}}}
	if err := kit.Dictionaries().Register(aula.DictionaryDefinition{Code: "test.dict", Entries: declared}); err != nil {
		t.Fatal(err)
	}
	declared[0].Labels["en-US"] = "MutatedCaller"
	got, ok := kit.Dictionaries().Definition("test.dict")
	if !ok || got.Entries[0].Labels["en-US"] != "Initial" {
		t.Fatalf("caller mutation leaked into registry: %+v", got)
	}
	got.Entries[0].Labels["en-US"] = "MutatedRead"
	again, _ := kit.Dictionaries().Definition("test.dict")
	if again.Entries[0].Labels["en-US"] != "Initial" {
		t.Fatalf("reader mutation leaked into registry: %+v", again)
	}
}
