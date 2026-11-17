package aula

import (
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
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
	Routes       []ResourcePageRoute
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
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// ResourceBuilder configures one module resource before registration.
type ResourceBuilder[Model any] struct {
	kit        *Kit
	definition ResourceDefinition
	label      string
	labelKey   string
	icon       string
	parent     string
	summary    string
	group      []func(*runaresource.Resource)
	configure  []func(*crud.Builder[Model, *oro.ModelQuery[Model]])
	store      crud.Store[Model, *oro.ModelQuery[Model]]
}

// Resource binds Runa CRUD, pagination, permissions and module pages in one place.
// Runa's builder retains its query type so Oro query hooks stay typed.
func Resource[Model any](kit *Kit, name, path string) *ResourceBuilder[Model] {
	return &ResourceBuilder[Model]{kit: kit, definition: ResourceDefinition{
		Name: name, Module: kit.ModuleName(), Path: path, FrontendPath: path,
	}}
}

// Label sets the menu's English fallback and translation key.
func (builder *ResourceBuilder[Model]) Label(label, key string) *ResourceBuilder[Model] {
	builder.label, builder.labelKey = label, key
	return builder
}

func (builder *ResourceBuilder[Model]) Icon(icon string) *ResourceBuilder[Model] {
	builder.icon = icon
	return builder
}

// Parent places the list menu inside a registered directory at any depth.
func (builder *ResourceBuilder[Model]) Parent(alias string) *ResourceBuilder[Model] {
	builder.parent = alias
	return builder
}

// FrontendPath overrides the list URL when it differs from the API resource path.
func (builder *ResourceBuilder[Model]) FrontendPath(path string) *ResourceBuilder[Model] {
	builder.definition.FrontendPath = path
	return builder
}

// Page associates a list page without creating create/edit routes.
func (builder *ResourceBuilder[Model]) Page(source string) *ResourceBuilder[Model] {
	builder.definition.Page = source
	return builder
}

// Route explicitly adds a hidden page route for a large, standalone form.
func (builder *ResourceBuilder[Model]) Route(action, path, source string) *ResourceBuilder[Model] {
	builder.definition.Routes = append(builder.definition.Routes, ResourcePageRoute{Action: action, Path: path, Source: source})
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

// Register adds the API, list menu and explicit page routes. Invalid menu or
// metadata registration is rejected before any API routes are added.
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
	registry := builder.kit.resources
	registry.mu.Lock()
	if _, exists := registry.items[definition.Name]; exists {
		registry.mu.Unlock()
		return fmt.Errorf("aula: resource %s is already registered", definition.Name)
	}
	var entries []*menu.Item
	for index, page := range pages {
		if page.Source == "" {
			continue
		}
		if builder.label == "" {
			registry.mu.Unlock()
			return fmt.Errorf("aula: resource %s requires a menu label", definition.Name)
		}
		action := page.Action
		if index == 0 {
			action = "list"
		}
		entry := menu.Page(definition.Name+"."+action, builder.label).LabelKey(builder.labelKey).Icon(builder.icon).Path(page.Path).Page(page.Source)
		if index > 0 {
			entry.Hidden()
		}
		setMenuModule(entry, definition.Module)
		entries = append(entries, entry)
	}
	if len(entries) > 0 {
		if err := builder.kit.menus.AddTo(builder.parent, entries...); err != nil {
			registry.mu.Unlock()
			return err
		}
	}
	definition.Routes = append([]ResourcePageRoute(nil), definition.Routes...)
	registry.items[definition.Name] = definition
	registry.mu.Unlock()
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
	for _, configure := range builder.configure {
		configure(crudBuilder)
	}
	return nil
}

func validResourcePath(path string) bool {
	return strings.HasPrefix(path, "/") && path != "/" && !strings.HasSuffix(path, "/") && !strings.ContainsAny(path, "?#")
}
