package menu

import "testing"

func TestItemsAreSortedAndNested(t *testing.T) {
	registry := NewRegistry()
	err := registry.Add(
		Dir("shop", "Shop").Sort(20).Children(
			Dir("shop.sales", "Sales").Children(Preset("shop.order.list")),
		),
		Preset("dashboard").Sort(1),
	)
	if err != nil {
		t.Fatal(err)
	}
	items := registry.Items()
	if len(items) != 2 || items[0].Alias != "dashboard" || items[1].Alias != "shop" {
		t.Fatalf("menu order = %#v", items)
	}
	if items[1].ChildItems[0].ChildItems[0].Alias != "shop.order.list" {
		t.Fatalf("nested presets = %#v", items[1])
	}
}

func TestParentPlacesAnItemInADirectoryAtAnyDepth(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Add(Dir("shop", "Shop").Children(Dir("shop.sales", "Sales"))); err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(Preset("shop.order.list").Parent("shop.sales"), Preset("shop.home")); err != nil {
		t.Fatal(err)
	}
	trail := registry.Trail("shop.order.list")
	if len(trail) != 3 || trail[0].Alias != "shop" || trail[1].Alias != "shop.sales" || trail[2].Alias != "shop.order.list" {
		t.Fatalf("trail = %#v", trail)
	}
	if registry.Trail("missing") != nil {
		t.Fatal("an unregistered alias has a trail")
	}
	if got := len(registry.Items()); got != 2 {
		t.Fatalf("registry contains %d roots, want the directory and the unparented preset", got)
	}
}

func TestAddRejectsInvalidEntriesWithoutPartialMutation(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Add(Dir("shop", "Shop").Children(Preset("shop.order.list"))); err != nil {
		t.Fatal(err)
	}
	for name, items := range map[string][]*Item{
		"duplicate":        {Preset("reports"), Preset("shop.order.list")},
		"missing parent":   {Preset("reports"), Preset("stock").Parent("warehouse")},
		"preset as parent": {Preset("stock").Parent("shop.order.list")},
		"preset children":  {Preset("stock").Children(Preset("stock.item"))},
		"nil":              {nil},
	} {
		if err := registry.Add(items...); err == nil {
			t.Errorf("Add accepted %s", name)
		}
	}
	if items := registry.Items(); len(items) != 1 || len(items[0].ChildItems) != 1 {
		t.Fatalf("a rejected add changed the registry: %#v", items)
	}
}

func TestItemsReturnsDeepCopy(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Add(Dir("shop", "Shop").Children(Preset("shop.order.list"))); err != nil {
		t.Fatal(err)
	}
	items := registry.Items()
	items[0].Title = "changed"
	items[0].ChildItems[0].Alias = "changed"

	stored := registry.Items()
	if stored[0].Title != "Shop" || stored[0].ChildItems[0].Alias != "shop.order.list" {
		t.Fatalf("registry changed through returned copy: %#v", stored)
	}
}

func TestRemoveModuleDropsItsEntriesAtAnyDepth(t *testing.T) {
	registry := NewRegistry()
	plugin := Preset("plugin.report.list")
	plugin.ModuleName = "plugin"
	if err := registry.Add(Dir("shop", "Shop").Children(plugin, Preset("shop.order.list"))); err != nil {
		t.Fatal(err)
	}
	registry.RemoveModule("plugin")
	items := registry.Items()
	if len(items[0].ChildItems) != 1 || items[0].ChildItems[0].Alias != "shop.order.list" {
		t.Fatalf("items after removal = %#v", items[0].ChildItems)
	}
}

func TestNodesInheritTitlesUntilAnAdministratorSetsOne(t *testing.T) {
	nodes := FromItems([]*Item{Dir("shop", "Shop").Children(Preset("shop.order.list").Sort(3))})
	if len(nodes) != 1 || nodes[0].Kind != Group || nodes[0].PresetKey != "shop" || nodes[0].Name() != "shop" {
		t.Fatalf("group node = %#v", nodes[0])
	}
	route := nodes[0].Children[0]
	if route.Kind != Route || route.Name() != "shop.order.list" || route.Sort != 3 {
		t.Fatalf("route node = %#v", route)
	}
	if _, custom := route.Title("zh-CN"); custom || route.AnyTitle() != "" {
		t.Fatal("a seeded node has a title of its own")
	}
	custom := &Node{ID: 7, Kind: Link, Titles: map[string]string{"zh-CN": "文档", "fr-FR": "Docs", "de-DE": " "}}
	if title, ok := custom.Title("zh-CN"); !ok || title != "文档" {
		t.Fatalf("title for the entered locale = %q", title)
	}
	if _, ok := custom.Title("en-US"); ok {
		t.Fatal("a locale without a title reports one")
	}
	if custom.AnyTitle() != "Docs" || custom.Name() != "menu.7" {
		t.Fatalf("fallback title = %q, name = %q", custom.AnyTitle(), custom.Name())
	}
	custom.Titles["en-US"] = "Documentation"
	if custom.AnyTitle() != "Documentation" {
		t.Fatal("English is not preferred among other locales")
	}
}

