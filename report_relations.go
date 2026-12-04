package aula

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/duxweb/oro"
)

// ReportSourceEventPrefix routes requests for a dataset's scoped SQL projection.
const ReportSourceEventPrefix = "aula.report.source."

// ReportRelation declares a many-to-one link from Field to TargetField of
// another dataset. Joined fields are named "<Key>__<target field>".
type ReportRelation struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	LabelKey    string        `json:"label_key,omitempty"`
	Field       string        `json:"field"`
	Target      string        `json:"target"`
	TargetField string        `json:"target_field,omitempty"`
	Fields      []string      `json:"fields,omitempty"`
	Columns     []ReportField `json:"columns,omitempty"`
}

// ReportSourceInput asks a dataset for a projection of the named fields.
type ReportSourceInput struct {
	DatasetKey string   `json:"dataset_key"`
	Fields     []string `json:"fields"`
}

// ReportSource is a permission-checked, data-scoped projection exposing each
// requested field under its Name. It only crosses in-process event boundaries.
type ReportSource struct {
	Connection string
	Query      *oro.TableQuery
}

// ReportSourceOf addresses the projection of one statically registered dataset.
func ReportSourceOf(key string) RequestContract[ReportSourceInput, *ReportSource] {
	return RequestOf[ReportSourceInput, *ReportSource](ReportSourceEventPrefix + key)
}

// ReportSourceNamespace serves projections for datasets a module declares at runtime.
func ReportSourceNamespace(module string) RequestContract[ReportSourceInput, *ReportSource] {
	return RequestOf[ReportSourceInput, *ReportSource]("aula.report.source-namespace." + module)
}

const reportJoinSeparator = "__"

func (r ReportRelation) targetField() string {
	if r.TargetField == "" {
		return "id"
	}
	return r.TargetField
}

func findReportDataset(items []ReportDataset, key string) *ReportDataset {
	for i := range items {
		if items[i].Key == key {
			return &items[i]
		}
	}
	return nil
}

func findReportRelation(spec ReportDataset, key string) (ReportRelation, bool) {
	for _, r := range spec.Relations {
		if r.Key == key {
			return r, true
		}
	}
	return ReportRelation{}, false
}

func validateReportRelations(spec ReportDataset) error {
	fields := fieldMap(spec)
	seen := map[string]bool{}
	for _, r := range spec.Relations {
		if !reportIdentifier.MatchString(r.Key) || strings.Contains(r.Key, reportJoinSeparator) || seen[r.Key] {
			return fmt.Errorf("invalid or repeated report relation %q", r.Key)
		}
		seen[r.Key] = true
		if _, ok := fields[r.Field]; !ok {
			return fmt.Errorf("report relation %q references unknown field %q", r.Key, r.Field)
		}
		if !reportDatasetKey.MatchString(r.Target) || r.Target == spec.Key || !reportIdentifier.MatchString(r.targetField()) {
			return fmt.Errorf("report relation %q has an invalid target", r.Key)
		}
		for name := range fields {
			if strings.HasPrefix(name, r.Key+reportJoinSeparator) {
				return fmt.Errorf("field %q collides with relation %q", name, r.Key)
			}
		}
	}
	return nil
}

// relationColumns derives the joined fields. Only target dimensions are joined:
// aggregating a many-to-one target's measures would count each target row once
// per referencing row.
func relationColumns(r ReportRelation, target ReportDataset) ([]ReportField, error) {
	if !slices.ContainsFunc(target.Fields, func(f ReportField) bool { return f.Name == r.targetField() }) {
		return nil, reportQueryError("Relation %q targets unknown field %q", r.Key, r.targetField())
	}
	var out []ReportField
	for _, f := range target.Fields {
		if f.Relation != "" || f.Role == "metric" || (len(r.Fields) > 0 && !slices.Contains(r.Fields, f.Name)) {
			continue
		}
		c := f
		c.Name = r.Key + reportJoinSeparator + f.Name
		c.Column = ""
		c.Role = "dimension"
		c.Aggregations = []string{"count", "count_distinct"}
		c.Operators = slices.Clone(f.Operators)
		c.Options = slices.Clone(f.Options)
		c.DrillLink = ""
		c.DefaultVisible = false
		c.Relation = r.Key
		out = append(out, c)
	}
	return out, nil
}

