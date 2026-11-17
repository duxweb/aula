package aula

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	moduleassets "github.com/duxweb/aula/assets"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/config"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/provider"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/storage"
)

// Kit exposes Aula registries to modules.
type Kit struct {
	events         *event.Registry
	routes         *route.Registry
	admin          *route.Group
	menus          *menu.Registry
	assets         *moduleassets.Registry
	auth           *auth.Registry
	tools          *tool.Registry
	storage        *storage.Registry
	cache          *cache.Registry
	config         *config.Store
	logger         *slog.Logger
	propagation    *contextKeys
	definitions    *definitionRegistry
	resources      *resourceRegistry
	branding       *brandingCache
	dbExtensions   []setup.DatabaseExtension
	restart        *restartSignal
	schema         *schemaRegistry
	setup          *setup.Manager
	module         string
	eventTransport EventTransport
}

func newKit() *Kit {
	routes := route.New()
	routes.Error(route.NegotiatedErrorRenderer{Default: "application/json"})
	registry := auth.New()
	routes.Service(registry)
	return &Kit{
		events:      event.New(),
		routes:      routes,
		admin:       routes.Group("/api/admin").Doc("admin").Use(authmiddleware.Use(), authmiddleware.Permission()),
		menus:       menu.NewRegistry(),
		assets:      moduleassets.NewRegistry(),
		auth:        registry,
		tools:       tool.NewRegistry(),
		storage:     storage.New(storage.Root("storage")),
		cache:       cache.New(),
		config:      config.New("", nil),
		logger:      slog.Default(),
		propagation: &contextKeys{},
		definitions: &definitionRegistry{settings: map[string]SettingDefinition{}, dictionaries: map[string]DictionaryDefinition{}},
		resources:   &resourceRegistry{items: map[string]ResourceDefinition{}},
		branding:    &brandingCache{},
		restart:     &restartSignal{requests: make(chan struct{}, 1)},
		schema:      &schemaRegistry{locker: lock.New().MustOf("default")},
	}
}

func (kit *Kit) forModule(name string) *Kit {
	return &Kit{
		events:         kit.events,
		routes:         kit.routes,
		admin:          kit.admin,
		menus:          kit.menus,
		assets:         kit.assets,
		auth:           kit.auth,
		tools:          kit.tools,
		storage:        kit.storage,
		cache:          kit.cache,
		config:         kit.config,
		logger:         kit.logger,
		propagation:    kit.propagation,
		definitions:    kit.definitions,
		resources:      kit.resources,
		branding:       kit.branding,
		dbExtensions:   kit.dbExtensions,
		restart:        kit.restart,
		schema:         kit.schema,
		setup:          kit.setup,
		module:         name,
		eventTransport: kit.eventTransport,
	}
}

// ModuleName returns the module currently using this Kit.
func (kit *Kit) ModuleName() string { return kit.module }

// Auth returns Runa's shared authentication and permission registry.
func (kit *Kit) Auth() *auth.Registry { return kit.auth }

// Tools returns Runa's shared tool registry.
func (kit *Kit) Tools() *tool.Registry { return kit.tools }

// Storage returns the shared Runa storage registry.
func (kit *Kit) Storage() *storage.Registry { return kit.storage }

// Cache returns the host's named cache pools.
func (kit *Kit) Cache() *cache.Registry { return kit.cache }

// Config returns application configuration shared with process modules.
func (kit *Kit) Config() *config.Store { return kit.config }

// Logger returns the application logger.
func (kit *Kit) Logger() *slog.Logger { return kit.logger }

// SetLogger replaces the application logger, including a plugin host adapter.
func (kit *Kit) SetLogger(logger *slog.Logger) { kit.logger = logger }

// ContextKeys declares additional scope values to carry across process boundaries.
func (kit *Kit) ContextKeys(keys ...string) {
	kit.propagation.mu.Lock()
	defer kit.propagation.mu.Unlock()
	kit.propagation.keys = append(kit.propagation.keys, keys...)
}

// PropagatedKeys returns the declared additional scope keys.
func (kit *Kit) PropagatedKeys() []string {
	kit.propagation.mu.RLock()
	defer kit.propagation.mu.RUnlock()
	return append([]string(nil), kit.propagation.keys...)
}

type contextKeys struct {
	mu   sync.RWMutex
	keys []string
}

// Events returns the module-facing event API.
func (kit *Kit) Events() *Events { return &Events{registry: kit.events, transport: kit.eventTransport} }

// EventTransport forwards serialized events to an application host.
type EventTransport func(context.Context, string, *json.RawMessage, ...event.EmitOption) error

// SetEventTransport connects a process module to its host event registry.
func (kit *Kit) SetEventTransport(transport EventTransport) { kit.eventTransport = transport }

// Locker returns the schema and application coordination lock.
func (kit *Kit) Locker() lock.Locker { return kit.schema.locker }

// RouteRegistry returns the application's Runa route registry.
func (kit *Kit) RouteRegistry() *route.Registry { return kit.routes }

// Admin returns the route group mounted below /api/admin.
func (kit *Kit) Admin() *AdminGroup {
	return &AdminGroup{Group: kit.admin, module: kit.module}
}

