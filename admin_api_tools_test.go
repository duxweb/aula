package aula_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

func TestAdminAPIToolsDiscoveryAndExecution(t *testing.T) {
	ctx := context.Background()
	app := aula.New()
	defer app.Runa().Shutdown(ctx)

	app.Kit().Auth().Permission(auth.PermissionFunc(func(_ any, info *auth.Info, id string) error {
		if info == nil {
			return auth.ErrNoCredentials{}
		}
		if role, _ := info.Data["role"].(string); role == "super" {
			return nil
		}
		if perms, ok := info.Data["perms"].([]string); ok {
			for _, p := range perms {
				if p == id {
					return nil
				}
			}
		}
		return http.ErrNoCookie
	}))

	type updateItemInput struct {
		ID   string `param:"id"`
		Name string `json:"name"`
	}
	var storedName = "alpha"

	app.Kit().Admin().Get("/demo/items", func(c *route.Context) error {
		return c.JSON(map[string]any{"items": []map[string]any{{"id": "1", "name": storedName}}, "q": c.Request().URL.Query().Get("q")})
	}).Name("demo.item.list").Summary("List demo items")

	app.Kit().Admin().Put("/demo/items/{id}", func(c *route.Context) error {
		in, err := c.Input[updateItemInput]()
		if err != nil {
			return err
		}
		if strings.TrimSpace(in.Name) == "" {
			return c.Status(http.StatusUnprocessableEntity).JSON(map[string]any{"code": 422, "message": "name is required"})
		}
		storedName = in.Name
		return c.JSON(map[string]any{"id": in.ID, "name": storedName})
	}).Name("demo.item.edit").Summary("Update demo item").Schema(route.TypedSchema[updateItemInput, map[string]any]())

	app.Kit().Admin().Delete("/demo/items/{id}", func(c *route.Context) error {
		return c.JSON(map[string]any{"deleted": c.Param[string]("id")})
	}).Name("demo.item.delete").Summary("Delete demo item")

	app.Kit().Admin().Post("/ai/chat", func(c *route.Context) error {
		return c.JSON(map[string]any{"ok": true})
	}).Name("ai.assistant.chat").Summary("Chat")

	app.Kit().Admin().Get("/demo/public", func(c *route.Context) error {
		return c.JSON(map[string]any{"public": true})
	}).Name("demo.public.show").SkipAuth().SkipPermission()

	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}

	listTool, err := app.Kit().Tools().Get("admin.api.list")
	if err != nil {
		t.Fatalf("expected admin.api.list tool: %v", err)
	}
	getTool, err := app.Kit().Tools().Get("admin.api.get")
	if err != nil {
		t.Fatalf("expected admin.api.get tool: %v", err)
	}
	writeTool, err := app.Kit().Tools().Get("admin.api.write")
	if err != nil {
		t.Fatalf("expected admin.api.write tool: %v", err)
	}
	deleteTool, err := app.Kit().Tools().Get("admin.api.delete")
	if err != nil {
		t.Fatalf("expected admin.api.delete tool: %v", err)
	}

	if meta := app.Kit().ToolMeta("admin.api.list"); meta.Audience != aula.ToolAudienceAdmin {
		t.Fatalf("expected admin audience, got %q", meta.Audience)
	}

	// Unauthenticated and user-caller contexts must be rejected.
	if _, err := listTool.Invoke(ctx, json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected unauthenticated admin.api.list to fail")
	}
	viewerInfo := &auth.Info{Name: "default", Data: core.Map{"id": "2", "role": "viewer", "perms": []string{"demo.item.list"}}}
	userCtx := aula.WithCaller(auth.WithInfo(ctx, viewerInfo), aula.Caller{Kind: aula.CallerUser, UID: "u1"})
	if _, err := listTool.Invoke(userCtx, json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected CallerUser admin.api.list to fail")
	}

	// Viewer only sees permitted demo.item.list, never demo.item.edit/delete, /ai/chat, /events, or SkipAuth routes.
	viewerCtx := aula.WithCaller(auth.WithInfo(ctx, viewerInfo), aula.Caller{Kind: aula.CallerAdmin, UID: "2"})
	rawList, err := listTool.Invoke(viewerCtx, json.RawMessage(`{"prefix":"/api/admin/demo"}`))
	if err != nil {
		t.Fatalf("viewer list failed: %v", err)
	}
	var listOut aula.AdminAPIListOutput
	if err := json.Unmarshal(rawList, &listOut); err != nil {
		t.Fatal(err)
	}
	if listOut.Total != 1 || listOut.Endpoints[0].Name != "demo.item.list" {
		t.Fatalf("unexpected viewer endpoints: %+v", listOut)
	}

	// Blocked paths never appear in admin.api.list even for superadmin.
	superInfo := &auth.Info{Name: "default", Data: core.Map{"id": "1", "role": "super"}}
	superCtx := aula.WithCaller(auth.WithInfo(ctx, superInfo), aula.Caller{Kind: aula.CallerAdmin, UID: "1"})
	allRaw, err := listTool.Invoke(superCtx, json.RawMessage(`{"limit":200}`))
	if err != nil {
		t.Fatalf("super list failed: %v", err)
	}
	if strings.Contains(string(allRaw), "/api/admin/ai/chat") || strings.Contains(string(allRaw), "/api/admin/events") || strings.Contains(string(allRaw), "/api/admin/demo/public") {
		t.Fatalf("blocked or SkipAuth endpoints leaked into admin.api.list: %s", string(allRaw))
	}

	// Filtered query includes schema metadata.
	editListRaw, err := listTool.Invoke(superCtx, json.RawMessage(`{"keyword":"Update demo","method":"PUT"}`))
	if err != nil {
		t.Fatalf("edit list failed: %v", err)
	}
	var editList aula.AdminAPIListOutput
	if err := json.Unmarshal(editListRaw, &editList); err != nil {
		t.Fatal(err)
	}
	if editList.Total != 1 || editList.Endpoints[0].RequestBody == nil {
		t.Fatalf("expected PUT demo endpoint with request_body schema, got %+v", editList)
	}

	// GET succeeds for viewer with query parameters.
	getRaw, err := getTool.Invoke(viewerCtx, json.RawMessage(`{"path":"/api/admin/demo/items","query":{"q":"hello"}}`))
	if err != nil {
		t.Fatalf("viewer get failed: %v", err)
	}
	if !strings.Contains(string(getRaw), `"alpha"`) || !strings.Contains(string(getRaw), `"hello"`) {
		t.Fatalf("unexpected get output: %s", string(getRaw))
	}

	// Viewer cannot PUT or DELETE (RBAC 403 -> error).
	if _, err := writeTool.Invoke(viewerCtx, json.RawMessage(`{"method":"PUT","path":"/api/admin/demo/items/1","body":{"name":"hacked"}}`)); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected 403 error for viewer PUT, got %v", err)
	}
	if _, err := deleteTool.Invoke(viewerCtx, json.RawMessage(`{"path":"/api/admin/demo/items/1"}`)); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected 403 error for viewer DELETE, got %v", err)
	}

	// Path traversal, non-admin prefix, blocked endpoints, and wrong methods are rejected.
	for _, bad := range []string{
		`{"path":"/api/v1/models"}`,
		`{"path":"/api/admin/../api/v1/models"}`,
		`{"path":"/api/admin/events"}`,
		`{"path":"http://example.com/api/admin/demo/items"}`,
	} {
		if _, err := getTool.Invoke(superCtx, json.RawMessage(bad)); err == nil {
			t.Fatalf("expected error for bad GET input %s", bad)
		}
	}
	if _, err := writeTool.Invoke(superCtx, json.RawMessage(`{"method":"POST","path":"/api/admin/ai/chat","body":{}}`)); err == nil {
		t.Fatal("expected /api/admin/ai/chat to be blocked")
	}

	// Validation error (422) returns structured JSON so the model can self-correct.
	valRaw, err := writeTool.Invoke(superCtx, json.RawMessage(`{"method":"PUT","path":"/api/admin/demo/items/1","body":{"name":""}}`))
	if err != nil {
		t.Fatalf("expected 422 to return structured response, got error: %v", err)
	}
	var valOut aula.AdminAPIResponse
	if err := json.Unmarshal(valRaw, &valOut); err != nil {
		t.Fatal(err)
	}
	if valOut.OK || valOut.Status != http.StatusUnprocessableEntity {
		t.Fatalf("expected status 422 ok=false, got %+v", valOut)
	}

	// Superadmin PUT and DELETE succeed end-to-end.
	putRaw, err := writeTool.Invoke(superCtx, json.RawMessage(`{"method":"PUT","path":"/api/admin/demo/items/1","body":{"name":"beta"}}`))
	if err != nil {
		t.Fatalf("super PUT failed: %v", err)
	}
	if !strings.Contains(string(putRaw), `"beta"`) || storedName != "beta" {
		t.Fatalf("expected storedName=beta, got %q (%s)", storedName, string(putRaw))
	}
	delRaw, err := deleteTool.Invoke(superCtx, json.RawMessage(`{"path":"/api/admin/demo/items/1"}`))
	if err != nil {
		t.Fatalf("super DELETE failed: %v", err)
	}
	if !strings.Contains(string(delRaw), `"deleted":"1"`) {
		t.Fatalf("unexpected DELETE output: %s", string(delRaw))
	}
}

