package aula

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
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

func TestManifestTransientMenus(t *testing.T) {
	kit := New().Kit()
	if err := kit.PageRegistry().Add(
		PageRoute{Name: "detail", Path: "/teams/{team}/items/{id}", Page: "detail.json"},
		PageRoute{Name: "home", Path: "/embed/item-1", Page: "home.json"},
	); err != nil {
		t.Fatal(err)
	}
	nodes := []*menu.Node{
		{Kind: menu.Group, Children: []*menu.Node{
			{Kind: menu.Link, URL: "/docs"}, {Kind: menu.Iframe, URL: "/frame"},
			{Kind: menu.Route, Route: "detail"}, {Kind: menu.Iframe, URL: "/frame2"},
		}},
		{Kind: menu.Group, PresetKey: "menu.item-1", Children: []*menu.Node{{ID: 7, Kind: menu.Iframe, URL: "/stored"}}},
	}
	for _, layout := range []string{"single", "dual"} {
		t.Run(layout, func(t *testing.T) {
			config := FrontendConfig{ID: "test", Title: "Test", App: map[string]any{"layout": layout}}
			doc, err := kit.Manifest(config, nodes, nil)
			if err != nil {
				t.Fatal(err)
			}
			again, err := kit.Manifest(config, nodes, nil)
			if err != nil || !reflect.DeepEqual(doc, again) {
				t.Fatalf("unstable manifest: %v", err)
			}
			routes := doc["routes"].([]map[string]any)
			if routes[0]["redirect"] != "/embed/item-1" || routes[1]["path"] != "/teams/:team/items/:id" {
				t.Fatalf("routes: %v", routes)
			}
			entries := doc["menu"].([]map[string]any)
			if layout == "single" {
				if entries[0]["name"] == entries[1]["name"] || entries[1]["name"] != "menu.item-1" {
					t.Fatalf("group names: %v", entries)
				}
				entries = navigationPages(entries)
			}
			seen := map[any]bool{}
			for _, entry := range entries {
				name := entry["name"]
				if name == "" || name == "menu.0" || name == "menu.item-1" || seen[name] {
					t.Fatalf("invalid name %v: %v", name, entries)
				}
				seen[name] = true
			}
			if len(entries) != 5 || entries[1]["path"] != "/embed/item-2" || entries[2]["name"] != "detail" || entries[2]["path"] != routes[1]["path"] || entries[3]["path"] != "/embed/item-3" || entries[4]["name"] != "menu.7" || entries[4]["path"] != "/embed/7" {
				t.Fatalf("navigation: %v", entries)
			}
			t.Run("Lumi", func(t *testing.T) {
				// Optional offline integration with an installed @duxweb/lumi-admin checkout.
				dir := os.Getenv("LUMI_ADMIN_DIR")
				if dir == "" {
					t.Skip("set LUMI_ADMIN_DIR to run the local Lumi contract check")
				}
				data, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("node", "--input-type=module", "-e", `
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';
import { matchRoutes } from 'react-router';
import { validateAdminManifest } from '@duxweb/lumi-admin/catalog';
const doc = JSON.parse(readFileSync(0, 'utf8'));
const result = validateAdminManifest(doc); // all page sources are external
assert.ok(result.valid, JSON.stringify(result.issues));
const match = matchRoutes(doc.routes, '/teams/blue/items/42')?.at(-1);
assert.equal(match?.route.name, 'detail');
assert.deepEqual(match.params, { team: 'blue', id: '42' });`)
				cmd.Dir, cmd.Stdin = dir, bytes.NewReader(data)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("Lumi: %v\n%s", err, out)
				}
			})
		})
	}
}

func TestManifestRejectsStableMenuConflicts(t *testing.T) {
	kit := New().Kit()
	if err := kit.PageRegistry().Add(PageRoute{Name: "page", Path: "/embed/7", Page: "page.json"}); err != nil {
		t.Fatal(err)
	}
	for _, nodes := range [][]*menu.Node{
		{{ID: 1, Kind: menu.Link, URL: "/a"}, {Kind: menu.Group, PresetKey: "menu.1", Children: []*menu.Node{{Kind: menu.Link, URL: "/b"}}}},
		{{ID: 7, Kind: menu.Iframe, URL: "/frame"}},
	} {
		if _, err := kit.Manifest(FrontendConfig{}, nodes, nil); err == nil {
			t.Fatalf("stable conflict accepted: %v", nodes)
		}
	}
}
