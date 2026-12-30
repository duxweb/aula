package aula_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/duxweb/aula"
)

func TestAssistantMentionsEventCollectionAndManifest(t *testing.T) {
	app := aula.New()
	app.Module(&testModule{name: "users", register: func(_ context.Context, kit *aula.Kit) error {
		if err := kit.AddAssistantMention(aula.AssistantMention{}); err == nil {
			t.Fatal("expected error when value is empty")
		}
		if err := kit.AddAssistantMention(aula.AssistantMention{Value: "empty"}); err == nil {
			t.Fatal("expected error when neither source nor options is provided")
		}
		if err := kit.AddAssistantMention(aula.AssistantMention{
			Value:      "users",
			Label:      "Users",
			LabelKey:   "member.users",
			Icon:       "users",
			Sort:       20,
			Permission: "member.user.list",
			Source: &aula.AssistantMentionSource{
				Resource:         "member/users",
				LabelField:       "nickname",
				ValueField:       "id",
				DescriptionField: "email",
				SearchField:      "q",
				PageSize:         20,
			},
		}); err != nil {
			return err
		}
		return kit.AddAssistantMention(aula.AssistantMention{
			Value: "tags",
			Label: "Tags",
			Sort:  10,
			Options: []aula.AssistantMentionOption{
				{Value: "vip", Label: "VIP", Description: "Priority members"},
			},
		})
	}})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	// Reader with member.user.list sees both tabs sorted by Sort (tags first, then users).
	all, err := app.Kit().CollectAssistantMentions(context.Background(), func(perm string) bool {
		return perm == "member.user.list"
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Value != "tags" || all[1].Value != "users" {
		t.Fatalf("unexpected collected mentions: %+v", all)
	}
	manifest := aula.AssistantMentionsManifest(all)
	types, ok := manifest["types"].([]map[string]any)
	if !ok || len(types) != 2 {
		t.Fatalf("unexpected manifest types: %#v", manifest["types"])
	}
	if types[0]["label"] != "Tags" || types[1]["label"] != "member.users" || types[1]["icon"] != "users" {
		t.Fatalf("unexpected type entries: %#v", types)
	}
	sources, ok := manifest["sources"].(map[string]any)
	if !ok {
		t.Fatalf("expected sources map, got %#v", manifest["sources"])
	}
	wantUserSource := map[string]any{
		"resource":         "member/users",
		"labelField":       "nickname",
		"valueField":       "id",
		"descriptionField": "email",
		"searchField":      "q",
		"pageSize":         20,
	}
	if !reflect.DeepEqual(sources["users"], wantUserSource) {
		t.Fatalf("users source = %#v, want %#v", sources["users"], wantUserSource)
	}
	options, ok := manifest["options"].([]map[string]any)
	if !ok || len(options) != 1 || options[0]["type"] != "tags" || options[0]["value"] != "vip" {
		t.Fatalf("unexpected options: %#v", manifest["options"])
	}

	// Reader without member.user.list only sees public tags tab.
	limited, err := app.Kit().CollectAssistantMentions(context.Background(), func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 1 || limited[0].Value != "tags" {
		t.Fatalf("expected permission-filtered mentions, got %+v", limited)
	}
	if aula.AssistantMentionsManifest(nil) != nil {
		t.Fatal("expected nil manifest for empty mentions")
	}
}