func TestAdminAPIToolsHardening(t *testing.T) {
	ctx := context.Background()
	app := aula.New()
	defer app.Runa().Shutdown(ctx)
	kit := app.Kit()

	kit.Auth().Permission(auth.PermissionFunc(func(_ any, info *auth.Info, _ string) error {
		if info == nil {
			return auth.ErrNoCredentials{}
		}
		return nil
	}))

	var seenLang string
	kit.Admin().Get("/demo/lang", func(ctx *route.Context) error {
		seenLang = ctx.Lang()
		return ctx.JSON(map[string]any{"lang": ctx.Lang()})
	}).Name("demo.lang.show").SkipPermission()
	kit.Admin().Get("/demo/public-health", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"ok": true})
	}).Name("demo.public.health").SkipAuth()
	kit.Admin().Get("/demo/cms/{model}", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"model": ctx.Param[string]("model")})
	}).Name("demo.cms.list").Fallback().SkipPermission()

	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	listTool, _ := kit.Tools().Get("admin.api.list")
	getTool, _ := kit.Tools().Get("admin.api.get")
	writeTool, _ := kit.Tools().Get("admin.api.write")

	superCtx := auth.WithInfo(ctx, &auth.Info{Data: map[string]any{"role": "super"}})
	superCtx = aula.WithLocale(superCtx, "zh-CN")

	// 1. /api/admin/login and /api/admin/logout are blocked.
	if _, err := writeTool.Invoke(superCtx, json.RawMessage(`{"method":"POST","path":"/api/admin/login","body":{}}`)); err == nil {
		t.Fatal("expected /api/admin/login to be blocked")
	}
	if _, err := writeTool.Invoke(superCtx, json.RawMessage(`{"method":"POST","path":"/api/admin/logout","body":{}}`)); err == nil {
		t.Fatal("expected /api/admin/logout to be blocked")
	}

	// 2. SkipAuth routes under /api/admin/ cannot be invoked via dispatchAdminAPI.
	if _, err := getTool.Invoke(superCtx, json.RawMessage(`{"path":"/api/admin/demo/public-health"}`)); err == nil {
		t.Fatal("expected SkipAuth route to be blocked")
	}

	// 3. Fallback routes under /api/admin/ are discoverable by admin.api.list.
	rawList, err := listTool.Invoke(superCtx, json.RawMessage(`{"prefix":"/api/admin/demo/cms"}`))
	if err != nil {
		t.Fatalf("admin.api.list fallback failed: %v", err)
	}
	if !strings.Contains(string(rawList), "/api/admin/demo/cms/{model}") {
		t.Fatalf("expected fallback route in admin.api.list, got %s", string(rawList))
	}

	// 4. LocaleFromContext is forwarded via X-Lang into in-process dispatch.
	if _, err := getTool.Invoke(superCtx, json.RawMessage(`{"path":"/api/admin/demo/lang"}`)); err != nil {
		t.Fatalf("admin.api.get lang failed: %v", err)
	}
	if seenLang == "" {
		t.Fatalf("expected non-empty negotiated lang, got empty")
	}
}
