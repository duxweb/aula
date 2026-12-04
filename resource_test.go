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
	"github.com/duxweb/runa/crud/filter"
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
					Search("Name").Filters(filter.Eq[string]("name")).
					CRUD(func(builder *crud.Builder[resourceRecord, *oro.ModelQuery[resourceRecord]]) {
						builder.Actions(crud.ListAction, crud.ShowAction)
					}).Register()
			}
			group := resource.New(kit.Admin().Group, "/records").Name("sample.record").Meta("module", "sample")
			crud.New(group, orostore.Store[resourceRecord](db)).PageFields(crud.PageFields{Page: "page", PageSize: "pageSize"}).ListDataField("data").Actions(crud.ListAction, crud.ShowAction)
			if err := kit.Pages().Add(aula.PageRoute{Name: "sample.record.list", Path: "/sample/records", Page: "pages/records.json", Title: "Records", TitleKey: "sample.records"}); err != nil {
				return err
			}
			if err := kit.Permissions().Resource("sample.record", "Records", "sample.records"); err != nil {
				return err
			}
			return kit.Menus().Add(menu.Preset("sample.record.list").Parent("sample.data"))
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
			// The search box's keyword matches part of a field; a filter matches it exactly.
			for query, want := range map[string]int{"keyword=con": 1, "keyword=s": 2, "keyword=zzz": 0, "name=First": 1, "name=Fir": 0} {
				response := httptest.NewRecorder()
				app.Kit().RouteRegistry().Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/admin/records?"+query, nil))
				var found struct {
					Data []resourceRecord `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &found); err != nil || response.Code != 200 || len(found.Data) != want {
					t.Fatalf("%s matched %d records, want %d: %d %s", query, len(found.Data), want, response.Code, response.Body)
				}
			}
			definitions := app.Kit().Resources()
			if len(definitions) != 1 || definitions[0].Module != "sample" || definitions[0].Path != "/records" || definitions[0].FrontendPath != "/sample/records" || definitions[0].Label != "Records" || definitions[0].LabelKey != "sample.records" || definitions[0].LabelField != "name" {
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
	// Only the list page gets a preset menu; standalone forms are routes alone.
	items, pages := kit.MenuRegistry().Items(), kit.PageRegistry().List()
	if len(items) != 1 || items[0].Alias != "article.list" || items[0].Kind != menu.PresetKind {
		t.Fatalf("preset menus = %#v", items)
	}
	if len(pages) != 3 || pages[0].Name != "article.list" || pages[1].Name != "article.create" || pages[2].Path != "/articles/{id}/edit" || pages[2].Title != "Articles" {
		t.Fatalf("form page routes = %#v", pages)
	}
	if resources := kit.Permissions().Resources(); len(resources) != 1 || resources[0].Name != "article" || resources[0].LabelKey != "articles" {
		t.Fatalf("permission resources = %#v", resources)
	}
	before := len(kit.RouteRegistry().Routes())
	for _, builder := range []*aula.ResourceBuilder[resourceRecord]{
		aula.Resource[resourceRecord](kit, "article", "/articles").Label("Articles", "articles"),
		aula.Resource[resourceRecord](kit, "invalid", "relative").Label("Invalid", "invalid"),
		aula.Resource[resourceRecord](kit, "missing-parent", "/missing").Label("Missing", "missing").Parent("unknown").Page("pages/list.json"),
		aula.Resource[resourceRecord](kit, "invalid-page", "/invalid").Label("Invalid", "invalid").Page("../outside.json"),
		aula.Resource[resourceRecord](kit, "duplicate-path", "/duplicates").Label("Duplicate", "duplicate").FrontendPath("/articles").Page("pages/list.json"),
		// Its routes need permissions, which nobody could read without a label.
		aula.Resource[resourceRecord](kit, "unlabelled", "/unlabelled"),
	} {
		if err := builder.Register(); err == nil {
			t.Fatal("invalid resource registration succeeded")
		}
	}
	if len(kit.RouteRegistry().Routes()) != before || len(kit.Resources()) != 1 || len(kit.PageRegistry().List()) != 3 || len(kit.MenuRegistry().Items()) != 1 || len(kit.Permissions().Resources()) != 1 {
		t.Fatal("invalid registration left partial routes, pages, menus or resource metadata")
	}
}

func TestResourceRollbackPreservesExistingSubpage(t *testing.T) {
	for _, failure := range []string{"menu", "permission"} {
		t.Run(failure, func(t *testing.T) {
			kit := aula.New().Kit()
			existing := aula.PageRoute{Name: "article.comments.list", Path: "/comments", Page: "pages/comments.json"}
			if err := kit.PageRegistry().Add(existing); err != nil {
				t.Fatal(err)
			}
			switch failure {
			case "menu":
				if err := kit.MenuRegistry().Add(menu.Dir("article.list", "Existing directory")); err != nil {
					t.Fatal(err)
				}
			case "permission":
				if err := kit.Permissions().Resource("article", "Existing permission", ""); err != nil {
					t.Fatal(err)
				}
			}
			routesBefore := len(kit.RouteRegistry().Routes())
			menusBefore := kit.MenuRegistry().Items()
			if err := aula.Resource[resourceRecord](kit, "article", "/articles").Label("Articles", "articles").
				Page("pages/list.json").Route("edit", "/articles/{id}/edit", "pages/edit.json").Register(); err == nil {
				t.Fatal("expected the registration conflict to fail")
			}
			if pages := kit.PageRegistry().List(); !reflect.DeepEqual(pages, []aula.PageRoute{existing}) {
				t.Fatalf("pages after rollback = %+v, want only the pre-existing subpage", pages)
			}
			if len(kit.Resources()) != 0 || len(kit.RouteRegistry().Routes()) != routesBefore || !reflect.DeepEqual(kit.MenuRegistry().Items(), menusBefore) {
				t.Fatal("resource rollback left partial registrations or removed an existing menu")
			}
		})
	}
}

func TestResourceOptionsFiltersRoutesAndPermissions(t *testing.T) {
	ctx := context.Background()
	db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "options.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db)
	app.Use(&testModule{name: "sample", register: func(_ context.Context, kit *aula.Kit) error {
		if err := kit.Models(resourceRecord{}); err != nil {
			return err
		}
		if err := aula.Resource[resourceRecord](kit, "sample.record", "/records").
			Label("Records", "sample.records").
			CRUD(func(builder *crud.Builder[resourceRecord, *oro.ModelQuery[resourceRecord]]) {
				builder.Actions(crud.ListAction, crud.ShowAction)
			}).Register(); err != nil {
			return err
		}
		return aula.Resource[resourceRecord](kit, "sample.listonly", "/list-only").
			Label("List only", "sample.listonly").
			CRUD(func(builder *crud.Builder[resourceRecord, *oro.ModelQuery[resourceRecord]]) {
				builder.Actions(crud.ListAction)
			}).Register()
	}})
	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(ctx) })

	all := app.Kit().ResourceOptions(ctx, "en-US")
	if len(all) != 1 || all[0].Name != "sample.record" || all[0].Path != "records" || all[0].Label != "Records" || all[0].LabelField != "name" || all[0].ValueField != "id" {
		t.Fatalf("resource options = %#v", all)
	}
	hasName := false
	for _, f := range all[0].Fields {
		if f == "name" {
			hasName = true
		}
	}
	if !hasName {
		t.Fatalf("expected name in fields, got %#v", all[0].Fields)
	}

	deniedCtx := auth.WithInfo(ctx, &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"other.read"}}})
	if got := app.Kit().ResourceOptions(deniedCtx, "en-US"); len(got) != 0 {
		t.Fatalf("expected 0 options without permission, got %#v", got)
	}
	allowedCtx := auth.WithInfo(ctx, &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"sample.record.list"}}})
	if got := app.Kit().ResourceOptions(allowedCtx, "en-US"); len(got) != 1 || got[0].Path != "records" {
		t.Fatalf("expected 1 option with permission, got %#v", got)
	}
}
