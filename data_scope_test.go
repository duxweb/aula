package aula_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/route"
)

type scopedWork struct {
	oro.Model
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	OwnerID      uint64 `json:"owner_id"`
	DepartmentID uint64 `json:"department_id"`
}

func (scopedWork) Define(schema *oro.SchemaBuilder) {
	schema.Table("scope_work")
	schema.Field("Name").String()
	schema.Field("Kind").String()
	schema.Field("OwnerID").UnsignedBigInt().Index()
	schema.Field("DepartmentID").UnsignedBigInt().Index()
}

func TestResourceDataScopeThroughAdminRoutes(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "scopes.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db)
	app.Kit().RouteRegistry().OnError(func(_ *route.Context, err error) error {
		t.Logf("admin route: %v", err)
		return err
	})
	app.Use(&testModule{name: "scope", register: func(_ context.Context, kit *aula.Kit) error {
		kit.Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
			profile := value.(interface{ Request() *http.Request }).Request().Header.Get("X-Test-Profile")
			permissions := []string{"scope.work.list", "scope.work.show", "scope.work.export"}
			if profile != "audit" {
				permissions = append(permissions, "scope.work.create", "scope.work.edit", "scope.work.store", "scope.work.delete")
			}
			return &auth.Info{Data: map[string]any{"profile": profile, "permissions": permissions}}, nil
		}))
		if err := kit.SetDataScopeResolver(func(ctx context.Context, _ string) (aula.DataScopeGrant, error) {
			switch auth.InfoFromContext(ctx).Data["profile"] {
			case "manager":
				return aula.DataScopeGrant{ActorID: 21, DepartmentID: 7, DepartmentIDs: []uint64{8}, Read: aula.ScopeDepartmentTree, Write: aula.ScopeDepartment}, nil
			case "audit":
				return aula.DataScopeGrant{ActorID: 22, Read: aula.ScopeAll, Write: aula.ScopeNone}, nil
			case "unconfigured":
				return aula.DataScopeGrant{ActorID: 23, Read: aula.ScopeNone, Write: aula.ScopeNone}, nil
			case "self-reader":
				return aula.DataScopeGrant{ActorID: 21, DepartmentID: 7, Read: aula.ScopeSelf, Write: aula.ScopeAll}, nil
			default:
				return aula.DataScopeGrant{}, nil
			}
		}); err != nil {
			return err
		}
		if err := kit.Models(scopedWork{}); err != nil {
			return err
		}
		return aula.Resource[scopedWork](kit, "scope.work", "/scope-work").Label("Work", "scope.work").
			DataScope(aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}).Search("Name", "Kind").
			CRUD(func(builder *crud.Builder[scopedWork, *oro.ModelQuery[scopedWork]]) {
				builder.Actions(crud.ListAction, crud.ShowAction, crud.CreateAction, crud.EditAction, crud.StoreAction, crud.DeleteAction).
					Query(func(_ *crud.Context[scopedWork], query *oro.ModelQuery[scopedWork]) (*oro.ModelQuery[scopedWork], error) {
						return query.Where("Kind", "issue").OrWhere("Kind", "request"), nil
					}).Format(func(c *crud.Context[scopedWork], fields *crud.Formatter[scopedWork]) {
					fields.Field("name").To(&c.Model.Name)
					fields.Field("kind").To(&c.Model.Kind)
					fields.Field("owner_id").To(&c.Model.OwnerID)
					fields.Field("department_id").To(&c.Model.DepartmentID).Actions(crud.CreateAction, crud.EditAction, crud.StoreAction)
				}, crud.CreateAction, crud.EditAction, crud.StoreAction).Export[scopedWork](func(_ *crud.Context[scopedWork], row *scopedWork) (scopedWork, error) {
					return *row, nil
				}, func(exporter *crud.Exporter[scopedWork, scopedWork]) error {
					exporter.Field("Name").Title("Name")
					return nil
				})
			}).Register()
	}})
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
	own := &scopedWork{Name: "own", Kind: "issue", OwnerID: 21, DepartmentID: 7}
	peer := &scopedWork{Name: "peer", Kind: "request", OwnerID: 29, DepartmentID: 7}
	child := &scopedWork{Name: "branch", Kind: "request", OwnerID: 31, DepartmentID: 8}
	outside := &scopedWork{Name: "outside", Kind: "issue", OwnerID: 41, DepartmentID: 9}
	for _, row := range []*scopedWork{own, peer, child, outside} {
		if _, err := db.Use[scopedWork]().Create(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	handler := app.Kit().RouteRegistry().Handler()
	do := func(profile, method, suffix, body string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/api/admin/scope-work"+suffix, strings.NewReader(body))
		req.Header.Set("X-Test-Profile", profile)
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s %s: got %d, want %d: %s", profile, method, suffix, res.Code, want, res.Body)
		}
		return res.Body.Bytes()
	}
	detail := func(row *scopedWork) string { return fmt.Sprintf("/%d", row.ID) }
	list := func(profile, suffix string, total int) {
		t.Helper()
		var result struct {
			Data []scopedWork
			Meta struct{ Total int }
		}
		if err := json.Unmarshal(do(profile, "GET", suffix, "", 200), &result); err != nil || result.Meta.Total != total || len(result.Data) != total {
			t.Fatalf("%s %s list: %+v %v", profile, suffix, result, err)
		}
	}
	list("manager", "", 3)
	list("manager", "?keyword=outside", 0)
	list("audit", "", 4)
	list("unconfigured", "", 0)
	list("self-reader", "", 1)
	do("invalid-actor", "GET", "", "", 403)
	do("manager", "GET", detail(child), "", 200)
	do("manager", "GET", detail(outside), "", 404)
	do("manager", "PUT", detail(child), `{"name":"not written"}`, 404)
	do("manager", "PATCH", detail(child), `{}`, 404)
	do("manager", "DELETE", detail(outside), "", 404)
	do("self-reader", "PUT", detail(peer), `{"name":"not written"}`, 404)
	do("audit", "PUT", detail(own), `{"name":"not written"}`, 403)
	do("unconfigured", "POST", "", `{"name":"not created","kind":"issue"}`, 403)
	do("manager", "POST", "", `{"name":"not created","kind":"issue","department_id":8}`, 403)
	do("manager", "PATCH", detail(peer), `{"department_id":8}`, 403)
	do("manager", "PUT", detail(peer), `{"name":"edited peer"}`, 200)
	for _, row := range []*scopedWork{own, peer, child, outside} {
		found, err := db.Use[scopedWork]().Where("ID", row.ID).First(ctx)
		want := row.Name
		if row.ID == peer.ID {
			want = "edited peer"
		}
		if err != nil || found == nil || found.Name != want || found.DepartmentID != row.DepartmentID {
			t.Fatalf("row %d: got %+v %v, want name %s, department %d", row.ID, found, err, want, row.DepartmentID)
		}
	}
	var created scopedWork
	if err := json.Unmarshal(do("manager", "POST", "", `{"name":"new work","kind":"issue"}`, 200), &created); err != nil || created.OwnerID != 21 || created.DepartmentID != 7 {
		t.Fatalf("server-derived ownership = %+v: %v", created, err)
	}
	export := string(do("manager", "GET", "/export", "", 200))
	if !strings.Contains(export, "branch") || !strings.Contains(export, "edited peer") || strings.Contains(export, "outside") {
		t.Fatalf("export did not use the read range: %s", export)
	}
	do("manager", "DELETE", detail(peer), "", 200)
	list("manager", "", 3)
}
