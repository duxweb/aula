package aula

import (
	"context"
	"math"
	"net/http"
	"strings"

	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
	"github.com/duxweb/runa/crud/orostore"
	runaresource "github.com/duxweb/runa/resource"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/validate"
)

// PageQuery is an embeddable query struct for typed public/member /api endpoints.
// Runa's route.Get/Post[In, Out] flattens anonymous embedded structs into query
// bindings and OpenAPI 3.1 parameters automatically.
type PageQuery struct {
	Page          int    `query:"page" default:"1" desc:"Page number (1-based)"`
	PageSize      int    `query:"pageSize" default:"20" desc:"Items per page (max 100)"`
	Keyword       string `query:"keyword" desc:"Search keyword"`
	Sort          string `query:"sort" desc:"Sort expression, e.g. created_at:desc or -created_at"`
	CreatedAfter  string `query:"created_at[gte]" desc:"Filter start date/time (YYYY-MM-DD or RFC3339)"`
	CreatedBefore string `query:"created_at[lte]" desc:"Filter end date/time (YYYY-MM-DD or RFC3339)"`
}

// Normalize returns bounded (page, pageSize, offset) with page >= 1 and 1 <= pageSize <= 100.
func (q PageQuery) Normalize() (page, pageSize, offset int) {
	page = q.Page
	if page <= 0 {
		page = 1
	}
	pageSize = q.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	// Keep this legacy, non-error API safe even when used directly.
	page = min(page, math.MaxInt/pageSize)
	return page, pageSize, (page - 1) * pageSize
}

// PageMeta carries standard SQL pagination metadata for API responses.
type PageMeta struct {
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	HasMore  bool  `json:"hasMore,omitempty"`
}

// PageResult is the standard paginated API envelope (`{"data": [...], "meta": {...}}`)
// with full typed OpenAPI 3.1 schema derivation.
type PageResult[T any] struct {
	Data []T      `json:"data"`
	Meta PageMeta `json:"meta"`
}

// QueryHelper chains common SQL filters, search, date-range, allowlisted sorting,
// and SQL-only pagination onto an Oro ModelQuery.
type QueryHelper[Model any] struct {
	query *oro.ModelQuery[Model]
	pq    PageQuery
}

// QueryOf wraps an Oro ModelQuery with a PageQuery for fluent SQL-only filtering and pagination.
func QueryOf[Model any](q *oro.ModelQuery[Model], pq PageQuery) *QueryHelper[Model] {
	return &QueryHelper[Model]{query: q, pq: pq}
}

// Query returns the underlying *oro.ModelQuery[Model] for custom clauses.
func (h *QueryHelper[Model]) Query() *oro.ModelQuery[Model] {
	return h.query
}

// Where forwards an arbitrary Where clause to the underlying Oro query.
func (h *QueryHelper[Model]) Where(cond any, args ...any) *QueryHelper[Model] {
	h.query = h.query.Where(cond, args...)
	return h
}

// Apply attaches reusable Oro scopes to the query.
func (h *QueryHelper[Model]) Apply(scopes ...oro.Scope[Model]) *QueryHelper[Model] {
	if len(scopes) > 0 {
		h.query = h.query.Scope(scopes...)
	}
	return h
}

// Eq adds `Where(field, value)` when value is non-empty/non-zero.
func (h *QueryHelper[Model]) Eq(field string, value any) *QueryHelper[Model] {
	switch v := value.(type) {
	case nil:
		return h
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return h
		}
		h.query = h.query.Where(field, trimmed)
	case uint64:
		if v == 0 {
			return h
		}
		h.query = h.query.Where(field, v)
	case int64:
		if v == 0 {
			return h
		}
		h.query = h.query.Where(field, v)
	case int:
		if v == 0 {
			return h
		}
		h.query = h.query.Where(field, v)
	default:
		h.query = h.query.Where(field, value)
	}
	return h
}

// In adds `Where(oro.Field(field).In(values...))` when values is non-empty.
func (h *QueryHelper[Model]) In(field string, values ...any) *QueryHelper[Model] {
	if len(values) == 0 {
		return h
	}
	h.query = h.query.Where(oro.Field(field).In(values...))
	return h
}

