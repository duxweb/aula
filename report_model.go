package aula

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
)

// AddModelReportDataset exposes only the fields declared by the module and applies
// the model's scopes before deriving, filtering, or aggregating their values.
// It also serves the dataset's projection so other datasets may relate to it.
func (kit *Kit) AddModelReportDataset[T any](spec ReportDataset) error {
	spec = cloneReportDataset(spec)
	err := kit.AddReportDataset(spec, func(ctx context.Context, q ReportQuery) (*ReportResult, error) {
		src, schema, err := modelReportSource[T](ctx, kit, spec, spec.Fields, true)
		if err != nil {
			return nil, err
		}
		db := src.db
		base, expanded, err := kit.JoinReportRelations(ctx, db, schema.Connection, src.query, spec, q.Joins)
		if err != nil {
			return nil, err
		}
		dialect, err := db.Dialect()
		if err != nil {
			return nil, err
		}
		return queryReportSource(ctx, db, dialect, base, expanded, q, src.ties)
	})
	if err != nil {
		return err
	}
	return Handle(kit, ReportSourceOf(spec.Key), func(ctx context.Context, in ReportSourceInput) (*ReportSource, error) {
		ctx, err := kit.ReportContext(ctx)
		if err != nil {
			return nil, err
		}
		if !kit.ReportAllowed(ctx, spec.Permission) {
			return nil, ReportPermissionDenied(spec.Permission)
		}
		fields := make([]ReportField, 0, len(in.Fields))
		all := fieldMap(spec)
		for _, name := range in.Fields {
			f, ok := all[name]
			if !ok {
				return nil, reportQueryError("Unknown field %q", name)
			}
			fields = append(fields, f)
		}
		src, schema, err := modelReportSource[T](ctx, kit, spec, fields, false)
		if err != nil {
			return nil, err
		}
		return &ReportSource{Connection: schema.Connection, Query: src.query}, nil
	}, event.ListenerName("source."+spec.Key), event.Isolate(false))
}

type modelSource struct {
	db    *oro.DB
	query *oro.TableQuery
	ties  []string
}

// modelReportSource projects the declared fields of a scoped model query. With
// keys set it also exposes the primary key columns used as stable sort ties.
func modelReportSource[T any](ctx context.Context, kit *Kit, spec ReportDataset, fields []ReportField, keys bool) (*modelSource, *oro.ModelSchema, error) {
	if kit.DB() == nil {
		return nil, nil, fmt.Errorf("database unavailable for %s", spec.Key)
	}
	schema, err := oro.SchemaOf[T](kit.DB())
	if err != nil {
		return nil, nil, err
	}
	db := kit.DB()
	if schema.Connection != "" {
		db = db.Connection(schema.Connection)
	}
	dialect, err := db.Dialect()
	if err != nil {
		return nil, nil, err
	}
	source := db.Use[T]()
	if spec.DataScopeResource != "" {
		source, err = ScopedQuery(kit, ctx, spec.DataScopeResource, source, false)
		if err != nil {
			return nil, nil, err
		}
	}
	selects := make([]any, 0, len(fields)+len(schema.PrimaryColumns))
	for _, f := range fields {
		name := f.Column
		if name == "" {
			name = f.Name
		}
		actual, ok := schema.FieldByGo[name]
		if !ok {
			actual, ok = schema.FieldByDB[name]
		}
		if !ok || actual.Virtual || actual.Ignore {
			return nil, nil, fmt.Errorf("report field %s references unknown model column %s", f.Name, name)
		}
		expr := dialect.QuoteIdent(actual.Column)
		if f.Type == "duration_ms" && schema.Type.FieldByIndex(actual.Index).Type == reflect.TypeFor[time.Duration]() {
			expr = "(" + expr + " / 1000000.0)"
		}
		selects = append(selects, oro.Raw(expr+" AS "+dialect.QuoteIdent(f.Name)))
	}
	var ties []string
	if keys {
		ties = make([]string, len(schema.PrimaryColumns))
		for i, primary := range schema.PrimaryColumns {
			alias := fmt.Sprintf("__report_pk%d", i)
			for slices.ContainsFunc(spec.Fields, func(f ReportField) bool { return f.Name == alias }) {
				alias += "_"
			}
			selects = append(selects, oro.Raw(dialect.QuoteIdent(primary)+" AS "+dialect.QuoteIdent(alias)))
			ties[i] = alias
		}
	}
	return &modelSource{db: db, query: db.From(oro.Query(source.Select(selects...)).As("report_source")), ties: ties}, schema, nil
}

