package aula

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
)

const (
	// ReportDatasetsEvent collects semantic descriptions from installed modules and plugins.
	ReportDatasetsEvent = "aula.report.datasets"

	// ReportQueryEventPrefix routes structured queries to dataset executors.
	ReportQueryEventPrefix = "aula.report.query."

	// ReportPagesEvent collects report pages visible in the current manifest.
	ReportPagesEvent = "aula.report.pages"
)

type ReportField struct {
	Name           string         `json:"name"`
	Column         string         `json:"column,omitempty"`
	Label          string         `json:"label"`
	LabelKey       string         `json:"label_key,omitempty"`
	Description    string         `json:"description,omitempty"`
	Type           string         `json:"type"`
	Role           string         `json:"role"`
	Aggregations   []string       `json:"aggregations,omitempty"`
	Operators      []string       `json:"operators,omitempty"`
	Dictionary     string         `json:"dictionary,omitempty"`
	Options        []ReportOption `json:"options,omitempty"`
	Format         string         `json:"format,omitempty"`
	DrillLink      string         `json:"drill_link,omitempty"`
	Sortable       bool           `json:"sortable,omitempty"`
	Filterable     bool           `json:"filterable,omitempty"`
	DefaultVisible bool           `json:"default_visible,omitempty"`
	// Relation names the declared relation a joined field comes from.
	Relation string `json:"relation,omitempty"`
}

type ReportOption struct {
	Value    any    `json:"value"`
	Label    string `json:"label"`
	LabelKey string `json:"label_key,omitempty"`
	Tone     string `json:"tone,omitempty"`
}

type ReportDataset struct {
	Revision          string `json:"revision,omitempty"`
	Key               string `json:"key"`
	Label             string `json:"label"`
	LabelKey          string `json:"label_key,omitempty"`
	Description       string `json:"description,omitempty"`
	Group             string `json:"group,omitempty"`
	Permission        string `json:"permission,omitempty"`
	DataScopeResource string `json:"data_scope_resource,omitempty"`
	// ViewerKey separates cached results and snapshots of viewers to whom the
	// provider shows different rows or fields beyond DataScopeResource. The
	// provider sets it per request when listing datasets.
	ViewerKey   string           `json:"viewer_key,omitempty"`
	DefaultSort string           `json:"default_sort,omitempty"`
	Fields      []ReportField    `json:"fields"`
	Relations   []ReportRelation `json:"relations,omitempty"`
	Module      string           `json:"module,omitempty"`
}

type ReportDatasets struct {
	Items []ReportDataset `json:"items"`
}

type ReportFilter struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
}

type ReportMetricSpec struct {
	Alias string `json:"alias"`
	Field string `json:"field"`
	Op    string `json:"op"`
	Label string `json:"label,omitempty"`
}

type ReportQuery struct {
	DatasetKey string             `json:"dataset_key"`
	Mode       string             `json:"mode"`
	Fields     []string           `json:"fields,omitempty"`
	Filters    []ReportFilter     `json:"filters,omitempty"`
	AndFilters []ReportFilter     `json:"and_filters,omitempty"`
	FilterMode string             `json:"filter_mode,omitempty"`
	GroupBy    []string           `json:"group_by,omitempty"`
	TimeBucket string             `json:"time_bucket,omitempty"`
	Metrics    []ReportMetricSpec `json:"metrics,omitempty"`
	Sort       []string           `json:"sort,omitempty"`
	Page       int                `json:"page,omitempty"`
	PageSize   int                `json:"page_size,omitempty"`
	WithTotals bool               `json:"with_totals,omitempty"`
	MaxRows    int                `json:"max_rows,omitempty"`
	Joins      []string           `json:"joins,omitempty"`
}

type ReportResult struct {
	Columns []ReportField    `json:"columns"`
	Rows    []map[string]any `json:"rows"`
	Totals  map[string]any   `json:"totals,omitempty"`
	Total   int64            `json:"total"`
}

type ReportQueryHandler func(ctx context.Context, query ReportQuery) (*ReportResult, error)

type ReportPublishedPage struct {
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Icon       string `json:"icon,omitempty"`
	MenuParent string `json:"menu_parent,omitempty"`
	MenuSort   int    `json:"menu_sort,omitempty"`
	Permission string `json:"permission,omitempty"`
}

type ReportPublishedPages struct {
	Items []ReportPublishedPage `json:"items"`
}

var reportIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
var reportDatasetKey = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)

// ReportQueryNamespace handles dataset keys declared at runtime by a module.
// An exact per-dataset handler takes precedence over its namespace.
func ReportQueryNamespace(module string) RequestContract[ReportQuery, *ReportResult] {
	return RequestOf[ReportQuery, *ReportResult]("aula.report.namespace." + module)
}

