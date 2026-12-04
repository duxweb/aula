package aula

import (
	"context"
	"github.com/duxweb/runa/event"
	"testing"
)

func TestDefinitionDefaultsAndPersistedOverrides(t *testing.T) {
	kit := New().Kit()
	if err := kit.Settings().Register(SettingDefinition{Key: "shop.name", Default: "Default"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.Dictionaries().Register(DictionaryDefinition{Code: "status", Entries: []DictionaryEntry{{Value: "ready", Label: "Ready", Sort: 1}, {Value: "draft", Label: "Draft"}}}); err != nil {
		t.Fatal(err)
	}
	values, err := kit.Settings().Get(context.Background())
	if err != nil || values["shop.name"] != "Default" {
		t.Fatalf("defaults=%v,%v", values, err)
	}
	_ = Handle(kit, SettingsGet, func(context.Context, SettingValuesInput) (map[string]string, error) {
		return map[string]string{"shop.name": "Saved"}, nil
	})
	_ = Handle(kit, DictionariesGet, func(context.Context, string) ([]DictionaryEntry, error) {
		return []DictionaryEntry{{Value: "ready", Labels: map[string]string{"en-US": "Published"}, Sort: 1}}, nil
	})
	values, err = kit.Settings().Get(context.Background(), "shop.name")
	if err != nil || values["shop.name"] != "Saved" {
		t.Fatalf("saved=%v,%v", values, err)
	}
	entries, err := kit.Dictionaries().Get(context.Background(), "status")
	if err != nil || len(entries) != 2 || entries[1].Labels["en-US"] != "Published" || entries[1].Label != "Ready" {
		t.Fatalf("entries=%v,%v", entries, err)
	}
}

func TestRequestHandlerCanDeclineToNextPriority(t *testing.T) {
	kit := New().Kit()
	contract := RequestOf[string, string]("example.lookup")
	if err := Handle(kit, contract, func(context.Context, string) (string, error) { return "", ErrNoHandler }, event.Priority(100)); err != nil {
		t.Fatal(err)
	}
	if err := Handle(kit, contract, func(_ context.Context, input string) (string, error) { return "fallback:" + input, nil }); err != nil {
		t.Fatal(err)
	}
	value, err := Request(context.Background(), kit, contract, "reader")
	if err != nil || value != "fallback:reader" {
		t.Fatalf("request=%q,%v", value, err)
	}
}