func TestPageRegistryValidatesRoutes(t *testing.T) {
	registry := NewPageRegistry()
	if err := registry.Add(PageRoute{Name: "shop.order.list", Path: "/shop/orders", Page: "pages/orders.json", Owner: "shop"}); err != nil {
		t.Fatal(err)
	}
	for name, page := range map[string]PageRoute{
		"duplicate name": {Name: "shop.order.list", Path: "/other", Page: "pages/other.json"},
		"duplicate path": {Name: "shop.order.copy", Path: "/shop/orders", Page: "pages/other.json"},
		"relative path":  {Name: "shop.stock.list", Path: "stock", Page: "pages/stock.json"},
		"no source":      {Name: "shop.stock.list", Path: "/stock"},
		"two sources":    {Name: "shop.stock.list", Path: "/stock", Page: "pages/stock.json", Module: "pages/stock.js"},
		"outside assets": {Name: "shop.stock.list", Path: "/stock", Page: "../stock.json"},
	} {
		if err := registry.Add(page); err == nil {
			t.Errorf("Add accepted a page route with %s", name)
		}
	}
	if err := registry.Add(PageRoute{Name: "shop.order.edit", Path: "/shop/orders/{id}/edit", Module: "pages/edit.js", Owner: "shop"}); err != nil {
		t.Fatal(err)
	}
	edit, ok := registry.Get("shop.order.edit")
	if !ok || !edit.HasParams() || len(registry.List()) != 2 {
		t.Fatalf("registered pages = %#v", registry.List())
	}
	registry.RemoveModule("shop")
	if len(registry.List()) != 0 {
		t.Fatal("a removed module left page routes behind")
	}
}

func TestFrontendPathAndRegistryConflicts(t *testing.T) {
	for _, tc := range []struct {
		path, want string
		params     bool
	}{
		{"/teams/{team}/items/{id}/edit", "/teams/:team/items/:id/edit", true},
		{"/teams/:team/items/:id/edit", "/teams/:team/items/:id/edit", true},
		{"/docs/*", "/docs/*", true},
		{"/docs/version:1", "/docs/version:1", false},
		{"/literal{x}", "/literal{x}", false},
	} {
		page := PageRoute{Path: tc.path}
		if got := page.FrontendPath(); got != tc.want || page.HasParams() != tc.params {
			t.Errorf("%q: frontend path = %q, params = %t", tc.path, got, page.HasParams())
		}
	}
	reg := NewPageRegistry()
	base := PageRoute{Name: "show", Path: "/items/{id}", Page: "show.json"}
	static := PageRoute{Name: "new", Path: "/items/new", Page: "new.json"}
	if err := reg.Add(base, static); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/items/:id", "/items/{slug}", "/ITEMS/:other/"} {
		if err := reg.Add(PageRoute{Name: "another", Path: "/another", Page: "a.json"}, PageRoute{Name: "conflict", Path: path, Page: "b.json"}); err == nil || len(reg.List()) != 2 {
			t.Fatalf("non-atomic or missing conflict for %s: %v, %v", path, err, reg.List())
		}
	}
	if err := reg.Add(PageRoute{Name: "setup", Path: "/items/:id", Page: "i.json", Owner: "install"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := reg.Get(base.Name); got != base {
		t.Fatalf("modified declaration: %+v", got)
	}
	reg.Remove(base)
	if _, ok := reg.Get(base.Name); ok {
		t.Fatal("exact removal failed")
	}
}

func TestMenuIndexSurvivesFailedAddAndSubtreeRemoval(t *testing.T) {
	var r Registry
	root := Dir("root", "Root")
	if err := r.AddModuleTo("host", "", root); err != nil {
		t.Fatal(err)
	}
	cycle := Dir("cycle", "Cycle")
	cycle.Children(cycle)
	if err := r.AddModuleTo("plugin", "root", Preset("first"), cycle); err == nil {
		t.Fatal("accepted cyclic declaration")
	}
	for _, alias := range []string{"first", "cycle"} {
		if _, ok := r.Lookup(alias); ok {
			t.Fatalf("partially registered %q", alias)
		}
	}
	for _, remove := range []func(){func() { r.Remove("root") }, func() { r.RemoveModule("host") }} {
		if _, ok := r.Lookup("root"); !ok {
			if err := r.AddModuleTo("host", "", root); err != nil {
				t.Fatal(err)
			}
		}
		if err := r.AddModuleTo("plugin", "root", Dir("child", "Child").Children(Preset("leaf"))); err != nil {
			t.Fatal(err)
		}
		trail := r.Trail("leaf")
		if len(trail) != 3 || trail[2].ModuleName != "plugin" || len(trail[0].ChildItems) != 0 {
			t.Fatalf("trail = %v", trail)
		}
		trail[0].Alias = "edited"
		remove()
		for _, alias := range []string{"root", "child", "leaf"} {
			if r.Trail(alias) != nil {
				t.Fatalf("removed alias %q remained indexed", alias)
			}
		}
	}
}
