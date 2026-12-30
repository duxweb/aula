package pluginsdk

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/duxweb/aula"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
)

func TestDelegatedSDKEventAndTool(t *testing.T) {
	const permission = "sample.view"
	app := aula.New()
	kit := app.Kit()
	sdk := &server{app: app, host: &wire.Client{BoundDelegation: true}}
	var seen aula.Caller
	observe := func(ctx context.Context) bool {
		var ok bool
		seen, ok = aula.CallerFrom(ctx)
		if !ok || wire.CaptureContext(ctx, nil).Delegation != "dispatch" {
			t.Fatal("lost caller or callback binding")
		}
		return kit.ReportAllowed(ctx, permission)
	}
	kit.Events().On("sample.visible", func(ctx context.Context, e *event.EventOf[*bool]) error { *e.Payload = observe(ctx); return nil }, event.ListenerName("visible"))
	if err := kit.RegisterTool(tool.Define[struct{}, bool]{Name: "sample.visible", Description: "Check visibility", Permission: permission, Handler: func(ctx context.Context, _ struct{}) (bool, error) { return observe(ctx), nil }}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	for _, tc := range []struct {
		name  string
		perms []string
		want  bool
	}{{"inherit", nil, true}, {"empty", []string{}, false}, {"match", []string{permission}, true}, {"different", []string{"other"}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			caller := wire.Caller{Kind: aula.CallerAdmin, UID: "7", TenantID: "north", SessionID: "chat", AssistantID: 2, Permissions: tc.perms}
			identity := wire.ContextData{Delegation: "dispatch", Caller: &caller, Auth: &auth.Info{Data: map[string]any{"id": 7, "permissions": []string{permission}}}}
			for method, body := range map[string]any{"event": wire.EventCall{Name: "sample.visible", Listener: "visible", Payload: json.RawMessage(`false`)}, "tool": wire.ToolCall{Name: "sample.visible", Input: json.RawMessage(`{}`)}} {
				raw, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(wire.Request{Method: method, Data: raw, Context: &identity})
				if err != nil {
					t.Fatal(err)
				}
				var request wire.Request
				if err := json.Unmarshal(encoded, &request); err != nil {
					t.Fatal(err)
				}
				result, err := sdk.Call(t.Context(), request)
				var allowed bool
				if err != nil || json.Unmarshal(result, &allowed) != nil || allowed != tc.want || !reflect.DeepEqual(seen, aula.Caller(caller)) {
					t.Fatalf("%s: allowed=%s caller=%#v err=%v", method, result, seen, err)
				}
			}
		})
	}
}

func TestDelegatedSDKLegacyHost(t *testing.T) {
	app := aula.New()
	kit := app.Kit()
	sdk := &server{app: app, host: &wire.Client{}}
	const perm = "sample.view"
	identity := &auth.Info{Data: map[string]any{"id": 7, "permissions": []string{perm}}}
	kit.Events().On("sample.visible", func(ctx context.Context, e *event.EventOf[*bool]) error {
		*e.Payload = kit.ReportAllowed(ctx, perm)
		return nil
	}, event.ListenerName("visible"))
	if err := kit.RegisterTool(tool.Define[struct{}, bool]{Name: "sample.visible", Description: "Check visibility", Permission: perm, Handler: func(ctx context.Context, _ struct{}) (bool, error) { return kit.ReportAllowed(ctx, perm), nil }}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	for _, tc := range []struct {
		method  string
		body    any
		allowed bool
	}{
		{"event", wire.EventCall{Name: "sample.visible", Listener: "visible", Payload: json.RawMessage(`false`), Auth: identity}, true},
		{"tool", wire.ToolCall{Name: "sample.visible", Input: json.RawMessage(`{}`), Auth: identity}, true},
		{"tool", wire.ToolCall{Name: "sample.visible", Input: json.RawMessage(`{}`), Auth: identity, Caller: &wire.Caller{Kind: aula.CallerAdmin, UID: "7", Permissions: []string{}}}, false},
	} {
		data, err := json.Marshal(tc.body)
		if err != nil {
			t.Fatal(err)
		}
		result, err := sdk.Call(t.Context(), wire.Request{Method: tc.method, Context: &wire.ContextData{Auth: identity}, Data: data})
		if tc.allowed {
			if err != nil || string(result) != "true" {
				t.Fatalf("ordinary legacy %s = %s, %v", tc.method, result, err)
			}
		} else if err == nil {
			t.Fatal("unbound delegated legacy tool was accepted")
		}
	}
}
