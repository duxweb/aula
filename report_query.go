package aula

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/duxweb/oro"
	"github.com/duxweb/runa/core"
)

func defaultReportQuery(spec ReportDataset, q ReportQuery) ReportQuery {
	if q.DatasetKey == "" {
		q.DatasetKey = spec.Key
	}
	if q.Mode == "" {
		q.Mode = "detail"
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = 20
	}
	if q.Mode == "detail" {
		if len(q.Fields) == 0 {
			for _, f := range spec.Fields {
				if f.DefaultVisible {
					q.Fields = append(q.Fields, f.Name)
				}
			}
			if len(q.Fields) == 0 {
				for _, f := range spec.Fields {
					q.Fields = append(q.Fields, f.Name)
				}
			}
		}
		if len(q.Sort) == 0 && spec.DefaultSort != "" {
			q.Sort = []string{spec.DefaultSort}
		}
	} else if q.Mode == "summary" && len(q.Metrics) == 0 {
		q.Metrics = []ReportMetricSpec{{Alias: "count", Field: "*", Op: "count", Label: "Count"}}
	}
	return q
}

func fieldMap(spec ReportDataset) map[string]ReportField {
	fields := make(map[string]ReportField, len(spec.Fields))
	for _, f := range spec.Fields {
		fields[f.Name] = f
	}
	return fields
}

func reportQueryError(message string, args ...any) error {
	return &HTTPError{Status: 422, Code: "invalid_report_query", Message: fmt.Sprintf(message, args...)}
}

// ValidateReportQuery checks every query identifier before a model or plugin receives it.
func ValidateReportQuery(spec ReportDataset, q ReportQuery) error {
	q = defaultReportQuery(spec, q)
	if q.DatasetKey != spec.Key || (q.Mode != "detail" && q.Mode != "summary") {
		return reportQueryError("Invalid dataset or query mode")
	}
	if q.Page < 1 || q.PageSize < 1 || q.PageSize > 200 || q.Page > math.MaxInt/q.PageSize || q.MaxRows < 0 {
		return reportQueryError("Invalid pagination")
	}
	if q.FilterMode != "" && q.FilterMode != "and" && q.FilterMode != "or" {
		return reportQueryError("Unsupported filter mode %q", q.FilterMode)
	}
	fields := fieldMap(spec)
	joined := map[string]bool{}
	for _, key := range q.Joins {
		_, declared := findReportRelation(spec, key)
		expanded := slices.ContainsFunc(spec.Fields, func(f ReportField) bool { return f.Relation == key })
		if !declared || !expanded || joined[key] {
			return reportQueryError("Unknown or repeated relation %q", key)
		}
		joined[key] = true
	}
	for _, f := range fields {
		if f.Relation != "" && !joined[f.Relation] {
			return reportQueryError("Relation %q is not enabled", f.Relation)
		}
	}
	selected := map[string]bool{}
	if len(q.GroupBy) > 2 || (q.Mode == "detail" && (len(q.GroupBy) != 0 || q.TimeBucket != "")) || (q.Mode == "summary" && len(q.Fields) != 0) {
		return reportQueryError("Invalid grouping or detail projection")
	}
	for _, name := range q.Fields {
		if _, exists := fields[name]; !exists || selected[name] {
			return reportQueryError("Unknown or repeated field %q", name)
		}
		selected[name] = true
	}
	timeGroup := false
	for _, name := range q.GroupBy {
		f, ok := fields[name]
		if !ok || selected[name] || (f.Role != "dimension" && f.Role != "both" && f.Role != "") {
			return reportQueryError("Invalid grouping field %q", name)
		}
		selected[name] = true
		timeGroup = timeGroup || f.Type == "date" || f.Type == "datetime"
	}
	if q.TimeBucket != "" && (!timeGroup || !slices.Contains([]string{"hour", "day", "week", "month"}, q.TimeBucket)) {
		return reportQueryError("Invalid time bucket %q", q.TimeBucket)
	}
	metricAliases := map[string]bool{}
	for _, m := range q.Metrics {
		if !reportIdentifier.MatchString(m.Alias) || metricAliases[m.Alias] || (q.Mode == "summary" && selected[m.Alias]) {
			return reportQueryError("Invalid metric alias %q", m.Alias)
		}
		if !(m.Op == "count" && m.Field == "*") && (!slices.Contains([]string{"count", "sum", "avg", "min", "max", "count_distinct"}, m.Op) || !slices.Contains(fields[m.Field].Aggregations, m.Op)) {
			return reportQueryError("Unsupported aggregation %s(%s)", m.Op, m.Field)
		}
		metricAliases[m.Alias] = true
	}
	for _, sort := range q.Sort {
		name := strings.TrimPrefix(sort, "-")
		if q.Mode == "summary" && metricAliases[name] {
			continue
		}
		if !fields[name].Sortable || (q.Mode == "summary" && !selected[name]) {
			return reportQueryError("Invalid sort field %q", name)
		}
	}
	for _, set := range [][]ReportFilter{q.Filters, q.AndFilters} {
		for _, filter := range set {
			field := fields[filter.Field]
			if !field.Filterable || !slices.Contains(field.Operators, filter.Operator) {
				return reportQueryError("Invalid filter %s on %q", filter.Operator, filter.Field)
			}
			if _, err := reportCondition(filter, core.Now()); err != nil {
				return err
			}
		}
	}
	return nil
}

