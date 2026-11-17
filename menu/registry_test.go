package menu

import "testing"

func TestVisibleFiltersRoutePermissionsAndEmptyDirectories(t *testing.T) {
	registry := NewRegistry()
	err := registry.Add(
		Dir("shop", "Shop").Sort(20).Children(
			Page("shop.order.list", "Orders"),
		),
		Page("dashboard", "Dashboard").Sort(1),
	)
	if err != nil {
		t.Fatal(err)
	}

	visible := registry.VisibleForRoutes(
		map[string]struct{}{"shop.order.list": {}},
		func(permission string) bool { return permission == "shop.order.list" },
	)
	if len(visible) != 2 || visible[0].Alias != "dashboard" || visible[1].Alias != "shop" {
		t.Fatalf("visible menu order = %#v", visible)
	}
	withoutShop := registry.VisibleForRoutes(map[string]struct{}{"shop.order.list": {}}, func(string) bool { return false })
	if len(withoutShop) != 1 || withoutShop[0].Alias != "dashboard" {
		t.Fatalf("menu with empty directory = %#v", withoutShop)
	}
}

func TestVisibleForRoutesSupportsArbitraryNesting(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Add(Dir("level-1", "Level One").Children(
		Dir("level-2", "Level Two").Children(
			Dir("level-3", "Level Three").Children(
				Page("system.user.list", "Users"),
			),
		),
	)); err != nil {
		t.Fatal(err)
	}

	var checked []string
	visible := registry.VisibleForRoutes(map[string]struct{}{"system.user.list": {}}, func(permission string) bool {
		checked = append(checked, permission)
		return permission == "system.user.list"
	})
	if len(visible) != 1 || visible[0].ChildItems[0].ChildItems[0].ChildItems[0].Alias != "system.user.list" {
		t.Fatalf("nested visible menus = %#v", visible)
	}
	if len(checked) != 1 || checked[0] != "system.user.list" {
		t.Fatalf("permission checks = %v, want exact route alias", checked)
	}
}

func TestAddRejectsDuplicatesWithoutPartialMutation(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Add(Dir("shop", "Shop").Children(Page("shop.order", "Orders"))); err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(Page("reports", "Reports"), Page("shop.order", "Duplicate")); err == nil {
		t.Fatal("Add accepted a duplicate menu name")
	}
	if got := len(registry.Items()); got != 1 {
		t.Fatalf("registry contains %d roots after rejected add, want 1", got)
	}
}

func TestItemsReturnsDeepCopy(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Add(Dir("shop", "Shop").Children(Page("shop.order", "Orders"))); err != nil {
		t.Fatal(err)
	}
	items := registry.Items()
	items[0].Title = "changed"
	items[0].ChildItems[0].Title = "changed"

	stored := registry.Items()
	if stored[0].Title != "Shop" || stored[0].ChildItems[0].Title != "Orders" {
		t.Fatalf("registry changed through returned copy: %#v", stored)
	}
}
