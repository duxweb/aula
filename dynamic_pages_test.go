package aula

import (
	"context"
	"testing"

	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/auth"
)

func TestDynamicPagesManifestMountingPermissionAndValidation(t *testing.T) {
	kit := newKit()
	scoped := kit.forModule("custom")
	scoped.AddDynamicPages("custom.dynamic", func(context.Context) ([]DynamicPage, error) {
		return []DynamicPage{
			{
				Name:       "custom.spec.list",
				Path:       "/custom/items",
				Title:      "Items",
				Icon:       "list",
				SpecURL:    "/api/admin/custom/specs/items.json?route=1",
				Permission: "custom.item.list",
				InMenu:     true,
				MenuParent: "custom.group",
				MenuSort:   10,
			},
			{
				Name:       "custom.mod.hidden",
				Path:       "/custom/hidden",
				Title:      "Hidden Route",
				ModuleURL:  "/admin/assets/custom/pages/view.js",
				Permission: "custom.item.list",
				InMenu:     false,
			},
			{
				Name:       "custom.forbidden",
				Path:       "/custom/secret",
				Title:      "Secret",
				SpecURL:    "/api/admin/custom/secret.json",
				Permission: "custom.secret.view",
				InMenu:     true,
			},
			// Unsafe items must be silently rejected.
			{Name: "bad.external", Path: "/custom/ext", SpecURL: "https://evil.example/x.json"},
			{Name: "bad.traversal", Path: "/custom/../etc", SpecURL: "/api/admin/x.json"},
			{Name: "bad.dual", Path: "/custom/dual", SpecURL: "/a.json", ModuleURL: "/b.js"},
			{Name: "", Path: "/custom/noname", SpecURL: "/a.json"},
		}, nil
	})

	ctx := auth.WithInfo(context.Background(), &auth.Info{
		Data: map[string]any{"id": 1, "permissions": []string{"custom.item.list"}},
	})
	nodes := []*menu.Node{{Kind: menu.Group, PresetKey: "custom.group", Source: "custom"}}
	pages := map[string]menu.PageRoute{}
	perms := map[string]string{}
	can := func(perm string) bool { return perm == "custom.item.list" }

	outNodes, outRoutes := kit.manifestPublished(ctx, nodes, nil, pages, perms, can)
	if len(outRoutes) != 2 {
		t.Fatalf("expected 2 allowed safe routes, got %d: %#v", len(outRoutes), outRoutes)
	}
	if _, ok := pages["custom.spec.list"]; !ok {
		t.Fatal("expected custom.spec.list in pages")
	}
	if _, ok := pages["custom.mod.hidden"]; !ok {
		t.Fatal("expected custom.mod.hidden in pages")
	}
	if pages["custom.spec.list"].Owner != "custom" {
		t.Fatalf("owner = %q, want custom", pages["custom.spec.list"].Owner)
	}
	if _, ok := pages["custom.forbidden"]; ok {
		t.Fatal("forbidden page should not be mounted")
	}
	if len(outNodes) != 1 || len(outNodes[0].Children) != 1 || outNodes[0].Children[0].Route != "custom.spec.list" {
		t.Fatalf("unexpected menu tree: %#v", outNodes)
	}
}
