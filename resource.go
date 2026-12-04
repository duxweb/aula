package aula

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/crud"
	"github.com/duxweb/runa/crud/filter"
	"github.com/duxweb/runa/crud/orostore"
	runaresource "github.com/duxweb/runa/resource"
)

// ResourcePageRoute is an explicitly addressable page, outside a form layer.
type ResourcePageRoute struct {
	Action string
	Path   string
	Source string
}

// ResourceDefinition connects an API resource to its list and independent pages.
// Form layers and their presentation remain in the page JSON.
type ResourceDefinition struct {
	Name         string
	Module       string
	Path         string
	FrontendPath string
	Page         string
	Label        string
	LabelKey     string
	Icon         string
	LabelField   string
	Fields       []string
	Routes       []ResourcePageRoute
}

// ResourceOption describes a registered admin resource that can be referenced
// by cross-module selectors, relation pickers, or automation forms.
type ResourceOption struct {
	Name       string   `json:"name"`
	Module     string   `json:"module,omitempty"`
	Path       string   `json:"path"`
	Label      string   `json:"label"`
	Icon       string   `json:"icon,omitempty"`
	LabelField string   `json:"label_field"`
	ValueField string   `json:"value_field"`
	Fields     []string `json:"fields,omitempty"`
}

type resourceRegistry struct {
	mu    sync.RWMutex
	items map[string]ResourceDefinition
}

