package aula

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duxweb/runa"
	"github.com/duxweb/runa/crypt"
	"github.com/duxweb/runa/runtime"
)

func TestKitCryptLoadsAppTomlSecretAndDerivesKeys(t *testing.T) {
	root := t.TempDir()
	cfgDir := filepath.Join(root, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tomlContent := `
name = "aula-test"
secret = "aula-primary-secret"
previous_secrets = ["aula-old-secret"]
`
	if err := os.WriteFile(filepath.Join(cfgDir, "app.toml"), []byte(strings.TrimSpace(tomlContent)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := runa.New(
		runa.BasePath(root),
		runa.ConfigPath("config"),
		runa.DataPath("storage"),
	)
	app.Install(
		crypt.Provider(),
		Provider(),
	)
	ctx := context.Background()
	if err := app.Freeze(ctx); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	defer app.Shutdown(ctx)

	kit := runtime.MustInvoke[*Kit](app)

	// Encrypt/Decrypt with primary secret
	sealed, err := kit.Crypt().Encrypt("sensitive-text")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	plain, err := crypt.Decrypt(sealed, "aula-primary-secret")
	if err != nil || plain != "sensitive-text" {
		t.Fatalf("Decrypt with primary = %q, %v", plain, err)
	}

	// Decrypt ciphertext encrypted with previous_secrets
	legacy, err := crypt.Encrypt("rotated-text", "aula-old-secret")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := kit.Crypt().Decrypt(legacy); err != nil || got != "rotated-text" {
		t.Fatalf("Decrypt legacy = %q, %v", got, err)
	}

	// DeriveKey produces distinct 32-byte keys per purpose (e.g., JWT vs session)
	jwtKey := kit.Crypt().DeriveKey("jwt")
	if len(jwtKey) != 32 || bytes.Equal(jwtKey, kit.Crypt().DeriveKey("other")) {
		t.Fatalf("unexpected derived jwt key len=%d", len(jwtKey))
	}
}

func TestKitCryptStartupBackfillWhenInstalled(t *testing.T) {
	t.Setenv("APP_SECRET", "")
	t.Setenv("RUNA_SECRET", "")

	// 1. Installed (database.toml + install.lock) with missing app.toml -> auto-backfills secret and persists across restarts.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "storage"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config", "database.toml"), []byte("driver = \"sqlite\"\ndsn = \"storage/app.sqlite\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "storage", "install.lock"), []byte("2026-01-01T00:00:00Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	startApp := func() (*runa.App, *Kit) {
		app := runa.New(
			runa.BasePath(root),
			runa.ConfigPath("config"),
			runa.DataPath("storage"),
		)
		app.Install(
			crypt.Provider(),
			Provider(WithSetup(SetupConfig{Root: root, DisableRestart: true})),
		)
		if err := app.Freeze(context.Background()); err != nil {
			t.Fatalf("freeze: %v", err)
		}
		return app, runtime.MustInvoke[*Kit](app)
	}

	app1, kit1 := startApp()
	sealed, err := kit1.Crypt().Encrypt("survives-restart")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	_ = app1.Shutdown(context.Background())

	appTomlPath := filepath.Join(root, "config", "app.toml")
	info, err := os.Stat(appTomlPath)
	if err != nil {
		t.Fatalf("expected auto-backfilled config/app.toml: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("app.toml perm = %o, want 0600", info.Mode().Perm())
	}

	app2, kit2 := startApp()
	defer app2.Shutdown(context.Background())
	plain, err := kit2.Crypt().Decrypt(sealed)
	if err != nil || plain != "survives-restart" {
		t.Fatalf("Decrypt after restart = %q, err=%v", plain, err)
	}

	// 2. Installed + APP_SECRET env set -> uses env and does NOT write config/app.toml.
	rootEnv := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootEnv, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(rootEnv, "storage"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootEnv, "config", "database.toml"), []byte("driver = \"sqlite\"\ndsn = \"storage/app.sqlite\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootEnv, "storage", "install.lock"), []byte("2026-01-01T00:00:00Z\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APP_SECRET", "env-provided-secret")
	appEnv := runa.New(runa.BasePath(rootEnv), runa.ConfigPath("config"), runa.DataPath("storage"))
	appEnv.Install(crypt.Provider(), Provider(WithSetup(SetupConfig{Root: rootEnv, DisableRestart: true})))
	if err := appEnv.Freeze(context.Background()); err != nil {
		t.Fatalf("freeze env: %v", err)
	}
	kitEnv := runtime.MustInvoke[*Kit](appEnv)
	sealedEnv, err := kitEnv.Crypt().Encrypt("env-secret-ok")
	if err != nil {
		t.Fatalf("Encrypt env: %v", err)
	}
	if got, err := crypt.Decrypt(sealedEnv, "env-provided-secret"); err != nil || got != "env-secret-ok" {
		t.Fatalf("Decrypt env = %q, %v", got, err)
	}
	_ = appEnv.Shutdown(context.Background())
	if _, err := os.Stat(filepath.Join(rootEnv, "config", "app.toml")); !os.IsNotExist(err) {
		t.Fatalf("expected config/app.toml NOT to be created when APP_SECRET is set, err=%v", err)
	}

	// 3. Unconfigured (no install.lock) -> does NOT create config/app.toml.
	t.Setenv("APP_SECRET", "")
	rootFresh := t.TempDir()
	appFresh := runa.New(runa.BasePath(rootFresh), runa.ConfigPath("config"), runa.DataPath("storage"))
	appFresh.Install(crypt.Provider(), Provider(WithSetup(SetupConfig{Root: rootFresh, DisableRestart: true})))
	if err := appFresh.Freeze(context.Background()); err != nil {
		t.Fatalf("freeze fresh: %v", err)
	}
	_ = appFresh.Shutdown(context.Background())
	if _, err := os.Stat(filepath.Join(rootFresh, "config", "app.toml")); !os.IsNotExist(err) {
		t.Fatalf("expected config/app.toml NOT to be created before install, err=%v", err)
	}
}
