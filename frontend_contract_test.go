package aula

import (
	"context"
	"testing"
)

func TestAssistantConfigurationBelongsToManifest(t *testing.T) {
	config := FrontendConfig{App: map[string]any{"assistant": map[string]any{"endpoint": "/api/admin/ai/chat"}}}
	app := New().Frontend(config)
	if _, exists := app.frontendConfig(context.Background())["app"]; exists {
		t.Fatal("base configuration contains unsupported app metadata")
	}
	manifest, err := app.Kit().Manifest(*app.frontend, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	metadata := manifest["app"].(map[string]any)
	if metadata["assistant"].(map[string]any)["endpoint"] != "/api/admin/ai/chat" {
		t.Fatal("assistant endpoint was lost")
	}
}