// Search applies case-insensitive substring matching across one or more fields when Keyword is non-empty.
func (h *QueryHelper[Model]) Search(fields ...string) *QueryHelper[Model] {
	kw := strings.TrimSpace(h.pq.Keyword)
	if kw == "" || len(fields) == 0 {
		return h
	}
	conds := make([]oro.Condition, 0, len(fields))
	for _, field := range fields {
		if strings.TrimSpace(field) != "" {
			conds = append(conds, oro.Field(field).ContainsFold(kw))
		}
	}
	if len(conds) == 1 {
		h.query = h.query.Where(conds[0])
	} else if len(conds) > 1 {
		h.query = h.query.Where(oro.Or(conds...))
	}
	return h
}

// DateRange filters `field` using PageQuery's CreatedAfter / CreatedBefore parameters.
// Bare dates (YYYY-MM-DD) for CreatedBefore cover the entire end day.
func (h *QueryHelper[Model]) DateRange(field string) *QueryHelper[Model] {
	h.query, _ = applyDateRange(h.query, field, h.pq.CreatedAfter, h.pq.CreatedBefore)
	return h
}

func applyDateRange[M any](query *oro.ModelQuery[M], field, after, before string) (*oro.ModelQuery[M], bool) {
	start, hasStart := rangeTime(after)
	if hasStart {
		query = query.Where(oro.Field(field).Gte(start))
	}
	end, hasEnd := rangeTime(before)
	if hasEnd {
		if len(strings.TrimSpace(before)) == len("2006-01-02") {
			query = query.Where(oro.Field(field).Lt(end.AddDate(0, 0, 1)))
		} else {
			query = query.Where(oro.Field(field).Lte(end))
		}
	}
	return query, hasStart || hasEnd
}

// AllowedSorts applies a validated sort expression from PageQuery.Sort against `allowed`
// (mapping API sort key -> Oro struct field name), falling back to defaultField / defaultDesc.
func (h *QueryHelper[Model]) AllowedSorts(defaultField string, defaultDesc bool, allowed map[string]string) *QueryHelper[Model] {
	raw := strings.TrimSpace(h.pq.Sort)
	if raw != "" && len(allowed) > 0 {
		desc := false
		key := raw
		if strings.HasPrefix(key, "-") {
			desc = true
			key = strings.TrimPrefix(key, "-")
		} else if parts := strings.SplitN(key, ":", 2); len(parts) == 2 {
			key = strings.TrimSpace(parts[0])
			desc = strings.EqualFold(strings.TrimSpace(parts[1]), "desc")
		}
		if col, ok := allowed[strings.ToLower(strings.TrimSpace(key))]; ok && col != "" {
			if desc {
				h.query = h.query.OrderByDesc(col)
			} else {
				h.query = h.query.OrderBy(col)
			}
			return h
		}
	}
	if defaultField != "" {
		if defaultDesc {
			h.query = h.query.OrderByDesc(defaultField)
		} else {
			h.query = h.query.OrderBy(defaultField)
		}
	}
	return h
}

// Checked returns the normalized page parameters or a client error on overflow.
func (q PageQuery) Checked() (int, int, int, error) {
	page, size, offset := q.Normalize()
	if q.Page > page {
		return 0, 0, 0, &HTTPError{Status: http.StatusBadRequest, Code: "invalid_page", Message: "Page offset is too large"}
	}
	return page, size, offset, nil
}

// Paginate executes SQL COUNT + LIMIT/OFFSET and returns a standard PageResult.
func (h *QueryHelper[Model]) Paginate(ctx context.Context) (*PageResult[*Model], error) {
	page, size, offset, err := h.pq.Checked()
	if err != nil {
		return nil, err
	}
	result, err := h.query.Paginate(size).Page(ctx, page)
	if err != nil {
		return nil, err
	}
	return pageResult(result.Items, PageMeta{Page: page, PageSize: size, Total: result.Total, HasMore: int64(offset)+int64(len(result.Items)) < result.Total}), nil
}

