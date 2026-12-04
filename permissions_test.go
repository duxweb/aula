package aula_test

import (
	"context"
	"net/http/httptest"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/route"
)

func permissionApp(t *testing.T) *aula.App {
	t.Helper()
	noop := func(*route.Context) error { return nil }
	app := aula.New()
	app.Module(&testModule{name: "shop", register: func(_ context.Context, kit *aula.Kit) error {
		if err := kit.Menus().Add(menu.Dir("shop", "Shop").LabelKey("shop.title").Children(
			menu.Dir("shop.sales", "Sales").LabelKey("shop.group.sales").Sort(10),
		)); err != nil {
			return err
		}
		if err := aula.Resource[struct{}](kit, "shop.order", "/orders").Label("Orders", "shop.orders").Parent("shop.sales").Page("pages/orders.json").Register(); err != nil {
			return err
		}
		orders := kit.Admin().Resource("/orders").Name("shop.order")
		orders.Post("refund", "/{id}/refund", noop).Meta("labelKey", "shop.action.refund")
		orders.Post("archive", "/{id}/archive", noop).Summary("Archive an order")
		// Outside every preset group.
		coupons := kit.Admin().Resource("/coupons").Name("shop.coupon")
		coupons.List(noop)
		if err := kit.Permissions().Resource("shop.coupon", "Coupons", "shop.coupons"); err != nil {
			return err
		}
		kit.Admin().Get("/shop/search", noop).Name("shop.search").Meta("module", "shop")
		kit.Admin().Get("/shop/me", noop).Name("shop.profile.show").Meta("module", "shop").SkipPermission()
		return kit.Assets(fstest.MapFS{
			"locales/en-US.json": {Data: []byte(`{"shop.title":"Shop","shop.group.sales":"Sales","shop.orders":"Orders","shop.coupons":"Coupons","shop.action.refund":"Refund"}`)},
			"locales/zh-CN.json": {Data: []byte(`{"shop.title":"商城","shop.group.sales":"销售","shop.orders":"订单","shop.action.refund":"退款"}`)},
		})
	}})
	// A module with no preset group lists its resources directly.
	app.Module(&testModule{name: "blog", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Admin().Resource("/posts").Name("blog.post").List(noop)
		return nil
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	return app
}

func labels(nodes []*aula.PermissionNode) []string {
	result := make([]string, len(nodes))
	for index, node := range nodes {
		result[index] = node.Label
	}
	return result
}

func TestPermissionTreeFollowsPresetGroupsInTheRequestedLanguage(t *testing.T) {
	kit := permissionApp(t).Kit()
	request := httptest.NewRequest("GET", "/", nil)
	request.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	chinese := kit.Translator(route.NewContext(httptest.NewRecorder(), request, nil, nil))
	tree := kit.Permissions().TreeFor(chinese)
	if got := labels(tree); !reflect.DeepEqual(got, []string{"商城", "blog"}) {
		t.Fatalf("modules = %v", got)
	}
	shop := tree[0]
	if shop.Value != "@module:shop" || !reflect.DeepEqual(labels(shop.Children), []string{"销售", "其他"}) {
		t.Fatalf("shop groups = %v (%s)", labels(shop.Children), shop.Value)
	}
	orders := shop.Children[0].Children[0]
	if orders.Label != "订单" || orders.Value != "@resource:shop:shop.order" {
		t.Fatalf("resource = %#v", orders)
	}
	// Standard actions first, in a fixed order, then custom ones: a declared
	// key is translated, and a route without one falls back to its summary.
	if got := labels(orders.Children); !reflect.DeepEqual(got, []string{"查看列表", "查看详情", "新建", "编辑", "删除", "Archive an order", "退款"}) {
		t.Fatalf("order actions = %v", got)
	}
	if orders.Children[0].Value != "shop.order.list" {
		t.Fatalf("leaf value = %q, want the route name", orders.Children[0].Value)
	}
	// A missing translation shows the declared English text, never the key.
	other := shop.Children[1].Children
	if got := labels(other); !reflect.DeepEqual(got, []string{"Coupons", "shop.search"}) {
		t.Fatalf("ungrouped resources = %v", got)
	}
	if search := other[1].Children; len(search) != 1 || search[0].Value != "shop.search" || search[0].Label != "访问" {
		t.Fatalf("a route without a resource segment = %#v", search)
	}
	if blog := tree[1].Children; len(blog) != 1 || blog[0].Value != "@resource:blog:blog.post" {
		t.Fatalf("a module without groups = %#v", blog)
	}

	english := kit.Permissions().TreeFor(kit.TranslatorFor("en-US"))
	if got := labels(english[0].Children[0].Children[0].Children); !reflect.DeepEqual(got, []string{"View list", "View details", "Create", "Edit", "Delete", "Archive an order", "Refund"}) {
		t.Fatalf("English actions = %v", got)
	}
	for _, permission := range kit.Permissions().List() {
		if permission.Name == "shop.profile.show" {
			t.Fatal("a route that skips permission checks is offered as a permission")
		}
	}
}

func TestPermissionsNormalizeAddsListAndDropsUnknownNames(t *testing.T) {
	permissions := permissionApp(t).Kit().Permissions()
	got := permissions.Normalize([]string{"shop.order.edit", "shop.order.edit", "plugin.removed.list", "@module:shop", "shop.search", "shop.coupon.list"})
	if want := []string{"shop.order.list", "shop.order.edit", "shop.search", "shop.coupon.list"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized = %v, want %v", got, want)
	}
	actions := permissions.Actions("shop.order.list", func(_, fallback string) string { return fallback })
	if len(actions) != 7 || actions[0].Name != "shop.order.list" || actions[6].Name != "shop.order.refund" || actions[6].Action != "refund" {
		t.Fatalf("actions of a route's resource = %#v", actions)
	}
	if len(permissions.Actions("shop.missing.list", func(_, fallback string) string { return fallback })) != 0 {
		t.Fatal("an unknown route has actions")
	}
}

func TestTranslationsAreCachedUntilModulesChange(t *testing.T) {
	kit := aula.New().Kit()
	translate := kit.TranslatorFor("en-US")
	if translate("late.title", "fallback") != "fallback" || translate("", "empty key") != "empty key" {
		t.Fatal("a missing key did not fall back")
	}
	if err := kit.AssetRegistry().Register("late", fstest.MapFS{"locales/en-US.json": {Data: []byte(`{"late.title":"Late"}`)}}); err != nil {
		t.Fatal(err)
	}
	if translate("late.title", "fallback") != "Late" {
		t.Fatal("a module registered after the first lookup is not translated")
	}
	messages, err := kit.AssetRegistry().Messages("en-US")
	if err != nil {
		t.Fatal(err)
	}
	// The caller owns the returned map; changing it must not reach the cache.
	messages["late.title"] = "changed"
	if translate("late.title", "fallback") != "Late" {
		t.Fatal("a caller changed the cached translations")
	}
	kit.AssetRegistry().Unregister("late")
	if translate("late.title", "fallback") != "fallback" {
		t.Fatal("a removed module is still translated")
	}
}
