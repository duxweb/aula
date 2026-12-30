package pluginsdk

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/route"
)

func TestToolRPCPreservesCallerReportPermissions(t *testing.T) {
	const permission = "sample.report.read"
	app := aula.New()
	if err := app.Kit().RegisterTool(tool.Define[struct{}, bool]{
		Name: "sample.report", Description: "Check report visibility", Permission: permission,
		Handler: func(ctx context.Context, _ struct{}) (bool, error) {
			return app.Kit().ReportAllowed(ctx, permission), nil
		},
	}, aula.ToolMeta{}); err != nil {
		t.Fatal(err)
	}
	sdk := &server{app: app}
	for _, tt := range []struct {
		name        string
		permissions []string
		allowed     bool
	}{
		{name: "nil uses administrator permissions", allowed: true},
		{name: "empty denies access", permissions: []string{}},
		{name: "matching permission", permissions: []string{permission}, allowed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(wire.ToolCall{
				Name: "sample.report", Input: json.RawMessage(`{}`),
				Auth:   &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{permission}}},
				Caller: &wire.Caller{Kind: aula.CallerAdmin, UID: "1", Permissions: tt.permissions},
			})
			if err != nil {
				t.Fatal(err)
			}
			result, err := sdk.Call(t.Context(), wire.Request{Method: "tool", Data: data})
			if err != nil {
				t.Fatal(err)
			}
			var allowed bool
			if err := json.Unmarshal(result, &allowed); err != nil || allowed != tt.allowed {
				t.Fatalf("ReportAllowed returned %s, want %t (decode error: %v)", result, tt.allowed, err)
			}
		})
	}
}

type sampleSDKModule struct{}

func (sampleSDKModule) Name() string { return "sample" }
func (sampleSDKModule) Register(_ context.Context, kit *aula.Kit) error {
	kit.Admin().Post("/sample/items", func(ctx *route.Context) error { return nil }).Name("sample.item.create").Meta("module", "sample").Meta(aula.AdminAPIRequireApproval, true)
	kit.Events().OnRaw("sample.changed", func(context.Context, *event.RawEvent) error { return nil })
	return kit.RegisterTool(tool.Define[struct{}, bool]{Name: "sample.save", Description: "Save item", Permission: "sample.item.create", Risk: tool.Write, Handler: func(context.Context, struct{}) (bool, error) { return true, nil }}, aula.ToolMeta{RequireApproval: true})
}

func TestCollectModuleRegistrationFiltersHostRoutesAndListeners(t *testing.T) {
	app := aula.New()
	app.Module(sampleSDKModule{})
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	reg := wire.Registration{Name: "sample", Assets: map[string][]byte{}}
	collectModuleRegistration(app, &reg, "sample")

	if len(reg.Routes) != 1 || reg.Routes[0].Name != "sample.item.create" || !reg.Routes[0].RequireApproval {
		t.Fatalf("filtered routes = %#v", reg.Routes)
	}
	if len(reg.ToolMeta) != 1 || reg.ToolMeta[0].Name != "sample.save" || !reg.ToolMeta[0].RequireApproval {
		t.Fatalf("plugin tool metadata = %+v", reg.ToolMeta)
	}
	for _, routeItem := range reg.Routes {
		if !strings.HasPrefix(routeItem.Name, "sample.") {
			t.Fatalf("unexpected non-plugin route exported: %+v", routeItem)
		}
	}
	for _, listener := range reg.Listeners {
		if listener.Name == aula.RealtimePublish.Name() {
			t.Fatalf("host internal listener %q was exported", listener.Name)
		}
	}
}

func cleanupTestApp(t *testing.T, app *aula.App) {
	t.Helper()
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
}