// SimplePaginate fetches pageSize+1 rows without COUNT(*) and sets Meta.HasMore.
func (h *QueryHelper[Model]) SimplePaginate(ctx context.Context) (*PageResult[*Model], error) {
	page, size, _, err := h.pq.Checked()
	if err != nil {
		return nil, err
	}
	result, err := h.query.SimplePaginate(ctx, page, size)
	if err != nil {
		return nil, err
	}
	return pageResult(result.Items, PageMeta{Page: page, PageSize: size, HasMore: result.HasMore}), nil
}

func pageResult[T any](rows []T, meta PageMeta) *PageResult[T] {
	if rows == nil {
		rows = []T{}
	}
	return &PageResult[T]{Data: rows, Meta: meta}
}

// APIResourceBuilder registers a lightweight Runa CRUD resource on any /api route.Group
// (public or member-authenticated) without admin menus or admin RBAC permissions.
type APIResourceBuilder[Model any] struct {
	kit        *Kit
	group      *route.Group
	name       string
	path       string
	summary    string
	actions    []crud.Action
	search     []string
	filters    []filter.Filter
	ranges     [][2]string
	sorts      [][2]string
	sortFields []crud.SortField
	ownerField string
	ownerFn    func(*route.Context) (any, error)
	scrollMode bool
	pageSize   int
	pageMax    int
	configure  []func(*crud.Builder[Model, *oro.ModelQuery[Model]])
	store      crud.Store[Model, *oro.ModelQuery[Model]]
}

// APIResource creates a declarative CRUD/list resource mounted on a public or member /api group.
func APIResource[Model any](kit *Kit, group *route.Group, name, path string) *APIResourceBuilder[Model] {
	if group == nil && kit != nil {
		group = kit.API().Group
	}
	return &APIResourceBuilder[Model]{
		kit:      kit,
		group:    group,
		name:     name,
		path:     path,
		actions:  []crud.Action{crud.ListAction, crud.ShowAction},
		pageSize: 20,
		pageMax:  100,
	}
}

func (b *APIResourceBuilder[Model]) Actions(actions ...crud.Action) *APIResourceBuilder[Model] {
	b.actions = append([]crud.Action(nil), actions...)
	return b
}

func (b *APIResourceBuilder[Model]) Summary(summary string) *APIResourceBuilder[Model] {
	b.summary = summary
	return b
}

func (b *APIResourceBuilder[Model]) Page(size, max int) *APIResourceBuilder[Model] {
	b.scrollMode = false
	b.pageSize = size
	b.pageMax = max
	return b
}

func (b *APIResourceBuilder[Model]) Scroll(limit, max int) *APIResourceBuilder[Model] {
	b.scrollMode = true
	b.pageSize = limit
	b.pageMax = max
	return b
}

func (b *APIResourceBuilder[Model]) Search(fields ...string) *APIResourceBuilder[Model] {
	b.search = append(b.search, fields...)
	return b
}

func (b *APIResourceBuilder[Model]) Filters(filters ...filter.Filter) *APIResourceBuilder[Model] {
	b.filters = append(b.filters, filters...)
	return b
}

func (b *APIResourceBuilder[Model]) DateRange(name, field string) *APIResourceBuilder[Model] {
	b.ranges = append(b.ranges, [2]string{name, field})
	return b
}

func (b *APIResourceBuilder[Model]) Sort(field, direction string) *APIResourceBuilder[Model] {
	b.sorts = append(b.sorts, [2]string{field, direction})
	return b
}

func (b *APIResourceBuilder[Model]) SortFields(fields ...crud.SortField) *APIResourceBuilder[Model] {
	b.sortFields = append(b.sortFields, fields...)
	return b
}

// Owner scopes all queries (list/show/edit/delete) to the resolved owner value.
func (b *APIResourceBuilder[Model]) Owner(field string, resolver func(*route.Context) (any, error)) *APIResourceBuilder[Model] {
	b.ownerField = field
	b.ownerFn = resolver
	return b
}

