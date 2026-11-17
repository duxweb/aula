package aula_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/orostore"
	"github.com/duxweb/runa/resource"
)

type resourceRecord struct {
	oro.Model
	Name string `json:"name"`
}

func (resourceRecord) Define(schema *oro.SchemaBuilder) {
	schema.Table("resource_records")
	schema.Field("Name").String()
}

func TestResourcePreservesManifestAndPagination(t *testing.T) {
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "records.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	var manifests []map[string]any
	for _, wrapped := range []bool{false, true} {
		app := aula.New().Database(db)
		app.Use(&testModule{name: "sample", register: func(_ context.Context, kit *aula.Kit) error {
			kit.Auth().Auth("default", auth.AuthFunc(func(any) (*auth.Info, error) {
				return &auth.Info{Data: map[string]any{"permissions": []string{"*"}}}, nil
			}))
			if err := kit.Models(resourceRecord{}); err != nil {
				return err
			}
			if err := kit.Menus().Add(menu.Dir("sample", "Sample").Children(menu.Dir("sample.data", "Data"))); err != nil {
				return err
			}
			if wrapped {
				return aula.Resource[resourceRecord](kit, "sample.record", "/records").
					Label("Records", "sample.records").Parent("sample.data").FrontendPath("/sample/records").
					Page("pages/records.json").
					CRUD(func(builder *crud.Builder[resourceRecord, *oro.ModelQuery[resourceRecord]]) {
						builder.Actions(crud.ListAction, crud.ShowAction)
					}).Register()
			}
			group := resource.New(kit.Admin().Group, "/records").Name("sample.record").Meta("module", "sample")
			crud.New(group, orostore.Store[resourceRecord](db)).PageFields(crud.PageFields{Page: "page", PageSize: "pageSize"}).ListDataField("data").Actions(crud.ListAction, crud.ShowAction)
			entry := menu.Page("sample.record.list", "Records").LabelKey("sample.records").Path("/sample/records").Page("pages/records.json")
			entry.ModuleName = "sample"
			return kit.MenuRegistry().AddTo("sample.data", entry)
		}})
		if err := app.Freeze(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })
		manifest, err := app.Kit().Manifest(aula.FrontendConfig{ID: "test"}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		manifests = append(manifests, manifest)
		if wrapped {
			for _, name := range []string{"First", "Second"} {
				if _, err := db.Use[resourceRecord]().Create(ctx, &resourceRecord{Name: name}); err != nil {
					t.Fatal(err)
				}
			}
			response := httptest.NewRecorder()
			app.Kit().RouteRegistry().Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/admin/records?page=2&pageSize=1", nil))
			var result struct {
				Data []resourceRecord `json:"data"`
				Meta struct {
					Page     int `json:"page"`
					PageSize int `json:"page_size"`
					Total    int `json:"total"`
				} `json:"meta"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 || len(result.Data) != 1 || result.Meta.Total != 2 || result.Meta.Page != 2 || result.Meta.PageSize != 1 {
				t.Fatalf("pagination response = %d %s, error = %v", response.Code, response.Body, err)
			}
			definitions := app.Kit().Resources()
			if len(definitions) != 1 || definitions[0].Module != "sample" || definitions[0].Path != "/records" || definitions[0].FrontendPath != "/sample/records" {
				t.Fatalf("resource metadata = %#v", definitions)
			}
		}
	}
	if !reflect.DeepEqual(manifests[0], manifests[1]) {
		t.Fatalf("resource wrapper changed the manifest: before=%#v after=%#v", manifests[0], manifests[1])
	}
}

func TestResourceFormPagesAndInvalidRegistration(t *testing.T) {
	app := aula.New()
	kit := app.Kit()
	if err := aula.Resource[resourceRecord](kit, "article", "/articles").Label("Articles", "articles").
		Page("pages/list.json").Route("create", "/articles/create", "pages/create.json").Route("edit", "/articles/{id}/edit", "pages/edit.json").Register(); err != nil {
		t.Fatal(err)
	}
	items := kit.MenuRegistry().Items()
	if len(items) != 3 || items[0].HideMenu || !items[1].HideMenu || !items[2].HideMenu || items[2].RoutePath != "/articles/{id}/edit" {
		t.Fatalf("form page routes = %#v", items)
	}
	before := len(kit.RouteRegistry().Routes())
	for _, builder := range []*aula.ResourceBuilder[resourceRecord]{
		aula.Resource[resourceRecord](kit, "article", "/articles"),
		aula.Resource[resourceRecord](kit, "invalid", "relative"),
		aula.Resource[resourceRecord](kit, "missing-parent", "/missing").Label("Missing", "missing").Parent("unknown").Page("pages/list.json"),
		aula.Resource[resourceRecord](kit, "invalid-page", "/invalid").Page("../outside.json"),
	} {
		if err := builder.Register(); err == nil {
			t.Fatal("invalid resource registration succeeded")
		}
	}
	if len(kit.RouteRegistry().Routes()) != before || len(kit.Resources()) != 1 {
		t.Fatal("invalid registration left partial routes or resource metadata")
	}
}