func reportQueryFallback(name string, input any) string {
	var key, prefix string
	var namespace func(string) string
	switch v := input.(type) {
	case ReportQuery:
		key, prefix, namespace = v.DatasetKey, ReportQueryEventPrefix, func(m string) string { return ReportQueryNamespace(m).Name() }
	case ReportSourceInput:
		key, prefix, namespace = v.DatasetKey, ReportSourceEventPrefix, func(m string) string { return ReportSourceNamespace(m).Name() }
	default:
		return ""
	}
	if name != prefix+key {
		return ""
	}
	module, _, ok := strings.Cut(key, ".")
	if !ok || !reportIdentifier.MatchString(module) {
		return ""
	}
	return namespace(module)
}

// AddReportDataset declares trusted metadata and a typed event executor.
func (kit *Kit) AddReportDataset(spec ReportDataset, handler ReportQueryHandler) error {
	if handler == nil || !reportDatasetKey.MatchString(spec.Key) || len(spec.Fields) == 0 {
		return fmt.Errorf("invalid report dataset %q", spec.Key)
	}
	seen := map[string]bool{}
	for _, field := range spec.Fields {
		if !reportIdentifier.MatchString(field.Name) || seen[field.Name] {
			return fmt.Errorf("invalid or repeated dataset field %q", field.Name)
		}
		seen[field.Name] = true
	}
	if err := validateReportRelations(spec); err != nil {
		return err
	}
	if kit == nil || kit.events == nil {
		return ErrInvalidKit
	}
	for _, registered := range kit.Events().Info() {
		if registered.Name == ReportQueryEventPrefix+spec.Key {
			return fmt.Errorf("duplicate report dataset %q", spec.Key)
		}
	}
	spec = cloneReportDataset(spec)
	spec.Module = kit.ModuleName()
	kit.Events().On(ReportDatasetsEvent, func(ctx context.Context, e *event.EventOf[*ReportDatasets]) error {
		e.Payload.Items = append(e.Payload.Items, cloneReportDataset(spec))
		return nil
	}, event.ListenerName("dataset."+spec.Key))
	return Handle(kit, RequestOf[ReportQuery, *ReportResult](ReportQueryEventPrefix+spec.Key), func(ctx context.Context, q ReportQuery) (*ReportResult, error) {
		ctx, err := kit.ReportContext(ctx)
		if err != nil {
			return nil, err
		}
		if !kit.ReportAllowed(ctx, spec.Permission) {
			return nil, ReportPermissionDenied(spec.Permission)
		}
		check := spec
		if len(q.Joins) > 0 {
			visible, err := kit.CollectReportDatasets(ctx)
			if err != nil {
				return nil, err
			}
			if check, err = ExpandReportDataset(spec, q.Joins, visible); err != nil {
				return nil, err
			}
		}
		if err := ValidateReportQuery(check, q); err != nil {
			return nil, err
		}
		return handler(ctx, defaultReportQuery(check, q))
	}, event.ListenerName("query."+spec.Key), event.Isolate(false))
}

func cloneReportDataset(spec ReportDataset) ReportDataset {
	spec.Fields = slices.Clone(spec.Fields)
	for i := range spec.Fields {
		f := &spec.Fields[i]
		f.Aggregations = slices.Clone(f.Aggregations)
		f.Operators = slices.Clone(f.Operators)
		f.Options = slices.Clone(f.Options)
	}
	spec.Relations = slices.Clone(spec.Relations)
	for i := range spec.Relations {
		r := &spec.Relations[i]
		r.Fields = slices.Clone(r.Fields)
		r.Columns = slices.Clone(r.Columns)
	}
	return spec
}

type reportDatasetsKey struct{}

type reportDatasetsMemo struct {
	info      *auth.Info
	authority string
	items     []ReportDataset
}

// WithReportDatasets collects the datasets the current administrator may
// discover once. CollectReportDatasets then reuses them within the returned
// context instead of asking every module again.
func (kit *Kit) WithReportDatasets(ctx context.Context) (context.Context, error) {
	ctx, err := kit.ReportContext(ctx)
	if err != nil {
		return nil, err
	}
	if _, ok := cachedReportDatasets(ctx); ok {
		return ctx, nil
	}
	authority := reportCacheAuthority(ctx)
	items, err := kit.collectReportDatasets(ctx)
	if err != nil {
		return nil, err
	}
	return context.WithValue(ctx, reportDatasetsKey{}, &reportDatasetsMemo{info: auth.InfoFromContext(ctx), authority: authority, items: items}), nil
}

