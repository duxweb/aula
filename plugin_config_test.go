package aula

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPluginConfigValidation(t *testing.T) {
	dir := t.TempDir()

	// Missing default plugin-keys.json is allowed.
	t.Setenv("AULA_PLUGIN_KEYS", "")
	t.Setenv("AULA_ALLOW_UNSIGNED_PLUGINS", "")
	t.Setenv("AULA_DEV", "")
	cfg, err := PluginConfigFromEnv(dir)
	if err != nil {
		t.Fatalf("expected missing default keys file to succeed, got %v", err)
	}
	if cfg.AllowUnsigned || len(cfg.TrustedKeys) != 0 {
		t.Fatalf("unexpected default plugin config: %+v", cfg)
	}

	// Explicit missing AULA_PLUGIN_KEYS must fail.
	t.Setenv("AULA_PLUGIN_KEYS", filepath.Join(dir, "missing.json"))
	if _, err := PluginConfigFromEnv(dir); err == nil {
		t.Fatal("expected error for explicit missing AULA_PLUGIN_KEYS")
	}

	// Valid key file + whitespace tolerance on value, reject padded key IDs.
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "keys.json")
	raw, _ := json.Marshal(map[string]string{
		"official": " " + base64.StdEncoding.EncodeToString(pub) + "\n",
	})
	if err := os.WriteFile(keyPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AULA_PLUGIN_KEYS", keyPath)
	cfg, err = PluginConfigFromEnv(dir)
	if err != nil {
		t.Fatalf("expected valid keys.json to load, got %v", err)
	}
	if len(cfg.TrustedKeys["official"]) != ed25519.PublicKeySize {
		t.Fatalf("expected official trusted key to be loaded")
	}

	// Padded key ID must be rejected.
	badRaw, _ := json.Marshal(map[string]string{
		" official ": base64.StdEncoding.EncodeToString(pub),
	})
	if err := os.WriteFile(keyPath, badRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PluginConfigFromEnv(dir); err == nil {
		t.Fatal("expected padded key id to fail")
	}

	// Unsigned plugins require AULA_DEV=true (case-insensitive / 1).
	if err := os.WriteFile(keyPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AULA_ALLOW_UNSIGNED_PLUGINS", "TRUE")
	t.Setenv("AULA_DEV", "")
	if _, err := PluginConfigFromEnv(dir); err == nil {
		t.Fatal("expected unsigned plugins without AULA_DEV to fail")
	}
	t.Setenv("AULA_DEV", "1")
	cfg, err = PluginConfigFromEnv(dir)
	if err != nil || !cfg.AllowUnsigned {
		t.Fatalf("expected unsigned plugins with AULA_DEV=1 to succeed, got %+v, %v", cfg, err)
	}
}
