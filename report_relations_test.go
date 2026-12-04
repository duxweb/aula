package aula_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
)

type reportDept struct {
	oro.Model
	Name   string `json:"name"`
	Region string `json:"region"`
}

func (reportDept) Define(schema *oro.SchemaBuilder) {
	schema.Table("report_depts")
	schema.Field("Name").String()
	schema.Field("Region").String()
}

func relationContext(permissions ...string) context.Context {
	return auth.WithInfo(context.Background(), &auth.Info{Data: map[string]any{"id": 1, "permissions": permissions}})
}

func TestReportRelations(t *testing.T) {
	ctx := relationContext("test.work.list", "test.dept.list")
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "relations.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	app := aula.New().Database(db)
	kit := app.Kit()
	if err := kit.Models(scopedWork{}, reportDept{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := kit.DeclareDataScope("test.work", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.SetDataScopeResolver(func(context.Context, string) (aula.DataScopeGrant, error) {
		return aula.DataScopeGrant{ActorID: 1, DepartmentID: 1, Read: aula.ScopeDepartment, Write: aula.ScopeNone}, nil
	}); err != nil {
		t.Fatal(err)
	}
	depts := aula.ReportDataset{Key: "test.depts", Permission: "test.dept.list", Fields: []aula.ReportField{
		aula.ReportDimension("id", "ID", "ID", "number"),
		aula.ReportDimension("name", "Name", "Name", "string"),
		aula.ReportDimension("region", "Region", "Region", "string"),
	}}
	work := aula.ReportDataset{Key: "test.work", Permission: "test.work.list", DataScopeResource: "test.work",
		Fields: []aula.ReportField{
			aula.ReportDimension("kind", "Kind", "Kind", "string"),
			aula.ReportDimension("department", "DepartmentID", "Department", "number"),
		},
		Relations: []aula.ReportRelation{{Key: "dept", Label: "Department", Field: "department", Target: "test.depts"}},
	}
	if err := kit.AddModelReportDataset[reportDept](depts); err != nil {
		t.Fatal(err)
	}
	if err := kit.AddModelReportDataset[scopedWork](work); err != nil {
		t.Fatal(err)
	}
	for _, d := range []reportDept{{Name: "R&D", Region: "north"}, {Name: "Ops", Region: "south"}} {
		if _, err := db.Use[reportDept]().Create(ctx, &d); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []scopedWork{{Name: "1", Kind: "a", DepartmentID: 1}, {Name: "2", Kind: "b", DepartmentID: 1}, {Name: "3", Kind: "a", DepartmentID: 2}} {
		if _, err := db.Use[scopedWork]().Create(ctx, &w); err != nil {
			t.Fatal(err)
		}
	}

	items, err := kit.CollectReportDatasets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var listed aula.ReportDataset
	for _, ds := range items {
		if ds.Key == "test.work" {
			listed = ds
		}
	}
	if len(listed.Relations) != 1 || len(listed.Relations[0].Columns) != 3 || listed.Relations[0].Columns[1].Name != "dept__name" || listed.Relations[0].Columns[1].Relation != "dept" {
		t.Fatalf("relation columns %+v", listed.Relations)
	}

	// The work data scope hides department 2; the joined name groups the rest.
	// One query asks the modules for their datasets once.
	collected := 0
	kit.Events().On(aula.ReportDatasetsEvent, func(context.Context, *event.EventOf[*aula.ReportDatasets]) error {
		collected++
		return nil
	}, event.ListenerName("count"))
	res, err := kit.QueryReportDataset(ctx, aula.ReportQuery{DatasetKey: "test.work", Mode: "summary", Joins: []string{"dept"},
		GroupBy: []string{"dept__name"}, Metrics: []aula.ReportMetricSpec{{Alias: "count", Field: "*", Op: "count"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Rows[0]["dept__name"] != "R&D" || res.Rows[0]["count"] != int64(2) {
		t.Fatalf("grouped %+v", res)
	}
	if collected != 1 {
		t.Fatalf("datasets were collected %d times for one query", collected)
	}

	res, err = kit.QueryReportDataset(ctx, aula.ReportQuery{DatasetKey: "test.work", Joins: []string{"dept"}, Fields: []string{"kind", "dept__region"},
		Filters: []aula.ReportFilter{{Field: "dept__region", Operator: "eq", Value: "north"}, {Field: "kind", Operator: "eq", Value: "b"}}, Sort: []string{"dept__region"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Rows[0]["kind"] != "b" || res.Rows[0]["dept__region"] != "north" {
		t.Fatalf("detail %+v", res)
	}

	for name, q := range map[string]aula.ReportQuery{
		"unknown relation":   {DatasetKey: "test.work", Joins: []string{"owner"}},
		"repeated":           {DatasetKey: "test.work", Joins: []string{"dept", "dept"}},
		"field without join": {DatasetKey: "test.work", Fields: []string{"dept__name"}},
		"joined measure":     {DatasetKey: "test.work", Mode: "summary", Joins: []string{"dept"}, Metrics: []aula.ReportMetricSpec{{Alias: "s", Field: "dept__id", Op: "sum"}}},
	} {
		if _, err := kit.QueryReportDataset(ctx, q); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}

	// Without access to the target the relation disappears and joining is refused.
	limited := relationContext("test.work.list")
	items, err = kit.CollectReportDatasets(limited)
	if err != nil || len(items) != 1 || len(items[0].Relations) != 0 {
		t.Fatalf("limited datasets %+v %v", items, err)
	}
	if _, err := kit.QueryReportDataset(limited, aula.ReportQuery{DatasetKey: "test.work", Joins: []string{"dept"}, Fields: []string{"dept__name"}}); err == nil {
		t.Fatal("expected the related dataset to be unavailable")
	}
}

func TestReportRelationRegistration(t *testing.T) {
	kit := aula.New().Kit()
	handler := func(context.Context, aula.ReportQuery) (*aula.ReportResult, error) { return &aula.ReportResult{}, nil }
	base := []aula.ReportField{aula.ReportDimension("owner", "", "Owner", "number"), aula.ReportDimension("a__b", "", "Clash", "string")}
	for name, rel := range map[string]aula.ReportRelation{
		"unknown field": {Key: "x", Field: "missing", Target: "test.t"},
		"self target":   {Key: "x", Field: "owner", Target: "test.self"},
		"separator":     {Key: "a__x", Field: "owner", Target: "test.t"},
		"prefix clash":  {Key: "a", Field: "owner", Target: "test.t"},
	} {
		spec := aula.ReportDataset{Key: "test.self", Fields: base, Relations: []aula.ReportRelation{rel}}
		if err := kit.AddReportDataset(spec, handler); err == nil {
			t.Fatalf("%s: expected registration to fail", name)
		}
	}
}
