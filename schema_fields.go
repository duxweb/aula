package aula

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// SchemaFields describes the options and inputs of a dynamic Lumi form.
type SchemaFields []SchemaField

type SchemaFieldOption struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	LabelKey string `json:"label_key,omitempty"`
}

type SchemaField struct {
	Key            string              `json:"key"`
	Label          string              `json:"label"`
	LabelKey       string              `json:"label_key,omitempty"`
	Type           string              `json:"type"`
	Required       bool                `json:"required"`
	Default        any                 `json:"default"`
	Placeholder    string              `json:"placeholder"`
	PlaceholderKey string              `json:"placeholder_key,omitempty"`
	Help           string              `json:"help"`
	HelpKey        string              `json:"help_key,omitempty"`
	Options        []SchemaFieldOption `json:"options"`
	Sensitive      bool                `json:"sensitive,omitempty"`
	// CredentialTargets names fields that select the destination of this
	// secret. Changing one requires an explicit replacement or deletion.
	CredentialTargets []string `json:"-"`
	// VisibleWhen compares sibling fields to scalar values. All must match.
	VisibleWhen map[string]any `json:"visibleWhen,omitempty"`
}

func (f SchemaField) sensitive() bool {
	return f.Sensitive || strings.EqualFold(f.Type, "password") || strings.EqualFold(f.Type, "secret") || isSensitiveField(f.Key, true)
}

// Localized translates a copy for the schema endpoint, without secret defaults.
func (fields SchemaFields) Localized(tr Translate) SchemaFields {
	out := make(SchemaFields, len(fields))
	for i, f := range fields {
		f.Sensitive = f.sensitive()
		if f.Sensitive {
			f.Default = nil
		}
		f.Label, f.LabelKey = tr(f.LabelKey, f.Label), ""
		f.Help, f.HelpKey = tr(f.HelpKey, f.Help), ""
		f.Placeholder, f.PlaceholderKey = tr(f.PlaceholderKey, f.Placeholder), ""
		f.Options = slices.Clone(f.Options)
		if f.Options == nil {
			f.Options = []SchemaFieldOption{}
		}
		for j, o := range f.Options {
			f.Options[j] = SchemaFieldOption{Value: o.Value, Label: tr(o.LabelKey, o.Label)}
		}
		out[i] = f
	}
	return out
}

// ConfigView exposes only declared fields. A write-only value is represented
// by the existing redaction marker. Invalid JSON never falls back to raw data.
func (fields SchemaFields) ConfigView(raw string) string {
	cfg, err := decodeConfigObject(raw)
	if err != nil {
		return "{}"
	}
	view := map[string]any{}
	for _, f := range fields {
		v, ok := cfg[f.Key]
		if !ok || v == nil {
			continue
		}
		if f.sensitive() {
			if v != "" {
				view[f.Key] = RedactedSentinel
			}
			continue
		}
		view[f.Key] = redactValue(v, true)
	}
	b, err := json.Marshal(view)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func decodeConfigObject(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	var cfg map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if !json.Valid([]byte(raw)) || dec.Decode(&cfg) != nil || cfg == nil {
		return nil, errors.New("aula: configuration must be a JSON object")
	}
	return cfg, nil
}

// MergeConfig applies an object or a JSON string (which takes precedence).
// Omitted keys and redaction markers preserve values, null deletes a key.
// Blank sensitive inputs preserve credentials. Pass an empty existing config
// on creation or when the driver changes to avoid carrying credentials across.
func (fields SchemaFields) MergeConfig(existing string, input map[string]any, raw string) (string, error) {
	cfg, err := decodeConfigObject(existing)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(raw) != "" {
		input, err = decodeConfigObject(raw)
		if err != nil {
			return "", err
		}
	}
	if err := fields.checkTargets(cfg, input); err != nil {
		return "", err
	}
	sensitive := map[string]bool{}
	for _, f := range fields {
		sensitive[f.Key] = f.sensitive()
	}
	if err := patchConfig(cfg, input, sensitive); err != nil {
		return "", err
	}
	b, err := json.Marshal(cfg)
	return string(b), err
}

func patchConfig(cfg, input map[string]any, sensitive map[string]bool) error {
	for k, v := range input {
		if v == nil {
			delete(cfg, k)
			continue
		}
		if s, ok := v.(string); ok {
			if strings.TrimSpace(s) == RedactedSentinel || strings.TrimSpace(s) == "" && (sensitive[k] || isSensitiveField(k, true)) {
				continue
			}
		}
		if child, ok := v.(map[string]any); ok {
			base, _ := cfg[k].(map[string]any)
			if base == nil {
				base = map[string]any{}
			}
			if err := patchConfig(base, child, nil); err != nil {
				return err
			}
			cfg[k] = base
			continue
		}
		if containsRedactionMarker(v) {
			return errors.New("aula: replace redacted arrays with explicit values")
		}
		cfg[k] = v
	}
	return nil
}

func containsRedactionMarker(v any) bool {
	switch value := v.(type) {
	case string:
		return strings.TrimSpace(value) == RedactedSentinel
	case []any:
		for _, item := range value {
			if containsRedactionMarker(item) {
				return true
			}
		}
	case map[string]any:
		for _, item := range value {
			if containsRedactionMarker(item) {
				return true
			}
		}
	}
	return false
}

// ErrCredentialTargetChanged keeps a saved credential from being forwarded
// to a newly selected destination without an explicit credential update.
var ErrCredentialTargetChanged = errors.New("aula: replace or clear saved credentials when changing their destination")

func (fields SchemaFields) checkTargets(cfg, input map[string]any) error {
	for _, field := range fields {
		if len(field.CredentialTargets) == 0 || cfg[field.Key] == nil || cfg[field.Key] == "" {
			continue
		}
		if value, present := input[field.Key]; present {
			if value == nil {
				continue
			}
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" && strings.TrimSpace(text) != RedactedSentinel {
				continue
			}
		}
		for _, target := range field.CredentialTargets {
			value, present := input[target]
			if !present || value == RedactedSentinel {
				continue
			}
			old := cfg[target]
			for _, option := range fields {
				if option.Key != target {
					continue
				}
				if old == nil {
					old = option.Default
				}
				if value == nil {
					value = option.Default
				}
				break
			}
			if fmt.Sprint(old) != fmt.Sprint(value) {
				return ErrCredentialTargetChanged
			}
		}
	}
	return nil
}
