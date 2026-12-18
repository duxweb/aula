package aula

import (
	"testing"
	"testing/fstest"
)

func TestDualNavigationUsesShortLabelsOnlyForModules(t *testing.T) {
	kit := New().Kit()
	if err := kit.AssetRegistry().Register("reports", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"reports.home.rail":"Overview","reports.rail":"Reports"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	home := map[string]any{"name": "reports.home", "label": "Reporting dashboard", "labelKey": "reports.home.title"}
	// A stored directory may no longer have a matching preset.
	stored := map[string]any{
		"name": "reports", "label": "reports", "labels": map[string]string{"fr-FR": "Custom"},
		"children": []map[string]any{{"name": "reports.list", "label": "All reports"}},
	}
	got := kit.dualNavigation([]map[string]any{home, stored})
	module := got[0]["module"].(map[string]any)
	group := got[0]["group"].(map[string]any)
	if module["label"] != "Overview" || module["labelKey"] != "reports.home.rail" || group["labelKey"] != "reports.home.title" || got[0]["label"] != "Reporting dashboard" {
		t.Fatalf("top-level page = %#v", got[0])
	}
	module = got[1]["module"].(map[string]any)
	if module["labelKey"] != "reports.rail" || module["label"] != "Reports" || module["labels"].(map[string]string)["fr-FR"] != "Custom" {
		t.Fatalf("stored directory = %#v", module)
	}
}

func TestDualNavigationMakesTopLevelEntriesModules(t *testing.T) {
	page := map[string]any{"name": "home", "label": "Dashboard", "icon": "layout-dashboard", "type": "page", "path": "/"}
	users := map[string]any{"name": "system.users", "label": "Users", "type": "page", "path": "/system/users"}
	system := map[string]any{"name": "system", "label": "System", "labelKey": "system.title", "icon": "settings", "type": "directory", "children": []map[string]any{users}}
	got := New().Kit().dualNavigation([]map[string]any{page, system})
	if len(got) != 2 || got[0]["name"] != "home" || got[1]["name"] != "system.users" {
		t.Fatalf("navigation = %#v", got)
	}
	module := got[1]["module"].(map[string]any)
	if module["name"] != "system" || module["labelKey"] != "system.title" || module["icon"] != "settings" || got[1]["group"].(map[string]any)["name"] != "system" {
		t.Fatalf("second-level item module = %#v", got[1])
	}
	if got[0]["module"].(map[string]any)["name"] != "home" {
		t.Fatalf("top-level page module = %#v", got[0])
	}
}

func TestDualNavigationTurnsSecondLevelDirectoriesIntoGroups(t *testing.T) {
	settings := map[string]any{"name": "system.settings", "label": "Settings", "type": "page", "path": "/system/settings"}
	users := map[string]any{"name": "system.users", "label": "Users", "type": "page", "path": "/system/users"}
	logs := map[string]any{"name": "system.logs", "label": "Logs", "type": "page", "path": "/system/logs"}
	deep := map[string]any{"name": "system.audit.more", "label": "More", "type": "directory", "children": []map[string]any{logs}}
	access := map[string]any{"name": "system.access", "label": "Access", "labelKey": "system.group.access", "type": "directory", "children": []map[string]any{users}}
	audit := map[string]any{"name": "system.audit", "label": "Audit", "type": "directory", "children": []map[string]any{deep}}
	system := map[string]any{"name": "system", "label": "System", "type": "directory", "children": []map[string]any{settings, access, audit}}
	got := New().Kit().dualNavigation([]map[string]any{system})
	if len(got) != 3 || got[0]["name"] != "system.settings" || got[1]["name"] != "system.users" || got[2]["name"] != "system.logs" {
		t.Fatalf("navigation = %#v", got)
	}
	for index, want := range []string{"system", "system.access", "system.audit"} {
		if got[index]["module"].(map[string]any)["name"] != "system" || got[index]["group"].(map[string]any)["name"] != want {
			t.Fatalf("item %d = %#v, want group %s", index, got[index], want)
		}
	}
	for index, item := range got {
		if item["order"] != index {
			t.Fatalf("item %d order = %v; the flat list must keep the tree order", index, item["order"])
		}
	}
	if got[1]["group"].(map[string]any)["labelKey"] != "system.group.access" {
		t.Fatalf("group label key = %#v", got[1]["group"])
	}
}