// QueryReportSource filters, aggregates and paginates a module-owned, scoped
// projection in SQL. The source must expose each declared field under its Name.
func QueryReportSource(ctx context.Context, db *oro.DB, source *oro.TableQuery, spec ReportDataset, q ReportQuery, ties ...string) (*ReportResult, error) {
	if err := ValidateReportQuery(spec, q); err != nil {
		return nil, err
	}
	dialect, err := db.Dialect()
	if err != nil {
		return nil, err
	}
	return queryReportSource(ctx, db, dialect, source, spec, defaultReportQuery(spec, q), ties)
}

func queryReportSource(ctx context.Context, db *oro.DB, dialect oro.Dialect, base *oro.TableQuery, spec ReportDataset, q ReportQuery, ties []string) (*ReportResult, error) {
	var err error
	now := core.Now()
	for i, set := range [][]ReportFilter{q.Filters, q.AndFilters} {
		if len(set) == 0 {
			continue
		}
		conditions := make([]oro.Condition, len(set))
		for j, f := range set {
			conditions[j], err = reportCondition(f, now)
			if err != nil {
				return nil, err
			}
		}
		if i == 0 && q.FilterMode == "or" {
			base = base.Where(oro.Or(conditions...))
		} else {
			base = base.Where(oro.And(conditions...))
		}
	}
	return runModelReport(ctx, db, dialect, base, spec, q, ties)
}

func runModelReport(ctx context.Context, db *oro.DB, dialect oro.Dialect, base *oro.TableQuery, spec ReportDataset, q ReportQuery, ties []string) (*ReportResult, error) {
	fields := fieldMap(spec)
	result := &ReportResult{Columns: []ReportField{}, Rows: []map[string]any{}}
	var aggregate []any
	for _, metric := range q.Metrics {
		col := dialect.QuoteIdent(metric.Field)
		if metric.Field == "*" {
			col = "*"
		}
		op := strings.ToUpper(metric.Op)
		if op == "COUNT_DISTINCT" {
			op = "COUNT"
			col = "DISTINCT " + col
		}
		aggregate = append(aggregate, oro.Raw(op+"("+col+") AS "+dialect.QuoteIdent(metric.Alias)))
	}
	if q.WithTotals && len(aggregate) > 0 {
		row, err := base.Select(aggregate...).First(ctx)
		if err != nil {
			return nil, err
		}
		for _, metric := range q.Metrics {
			kind := fields[metric.Field].Type
			if metric.Op == "count" || metric.Op == "count_distinct" {
				kind = "number"
			}
			row[metric.Alias] = reportValue(row[metric.Alias], kind)
		}
		result.Totals = row
	}
	page := base
	if q.Mode == "summary" {
		// Compute bucket columns in a derived table. GROUP BY then addresses
		// the derived value consistently on SQLite, PostgreSQL and MySQL.
		var prep, groupSelect []any
		var grouped []string
		for _, name := range q.GroupBy {
			f := fields[name]
			result.Columns = append(result.Columns, f)
			expr := dialect.QuoteIdent(name)
			if q.TimeBucket != "" && (f.Type == "date" || f.Type == "datetime") {
				var err error
				expr, err = reportBucket(dialect.Name(), expr, q.TimeBucket)
				if err != nil {
					return nil, err
				}
			}
			alias := fmt.Sprintf("__report_group%d", len(prep))
			for fields[alias].Name != "" {
				alias += "_"
			}
			grouped = append(grouped, alias)
			prep = append(prep, oro.Raw(expr+" AS "+dialect.QuoteIdent(alias)))
			groupSelect = append(groupSelect, oro.Raw(dialect.QuoteIdent(alias)+" AS "+dialect.QuoteIdent(name)))
		}
		if len(prep) > 0 {
			needed := map[string]bool{}
			for _, m := range q.Metrics {
				if m.Field != "*" && !needed[m.Field] {
					prep = append(prep, m.Field)
					needed[m.Field] = true
				}
			}
			page = db.From(oro.Query(base.Select(prep...)).As("report_groups")).GroupBy(grouped...)
		}
		page = page.Select(append(groupSelect, aggregate...)...)
		// Sorting output aliases on the outer table avoids collisions between
		// metric aliases and input columns and counts the grouped result.
		page = db.From(oro.Query(page).As("report_summary"))
		ties = q.GroupBy
		for _, m := range q.Metrics {
			f := fields[m.Field]
			f.Name = m.Alias
			f.Column = ""
			f.Label = m.Label
			if f.Label == "" {
				f.Label = m.Alias
			}
			f.LabelKey = ""
			f.Role = "metric"
			f.Sortable = true
			f.Filterable = false
			f.DrillLink = ""
			if m.Op == "count" || m.Op == "count_distinct" {
				f.Type = "number"
				f.Format = "compact"
				f.Dictionary = ""
				f.Options = nil
			}
			result.Columns = append(result.Columns, f)
		}
	} else {
		var cols []any
		for _, name := range q.Fields {
			cols = append(cols, name)
			result.Columns = append(result.Columns, fields[name])
		}
		page = page.Select(cols...)
	}
	total, err := page.Count(ctx)
	if err != nil {
		return nil, err
	}
	if q.MaxRows > 0 && total > int64(q.MaxRows) {
		total = int64(q.MaxRows)
	}
	result.Total = total
	offset := (q.Page - 1) * q.PageSize
	if int64(offset) >= total {
		return result, nil
	}
	ordered := map[string]bool{}
	for _, sort := range q.Sort {
		name := strings.TrimPrefix(sort, "-")
		ordered[name] = true
		if sort != name {
			page = page.OrderByDesc(name)
		} else {
			page = page.OrderBy(name)
		}
	}
	for _, name := range ties {
		if !ordered[name] {
			page = page.OrderBy(name)
		}
	}
	rows, err := page.Offset(offset).Limit(min(q.PageSize, int(total-int64(offset)))).Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		for _, col := range result.Columns {
			row[col.Name] = reportValue(row[col.Name], col.Type)
		}
		result.Rows = append(result.Rows, row)
	}
	return result, nil
}

