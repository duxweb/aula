package aula_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func reportContext() context.Context {
	return auth.WithInfo(context.Background(), &auth.Info{Data: map[string]any{"id": 1, "permissions": []string{"test.work.list"}}})
}

func TestModelReportQueries(t *testing.T) {
	ctx := reportContext()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "report.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	app := aula.New().Database(db)
	kit := app.Kit()
	if err := kit.Models(scopedWork{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := kit.DeclareDataScope("test.work", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		t.Fatal(err)
	}
	if err := kit.SetDataScopeResolver(func(context.Context, string) (aula.DataScopeGrant, error) {
		return aula.DataScopeGrant{ActorID: 1, DepartmentID: 4, Read: aula.ScopeDepartment, Write: aula.ScopeNone}, nil
	}); err != nil {
		t.Fatal(err)
	}
	spec := aula.ReportDataset{Key: "test.work", Permission: "test.work.list", DataScopeResource: "test.work", Fields: []aula.ReportField{
		{Name: "kind", Column: "Kind", Role: "dimension", Sortable: true, Filterable: true, Operators: []string{"eq", "in"}, Type: "string", DefaultVisible: true},
		{Name: "owner", Column: "OwnerID", Role: "both", Sortable: true, Filterable: true, Operators: []string{"gte"}, Aggregations: []string{"sum", "min", "max", "avg", "count_distinct"}, Type: "number", DefaultVisible: true},
		{Name: "date", Column: "CreatedAt", Role: "dimension", Type: "datetime", Filterable: true, Operators: []string{"relative_date"}, Sortable: true},
	}}
	if err := kit.AddModelReportDataset[scopedWork](spec); err != nil {
		t.Fatal(err)
	}
	now := core.Now().UTC()
	for _, row := range []scopedWork{{Name: "1", Kind: "a", OwnerID: 1, DepartmentID: 4}, {Name: "2", Kind: "a", OwnerID: 5, DepartmentID: 4}, {Name: "3", Kind: "b", OwnerID: 5, DepartmentID: 4}, {Name: "4", Kind: "b", OwnerID: 9, DepartmentID: 7}} {
		row.CreatedAt = now
		if _, err := db.Use[scopedWork]().Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	if items, err := kit.CollectReportDatasets(ctx); err != nil || len(items) != 1 {
		t.Fatalf("datasets=%v err=%v", items, err)
	}
	q := aula.ReportQuery{DatasetKey: spec.Key, PageSize: 1, WithTotals: true, Metrics: []aula.ReportMetricSpec{{Alias: "sum", Field: "owner", Op: "sum"}, {Alias: "unique", Field: "owner", Op: "count_distinct"}, {Alias: "count", Field: "*", Op: "count"}}}
	res, err := kit.QueryReportDataset(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || len(res.Rows) != 1 || len(res.Rows[0]) != 2 || res.Totals["sum"] != int64(11) || res.Totals["unique"] != int64(2) {
		t.Fatalf("%+v", res)
	}
	q.Mode = "summary"
	q.GroupBy = []string{"date", "kind"}
	q.TimeBucket = "day"
	q.Sort = []string{"-count"}
	q.Filters = []aula.ReportFilter{{Field: "date", Operator: "relative_date", Value: "today"}}
	res, err = kit.QueryReportDataset(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 || len(res.Rows) != 1 || res.Rows[0]["date"] != now.Format("2006-01-02") || res.Rows[0]["kind"] != "a" || res.Rows[0]["count"] != int64(2) {
		t.Fatalf("%+v", res)
	}
	monday := now.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	for _, test := range []struct {
		bucket string
		want   string
	}{
		{"hour", now.Format("2006-01-02 15:00")},
		{"day", now.Format("2006-01-02")},
		{"week", monday.Format("2006-01-02")},
		{"month", now.Format("2006-01") + "-01"},
	} {
		check := q
		check.GroupBy = []string{"date"}
		check.TimeBucket = test.bucket
		check.Metrics = []aula.ReportMetricSpec{{Alias: "minimum", Field: "owner", Op: "min"}, {Alias: "maximum", Field: "owner", Op: "max"}, {Alias: "average", Field: "owner", Op: "avg"}}
		check.Sort = nil
		got, err := kit.QueryReportDataset(ctx, check)
		if err != nil || len(got.Rows) != 1 {
			t.Fatalf("%s bucket: %+v, %v", test.bucket, got, err)
		}
		row := got.Rows[0]
		average, ok := row["average"].(float64)
		if row["date"] != test.want || fmt.Sprint(row["minimum"]) != "1" || fmt.Sprint(row["maximum"]) != "5" || !ok || math.Abs(average-11.0/3.0) > 0.001 {
			t.Fatalf("%s bucket expected %s, got %v", test.bucket, test.want, row)
		}
	}
	q.Filters = []aula.ReportFilter{{Field: "kind", Operator: "eq", Value: "a"}, {Field: "kind", Operator: "eq", Value: "b"}}
	q.FilterMode = "or"
	q.AndFilters = []aula.ReportFilter{{Field: "owner", Operator: "gte", Value: 5}}
	res, err = kit.QueryReportDataset(ctx, q)
	if err != nil || res.Totals["count"] != int64(2) {
		t.Fatalf("%+v %v", res, err)
	}
	q.GroupBy = nil
	q.TimeBucket = ""
	q.PageSize = 20
	res, err = kit.QueryReportDataset(ctx, q)
	if err != nil || res.Total != 1 || len(res.Rows) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, bad := range []aula.ReportQuery{{Fields: []string{"Secret"}}, {Sort: []string{"owner; DROP TABLE"}}, {GroupBy: []string{"kind"}, Mode: "detail"}, {Filters: []aula.ReportFilter{{Field: "kind", Operator: "in", Value: []any{map[string]any{}}}}}, {Metrics: []aula.ReportMetricSpec{{Field: "owner", Alias: "sum", Op: "invalid"}}}} {
		bad.DatasetKey = spec.Key
		if _, err := kit.QueryReportDataset(ctx, bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	denied := auth.WithInfo(context.Background(), &auth.Info{Data: map[string]any{"id": 2}})
	if rows, err := kit.CollectReportDatasets(denied); err != nil || len(rows) != 0 {
		t.Fatalf("discovery leaked: %v %v", rows, err)
	}
	if _, err := kit.QueryReportDataset(denied, q); err == nil {
		t.Fatal("query allowed")
	}
}

func TestCustomReportExecutor(t *testing.T) {
	kit := aula.New().Kit()
	want := errors.New("custom report error")
	spec := aula.ReportDataset{Key: "test.external", Fields: []aula.ReportField{{Name: "foo", Type: "string", Role: "dimension"}}}
	if err := kit.AddReportDataset(spec, func(ctx context.Context, q aula.ReportQuery) (*aula.ReportResult, error) {
		if q.Page != 1 || q.PageSize != 20 || q.Fields[0] != "foo" {
			t.Fatalf("defaults %+v", q)
		}
		return nil, want
	}); err != nil {
		t.Fatal(err)
	}
	_, err := kit.QueryReportDataset(reportContext(), aula.ReportQuery{DatasetKey: spec.Key})
	if !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
}

func TestReportRelativeDateCalendar(t *testing.T) {
	ctx := reportContext()
	root := t.TempDir()
	db, err := aula.OpenDatabase(ctx, root, setup.DatabaseConfig{Driver: "sqlite", DSN: filepath.Join(root, "dates.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	app := aula.New().Database(db)
	k := app.Kit()
	if err := k.Models(scopedWork{}); err != nil {
		t.Fatal(err)
	}
	if err := app.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	spec := aula.ReportDataset{Key: "test.calendar", Fields: []aula.ReportField{aula.ReportDimension("created_at", "CreatedAt", "Created at", "datetime")}}
	if err := k.AddModelReportDataset[scopedWork](spec); err != nil {
		t.Fatal(err)
	}
	today := core.Now()
	start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	firstMonth := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	quarter := time.Date(today.Year(), (today.Month()-1)/3*3+1, 1, 0, 0, 0, 0, today.Location())
	cases := []struct {
		macro    string
		from, to time.Time
	}{
		{"today", start, start.AddDate(0, 0, 1)}, {"yesterday", start.AddDate(0, 0, -1), start},
		{"last_7d", start.AddDate(0, 0, -6), start.AddDate(0, 0, 1)}, {"last_30d", start.AddDate(0, 0, -29), start.AddDate(0, 0, 1)},
		{"this_month", firstMonth, firstMonth.AddDate(0, 1, 0)}, {"last_month", firstMonth.AddDate(0, -1, 0), firstMonth},
		{"this_quarter", quarter, quarter.AddDate(0, 3, 0)},
	}
	for _, item := range cases {
		t.Run(item.macro, func(t *testing.T) {
			if _, err := db.Table("scope_work").Where("id", ">", 0).Delete(ctx); err != nil {
				t.Fatal(err)
			}
			for _, stamp := range []time.Time{item.from.Add(-time.Second), item.from, item.to.Add(-time.Second), item.to} {
				if _, err := db.Table("scope_work").Create(ctx, map[string]any{"created_at": stamp, "updated_at": stamp, "name": "test", "kind": "test", "owner_id": 1, "department_id": 1}); err != nil {
					t.Fatal(err)
				}
			}
			r, err := k.QueryReportDataset(ctx, aula.ReportQuery{DatasetKey: spec.Key, Filters: []aula.ReportFilter{{Field: "created_at", Operator: "relative_date", Value: item.macro}}})
			if err != nil || r.Total != 2 {
				t.Fatalf("range [%v, %v): %+v, %v", item.from, item.to, r, err)
			}
		})
	}
}