// Web returns a public route group at the site root, scoped to this module.
func (kit *Kit) Web() *route.Group {
	return kit.routes.Group("").Meta("module", kit.module)
}

// Menus returns the shared menu registry scoped to the current module.
func (kit *Kit) Menus() *ModuleMenus {
	return &ModuleMenus{registry: kit.menus, module: kit.module}
}

// MenuRegistry returns the shared menu registry.
func (kit *Kit) MenuRegistry() *menu.Registry { return kit.menus }

// VisibleMenus returns the menu tree filtered by route permissions and the
// caller's permission check.
func (kit *Kit) VisibleMenus(can func(string) bool) []*menu.Item {
	routeNames := make(map[string]struct{})
	for _, permission := range authmiddleware.PermissionInfo(kit.routes.Routes()) {
		if permission.ID != "" {
			routeNames[permission.ID] = struct{}{}
		}
	}
	return kit.menus.VisibleForRoutes(routeNames, can)
}

// Assets registers the current module's embedded or development assets.
func (kit *Kit) Assets(filesystem fs.FS) error {
	if kit.module == "" {
		return fs.ErrInvalid
	}
	if os.Getenv("AULA_DEV") == "true" {
		if _, file, _, ok := runtime.Caller(1); ok {
			root := filepath.Dir(file)
			if info, err := os.Stat(filepath.Join(root, "pages")); err == nil && info.IsDir() {
				filesystem = os.DirFS(root)
			}
		}
	}
	return kit.assets.Register(kit.module, filesystem)
}

// AssetRegistry returns the shared module asset registry.
func (kit *Kit) AssetRegistry() *moduleassets.Registry { return kit.assets }

// ModuleMenus applies the current module name to menu definitions.
type ModuleMenus struct {
	registry *menu.Registry
	module   string
}

// Add registers menu definitions for the current module.
func (menus *ModuleMenus) Add(items ...*menu.Item) error {
	return menus.AddTo("", items...)
}

// AddTo adds entries to a module menu directory at any depth.
func (menus *ModuleMenus) AddTo(parent string, items ...*menu.Item) error {
	clones := make([]*menu.Item, 0, len(items))
	for _, item := range items {
		if item == nil {
			return menu.ErrInvalidItem
		}
		clone := item.Clone()
		setMenuModule(clone, menus.module)
		clones = append(clones, clone)
	}
	return menus.registry.AddTo(parent, clones...)
}

func setMenuModule(item *menu.Item, module string) {
	if item == nil {
		return
	}
	if module != "" {
		item.ModuleName = module
	}
	for _, child := range item.ChildItems {
		setMenuModule(child, module)
	}
}

// HTTPServer installs Runa's route provider with the Aula route registry.
func (app *App) HTTPServer(addr string) *App {
	if app.httpServerSet {
		return app
	}
	app.httpServerSet = true
	app.Welcome()
	app.runa.Host(app.kit.routes.Server(route.ServerConfig{Addr: addr}))
	return app
}

// AdminGroup is the module-facing admin API route group.
type AdminGroup struct {
	*route.Group
	module string
}

// Resource starts a set of permissioned routes under a resource path.
func (group *AdminGroup) Resource(path string) *AdminResource {
	return &AdminResource{group: group, path: path, module: group.module}
}

// AdminResource groups route actions under a stable permission name.
type AdminResource struct {
	group  *AdminGroup
	path   string
	name   string
	module string
}

// Name sets the dotted resource name used by permissions.
func (resource *AdminResource) Name(name string) *AdminResource {
	resource.name = strings.Trim(name, ".")
	return resource
}

// Permission returns the permission identifier for an action.
func (resource *AdminResource) Permission(action string) string {
	return joinName(resource.name, action)
}

// List registers the resource list action.
func (resource *AdminResource) List(handler route.Handler) *route.Route {
	return resource.register("GET", "list", "", handler)
}

// Get registers a named GET action.
func (resource *AdminResource) Get(action, path string, handler route.Handler) *route.Route {
	return resource.register("GET", action, path, handler)
}

// Post registers a named POST action.
func (resource *AdminResource) Post(action, path string, handler route.Handler) *route.Route {
	return resource.register("POST", action, path, handler)
}

// Put registers a named PUT action.
func (resource *AdminResource) Put(action, path string, handler route.Handler) *route.Route {
	return resource.register("PUT", action, path, handler)
}

// Patch registers a named PATCH action.
func (resource *AdminResource) Patch(action, path string, handler route.Handler) *route.Route {
	return resource.register("PATCH", action, path, handler)
}

// Delete registers a named DELETE action.
func (resource *AdminResource) Delete(action, path string, handler route.Handler) *route.Route {
	return resource.register("DELETE", action, path, handler)
}

// TypedList registers a typed list action and derives its OpenAPI schema.
func TypedList[Input, Output any](resource *AdminResource, handler route.TypedHandler[Input, Output]) *route.Route {
	return typedResourceRoute(resource, "GET", "list", "", handler)
}