// Relative report dates use local calendar boundaries, including daylight-saving transitions.
func reportDateRange(macro string, now time.Time) (time.Time, time.Time, error) {
	start, end := oro.DayBounds(now, now.Location())
	switch macro {
	case "today":
	case "yesterday":
		return start.AddDate(0, 0, -1), start, nil
	case "last_7d":
		return end.AddDate(0, 0, -7), end, nil
	case "last_30d":
		return end.AddDate(0, 0, -30), end, nil
	case "this_month":
		start, end = oro.MonthBounds(now, now.Location())
	case "last_month":
		start, _ = oro.MonthBounds(now, now.Location())
		return start.AddDate(0, -1, 0), start, nil
	case "this_quarter":
		start = time.Date(now.Year(), 1+3*((now.Month()-1)/3), 1, 0, 0, 0, 0, now.Location())
		end = start.AddDate(0, 3, 0)
	default:
		return time.Time{}, time.Time{}, reportQueryError("Unknown relative date %q", macro)
	}
	return start, end, nil
}

func reportScalar(value any) bool {
	if value == nil {
		return false
	}
	switch reflect.TypeOf(value).Kind() {
	case reflect.String, reflect.Bool, reflect.Float32, reflect.Float64, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	_, ok := value.(time.Time)
	return ok
}

func reportCondition(f ReportFilter, now time.Time) (oro.Condition, error) {
	col := oro.Field(f.Field)
	switch f.Operator {
	case "in", "between":
		values := reflect.ValueOf(f.Value)
		if !values.IsValid() || (values.Kind() != reflect.Slice && values.Kind() != reflect.Array) || values.Len() == 0 || values.Len() > 1000 || (f.Operator == "between" && values.Len() != 2) {
			break
		}
		items := make([]any, values.Len())
		for i := range items {
			items[i] = values.Index(i).Interface()
			if !reportScalar(items[i]) {
				return oro.Condition{}, reportQueryError("Invalid list element for %q", f.Field)
			}
		}
		if f.Operator == "between" {
			return col.Between(items[0], items[1]), nil
		}
		return col.In(items...), nil
	case "relative_date":
		name, _ := f.Value.(string)
		start, end, err := reportDateRange(name, now)
		if err != nil {
			return oro.Condition{}, err
		}
		return oro.Time(f.Field).InRange(start, end), nil
	case "is_null":
		if f.Value == nil || f.Value == true {
			return col.IsNull(), nil
		}
		if f.Value == false {
			return col.IsNotNull(), nil
		}
	case "like":
		if v, ok := f.Value.(string); ok {
			return col.Like(v), nil
		}
	default:
		if reportScalar(f.Value) {
			switch f.Operator {
			case "eq":
				return col.Eq(f.Value), nil
			case "ne":
				return col.NotEq(f.Value), nil
			case "gt":
				return col.Gt(f.Value), nil
			case "gte":
				return col.Gte(f.Value), nil
			case "lt":
				return col.Lt(f.Value), nil
			case "lte":
				return col.Lte(f.Value), nil
			}
		}
	}
	return oro.Condition{}, reportQueryError("Invalid %q filter on %q", f.Operator, f.Field)
}