// Drivers may return DECIMAL, text and boolean columns as raw bytes.
func reportValue(value any, kind string) any {
	switch v := value.(type) {
	case []byte:
		value = string(v)
	case oro.Decimal:
		value = string(v)
	}
	switch kind {
	case "number", "money", "duration_ms", "percent":
		if text, ok := value.(string); ok {
			if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
				return integer
			}
			if integer, err := strconv.ParseUint(text, 10, 64); err == nil {
				return integer
			}
			if decimal, err := strconv.ParseFloat(text, 64); err == nil {
				return decimal
			}
		}
	case "bool":
		switch x := value.(type) {
		case int64:
			return x != 0
		case int:
			return x != 0
		case string:
			if flag, err := strconv.ParseBool(x); err == nil {
				return flag
			}
		}
	}
	return value
}

func reportBucket(driver, col, bucket string) (string, error) {
	switch oro.NormalizeDialectName(driver) {
	case oro.DialectSQLite:
		// Modernc may serialize a UTC timestamp with its Go zone suffix.
		value := "substr(" + col + ", 1, 19)"
		if bucket == "week" {
			return "date(" + value + ", '-6 days', 'weekday 1')", nil
		}
		format := map[string]string{"month": "%Y-%m-01", "day": "%Y-%m-%d", "hour": "%Y-%m-%d %H:00"}[bucket]
		return "strftime('" + format + "', " + value + ")", nil
	case oro.DialectPgSQL:
		format := "YYYY-MM-DD"
		if bucket == "hour" {
			format += " HH24:MI"
		}
		return "to_char(date_trunc('" + bucket + "', " + col + "), '" + format + "')", nil
	case oro.DialectMySQL:
		if bucket == "week" {
			return "DATE_FORMAT(DATE_SUB(DATE(" + col + "), INTERVAL WEEKDAY(" + col + ") DAY), '%Y-%m-%d')", nil
		}
		format := map[string]string{"month": "%Y-%m-01", "day": "%Y-%m-%d", "hour": "%Y-%m-%d %H:00"}[bucket]
		return "DATE_FORMAT(" + col + ", '" + format + "')", nil
	default:
		return "", fmt.Errorf("unsupported report time bucket dialect %s", driver)
	}
}
