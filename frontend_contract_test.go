package aula

import (
	"context"
	"testing"

	"github.com/duxweb/aula/menu"
)

func TestAssistantConfigurationBelongsToManifest(t *testing.T) {
	config := FrontendConfig{App: map[string]any{"assistant": map[string]any{"endpoint": "/ai/chat"}}}
	app := New().Frontend(config)
	if _, exists := app.frontendConfig(context.Background())["app"]; exists {
		t.Fatal("base configuration contains unsupported app metadata")
	}
	manifest, err := app.Kit().Manifest(*app.frontend, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	metadata := manifest["app"].(map[string]any)
	if metadata["assistant"].(map[string]any)["endpoint"] != "/ai/chat" {
		t.Fatal("assistant endpoint was lost")
	}
}

func TestManifestIgnoresNilNodesBeforeSorting(t *testing.T) {
	link := &menu.Node{ID: 1, Kind: menu.Link, URL: "/docs"}
	nodes := []*menu.Node{nil, {Kind: menu.Group, PresetKey: "group", Children: []*menu.Node{link, nil}}}
	doc, err := New().Kit().Manifest(FrontendConfig{App: map[string]any{"layout": "sidebar"}}, nodes, nil)
	if err != nil {
		t.Fatal(err)
	}
	items := doc["menu"].([]map[string]any)
	if len(items) != 1 || len(items[0]["children"].([]map[string]any)) != 1 || nodes[0] != nil || nodes[1].Children[0] != link {
		t.Fatalf("unexpected navigation: %v", items)
	}
}
