package menu

import "testing"

func TestApplyOverridesKeepsHiddenPageRoute(t *testing.T) {
	hidden := true
	items := ApplyOverrides([]*Item{
		Dir("system", "System").Children(Page("system.user.list", "Users").Path("/users").Page("users.json")),
	}, []Override{{Alias: "system.user.list", Hidden: &hidden}})

	if len(items) != 1 || len(items[0].ChildItems) != 1 {
		t.Fatalf("hidden page was removed from the route tree: %#v", items)
	}
	if !items[0].ChildItems[0].HideMenu {
		t.Fatal("hidden override did not mark the menu entry hidden")
	}

	visible := false
	items = ApplyOverrides(items, []Override{{Alias: "system.user.list", Hidden: &visible}})
	if items[0].ChildItems[0].HideMenu {
		t.Fatal("visible override did not restore the menu entry")
	}
}