// TypedGet registers a named typed GET action.
func TypedGet[Input, Output any](resource *AdminResource, action, path string, handler route.TypedHandler[Input, Output]) *route.Route {
	return typedResourceRoute(resource, "GET", action, path, handler)
}

// TypedPost registers a named typed POST action.
func TypedPost[Input, Output any](resource *AdminResource, action, path string, handler route.TypedHandler[Input, Output]) *route.Route {
	return typedResourceRoute(resource, "POST", action, path, handler)
}

// TypedPut registers a named typed PUT action.
func TypedPut[Input, Output any](resource *AdminResource, action, path string, handler route.TypedHandler[Input, Output]) *route.Route {
	return typedResourceRoute(resource, "PUT", action, path, handler)
}

// TypedPatch registers a named typed PATCH action.
func TypedPatch[Input, Output any](resource *AdminResource, action, path string, handler route.TypedHandler[Input, Output]) *route.Route {
	return typedResourceRoute(resource, "PATCH", action, path, handler)
}

// TypedDelete registers a named typed DELETE action.
func TypedDelete[Input, Output any](resource *AdminResource, action, path string, handler route.TypedHandler[Input, Output]) *route.Route {
	return typedResourceRoute(resource, "DELETE", action, path, handler)
}

func typedResourceRoute[Input, Output any](resource *AdminResource, method, action, path string, handler route.TypedHandler[Input, Output]) *route.Route {
	item := resource.register(method, action, path, func(ctx *route.Context) error {
		input, err := ctx.Input[Input]()
		if err != nil {
			return err
		}
		output, err := handler(ctx, input)
		if err != nil {
			return err
		}
		return ctx.RenderOutput(output)
	})
	return item.Schema(route.TypedSchema[Input, Output]())
}

func (resource *AdminResource) register(method, action, path string, handler route.Handler) *route.Route {
	fullPath := joinPath(resource.path, path)
	item := resource.group.Handle(method, fullPath, handler)
	if name := resource.Permission(action); name != "" {
		item.Name(name).Meta("resource", resource.name).Meta("action", action)
	}
	if resource.module != "" {
		item.Meta("module", resource.module)
	}
	return item
}

func joinName(prefix, name string) string {
	prefix = strings.Trim(prefix, ".")
	name = strings.Trim(name, ".")
	if prefix == "" {
		return name
	}
	if name == "" {
		return prefix
	}
	return prefix + "." + name
}

func joinPath(prefix, path string) string {
	prefix = strings.TrimRight("/"+strings.TrimLeft(prefix, "/"), "/")
	if prefix == "/" {
		prefix = ""
	}
	if path == "" || path == "/" {
		if prefix == "" {
			return "/"
		}
		return prefix
	}
	return prefix + "/" + strings.TrimLeft(path, "/")
}

type kitService struct {
	provider.ServiceBase
	kit *Kit
	app *App
}

func (service *kitService) Name() string { return "aula.core" }

func (service *kitService) Init(_ context.Context, ctx provider.Context) error {
	provider.ProvideValueOnce(ctx, service.kit.auth)
	provider.ProvideValueOnce(ctx, service.kit.events)
	provider.ProvideValueOnce(ctx, service.kit.tools)
	provider.ProvideValueOnce(ctx, service.kit.storage)
	provider.ProvideValueOnce(ctx, service.kit.cache)
	if store, err := provider.Invoke[*config.Store](ctx); err == nil {
		for key, value := range service.kit.config.Values() {
			_ = store.Set(key, value)
		}
		service.kit.config = store
	}
	if service.kit.schema.db != nil {
		if err := service.kit.schema.db.Register(moduleVersion{}); err != nil {
			return err
		}
		if service.app.plugins != nil {
			return service.kit.schema.db.Register(pluginRecord{})
		}
	}
	return nil
}

func (service *kitService) Boot(ctx context.Context, _ provider.Context) error {
	if err := service.kit.events.Freeze(); err != nil {
		return err
	}
	entries := service.kit.events.Info()
	for i, entry := range entries {
		if entry.Meta["aula.request"] != true {
			continue
		}
		for _, other := range entries[i+1:] {
			if other.Name == entry.Name && other.Priority == entry.Priority {
				service.kit.Logger().WarnContext(ctx, "Request handlers have equal priority", "event", entry.Name, "first", entry.Listener, "second", other.Listener)
			}
		}
	}
	if !service.app.skipAutoSync {
		if err := service.kit.schema.sync(ctx); err != nil {
			return err
		}
	}
	if service.app.plugins != nil && service.kit.schema.db != nil {
		if err := service.app.plugins.load(ctx); err != nil {
			return err
		}
	}
	return service.kit.routes.PendingError()
}

func (service *kitService) Shutdown(ctx context.Context, _ provider.Context) error {
	var err error
	if service.app.plugins != nil {
		service.app.plugins.close(ctx)
	}
	if service.app.ownedDB && service.kit.schema.db != nil {
		err = service.kit.schema.db.Close(ctx)
	}
	return errors.Join(err, service.kit.storage.Close(ctx), service.kit.cache.Close(ctx))
}