// ExpandReportDataset adds the fields of the enabled relations. visible must
// contain only datasets the current administrator may read.
func ExpandReportDataset(spec ReportDataset, joins []string, visible []ReportDataset) (ReportDataset, error) {
	if len(joins) == 0 {
		return spec, nil
	}
	out := cloneReportDataset(spec)
	names := fieldMap(spec)
	revisions := []string{spec.Revision}
	seen := map[string]bool{}
	for _, key := range joins {
		r, ok := findReportRelation(spec, key)
		if !ok || seen[key] {
			return ReportDataset{}, reportQueryError("Unknown or repeated relation %q", key)
		}
		seen[key] = true
		target := findReportDataset(visible, r.Target)
		if target == nil {
			return ReportDataset{}, &HTTPError{Status: 403, Code: "relation_unavailable", Message: "Related dataset is unavailable"}
		}
		cols, err := relationColumns(r, *target)
		if err != nil {
			return ReportDataset{}, err
		}
		for _, c := range cols {
			if _, exists := names[c.Name]; exists {
				return ReportDataset{}, reportQueryError("Joined field %q collides with an existing field", c.Name)
			}
			names[c.Name] = c
			out.Fields = append(out.Fields, c)
		}
		revisions = append(revisions, target.Key+"@"+target.Revision)
	}
	out.Revision = strings.Join(revisions, "+")
	return out, nil
}

// JoinReportRelations left-joins the scoped projections of the enabled
// relations onto base and returns the expanded dataset describing the result.
func (kit *Kit) JoinReportRelations(ctx context.Context, db *oro.DB, connection string, base *oro.TableQuery, spec ReportDataset, joins []string) (*oro.TableQuery, ReportDataset, error) {
	if len(joins) == 0 {
		return base, spec, nil
	}
	visible, err := kit.CollectReportDatasets(ctx)
	if err != nil {
		return nil, ReportDataset{}, err
	}
	expanded, err := ExpandReportDataset(spec, joins, visible)
	if err != nil {
		return nil, ReportDataset{}, err
	}
	dialect, err := db.Dialect()
	if err != nil {
		return nil, ReportDataset{}, err
	}
	q := db.From(oro.Query(base).As("r0"))
	selects := []any{oro.Raw(dialect.QuoteIdent("r0") + ".*")}
	for i, key := range joins {
		r, _ := findReportRelation(spec, key)
		need := []string{r.targetField()}
		var cols []ReportField
		for _, f := range expanded.Fields {
			if f.Relation == key {
				cols = append(cols, f)
				if name := strings.TrimPrefix(f.Name, key+reportJoinSeparator); !slices.Contains(need, name) {
					need = append(need, name)
				}
			}
		}
		src, err := Request(ctx, kit, ReportSourceOf(r.Target), ReportSourceInput{DatasetKey: r.Target, Fields: need})
		if err != nil {
			return nil, ReportDataset{}, err
		}
		if src == nil || src.Query == nil {
			return nil, ReportDataset{}, reportQueryError("Relation %q has no SQL source", key)
		}
		if src.Connection != connection {
			return nil, ReportDataset{}, &HTTPError{Status: 422, Code: "relation_cross_connection", Message: "Related datasets must share a database connection"}
		}
		alias := fmt.Sprintf("j%d", i)
		q = q.LeftJoin(oro.Query(src.Query).As(alias), func(j *oro.Join) {
			j.OnColumn(alias+"."+r.targetField(), "r0."+r.Field)
		})
		for _, c := range cols {
			column := strings.TrimPrefix(c.Name, key+reportJoinSeparator)
			selects = append(selects, oro.Raw(dialect.QuoteIdent(alias)+"."+dialect.QuoteIdent(column)+" AS "+dialect.QuoteIdent(c.Name)))
		}
	}
	return db.From(oro.Query(q.Select(selects...)).As("report_joined")), expanded, nil
}