// Resources returns a stable, independent snapshot of page/API associations.
func (kit *Kit) Resources() []ResourceDefinition {
	kit.resources.mu.RLock()
	defer kit.resources.mu.RUnlock()
	items := make([]ResourceDefinition, 0, len(kit.resources.items))
	for _, item := range kit.resources.items {
		item.Routes = append([]ResourcePageRoute(nil), item.Routes...)
		item.Fields = append([]string(nil), item.Fields...)
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// RegisterResource records an admin resource in the shared catalog for modules
// that mount custom CRUD routes without using aula.Resource[Model].
func (kit *Kit) RegisterResource(definition ResourceDefinition) error {
	if definition.Name == "" || strings.Trim(definition.Name, ". ") != definition.Name {
		return fmt.Errorf("aula: invalid resource name %q", definition.Name)
	}
	if !validResourcePath(definition.Path) {
		return fmt.Errorf("aula: resource %s requires an absolute API path", definition.Name)
	}
	if definition.Label == "" {
		return fmt.Errorf("aula: resource %s requires a label", definition.Name)
	}
	if definition.Module == "" {
		definition.Module = kit.ModuleName()
	}
	if definition.LabelField == "" {
		definition.LabelField = "name"
	}
	definition.Routes = append([]ResourcePageRoute(nil), definition.Routes...)
	definition.Fields = append([]string(nil), definition.Fields...)
	kit.resources.mu.Lock()
	defer kit.resources.mu.Unlock()
	if _, exists := kit.resources.items[definition.Name]; exists {
		return fmt.Errorf("aula: resource %s is already registered", definition.Name)
	}
	kit.resources.items[definition.Name] = definition
	return nil
}

// ResourceOptions returns localized, referenceable admin resources that expose
// both a GET list endpoint and a GET single-record endpoint, filtered by the
// caller's list permission when an authenticated identity is present in ctx.
func (kit *Kit) ResourceOptions(ctx context.Context, locale string) []ResourceOption {
	hasList := map[string]bool{}
	hasShow := map[string]bool{}
	for _, r := range kit.RouteRegistry().Routes() {
		if r.Method != http.MethodGet || !strings.HasPrefix(r.FullPath, "/api/admin/") {
			continue
		}
		if idx := strings.Index(r.FullPath, "/{"); idx > 0 {
			rest := r.FullPath[idx+2:]
			if strings.HasSuffix(rest, "}") && !strings.Contains(rest, "/") {
				hasShow[r.FullPath[:idx]] = true
			}
			continue
		}
		hasList[r.FullPath] = true
	}
	_, hasCaller := CallerFrom(ctx)
	checkPerm := auth.InfoFromContext(ctx) != nil || hasCaller
	t := kit.TranslatorFor(locale)
	defs := kit.Resources()
	options := make([]ResourceOption, 0, len(defs))
	for _, def := range defs {
		apiPath := "/api/admin" + def.Path
		if !hasList[apiPath] || !hasShow[apiPath] {
			continue
		}
		if checkPerm && !kit.ReportAllowed(ctx, def.Name+".list") {
			continue
		}
		label := t(def.LabelKey, def.Label)
		if label == "" {
			label = def.Name
		}
		labelField := def.LabelField
		if labelField == "" {
			labelField = "name"
		}
		options = append(options, ResourceOption{
			Name:       def.Name,
			Module:     def.Module,
			Path:       strings.TrimPrefix(def.Path, "/"),
			Label:      label,
			Icon:       def.Icon,
			LabelField: labelField,
			ValueField: "id",
			Fields:     append([]string(nil), def.Fields...),
		})
	}
	return options
}

// ResourceBuilder configures one module resource before registration.
type ResourceBuilder[Model any] struct {
	kit        *Kit
	definition ResourceDefinition
	label      string
	labelKey   string
	labelField string
	icon       string
	parent     string
	sort       int
	summary    string
	group      []func(*runaresource.Resource)
	search     []string
	ranges     [][2]string
	names      []relatedName
	filters    []filter.Filter
	configure  []func(*crud.Builder[Model, *oro.ModelQuery[Model]])
	store      crud.Store[Model, *oro.ModelQuery[Model]]
	dataScope  *DataScopeFields
}

// Resource binds Runa CRUD, pagination, permissions and module pages in one place.
// Runa's builder retains its query type so Oro query hooks stay typed.
func Resource[Model any](kit *Kit, name, path string) *ResourceBuilder[Model] {
	return &ResourceBuilder[Model]{kit: kit, definition: ResourceDefinition{
		Name: name, Module: kit.ModuleName(), Path: path, FrontendPath: path,
	}}
}

// Label names the resource: for its permissions, for its page routes and for
// a menu that points at them. It takes the English fallback and the
// translation key, and every resource needs one.
func (builder *ResourceBuilder[Model]) Label(label, key string) *ResourceBuilder[Model] {
	builder.label, builder.labelKey = label, key
	return builder
}

// LabelField overrides the default display field inferred from Model.
func (builder *ResourceBuilder[Model]) LabelField(field string) *ResourceBuilder[Model] {
	builder.labelField = strings.TrimSpace(field)
	return builder
}

// Icon sets the default icon of a menu that points at the list page.
func (builder *ResourceBuilder[Model]) Icon(icon string) *ResourceBuilder[Model] {
	builder.icon = icon
	return builder
}

// Parent declares the preset directory that holds the list page's menu when
// the module is installed. Without one the preset menu is top-level.
func (builder *ResourceBuilder[Model]) Parent(alias string) *ResourceBuilder[Model] {
	builder.parent = alias
	return builder
}

// Sort orders the preset menu among its siblings.
func (builder *ResourceBuilder[Model]) Sort(sort int) *ResourceBuilder[Model] {
	builder.sort = sort
	return builder
}

// FrontendPath overrides the list URL when it differs from the API resource path.
func (builder *ResourceBuilder[Model]) FrontendPath(path string) *ResourceBuilder[Model] {
	builder.definition.FrontendPath = path
	return builder
}

// Page registers the list page route, "<name>.list", and a preset menu for
// it. Create and edit forms open in layers and need no route.
func (builder *ResourceBuilder[Model]) Page(source string) *ResourceBuilder[Model] {
	builder.definition.Page = source
	return builder
}

// Route registers an addressable page, "<name>.<action>", for a large,
// standalone form. It has no menu; pages navigate to it.
func (builder *ResourceBuilder[Model]) Route(action, path, source string) *ResourceBuilder[Model] {
	builder.definition.Routes = append(builder.definition.Routes, ResourcePageRoute{Action: action, Path: path, Source: source})
	return builder
}

// Search makes the list answer the "keyword" query parameter, which a list
// page's search box sends: a row matches when any of the model fields
// contains the text.
func (builder *ResourceBuilder[Model]) Search(fields ...string) *ResourceBuilder[Model] {
	builder.search = append(builder.search, fields...)
	return builder
}

// Filters lets the list be narrowed by query parameters, such as
// filter.Eq[bool]("enabled") behind a list page's Enabled and Disabled views.
func (builder *ResourceBuilder[Model]) Filters(filters ...filter.Filter) *ResourceBuilder[Model] {
	builder.filters = append(builder.filters, filters...)
	return builder
}

// DateRange lets the list be narrowed by a date range a list page's filter
// sends as name[gte] and name[lte], e.g. DateRange("created_at", "CreatedAt").
// A bare date covers its whole day in the server's time zone.
func (builder *ResourceBuilder[Model]) DateRange(name, field string) *ResourceBuilder[Model] {
	builder.ranges = append(builder.ranges, [2]string{name, field})
	return builder
}

func (builder *ResourceBuilder[Model]) Summary(summary string) *ResourceBuilder[Model] {
	builder.summary = summary
	return builder
}

// Group customizes middleware, metadata and additional Runa resource actions.
func (builder *ResourceBuilder[Model]) Group(configure func(*runaresource.Resource)) *ResourceBuilder[Model] {
	builder.group = append(builder.group, configure)
	return builder
}

// CRUD keeps a resource's actions, validators, filters and hooks together.
func (builder *ResourceBuilder[Model]) CRUD(configure func(*crud.Builder[Model, *oro.ModelQuery[Model]])) *ResourceBuilder[Model] {
	builder.configure = append(builder.configure, configure)
	return builder
}

// Store replaces persistence while retaining the same CRUD routes and hooks.
// Use it when writes coordinate a database with external, retryable side effects.
func (builder *ResourceBuilder[Model]) Store(store crud.Store[Model, *oro.ModelQuery[Model]]) *ResourceBuilder[Model] {
	builder.store = store
	return builder
}

// DataScope opts the resource into server-side record authorization.
func (builder *ResourceBuilder[Model]) DataScope(fields DataScopeFields) *ResourceBuilder[Model] {
	builder.dataScope = &fields
	return builder
}

// Register adds the API, the page routes and the list page's preset menu.
// Invalid page or menu registration is rejected before any API route is added.
func (builder *ResourceBuilder[Model]) Register() error {
	definition := builder.definition
	if definition.Name == "" || strings.Trim(definition.Name, ". ") != definition.Name {
		return fmt.Errorf("aula: invalid resource name %q", definition.Name)
	}
	pages := []ResourcePageRoute{{Path: definition.FrontendPath, Source: definition.Page}}
	pages = append(pages, definition.Routes...)
	if !validResourcePath(definition.Path) {
		return fmt.Errorf("aula: resource %s requires an absolute API path", definition.Name)
	}
	seen := map[string]bool{}
	for index, page := range pages {
		if !validResourcePath(page.Path) || page.Source != "" && (!fs.ValidPath(page.Source) || !strings.HasSuffix(page.Source, ".json")) {
			return fmt.Errorf("aula: resource %s has an invalid page path or source", definition.Name)
		}
		if index > 0 && (page.Action == "" || page.Action == "list" || page.Source == "" || seen[page.Action]) {
			return fmt.Errorf("aula: resource %s has an invalid or duplicate page action", definition.Name)
		}
		seen[page.Action] = true
	}
	// Its routes need permissions, and a permission nobody can read cannot be granted.
	if builder.label == "" {
		return fmt.Errorf("aula: resource %s requires a label", definition.Name)
	}
	registry := builder.kit.resources
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.items[definition.Name]; exists {
		return fmt.Errorf("aula: resource %s is already registered", definition.Name)
	}
	if builder.dataScope != nil {
		if builder.store != nil || len(builder.names) != 0 {
			return fmt.Errorf("aula: scoped resource %s requires the default store and explicit scope-aware related data", definition.Name)
		}
		if _, err := dataScopeOwnerKind[Model](*builder.dataScope); err != nil {
			return err
		}
		if err := builder.kit.declareDataScope(definition.Name, *builder.dataScope, scopedRecord[Model](builder.kit, definition.Name)); err != nil {
			return err
		}
		defer func() {
			if _, registered := registry.items[definition.Name]; !registered {
				builder.kit.dataScopes.mu.Lock()
				delete(builder.kit.dataScopes.items, definition.Name)
				builder.kit.dataScopes.mu.Unlock()
			}
		}()
	}
	var routes []PageRoute
	for index, page := range pages {
		if page.Source == "" {
			continue
		}
		action := page.Action
		if index == 0 {
			action = "list"
		}
		routes = append(routes, PageRoute{Name: definition.Name + "." + action, Path: page.Path, Page: page.Source, Title: builder.label, TitleKey: builder.labelKey, Icon: builder.icon, Owner: definition.Module})
	}
	var preset *menu.Item
	if definition.Page != "" {
		preset = menu.Preset(definition.Name + ".list").Sort(builder.sort)
		preset.ModuleName = definition.Module
		// Checked first, so an unknown directory leaves no page route behind.
		if builder.parent != "" {
			if trail := builder.kit.menus.Trail(builder.parent); len(trail) == 0 || trail[len(trail)-1].Kind != menu.Directory {
				return fmt.Errorf("menu: parent %q is not a registered directory", builder.parent)
			}
		}
	}
	if err := builder.kit.pages.Add(routes...); err != nil {
		return err
	}
	if preset != nil {
		if err := builder.kit.menus.AddTo(builder.parent, preset); err != nil {
			builder.kit.pages.Remove(routes...)
			return err
		}
	}
	if err := builder.kit.Permissions().Resource(definition.Name, builder.label, builder.labelKey); err != nil {
		builder.kit.pages.Remove(routes...)
		if preset != nil {
			builder.kit.menus.Remove(preset.Alias)
		}
		return err
	}
	fields, defaultLabel := modelResourceFields[Model]()
	if builder.labelField != "" {
		defaultLabel = builder.labelField
		found := false
		for _, field := range fields {
			if field == defaultLabel {
				found = true
				break
			}
		}
		if !found {
			fields = append([]string{defaultLabel}, fields...)
		}
	}
	definition.Label = builder.label
	definition.LabelKey = builder.labelKey
	definition.Icon = builder.icon
	definition.LabelField = defaultLabel
	definition.Fields = fields
	definition.Routes = append([]ResourcePageRoute(nil), definition.Routes...)
	registry.items[definition.Name] = definition
	group := runaresource.New(builder.kit.Admin().Group, definition.Path).Name(definition.Name).Meta("module", definition.Module)
	if builder.summary != "" {
		group.Summary(builder.summary)
	}
	for _, configure := range builder.group {
		configure(group)
	}
	store := builder.store
	if store == nil {
		store = orostore.Store[Model](builder.kit.DB())
	}
	crudBuilder := crud.New(group, store).
		PageFields(crud.PageFields{Page: "page", PageSize: "pageSize"}).ListDataField("data")
	if builder.dataScope != nil {
		crudBuilder.Init(func(c *crud.Context[Model]) error {
			grant, err := builder.kit.ResolveDataScope(c.Context.Context(), definition.Name)
			if err != nil {
				if errors.Is(err, ErrDataScopeDenied) {
					return c.Error(http.StatusForbidden, err)
				}
				return err
			}
			c.Set(dataScopeGrantKey, grant)
			return nil
		})
	}
	if len(builder.filters) > 0 {
		crudBuilder.Filters(builder.filters...)
	}
	if fields := builder.search; len(fields) > 0 {
		crudBuilder.ListQuery(func(ctx *crud.Context[Model], query *oro.ModelQuery[Model]) (*oro.ModelQuery[Model], error) {
			keyword := strings.TrimSpace(ctx.Request().URL.Query().Get("keyword"))
			if keyword == "" {
				return query, nil
			}
			ctx.MarkFiltered()
			conditions := make([]oro.Condition, 0, len(fields))
			for _, field := range fields {
				conditions = append(conditions, oro.Field(field).Contains(keyword))
			}
			search := oro.Or(conditions...)
			if builder.dataScope != nil {
				return query.Apply(scopeWhere{search}), nil
			}
			return query.Where(search), nil
		})
	}
	for _, item := range builder.ranges {
		name, field := item[0], item[1]
		crudBuilder.ListQuery(func(ctx *crud.Context[Model], query *oro.ModelQuery[Model]) (*oro.ModelQuery[Model], error) {
			values := ctx.Request().URL.Query()
			if start, ok := rangeTime(values.Get(name + "[gte]")); ok {
				ctx.MarkFiltered()
				query = query.Where(oro.Field(field).Gte(start))
			}
			if end, ok := rangeTime(values.Get(name + "[lte]")); ok {
				ctx.MarkFiltered()
				lteRaw := strings.TrimSpace(values.Get(name + "[lte]"))
				if !strings.Contains(lteRaw, "T") && !strings.Contains(lteRaw, " ") {
					query = query.Where(oro.Field(field).Lt(end.AddDate(0, 0, 1)))
				} else {
					query = query.Where(oro.Field(field).Lte(end))
				}
			}
			return query, nil
		})
	}
	if names := builder.names; len(names) > 0 {
		crudBuilder.TransformMap(func(ctx *crud.Context[Model], row *Model) core.Map {
			const key = "aula.resource.names"
			cache, _ := ctx.Locals(key).(*sync.Map)
			if cache == nil {
				cache = &sync.Map{}
				ctx.Locals(key, cache)
			}
			return withNames(ctx.Context.Context(), cache, names, row)
		}, crud.ListAction)
	}
	for _, configure := range builder.configure {
		configure(crudBuilder)
	}
	if builder.dataScope != nil {
		fields := *builder.dataScope
		crudBuilder.DataScope(func(c *crud.Context[Model], query *oro.ModelQuery[Model]) (*oro.ModelQuery[Model], error) {
			grant := CurrentDataScope(c)
			if grant.ActorID == 0 {
				return nil, c.Error(http.StatusForbidden, ErrDataScopeDenied)
			}
			write := c.Action != crud.ListAction && c.Action != crud.ShowAction && c.Action != crud.ExportAction
			return restrictDataScope(query, fields, grant, write)
		}, func(c *crud.Context[Model], original *Model) error {
			return checkDataScopeWrite(c, fields, original)
		})
	}
	return nil
}

// rangeTime reads one end of a date range: a date, a date and time, or RFC 3339.
func rangeTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, true
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func validResourcePath(path string) bool {
	return strings.HasPrefix(path, "/") && path != "/" && !strings.HasSuffix(path, "/") && !strings.ContainsAny(path, "?#")
}

func modelResourceFields[Model any]() ([]string, string) {
	t := reflect.TypeFor[Model]()
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil, "name"
	}
	var fields []string
	var stringFields []string
	seen := map[string]bool{}
	var walk func(reflect.Type)
	walk = func(st reflect.Type) {
		for i := range st.NumField() {
			sf := st.Field(i)
			if !sf.IsExported() {
				continue
			}
			ft := sf.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if sf.Anonymous && ft.Kind() == reflect.Struct && ft != reflect.TypeFor[time.Time]() {
				walk(ft)
				continue
			}
			tag := sf.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, _, _ := strings.Cut(tag, ",")
			if name == "" {
				name = strings.ToLower(sf.Name)
			}
			lower := strings.ToLower(name)
			if seen[name] || strings.Contains(lower, "password") || strings.Contains(lower, "secret") || strings.Contains(lower, "token") || strings.Contains(lower, "hash") {
				continue
			}
			isScalar := ft == reflect.TypeFor[time.Time]()
			if !isScalar {
				switch ft.Kind() {
				case reflect.String, reflect.Bool,
					reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
					reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
					reflect.Float32, reflect.Float64:
					isScalar = true
				}
			}
			if !isScalar {
				continue
			}
			seen[name] = true
			fields = append(fields, name)
			if ft.Kind() == reflect.String {
				stringFields = append(stringFields, name)
			}
		}
	}
	walk(t)
	for _, preferred := range []string{"name", "title", "label", "username", "code", "slug", "key"} {
		if seen[preferred] {
			return fields, preferred
		}
	}
	if len(stringFields) > 0 {
		return fields, stringFields[0]
	}
	return fields, "name"
}
