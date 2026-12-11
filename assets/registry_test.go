package assets

import (
	"io"
	"reflect"
	"testing"
	"testing/fstest"
)

func TestOpenValidatesAndReadsModuleAssets(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("system", fstest.MapFS{"pages/users.json": {Data: []byte(`{"type":"page"}`)}}); err != nil {
		t.Fatal(err)
	}

	file, err := registry.Open("system", "pages/users.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != `{"type":"page"}` {
		t.Fatalf("asset content = %q", content)
	}
	if _, err := registry.Open("system", "../secret"); err == nil {
		t.Fatal("Open accepted a path traversal")
	}
}

func TestRegisterRejectsDuplicateModule(t *testing.T) {
	registry := NewRegistry()
	filesystem := fstest.MapFS{}
	if err := registry.Register("system", filesystem); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("system", filesystem); err == nil {
		t.Fatal("Register accepted a duplicate module")
	}
}

func TestLocalesMergeNamespacedMessages(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("system", fstest.MapFS{
		"locales/en.json":    {Data: []byte(`{"system.users":"Users"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"system.users":"Users"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("install", fstest.MapFS{
		"locales/en.json": {Data: []byte(`{"install.title":"Installation"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if got := registry.Locales(); len(got) != 2 || got[0] != "en" || got[1] != "zh-CN" {
		t.Fatalf("locale list = %v", got)
	}
	messages, err := registry.Messages("en")
	if err != nil {
		t.Fatal(err)
	}
	if messages["system.users"] != "Users" || messages["install.title"] != "Installation" {
		t.Fatalf("merged messages = %#v", messages)
	}
}

func TestMessagesSkipsModulesWithoutRequestedLocale(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("install", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"install.title":"Installation"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("system", fstest.MapFS{
		"locales/zh-CN.json": {Data: []byte(`{"system.title":"System"}`)},
	}); err != nil {
		t.Fatal(err)
	}

	messages, err := registry.Messages("en-US")
	if err != nil {
		t.Fatal(err)
	}
	if messages["install.title"] != "Installation" || len(messages) != 1 {
		t.Fatalf("English messages = %#v", messages)
	}
}

func languageRegistry(t *testing.T) *Registry {
	t.Helper()
	registry := NewRegistry()
	if err := registry.Register("system", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"system.title":"System","system.users":"Users"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"system.title":"系统"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	return registry
}

func TestOverridesWinOverModuleTextAndEmptyOnesAreIgnored(t *testing.T) {
	registry := languageRegistry(t)
	registry.SetLanguages(Languages{Overrides: map[string]map[string]string{
		"en-US": {"system.title": "Console", "system.users": ""},
		"zh-CN": {"system.users": "用户"},
		"../x":  {"system.title": "ignored"},
	}})
	english, err := registry.Messages("en-US")
	if err != nil {
		t.Fatal(err)
	}
	if english["system.title"] != "Console" || english["system.users"] != "Users" {
		t.Fatalf("English messages = %#v", english)
	}
	// An override may add a key its locale's module files lack.
	if text, ok := registry.Translate("zh-CN", "system.users"); !ok || text != "用户" {
		t.Fatalf("translated override = %q, %v", text, ok)
	}
	if text, ok := registry.Translate("en-US", "system.title"); !ok || text != "Console" {
		t.Fatalf("translated override = %q, %v", text, ok)
	}
	// The module text stays readable beneath the override.
	if text, ok := registry.ModuleText("en-US", "system.title"); !ok || text != "System" {
		t.Fatalf("module text = %q, %v", text, ok)
	}
	if _, ok := registry.ModuleText("zh-CN", "system.users"); ok {
		t.Fatal("an override was reported as module text")
	}
	module, err := registry.ModuleMessages("en-US")
	if err != nil || module["system.title"] != "System" || len(module) != 2 {
		t.Fatalf("module messages = %#v, error = %v", module, err)
	}
	// Callers own what they receive.
	english["system.title"], module["system.title"] = "changed", "changed"
	if text, _ := registry.Translate("en-US", "system.title"); text != "Console" {
		t.Fatalf("a returned map changed the registry: %q", text)
	}
	if text, _ := registry.ModuleText("en-US", "system.title"); text != "System" {
		t.Fatalf("a returned map changed the registry: %q", text)
	}
	if got := registry.AllLocales(); !reflect.DeepEqual(got, []string{"en-US", "zh-CN"}) {
		t.Fatalf("an invalid locale name was accepted: %v", got)
	}
}

func TestSetLanguagesReplacesThePreviousOnesAndInvalidatesCachedTables(t *testing.T) {
	registry := languageRegistry(t)
	if text, _ := registry.Translate("en-US", "system.title"); text != "System" {
		t.Fatalf("module text = %q", text)
	}
	overrides := map[string]map[string]string{"en-US": {"system.title": "Console"}}
	registry.SetLanguages(Languages{Overrides: overrides})
	if text, _ := registry.Translate("en-US", "system.title"); text != "Console" {
		t.Fatalf("a cached table outlived new overrides: %q", text)
	}
	// The registry keeps its own copy.
	overrides["en-US"]["system.title"] = "Changed outside"
	if text, _ := registry.Translate("en-US", "system.title"); text != "Console" {
		t.Fatalf("the caller's map changed the registry: %q", text)
	}
	registry.SetLanguages(Languages{Overrides: map[string]map[string]string{"en-US": {"system.users": "People"}}})
	messages, err := registry.Messages("en-US")
	if err != nil || messages["system.title"] != "System" || messages["system.users"] != "People" {
		t.Fatalf("messages after replacing overrides = %#v, error = %v", messages, err)
	}
	registry.SetLanguages(Languages{})
	if text, _ := registry.Translate("en-US", "system.users"); text != "Users" {
		t.Fatalf("a removed override is still served: %q", text)
	}
	// A module registered later is merged beneath the overrides.
	registry.SetLanguages(Languages{Overrides: map[string]map[string]string{"en-US": {"shop.title": "Store"}}})
	if err := registry.Register("shop", fstest.MapFS{"locales/en-US.json": {Data: []byte(`{"shop.title":"Shop","shop.orders":"Orders"}`)}}); err != nil {
		t.Fatal(err)
	}
	messages, err = registry.Messages("en-US")
	if err != nil || messages["shop.title"] != "Store" || messages["shop.orders"] != "Orders" || messages["system.title"] != "System" {
		t.Fatalf("messages after registering a module = %#v, error = %v", messages, err)
	}
	registry.Unregister("shop")
	if _, ok := registry.ModuleText("en-US", "shop.orders"); ok {
		t.Fatal("a removed module's text is still cached")
	}
}

func TestAddedLocalesAreListedAndDisabledOnesHiddenExceptTheFallback(t *testing.T) {
	registry := languageRegistry(t)
	if registry.LocaleName("zh-CN") != "" || !registry.BuiltinLocale("zh-CN") || registry.BuiltinLocale("fr-FR") {
		t.Fatal("a registry without languages reports names or added locales")
	}
	registry.SetLanguages(Languages{
		Overrides: map[string]map[string]string{"fr-FR": {"system.title": "Système"}},
		Added:     []string{"ja-JP", "bad locale"},
		Disabled:  []string{"zh-CN", "en-US"},
		Names:     map[string]string{"fr-FR": " Français ", "ja-JP": "日本語", "de-DE": " "},
	})
	if got := registry.Locales(); !reflect.DeepEqual(got, []string{"en-US", "fr-FR", "ja-JP"}) {
		t.Fatalf("locales = %v", got)
	}
	if got := registry.AllLocales(); !reflect.DeepEqual(got, []string{"en-US", "fr-FR", "ja-JP", "zh-CN"}) {
		t.Fatalf("all locales = %v", got)
	}
	for locale, want := range map[string]bool{"en-US": true, "fr-FR": true, "ja-JP": true, "zh-CN": false, "de-DE": false} {
		if registry.LocaleEnabled(locale) != want {
			t.Errorf("LocaleEnabled(%s) = %v", locale, !want)
		}
	}
	if registry.BuiltinLocale("fr-FR") || registry.BuiltinLocale("ja-JP") || !registry.BuiltinLocale("en-US") {
		t.Fatal("built-in and added locales are confused")
	}
	if registry.LocaleName("fr-FR") != "Français" || registry.LocaleName("ja-JP") != "日本語" || registry.LocaleName("de-DE") != "" {
		t.Fatalf("names = %q, %q, %q", registry.LocaleName("fr-FR"), registry.LocaleName("ja-JP"), registry.LocaleName("de-DE"))
	}
	// A locale that exists only as overrides is not filled in from another.
	french, err := registry.Messages("fr-FR")
	if err != nil || !reflect.DeepEqual(french, map[string]string{"system.title": "Système"}) {
		t.Fatalf("French messages = %#v, error = %v", french, err)
	}
	if _, ok := registry.Translate("fr-FR", "system.users"); ok {
		t.Fatal("a missing key was filled in on the server")
	}
	// A disabled locale keeps its texts for whoever manages it.
	if text, ok := registry.Translate("zh-CN", "system.title"); !ok || text != "系统" {
		t.Fatalf("disabled locale text = %q, %v", text, ok)
	}
	registry.SetLanguages(Languages{})
	if got := registry.Locales(); !reflect.DeepEqual(got, []string{"en-US", "zh-CN"}) {
		t.Fatalf("locales after clearing languages = %v", got)
	}
}

func TestLocaleDocumentTracksRegistrationAndDevelopmentEdits(t *testing.T) {
	t.Setenv("AULA_DEV", "false")
	r := NewRegistry()
	asset := &fstest.MapFile{Data: []byte(`{"sample":"one"}`)}
	if err := r.Register("sample", fstest.MapFS{"locales/en.json": asset}); err != nil {
		t.Fatal(err)
	}
	read := func() (string, string) {
		reader, tag, err := r.LocaleDocument("en")
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		return string(data), tag
	}
	body, tag := read()
	if body != string(asset.Data) {
		t.Fatalf("initial document %q", body)
	}
	t.Setenv("AULA_DEV", "true")
	asset.Data = []byte(`{"sample":"two"}`)
	if next, changed := read(); changed == tag || next != string(asset.Data) {
		t.Fatalf("development edit %q", next)
	}
	t.Setenv("AULA_DEV", "false")
	r.Unregister("sample")
	if next, changed := read(); changed == tag || next != "{}" {
		t.Fatalf("document after unregister %q", next)
	}
}

func TestMatchLocaleStrict(t *testing.T) {
	r := NewRegistry()
	if err := r.Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"a":"A"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"a":"甲"}`)},
	}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"zh-CN", "zh-CN", true},
		{"zh_CN", "zh-CN", true},
		{"zh-Hans,en;q=0.8", "zh-CN", true},
		{"en-GB", "en-US", true},
		{"fr-FR", "", false},
		{"not-a-locale!!!", "", false},
		{"", "", false},
	} {
		got, ok := r.MatchLocaleStrict(tc.in)
		if got != tc.want || ok != tc.wantOK {
			t.Fatalf("MatchLocaleStrict(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestUnknownLocalesDoNotLeakCache(t *testing.T) {
	t.Setenv("AULA_DEV", "false")
	r := NewRegistry()
	if err := r.Register("sample", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"a":"A"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"a":"甲"}`)},
	}); err != nil {
		t.Fatal(err)
	}

	// Query 1,000 random valid-format unknown locales and Accept-Language headers.
	for i := range 1000 {
		unknown := "x" + string(rune('a'+i%26)) + "-Y" + string(rune('A'+(i/26)%26)) + string(rune('0'+i%10))
		if _, ok := r.Translate(unknown, "a"); ok {
			t.Fatalf("unexpected hit for unknown locale %q", unknown)
		}
		_, _ = r.Messages(unknown)
		_, _ = r.MatchLocaleStrict(unknown + ",q=0.5")
	}

	r.mu.RLock()
	baseLen := len(r.base)
	mergedLen := len(r.merged)
	matchCacheLen := len(r.matchCache)
	r.mu.RUnlock()

	if baseLen > 2 || mergedLen > 2 {
		t.Fatalf("cache leaked unknown locales: base=%d merged=%d", baseLen, mergedLen)
	}
	if matchCacheLen > maxMatchCacheEntries {
		t.Fatalf("matchCache exceeded bound: got %d want <= %d", matchCacheLen, maxMatchCacheEntries)
	}

	// Verify SetLanguages invalidates matchCache cleanly.
	r.SetLanguages(Languages{Added: []string{"fr-FR"}})
	if got, ok := r.MatchLocaleStrict("fr-FR,fr;q=0.9"); !ok || got != "fr-FR" {
		t.Fatalf("expected fr-FR after SetLanguages invalidation, got (%q, %v)", got, ok)
	}
}
