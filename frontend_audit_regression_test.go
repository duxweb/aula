package aula_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
)

func TestManifestNavigationUsesEffectivePagePermission(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "auditmod", register: func(_ context.Context, kit *aula.Kit) error {
		if err := kit.Pages().Add(aula.PageRoute{
			Name:       "auditmod.dashboard",
			Permission: "custom.reports.view",
			Path:       "/audit-dashboard",
			Page:       "pages/dashboard.json",
			Title:      "Audit Dashboard",
		}); err != nil {
			return err
		}
		return kit.Menus().Add(menu.Preset("auditmod.dashboard"))
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatalf("freeze: %v", err)
	}
	cleanupTestApp(t, app)

	manifest, err := app.Kit().ManifestContext(context.Background(), aula.FrontendConfig{ID: "test", Title: "Test"}, nil, func(perm string) bool {
		return perm == "custom.reports.view"
	})
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}

	wantAccess := map[string]string{"resource": "custom.reports", "action": "view"}
	routes, _ := manifest["routes"].([]map[string]any)
	var pageRoute map[string]any
	for _, r := range routes {
		if r["name"] == "auditmod.dashboard" {
			pageRoute = r
			break
		}
	}
	if pageRoute == nil {
		t.Fatalf("page route auditmod.dashboard not found in %#v", routes)
	}
	if !reflect.DeepEqual(pageRoute["access"], wantAccess) {
		t.Fatalf("route access = %#v, want %#v", pageRoute["access"], wantAccess)
	}

	var findNav func([]map[string]any) map[string]any
	findNav = func(items []map[string]any) map[string]any {
		for _, item := range items {
			if item["path"] == "/audit-dashboard" {
				return item
			}
			if children, ok := item["children"].([]map[string]any); ok {
				if found := findNav(children); found != nil {
					return found
				}
			}
		}
		return nil
	}
	nav, _ := manifest["menu"].([]map[string]any)
	entry := findNav(nav)
	if entry == nil {
		t.Fatalf("navigation entry for /audit-dashboard not found in %#v", nav)
	}
	if !reflect.DeepEqual(entry["access"], wantAccess) {
		t.Fatalf("navigation access = %#v, want %#v", entry["access"], wantAccess)
	}
}