func (b *APIResourceBuilder[Model]) Store(store crud.Store[Model, *oro.ModelQuery[Model]]) *APIResourceBuilder[Model] {
	b.store = store
	return b
}

func (b *APIResourceBuilder[Model]) CRUD(configure func(*crud.Builder[Model, *oro.ModelQuery[Model]])) *APIResourceBuilder[Model] {
	b.configure = append(b.configure, configure)
	return b
}

// Register mounts the CRUD routes on the API group and enriches OpenAPI query metadata.
func (b *APIResourceBuilder[Model]) Register() error {
	if b.kit == nil || b.group == nil {
		return nil
	}
	res := runaresource.New(b.group, b.path).Name(b.name).Meta("module", b.kit.ModuleName())
	if b.summary != "" {
		res.Summary(b.summary)
	}
	store := b.store
	if store == nil {
		store = orostore.Store[Model](b.kit.DB())
	}
	cb := crud.New(res, store).
		Actions(b.actions...).
		PageFields(crud.PageFields{Page: "page", PageSize: "pageSize"}).
		ListDataField("data")
	if len(b.filters) > 0 {
		cb.Filters(b.filters...)
	}
	for _, s := range b.sorts {
		cb.Sort(s[0], s[1])
	}
	if len(b.sortFields) > 0 {
		cb.SortFields(b.sortFields...)
	}
	if b.scrollMode {
		cb.Scroll(b.pageSize, b.pageMax)
	} else {
		cb.Page(b.pageSize, b.pageMax)
	}
	if b.ownerField != "" && b.ownerFn != nil {
		ownerField := b.ownerField
		ownerFn := b.ownerFn
		cb.Query(func(c *crud.Context[Model], query *oro.ModelQuery[Model]) (*oro.ModelQuery[Model], error) {
			owner, err := ownerFn(c.Context)
			if err != nil {
				return nil, c.Error(http.StatusUnauthorized, err)
			}
			return query.Where(ownerField, owner), nil
		})
	}
	if len(b.search) > 0 {
		fields := append([]string(nil), b.search...)
		cb.ListQuery(func(c *crud.Context[Model], query *oro.ModelQuery[Model]) (*oro.ModelQuery[Model], error) {
			kw := strings.TrimSpace(c.Request().URL.Query().Get("keyword"))
			if kw == "" {
				return query, nil
			}
			c.MarkFiltered()
			conds := make([]oro.Condition, 0, len(fields))
			for _, f := range fields {
				conds = append(conds, oro.Field(f).ContainsFold(kw))
			}
			return query.Where(oro.Or(conds...)), nil
		})
	}
	for _, item := range b.ranges {
		name, field := item[0], item[1]
		cb.ListQuery(func(c *crud.Context[Model], query *oro.ModelQuery[Model]) (*oro.ModelQuery[Model], error) {
			values := c.Request().URL.Query()
			filtered, applied := applyDateRange(query, field, values.Get(name+"[gte]"), values.Get(name+"[lte]"))
			if applied {
				c.MarkFiltered()
			}
			return filtered, nil
		})
	}
	for _, configure := range b.configure {
		configure(cb)
	}
	// Enrich list route OpenAPI InputFields with keyword and date range parameters.
	if listRoute := cb.Route(crud.ListAction); listRoute != nil && listRoute.SchemaDef != nil {
		extra := make([]validate.FieldSchema, 0, 1+len(b.ranges)*2)
		if len(b.search) > 0 {
			extra = append(extra, validate.FieldSchema{Source: "query", Name: "keyword", Field: "keyword"})
		}
		for _, item := range b.ranges {
			extra = append(extra,
				validate.FieldSchema{Source: "query", Name: item[0] + "[gte]", Field: item[0] + "_gte"},
				validate.FieldSchema{Source: "query", Name: item[0] + "[lte]", Field: item[0] + "_lte"},
			)
		}
		if len(extra) > 0 {
			listRoute.SchemaDef.InputFields = append(listRoute.SchemaDef.InputFields, extra...)
		}
	}
	return nil
}