// Snapshot both the underlying identity and the delegation at collection time.
// Caller.Permissions has omitempty in its public JSON form, so key it separately:
// nil means no additional restriction, whereas an empty slice denies everything.
func reportCacheAuthority(ctx context.Context) string {
	caller, present := CallerFrom(ctx)
	key, err := json.Marshal(struct {
		Auth        *auth.Info
		Caller      Caller
		Present     bool
		Permissions []string
	}{auth.InfoFromContext(ctx), caller, present, caller.Permissions})
	if err != nil {
		return "" // Non-serializable context: collect normally, never reuse.
	}
	return string(key)
}

// cachedReportDatasets only answers for the effective authority at collection.
func cachedReportDatasets(ctx context.Context) ([]ReportDataset, bool) {
	memo, ok := ctx.Value(reportDatasetsKey{}).(*reportDatasetsMemo)
	if !ok || memo.info != auth.InfoFromContext(ctx) || memo.authority == "" || memo.authority != reportCacheAuthority(ctx) {
		return nil, false
	}
	return memo.items, true
}

// CollectReportDatasets returns only datasets the current administrator may discover.
func (kit *Kit) CollectReportDatasets(ctx context.Context) ([]ReportDataset, error) {
	ctx, err := kit.ReportContext(ctx)
	if err != nil {
		return nil, err
	}
	if items, ok := cachedReportDatasets(ctx); ok {
		out := make([]ReportDataset, len(items))
		for i := range items {
			out[i] = cloneReportDataset(items[i])
		}
		return out, nil
	}
	return kit.collectReportDatasets(ctx)
}

func (kit *Kit) collectReportDatasets(ctx context.Context) ([]ReportDataset, error) {
	payload := &ReportDatasets{}
	if err := kit.Events().Emit(ctx, ReportDatasetsEvent, payload); err != nil {
		return nil, err
	}
	out := make([]ReportDataset, 0, len(payload.Items))
	seen := map[string]bool{}
	for _, spec := range payload.Items {
		if seen[spec.Key] {
			return nil, fmt.Errorf("duplicate report dataset %q", spec.Key)
		}
		seen[spec.Key] = true
		if kit.ReportAllowed(ctx, spec.Permission) {
			out = append(out, spec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	// Offer only relations whose target the administrator may also read.
	for i := range out {
		relations := out[i].Relations[:0:0]
		for _, rel := range out[i].Relations {
			target := findReportDataset(out, rel.Target)
			if target == nil {
				continue
			}
			cols, err := relationColumns(rel, *target)
			if err != nil || len(cols) == 0 {
				continue
			}
			rel.Columns = cols
			relations = append(relations, rel)
		}
		out[i].Relations = relations
	}
	return out, nil
}

// QueryReportDataset authorizes and dispatches a validated query across the module event boundary.
func (kit *Kit) QueryReportDataset(ctx context.Context, q ReportQuery) (*ReportResult, error) {
	ctx, err := kit.WithReportDatasets(ctx)
	if err != nil {
		return nil, err
	}
	specs, err := kit.CollectReportDatasets(ctx)
	if err != nil {
		return nil, err
	}
	for _, spec := range specs {
		if spec.Key != q.DatasetKey {
			continue
		}
		spec, err := ExpandReportDataset(spec, q.Joins, specs)
		if err != nil {
			return nil, err
		}
		if err := ValidateReportQuery(spec, q); err != nil {
			return nil, err
		}
		ctx, err = kit.ReportContext(ctx)
		if err != nil {
			return nil, err
		}
		return Request(ctx, kit, RequestOf[ReportQuery, *ReportResult](ReportQueryEventPrefix+spec.Key), defaultReportQuery(spec, q))
	}
	return nil, &HTTPError{Status: 404, Code: "dataset_not_found", Message: "Report dataset not found"}
}

// ReportDimension declares a sortable, filterable dimension with operators appropriate for its type.
func ReportDimension(name, column, label, kind string) ReportField {
	f := ReportField{Name: name, Column: column, Label: label, Type: kind, Role: "dimension", Aggregations: []string{"count", "count_distinct"}, Operators: []string{"eq", "ne", "in", "is_null"}, Sortable: true, Filterable: true, DefaultVisible: true}
	switch kind {
	case "string":
		f.Operators = append(f.Operators, "like")
	case "date", "datetime":
		f.Operators = append(f.Operators, "gt", "gte", "lt", "lte", "between", "relative_date")
		f.Format = kind
	case "number", "money", "duration_ms", "percent":
		f.Operators = append(f.Operators, "gt", "gte", "lt", "lte", "between")
	}
	return f
}

// ReportMeasure declares a numeric metric with the module's permitted aggregations.
func ReportMeasure(name, column, label, kind string, aggregations ...string) ReportField {
	f := ReportDimension(name, column, label, kind)
	f.Role = "metric"
	f.Aggregations = aggregations
	switch kind {
	case "duration_ms":
		f.Format = "duration"
	case "money":
		f.Format = "currency"
	case "percent":
		f.Format = "percent"
	default:
		f.Format = "compact"
	}
	return f
}
