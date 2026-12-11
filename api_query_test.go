package aula

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
	"github.com/duxweb/runa/route"
)

type apiDemoArticle struct {
	oro.Model
	OwnerID uint64 `json:"owner_id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
}

func (apiDemoArticle) Define(s *oro.SchemaBuilder) {
	s.Table("api_demo_articles")
	s.Field("OwnerID").UnsignedBigInt().Index()
	s.Field("Title").String().Size(128)
	s.Field("Status").String().Size(32).Index()
}

type apiDemoListInput struct {
	PageQuery
	Status string `query:"status" desc:"Article status"`
}

func TestAPIQueryHelperAndOpenAPI(t *testing.T) {
	ctx := context.Background()
	db, err := OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: "api_query.sqlite"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })

	app := New().Database(db).APIOpenAPI()
	kit := app.Kit()
	if err := kit.Models(apiDemoArticle{}); err != nil {
		t.Fatal(err)
	}

	// Register a typed route with embedded PageQuery
	route.Get[apiDemoListInput, PageResult[*apiDemoArticle]](kit.API().Group, "/demo/custom-articles", func(c *route.Context, in *apiDemoListInput) (*PageResult[*apiDemoArticle], error) {
		return QueryOf(kit.DB().Use[apiDemoArticle](), in.PageQuery).
			Eq("Status", in.Status).
			Search("Title").
			DateRange("CreatedAt").
			AllowedSorts("ID", true, map[string]string{"id": "ID", "created_at": "CreatedAt"}).
			Paginate(c.Context())
	}).Name("demo.api.custom_articles").Summary("List articles with embedded PageQuery").Meta(APISkipAuthMeta, true)

	// Register an APIResource with Search, Filters, DateRange, and Owner scoping
	if err := APIResource[apiDemoArticle](kit, kit.API().Group, "demo.api.articles", "/demo/articles").
		Actions(crud.ListAction, crud.ShowAction).
		Summary("Declarative API articles").
		Search("Title").
		Filters(filter.Eq[string]("status")).
		DateRange("created_at", "CreatedAt").
		Sort("ID", "desc").
		Owner("OwnerID", func(c *route.Context) (any, error) {
			return uint64(42), nil
		}).
		CRUD(func(b *crud.Builder[apiDemoArticle, *oro.ModelQuery[apiDemoArticle]]) {
			if r := b.Route(crud.ListAction); r != nil {
				r.Meta(APISkipAuthMeta, true)
			}
			if r := b.Route(crud.ShowAction); r != nil {
				r.Meta(APISkipAuthMeta, true)
			}
		}).
		Register(); err != nil {
		t.Fatal(err)
	}

	if err := app.Freeze(ctx); err != nil {
		t.Fatal(err)
	}

	// Seed rows for owner 42 and owner 99
	for _, item := range []*apiDemoArticle{
		{OwnerID: 42, Title: "Alpha Guide", Status: "published"},
		{OwnerID: 42, Title: "Beta Draft", Status: "draft"},
		{OwnerID: 99, Title: "Other Owner Alpha", Status: "published"},
	} {
		if _, err := kit.DB().Use[apiDemoArticle]().Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}

	handler := kit.RouteRegistry().Handler()

	// 1. Test QueryOf typed route
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/demo/custom-articles?status=published&keyword=alpha&page=1&pageSize=10&sort=-id", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("custom-articles failed: %d %s", rec.Code, rec.Body.String())
	}
	var customResp PageResult[apiDemoArticle]
	if err := json.Unmarshal(rec.Body.Bytes(), &customResp); err != nil {
		t.Fatal(err)
	}
	if customResp.Meta.Total != 2 || len(customResp.Data) != 2 {
		t.Fatalf("expected 2 published alpha articles, got %+v", customResp)
	}

	// 2. Test SimplePaginate directly
	simple, err := QueryOf(kit.DB().Use[apiDemoArticle](), PageQuery{Page: 1, PageSize: 2}).AllowedSorts("ID", true, nil).SimplePaginate(ctx)
	if err != nil || len(simple.Data) != 2 || !simple.Meta.HasMore {
		t.Fatalf("expected SimplePaginate HasMore=true len=2, got %+v err=%v", simple, err)
	}

	// 3. Test APIResource owner isolation + Search + Filter + DateRange
	today := time.Now().Format("2006-01-02")
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/demo/articles?status=published&keyword=alpha&created_at[gte]="+today+"&created_at[lte]="+today, nil)
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("APIResource list failed: %d %s", rec2.Code, rec2.Body.String())
	}
	var res2 struct {
		Data []apiDemoArticle `json:"data"`
		Meta struct {
			Total int64 `json:"total"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &res2); err != nil {
		t.Fatal(err)
	}
	if res2.Meta.Total != 1 || len(res2.Data) != 1 || res2.Data[0].OwnerID != 42 {
		t.Fatalf("expected 1 owner-scoped article, got %+v", res2)
	}

	// 4. Verify OpenAPI 3.1 auto-docs include all pagination/filter/search/date-range params for BOTH routes!
	recSpec := httptest.NewRecorder()
	handler.ServeHTTP(recSpec, httptest.NewRequest(http.MethodGet, "/api/openapi.json", nil))
	if recSpec.Code != http.StatusOK {
		t.Fatalf("openapi.json failed: %d %s", recSpec.Code, recSpec.Body.String())
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name string `json:"name"`
				In   string `json:"in"`
			} `json:"parameters"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(recSpec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal openapi.json: %v", err)
	}
	for _, path := range []string{"/api/demo/custom-articles", "/api/demo/articles"} {
		op, ok := doc.Paths[path]["get"]
		if !ok {
			t.Fatalf("missing GET %s in OpenAPI paths: %+v", path, doc.Paths)
		}
		gotParams := map[string]bool{}
		for _, p := range op.Parameters {
			if p.In == "query" {
				gotParams[p.Name] = true
			}
		}
		for _, want := range []string{"page", "pageSize", "keyword", "status", "created_at[gte]", "created_at[lte]"} {
			if !gotParams[want] {
				t.Fatalf("GET %s missing OpenAPI query param %q (got: %+v)", path, want, gotParams)
			}
		}
	}
}
