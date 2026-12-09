package setup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestEnsureAppSecretCreatesPreservesAndKeepsExisting(t *testing.T) {
	// 1. Fresh directory creates config/app.toml with 64-hex secret
	root := t.TempDir()
	mgr := New(root)
	secret, err := mgr.EnsureAppSecret()
	if err != nil {
		t.Fatalf("EnsureAppSecret fresh: %v", err)
	}
	if len(secret) != 64 {
		t.Fatalf("expected 64-hex secret, got len=%d", len(secret))
	}
	appPath := filepath.Join(root, "config", "app.toml")
	info, err := os.Stat(appPath)
	if err != nil {
		t.Fatalf("stat app.toml: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("app.toml perm = %o, want 0600", info.Mode().Perm())
	}

	// Calling again keeps the exact same secret
	again, err := mgr.EnsureAppSecret()
	if err != nil || again != secret {
		t.Fatalf("EnsureAppSecret second call = %q, %v; want %q", again, err, secret)
	}

	// 2. Existing app.toml without secret preserves existing fields
	root2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root2, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	existing := "name = \"aula-starter\"\nenvironment = \"production\"\n"
	if err := os.WriteFile(filepath.Join(root2, "config", "app.toml"), []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr2 := New(root2)
	generated, err := mgr2.EnsureAppSecret()
	if err != nil || len(generated) != 64 {
		t.Fatalf("EnsureAppSecret existing = %q, %v", generated, err)
	}
	var parsed struct {
		Name        string `toml:"name"`
		Environment string `toml:"environment"`
		Secret      string `toml:"secret"`
	}
	if _, err := toml.DecodeFile(filepath.Join(root2, "config", "app.toml"), &parsed); err != nil {
		t.Fatalf("decode app.toml: %v", err)
	}
	if parsed.Name != "aula-starter" || parsed.Environment != "production" || parsed.Secret != generated {
		t.Fatalf("unexpected parsed app.toml: %+v", parsed)
	}

	// 3. Configure automatically populates app.toml secret
	root3 := t.TempDir()
	mgr3 := New(root3)
	if err := mgr3.Configure(context.Background(), DatabaseConfig{Driver: "sqlite", DSN: "storage/test.sqlite"}, func(context.Context, DatabaseConfig) error { return nil }); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root3, "config", "app.toml"))
	if err != nil || !strings.Contains(string(raw), "secret = ") {
		t.Fatalf("Configure did not create config/app.toml secret: err=%v body=%q", err, string(raw))
	}

	// 4. Existing app.toml starting with [docs] table places secret at top-level before [docs]
	root4 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root4, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	withSection := "[docs]\nusername = \"admin\"\n"
	if err := os.WriteFile(filepath.Join(root4, "config", "app.toml"), []byte(withSection), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr4 := New(root4)
	sec4, err := mgr4.EnsureAppSecret()
	if err != nil || len(sec4) != 64 {
		t.Fatalf("EnsureAppSecret section = %q, %v", sec4, err)
	}
	var parsed4 struct {
		Secret string `toml:"secret"`
		Docs   struct {
			Username string `toml:"username"`
		} `toml:"docs"`
	}
	if _, err := toml.DecodeFile(filepath.Join(root4, "config", "app.toml"), &parsed4); err != nil {
		t.Fatalf("decode section app.toml: %v", err)
	}
	if parsed4.Secret != sec4 || parsed4.Docs.Username != "admin" {
		t.Fatalf("unexpected parsed4: %+v", parsed4)
	}

	// 5. Existing empty secret = "" is replaced cleanly without duplicate key errors
	root5 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root5, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root5, "config", "app.toml"), []byte("secret = \"\"\nname = \"demo\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr5 := New(root5)
	sec5, err := mgr5.EnsureAppSecret()
	if err != nil || len(sec5) != 64 {
		t.Fatalf("EnsureAppSecret empty = %q, %v", sec5, err)
	}
	var parsed5 struct {
		Name   string `toml:"name"`
		Secret string `toml:"secret"`
	}
	if _, err := toml.DecodeFile(filepath.Join(root5, "config", "app.toml"), &parsed5); err != nil {
		t.Fatalf("decode empty app.toml: %v", err)
	}
	if parsed5.Name != "demo" || parsed5.Secret != sec5 {
		t.Fatalf("unexpected parsed5: %+v", parsed5)
	}
}
