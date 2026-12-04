package aula_test

import (
	"context"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/ai/tool"
)

func TestCallerContextIsIsolatedAndReadable(t *testing.T) {
	extra := map[string]any{"dept": 7}
	perms := []string{"orders.read"}
	ctx := aula.WithCaller(context.Background(), aula.Caller{
		Kind:        aula.CallerUser,
		UID:         "u_42",
		TenantID:    "t_1",
		AssistantID: 9,
		SessionID:   "sess_1",
		Permissions: perms,
		Extra:       extra,
	})
	// Mutating caller slices/maps after WithCaller must not mutate context state.
	extra["dept"] = 999
	perms[0] = "mutated"

	got, ok := aula.CallerFrom(ctx)
	if !ok {
		t.Fatal("expected caller in context")
	}
	if got.Kind != aula.CallerUser || got.UID != "u_42" || got.TenantID != "t_1" || got.AssistantID != 9 || got.SessionID != "sess_1" {
		t.Fatalf("unexpected caller: %#v", got)
	}
	if got.Extra["dept"] != 7 || got.Permissions[0] != "orders.read" {
		t.Fatalf("caller was mutated externally: %#v", got)
	}
	if aula.CallerUID(ctx) != "u_42" {
		t.Fatalf("CallerUID = %q, want u_42", aula.CallerUID(ctx))
	}
}

func TestRegisterToolAndToolMetaAudience(t *testing.T) {
	app := aula.New()
	kit := app.Kit()

	if err := kit.Tools().Register(tool.Define[struct{}, string]{
		Name:        "legacy.ping",
		Description: "Legacy admin tool",
		Permission:  "legacy.ping",
		Handler:     func(context.Context, struct{}) (string, error) { return "pong", nil },
	}); err != nil {
		t.Fatal(err)
	}
	if err := kit.RegisterTool(tool.Define[struct{}, string]{
		Name:        "order.mine",
		Description: "Read own orders",
		Permission:  "order.mine",
		Handler:     func(ctx context.Context, _ struct{}) (string, error) { return aula.CallerUID(ctx), nil },
	}, aula.ToolMeta{Audience: aula.ToolAudienceUser, Group: "order", Label: "My orders"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.RegisterTool(tool.Define[struct{}, string]{
		Name:        "knowledge.search",
		Description: "Search docs",
		Permission:  "knowledge.search",
		Handler:     func(context.Context, struct{}) (string, error) { return "ok", nil },
	}, aula.ToolMeta{Audience: aula.ToolAudienceBoth, Group: "knowledge"}); err != nil {
		t.Fatal(err)
	}

	legacy := kit.ToolMeta("legacy.ping")
	if legacy.Audience != aula.ToolAudienceAdmin || legacy.Group != "legacy" {
		t.Fatalf("legacy meta = %#v", legacy)
	}
	if !legacy.Audience.Matches("admin") || legacy.Audience.Matches("user") {
		t.Fatalf("legacy audience matching failed")
	}

	order := kit.ToolMeta("order.mine")
	if order.Audience != aula.ToolAudienceUser || order.Group != "order" || order.Label != "My orders" {
		t.Fatalf("order meta = %#v", order)
	}
	if order.Audience.Matches("admin") || !order.Audience.Matches("user") {
		t.Fatalf("user audience matching failed")
	}

	kb := kit.ToolMeta("knowledge.search")
	if !kb.Audience.Matches("admin") || !kb.Audience.Matches("user") {
		t.Fatalf("both audience matching failed")
	}

	list := kit.ListToolMeta()
	if len(list) != 3 {
		t.Fatalf("ListToolMeta len = %d, want 3", len(list))
	}
}
