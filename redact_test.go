package aula_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/route"
)

func TestRedactSensitiveJSON(t *testing.T) {
	resendFixture := "re_" + "testfixture_000000000000000000"
	input := `{
		"id": 1,
		"key": "chat",
		"app_key": "ak_public_123",
		"key_prefix": "sk-proj...",
		"label_key": "relay.title",
		"prompt_tokens": 1200,
		"promptTokens": 800,
		"accessKeySecret": "aliyun_camel_secret",
		"authToken": "tok_camel_999",
		"api_key": "sk-live-secret-1234567890abcdef",
		"plain_key": "sk-relay-secret-1234567890abcdef",
		"password": "my-secret-password",
		"empty_secret": "",
		"value": "` + resendFixture + `",
		"config_raw": "{\"api_key\":\"` + resendFixture + `\",\"key\":\"zpay_merchant_secret\",\"from\":\"Sailry <noreply@sailry.dev>\",\"pid\":\"20260717\"}"
	}`

	out := string(aula.RedactSensitiveJSON([]byte(input)))

	// Sensitive values must not appear in output.
	for _, secret := range []string{
		"aliyun_camel_secret",
		"tok_camel_999",
		"sk-live-secret-1234567890abcdef",
		"sk-relay-secret-1234567890abcdef",
		"my-secret-password",
		resendFixture,
		"zpay_merchant_secret",
	} {
		if strings.Contains(out, secret) {
			t.Fatalf("expected secret %q to be redacted in %s", secret, out)
		}
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["key"] != "chat" || parsed["app_key"] != "ak_public_123" || parsed["key_prefix"] != "sk-proj..." || parsed["label_key"] != "relay.title" {
		t.Fatalf("allowlisted fields should not be redacted: %+v", parsed)
	}
	if parsed["api_key"] != aula.RedactedSentinel || parsed["plain_key"] != aula.RedactedSentinel || parsed["password"] != aula.RedactedSentinel || parsed["value"] != aula.RedactedSentinel || parsed["accessKeySecret"] != aula.RedactedSentinel || parsed["authToken"] != aula.RedactedSentinel {
		t.Fatalf("expected sensitive fields to be %q: %+v", aula.RedactedSentinel, parsed)
	}
	if parsed["empty_secret"] != "" {
		t.Fatalf("empty string should stay empty, got %q", parsed["empty_secret"])
	}

	var cfg map[string]any
	if err := json.Unmarshal([]byte(parsed["config_raw"].(string)), &cfg); err != nil {
		t.Fatalf("config_raw should remain valid JSON string: %v", err)
	}
	if cfg["api_key"] != aula.RedactedSentinel || cfg["key"] != aula.RedactedSentinel {
		t.Fatalf("expected nested config_raw secrets redacted: %+v", cfg)
	}
	if cfg["from"] != "Sailry <noreply@sailry.dev>" || cfg["pid"] != "20260717" {
		t.Fatalf("expected non-secret config_raw fields preserved: %+v", cfg)
	}
}

func TestStripAndMergePreservingRedactedConfig(t *testing.T) {
	stripped := aula.StripRedactedSentinel(map[string]any{
		"name":    "OpenAI",
		"api_key": aula.RedactedSentinel,
		"config": map[string]any{
			"api_key": aula.RedactedSentinel,
			"from":    "Sailry <noreply@sailry.dev>",
		},
	}).(map[string]any)
	if _, exists := stripped["api_key"]; exists {
		t.Fatalf("expected top-level redacted api_key stripped: %+v", stripped)
	}
	cfg := stripped["config"].(map[string]any)
	if cfg["api_key"] != aula.RedactedSentinel || cfg["from"] != "Sailry <noreply@sailry.dev>" {
		t.Fatalf("expected config map sentinel preserved for merge: %+v", cfg)
	}

	existing := `{"api_key":"re_real_secret_key","from":"Old <old@sailry.dev>","base_url":"https://api.resend.com"}`
	incoming := `{"api_key":"[REDACTED]","from":"New <noreply@sailry.dev>","base_url":"https://api.resend.com"}`
	merged, err := aula.MergePreservingRedactedConfig(existing, incoming)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(merged), &out); err != nil {
		t.Fatal(err)
	}
	if out["api_key"] != "re_real_secret_key" || out["from"] != "New <noreply@sailry.dev>" {
		t.Fatalf("unexpected merged config: %+v", out)
	}
}

func TestAdminAPIToolsRedactionRoundTrip(t *testing.T) {
	ctx := context.Background()
	app := aula.New()
	defer app.Runa().Shutdown(ctx)
	kit := app.Kit()

	kit.Auth().Permission(auth.PermissionFunc(func(_ any, info *auth.Info, _ string) error {
		if info == nil {
			return auth.ErrNoCredentials{}
		}
		return nil
	}))

	storedKey := "sk-live-secret-1234567890abcdef"
	storedName := "OpenAI"

	kit.Admin().Get("/demo/provider", func(c *route.Context) error {
		return c.JSON(map[string]any{"name": storedName, "api_key": storedKey})
	}).Name("demo.provider.show").SkipPermission()

	kit.Admin().Put("/demo/provider", func(c *route.Context) error {
		var in struct {
			Name   string `json:"name"`
			APIKey string `json:"api_key"`
		}
		if err := json.NewDecoder(c.Request().Body).Decode(&in); err != nil {
			return err
		}
		if in.Name != "" {
			storedName = in.Name
		}
		if in.APIKey != "" {
			storedKey = in.APIKey
		}
		return c.JSON(map[string]any{"name": storedName, "api_key": storedKey})
	}).Name("demo.provider.edit").SkipPermission()

	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	getTool, _ := kit.Tools().Get("admin.api.get")
	writeTool, _ := kit.Tools().Get("admin.api.write")
	superCtx := auth.WithInfo(ctx, &auth.Info{Data: map[string]any{"role": "super"}})

	// 1. AI reads provider -> sees [REDACTED], never plaintext.
	rawGet, err := getTool.Invoke(superCtx, json.RawMessage(`{"path":"/api/admin/demo/provider"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawGet), storedKey) || !strings.Contains(string(rawGet), aula.RedactedSentinel) {
		t.Fatalf("expected api_key redacted for AI, got %s", string(rawGet))
	}

	// 2. AI updates name while echoing [REDACTED] api_key -> storedKey must NOT be overwritten!
	if _, err := writeTool.Invoke(superCtx, json.RawMessage(`{"method":"PUT","path":"/api/admin/demo/provider","body":{"name":"OpenAI-2","api_key":"[REDACTED]"}}`)); err != nil {
		t.Fatal(err)
	}
	if storedName != "OpenAI-2" || storedKey != "sk-live-secret-1234567890abcdef" {
		t.Fatalf("expected storedKey preserved, got name=%q key=%q", storedName, storedKey)
	}

	// 3. AI explicitly writes a new real key -> storedKey IS updated, and response stays redacted.
	rawPut, err := writeTool.Invoke(superCtx, json.RawMessage(`{"method":"PUT","path":"/api/admin/demo/provider","body":{"name":"OpenAI-2","api_key":"sk-new-secret-9999999999999999"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if storedKey != "sk-new-secret-9999999999999999" {
		t.Fatalf("expected storedKey updated to new key, got %q", storedKey)
	}
	if strings.Contains(string(rawPut), storedKey) {
		t.Fatalf("expected response body redacted after write, got %s", string(rawPut))
	}
}
