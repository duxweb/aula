package aula

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSchemaFieldsLocalized(t *testing.T) {
	fields := SchemaFields{{Key: "pin", Type: "password", Default: "internal", LabelKey: "label", Options: []SchemaFieldOption{{Label: "old", LabelKey: "option"}}}}
	out := fields.Localized(func(key, fallback string) string {
		if key != "" {
			return "translated " + key
		}
		return fallback
	})
	if out[0].Label != "translated label" || out[0].Options[0].Label != "translated option" || !out[0].Sensitive || out[0].Default != nil || fields[0].Options[0].Label != "old" {
		t.Fatalf("unexpected translated fields: %+v", out)
	}
}

func TestSchemaFieldsConfigRoundTrip(t *testing.T) {
	fields := SchemaFields{{Key: "pin", Type: "password"}, {Key: "private_key", Type: "textarea"}, {Key: "credentials", Sensitive: true}, {Key: "enabled"}, {Key: "id"}, {Key: "meta"}}
	raw := `{"pin":"keep","private_key":"hide","credentials":"hidden","id":9007199254740993,"enabled":true,"other":"internal","meta":{"api_key":"secret","label":"label"}}`
	view := fields.ConfigView(raw)
	for _, v := range []string{"keep", "hide", "secret", "hidden", "other", "internal"} {
		if strings.Contains(view, v) {
			t.Fatalf("leaked %s: %s", v, view)
		}
	}
	if strings.Count(view, RedactedSentinel) != 4 || !strings.Contains(view, "9007199254740993") {
		t.Fatalf("unexpected view: %s", view)
	}
	current, err := fields.MergeConfig(raw, nil, view)
	if err != nil {
		t.Fatal(err)
	}
	current, err = fields.MergeConfig(current, map[string]any{"pin": "", "private_key": nil, "credentials": "new", "enabled": false}, "")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err = json.Unmarshal([]byte(current), &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg["private_key"]; ok || cfg["pin"] != "keep" || cfg["other"] != "internal" || cfg["credentials"] != "new" || cfg["enabled"] != false || !strings.Contains(current, "9007199254740993") || !strings.Contains(current, "secret") || strings.Contains(current, RedactedSentinel) {
		t.Fatalf("unexpected merged config: %s", current)
	}
	for _, invalid := range []string{"null", "[]", "{}{}", `{"bad":["[REDACTED]"]}`} {
		if _, err := fields.MergeConfig("", nil, invalid); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
	if got := fields.ConfigView("broken"); got != "{}" {
		t.Fatal(got)
	}
	if _, err := fields.MergeConfig("broken", nil, "{}"); err == nil {
		t.Fatal("overwrote invalid stored config")
	}
}

func TestCredentialTargetsRequireExplicitReplacementOrClear(t *testing.T) {
	fields := SchemaFields{
		{Key: "host", Default: "mail.example.com"},
		{Key: "port", Default: 587},
		{Key: "password", Type: "password", CredentialTargets: []string{"host", "port"}},
	}
	const saved = `{"password":"old"}`
	for _, input := range []string{`{"host":"other.example.com"}`, `{"port":465,"password":"[REDACTED]"}`, `{"port":465,"password":""}`} {
		if _, err := fields.MergeConfig(saved, nil, input); err != ErrCredentialTargetChanged {
			t.Fatalf("unexpected target check: %v", err)
		}
	}
	for _, input := range []string{`{"host":"mail.example.com","port":587}`, `{"port":465,"password":"new"}`, `{"port":465,"password":null}`} {
		if _, err := fields.MergeConfig(saved, nil, input); err != nil {
			t.Fatal(err)
		}
	}
}
