package aula

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// SettingDefinition declares a module-owned setting and its fallback value.
type SettingDefinition struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Default string `json:"default"`
}

// DictionaryDefinition declares default options for a dictionary category.
type DictionaryDefinition struct {
	Name    string            `json:"name"`
	Label   string            `json:"label"`
	Entries []DictionaryEntry `json:"entries"`
}

type definitionRegistry struct {
	mu           sync.RWMutex
	settings     map[string]SettingDefinition
	dictionaries map[string]DictionaryDefinition
}

// Settings exposes module setting definitions and persisted values.
type Settings struct{ kit *Kit }

func (kit *Kit) Settings() *Settings { return &Settings{kit: kit} }
func (settings *Settings) Register(definitions ...SettingDefinition) error {
	registry := settings.kit.definitions
	registry.mu.Lock()
	defer registry.mu.Unlock()
	seen := map[string]bool{}
	for _, item := range definitions {
		if item.Key == "" || seen[item.Key] {
			return errors.New("aula: setting keys must be non-empty and unique")
		}
		if _, exists := registry.settings[item.Key]; exists {
			return fmt.Errorf("aula: setting %s is already defined", item.Key)
		}
		seen[item.Key] = true
	}
	for _, item := range definitions {
		registry.settings[item.Key] = item
	}
	return nil
}
func (settings *Settings) Definitions() []SettingDefinition {
	registry := settings.kit.definitions
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := make([]SettingDefinition, 0, len(registry.settings))
	for _, item := range registry.settings {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Key < items[j].Key })
	return items
}

// Get overlays saved settings on defaults; it also works without the system module.
func (settings *Settings) Get(ctx context.Context, keys ...string) (map[string]string, error) {
	selected := map[string]bool{}
	for _, key := range keys {
		selected[key] = true
	}
	result := map[string]string{}
	for _, item := range settings.Definitions() {
		if len(selected) == 0 || selected[item.Key] {
			result[item.Key] = item.Default
		}
	}
	values, err := Request(ctx, settings.kit, SettingsGet, SettingValuesInput{Keys: keys})
	if err != nil && !errors.Is(err, ErrNoHandler) {
		return nil, err
	}
	for key, value := range values {
		result[key] = value
	}
	return result, nil
}

// Dictionaries exposes dictionary definitions and saved overrides.
type Dictionaries struct{ kit *Kit }

func (kit *Kit) Dictionaries() *Dictionaries { return &Dictionaries{kit: kit} }
func (dicts *Dictionaries) Register(definitions ...DictionaryDefinition) error {
	registry := dicts.kit.definitions
	registry.mu.Lock()
	defer registry.mu.Unlock()
	seen := map[string]bool{}
	for _, item := range definitions {
		if item.Name == "" || seen[item.Name] {
			return errors.New("aula: dictionary names must be non-empty and unique")
		}
		if _, exists := registry.dictionaries[item.Name]; exists {
			return fmt.Errorf("aula: dictionary %s is already defined", item.Name)
		}
		seen[item.Name] = true
		keys := map[string]bool{}
		for _, entry := range item.Entries {
			if entry.Key == "" || keys[entry.Key] {
				return errors.New("aula: dictionary entry keys must be non-empty and unique")
			}
			keys[entry.Key] = true
		}
	}
	for _, item := range definitions {
		item.Entries = append([]DictionaryEntry(nil), item.Entries...)
		registry.dictionaries[item.Name] = item
	}
	return nil
}
func (dicts *Dictionaries) Definitions() []DictionaryDefinition {
	registry := dicts.kit.definitions
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := make([]DictionaryDefinition, 0, len(registry.dictionaries))
	for _, item := range registry.dictionaries {
		item.Entries = append([]DictionaryEntry(nil), item.Entries...)
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}
func (dicts *Dictionaries) Get(ctx context.Context, name string) ([]DictionaryEntry, error) {
	values, err := Request(ctx, dicts.kit, DictionariesGet, name)
	if err != nil && !errors.Is(err, ErrNoHandler) {
		return nil, err
	}
	merged := map[string]DictionaryEntry{}
	for _, definition := range dicts.Definitions() {
		if definition.Name == name {
			for _, entry := range definition.Entries {
				merged[entry.Key] = entry
			}
		}
	}
	for _, entry := range values {
		merged[entry.Key] = entry
	}
	result := make([]DictionaryEntry, 0, len(merged))
	for _, entry := range merged {
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Sort == result[j].Sort {
			return result[i].Key < result[j].Key
		}
		return result[i].Sort < result[j].Sort
	})
	return result, nil
}
