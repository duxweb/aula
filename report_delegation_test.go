package aula_test

import (
	"context"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/auth"
)

func TestReportMemoSeparatesDelegatedAuthority(t *testing.T) {
	kit := aula.New().Kit()
	const permission = "test.work.list"
	spec := aula.ReportDataset{Key: "test.work", Permission: permission, Fields: []aula.ReportField{aula.ReportDimension("name", "Name", "Name", "string")}}
	if err := kit.AddReportDataset(spec, func(context.Context, aula.ReportQuery) (*aula.ReportResult, error) { return &aula.ReportResult{}, nil }); err != nil {
		t.Fatal(err)
	}
	caller := aula.Caller{Kind: aula.CallerAdmin, UID: "1"}
	base, err := kit.WithReportDatasets(aula.WithCaller(reportContext(), caller))
	if err != nil {
		t.Fatal(err)
	}
	check := func(ctx context.Context, want int) {
		t.Helper()
		items, err := kit.CollectReportDatasets(ctx)
		if err != nil || len(items) != want {
			t.Fatalf("datasets = %v, %v; want %d", items, err, want)
		}
	}
	check(base, 1)
	caller.Permissions = []string{}
	narrow := aula.WithCaller(base, caller)
	check(narrow, 0)
	if _, err := kit.QueryReportDataset(narrow, aula.ReportQuery{DatasetKey: spec.Key}); err == nil {
		t.Fatal("restricted query was allowed")
	}
	narrow, err = kit.WithReportDatasets(narrow)
	if err != nil {
		t.Fatal(err)
	}
	caller.Permissions = []string{permission}
	check(aula.WithCaller(narrow, caller), 1)
	// An in-place revocation is still the same auth.Info pointer.
	auth.InfoFromContext(base).Data["permissions"] = []string{}
	check(base, 0)
}
