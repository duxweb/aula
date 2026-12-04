package aula

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// SettingDefinition declares a module-owned setting and its fallback value.
// Keys read "<group>.<field>"; the settings page edits a group as one form.
type SettingDefinition struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Default string `json:"default"`
	// Type is how the settings page sends and receives the value: text (the
	// default), bool, number, or image (a list of at most one URL).
	Type string `json:"type,omitempty"`
}

// Setting value types for SettingDefinition.Type.
const (
	SettingText   = "text"
	SettingBool   = "bool"
	SettingNumber = "number"
	SettingImage  = "image"
)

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

// Set stores values for declared settings. It needs the system module, which
// keeps them; keys that were never registered are refused.
func (settings *Settings) Set(ctx context.Context, values map[string]string) error {
	known := map[string]bool{}
	for _, item := range settings.Definitions() {
		known[item.Key] = true
	}
	for key := range values {
		if !known[key] {
			return fmt.Errorf("aula: setting %s is not defined", key)
		}
	}
	_, err := Request(ctx, settings.kit, SettingsSave, values)
	return err
}
