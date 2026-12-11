package aula

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	moduleassets "github.com/duxweb/aula/assets"
	"github.com/duxweb/aula/menu"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/config"
	"github.com/duxweb/runa/crypt"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/host"
	"github.com/duxweb/runa/lock"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/middleware/cors"
	httplogger "github.com/duxweb/runa/middleware/logger"
	"github.com/duxweb/runa/middleware/realip"
	recovermw "github.com/duxweb/runa/middleware/recover"
	"github.com/duxweb/runa/middleware/requestid"
	"github.com/duxweb/runa/provider"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/route"
	runaruntime "github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/schedule"
	"github.com/duxweb/runa/storage"
	"github.com/duxweb/runa/task"
)

// Kit exposes Aula registries to modules.
type Kit struct {
	events         *event.Registry
	routes         *route.Registry
	admin          *route.Group
	api            *route.Group
	apiState       *apiState
	stats          *Stats
	menus          *menu.Registry
	pages          *menu.PageRegistry
	permissions    *permissionRegistry
	assets         *moduleassets.Registry
	auth           *auth.Registry
	tools          *tool.Registry
	toolMeta       *toolCatalog
	storage        *storage.Registry
	cache          *cache.Registry
	tasks          *task.Registry
	queues         *queue.Registry
	schedules      *schedule.Registry
	config         *config.Store
	crypt          *crypt.Cipher
	logger         *slog.Logger
	propagation    *contextKeys
	definitions    *definitionRegistry
	resources      *resourceRegistry
	dataScopes     *dataScopeRegistry
	branding       *brandingCache
	capabilities   *capabilityCache
	dbExtensions   []setup.DatabaseExtension
	restart        *restartSignal
	schema         *schemaRegistry
	setup          *setup.Manager
	module         string
	eventTransport EventTransport
	// frontendExtensions holds page transforms. App options and settings
	// sections are collected by event, so plugin processes add them too.
	frontendExtensions *frontendExtensions
	realtime           *realtimeHub
	plugins            *pluginManager
	runa               *runaruntime.App
	routesConfigured   bool
	coreRegistered     bool
	loggerCustom       bool
	lockerCustom       bool
	skipAccessLog      bool
	accessLog          *accessLogFilter
	i18n               *i18nConfig
	skipRequestID      bool
}

type accessLogFilter struct {
	mu         sync.RWMutex
	skipPaths  []string
	basePrefix string
}

var defaultAccessLogSkipPrefixes = []string{
	"/admin/lumi/",
	"/admin/assets/",
	"/admin/ext/",
	"/admin/i18n/",
	"/admin/uploads/",
	"/public/",
	"/assets/",
	"/static/",
	"/uploads/",
}

var defaultAccessLogSkipExact = []string{
	"/favicon.ico",
	"/favicon.svg",
	"/robots.txt",
}

func matchesPrefixPath(reqPath, prefix string) bool {
	if prefix == "" {
		return false
	}
	return reqPath == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(reqPath, prefix)
}

// AccessLogSkipPaths appends path patterns (exact paths, trailing-slash prefixes,
// or * wildcards) to skip in Aula's HTTP access logger in addition to built-in
// static/public asset skips. Safe to call from modules during Register/Boot.
func (kit *Kit) AccessLogSkipPaths(patterns ...string) {
	if kit.accessLog == nil {
		kit.accessLog = &accessLogFilter{}
	}
	kit.accessLog.mu.Lock()
	defer kit.accessLog.mu.Unlock()
	for _, pattern := range patterns {
		if trimmed := strings.TrimSpace(pattern); trimmed != "" {
			kit.accessLog.skipPaths = append(kit.accessLog.skipPaths, trimmed)
		}
	}
}

func (kit *Kit) setFrontendBasePrefix(baseURL string) {
	if !strings.HasPrefix(baseURL, "/") {
		return
	}
	if kit.accessLog == nil {
		kit.accessLog = &accessLogFilter{}
	}
	kit.accessLog.mu.Lock()
	kit.accessLog.basePrefix = strings.TrimRight(baseURL, "/") + "/"
	kit.accessLog.mu.Unlock()
}

func (kit *Kit) shouldSkipAccessLog(ctx *route.Context) bool {
	if kit.skipAccessLog {
		return true
	}
	if ctx == nil || ctx.Request() == nil {
		return false
	}
	req := ctx.Request()
	reqPath := req.URL.Path
	basePrefix := ""
	if kit.accessLog != nil {
		kit.accessLog.mu.RLock()
		basePrefix = kit.accessLog.basePrefix
		for _, pattern := range kit.accessLog.skipPaths {
			if httplogger.MatchPath(reqPath, pattern) {
				kit.accessLog.mu.RUnlock()
				return true
			}
		}
		kit.accessLog.mu.RUnlock()
	}
	if req.Method == http.MethodGet || req.Method == http.MethodHead {
		if matchesPrefixPath(reqPath, basePrefix) {
			return true
		}
		for _, prefix := range defaultAccessLogSkipPrefixes {
			if matchesPrefixPath(reqPath, prefix) {
				return true
			}
		}
		for _, exact := range defaultAccessLogSkipExact {
			if reqPath == exact {
				return true
			}
		}
	}
	return false
}

func newKitShell(routes *route.Registry, authReg *auth.Registry, eventReg *event.Registry, cacheReg *cache.Registry, storageReg *storage.Registry, lockReg *lock.Registry, logReg *runalog.Registry, cfgStore *config.Store) *Kit {
	if cfgStore == nil {
		cfgStore = config.New("", nil)
	}
	logger := slog.Default()
	if logReg != nil {
		logger = logReg.Get(runalog.DefaultName)
	}
	var locker lock.Locker
	if lockReg != nil {
		locker = lockReg.MustOf("default")
	} else {
		locker = lock.New().MustOf("default")
	}
	kit := &Kit{
		events:             eventReg,
		routes:             routes,
		apiState:           newAPIState(),
		menus:              menu.NewRegistry(),
		pages:              menu.NewPageRegistry(),
		permissions:        &permissionRegistry{resources: map[string]PermissionResource{}},
		assets:             moduleassets.NewRegistry(),
		auth:               authReg,
		tools:              tool.NewRegistry(),
		toolMeta:           newToolCatalog(),
		storage:            storageReg,
		cache:              cacheReg,
		tasks:              task.New(),
		queues:             queue.New(),
		schedules:          schedule.New(),
		config:             cfgStore,
		crypt:              crypt.NewEphemeral(),
		logger:             logger,
		propagation:        &contextKeys{},
		definitions:        &definitionRegistry{settings: map[string]SettingDefinition{}, dictionaries: map[string]DictionaryDefinition{}},
		resources:          &resourceRegistry{items: map[string]ResourceDefinition{}},
		dataScopes:         &dataScopeRegistry{items: map[string]dataScopeResource{}},
		branding:           &brandingCache{},
		capabilities:       &capabilityCache{},
		restart:            &restartSignal{requests: make(chan struct{}, 1)},
		schema:             &schemaRegistry{locker: locker},
		realtime:           newRealtimeHub(),
		frontendExtensions: &frontendExtensions{transforms: map[string]PageTransform{}},
		accessLog:          &accessLogFilter{},
		i18n:               newI18nConfig(),
	}
	kit.stats = newStats(kit)
	kit.assets.SetLocaleAugmenter(func(locale string, texts map[string]string) {
		for _, info := range kit.tools.List() {
			key := "lumi.agent.tool." + info.Name
			if texts[key] != "" {
				continue
			}
			meta := kit.toolMeta.get(info.Name)
			if meta.LabelKey != "" {
				if translated := texts[meta.LabelKey]; translated != "" {
					texts[key] = translated
					continue
				}
			}
			if meta.Label != "" && locale == "en-US" {
				texts[key] = meta.Label
			}
		}
	})
	if eventReg != nil {
		eventReg.ContextPropagation(func(c context.Context) json.RawMessage {
			data, _ := json.Marshal(wire.CaptureContext(c, kit.PropagatedKeys()))
			return data
		}, func(c context.Context, data json.RawMessage) context.Context {
			var carried wire.ContextData
			if json.Unmarshal(data, &carried) != nil {
				return c
			}
			return wire.RestoreContext(c, carried)
		})
	}
	return kit
}

func newKit() *Kit {
	routes := route.New()
	routes.Error(route.NegotiatedErrorRenderer{Default: "application/json"})
	registry := auth.New()
	routes.Service(registry)
	kit := newKitShell(routes, registry, event.New(), cache.New(), storage.New(storage.Root("storage")), lock.New(), nil, config.New("", nil))
	kit.configureRouteI18n(routes)
	routes.Use(
		requestid.New(requestid.Config{Next: func(*route.Context) bool { return kit.skipRequestID }}),
		httplogger.New(httplogger.Config{Next: kit.shouldSkipAccessLog}),
		recovermw.New(),
	)
	kit.admin = routes.Group("/api/admin").Doc("admin").Tags("core").Security("adminBearer").Use(authmiddleware.Use(), authmiddleware.Permission())
	kit.api = routes.Group("/api").Doc("api").Tags("core").Security("apiKey:header:X-App-Key:appKey").Meta(APIRouteMeta, true).SkipAuth().SkipPermission().Use(realip.New(), cors.New(apiCORSConfig()), kit.apiMiddleware())
	kit.registerAPIPreflight()
	kit.routesConfigured = true
	return kit
}

func (kit *Kit) forModule(name string) *Kit {
	scoped := *kit
	scoped.module = name
	return &scoped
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

// Tasks returns Runa's shared task registry.
func (kit *Kit) Tasks() *task.Registry { return kit.tasks }

// Queues returns Runa's shared multi-worker queue registry.
func (kit *Kit) Queues() *queue.Registry { return kit.queues }

// Schedules returns Runa's shared cron schedule registry.
func (kit *Kit) Schedules() *schedule.Registry { return kit.schedules }

// Host registers one or more background host units on the Runa runtime (started during serve).
func (kit *Kit) Host(units ...host.Unit) {
	if kit != nil && kit.runa != nil {
		kit.runa.Host(units...)
	}
}

// Config returns application configuration shared with process modules.
func (kit *Kit) Config() *config.Store { return kit.config }

// Crypt returns the application-wide Runa cipher wired to config/app.toml secret.
// Modules can use kit.Crypt().Encrypt/Decrypt, Sign/Verify, Derive(purpose), or DeriveKey(purpose).
func (kit *Kit) Crypt() *crypt.Cipher { return kit.crypt }

// Logger returns the application logger.
func (kit *Kit) Logger() *slog.Logger { return kit.logger }

// SetLogger replaces the application logger, including a plugin host adapter.
func (kit *Kit) SetLogger(logger *slog.Logger) {
	kit.logger = logger
	kit.loggerCustom = true
}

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
	group := kit.admin
	if kit.module != "" {
		group = kit.admin.Group("").Meta("module", kit.module).Tags(kit.module)
	}
	return &AdminGroup{Group: group, module: kit.module}
}

// API returns the universal public/client API route group mounted below /api.
// Routes registered here are protected by unified HMAC-SHA256 app signing,
// per-app rate limiting, and automatic stats recording.
func (kit *Kit) API() *APIGroup {
	group := kit.api
	if kit.module != "" {
		group = kit.api.Group("").Meta("module", kit.module).Tags(kit.module)
	}
	return &APIGroup{Group: group, module: kit.module}
}

// SetAPIAppResolver registers the lookup callback used by kit.API() to verify X-App-Key requests.
func (kit *Kit) SetAPIAppResolver(resolver APIAppResolver) {
	if kit != nil && kit.apiState != nil {
		kit.apiState.setResolver(resolver)
	}
}

// Stats returns the shared multi-domain, multi-dimensional statistics engine.
func (kit *Kit) Stats() *Stats { return kit.stats }

// SetStatsStore attaches the persistence store used by kit.Stats().
func (kit *Kit) SetStatsStore(store StatsStore) {
	if kit != nil && kit.stats != nil {
		kit.stats.SetStore(store)
	}
}

// Web returns a public route group at the site root, scoped to this module.
func (kit *Kit) Web() *route.Group {
	return kit.routes.Group("").SkipDoc().Meta("module", kit.module)
}

// Menus returns the preset menu declarations scoped to the current module.
// They seed the stored navigation when the module is installed.
func (kit *Kit) Menus() *ModuleMenus {
	return &ModuleMenus{registry: kit.menus, module: kit.module}
}

// MenuRegistry returns the shared menu registry.
func (kit *Kit) MenuRegistry() *menu.Registry { return kit.menus }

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

// AddTo adds entries to a preset directory at any depth.
func (menus *ModuleMenus) AddTo(parent string, items ...*menu.Item) error {
	return menus.registry.AddModuleTo(menus.module, parent, items...)
}

// HTTPServer installs Runa's route provider with the Aula route registry.
func (app *App) HTTPServer(addr string) *App {
	if app.httpServerSet {
		return app
	}
	app.httpServerSet = true
	app.Welcome()
	app.httpServer = &route.ServerConfig{Addr: addr, ReadHeaderTimeout: 10 * time.Second}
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
	provider.ProvideValueOnce(ctx, service.kit.tools)
	service.kit.registerScheduledEventTask()
	if service.kit.stats != nil {
		service.kit.Host(service.kit.stats.hostUnit())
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
	if service.kit.schema.preview {
		return nil // The plan needs registered models, not workers or live plugins.
	}
	service.kit.wireTaskQueueFallback()
	service.kit.installQueueWorkerTags()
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
	if service.kit.stats != nil {
		if flushErr := service.kit.stats.Flush(ctx); flushErr != nil {
			err = errors.Join(err, flushErr)
		}
	}
	if service.app.plugins != nil {
		service.app.plugins.close(ctx)
	}
	if service.app.ownedDB && service.kit.schema.db != nil {
		err = service.kit.schema.db.Close(ctx)
	}
	return errors.Join(err, service.kit.storage.Close(ctx), service.kit.cache.Close(ctx))
}

type compiledAdminAPIRoute struct {
	route          *route.Route
	method         string
	path           string
	name           string
	skipPermission bool
	entry          AdminAPIEndpoint
	haystack       string
}

type capabilityIndex struct {
	permissionInfos  []auth.PermissionInfo
	permissioned     map[string]bool
	adminAPIs        []compiledAdminAPIRoute
	approvalMux      *http.ServeMux
	approvalFallback *http.ServeMux
	skipAuthMux      *http.ServeMux
}

type capabilityCache struct {
	mu      sync.RWMutex
	built   bool
	version uint64
	index   *capabilityIndex
}

// InvalidateCapabilities clears the cached capability index so subsequent lookups rebuild it.
func (kit *Kit) InvalidateCapabilities() {
	if kit == nil || kit.capabilities == nil {
		return
	}
	kit.capabilities.mu.Lock()
	kit.capabilities.built = false
	kit.capabilities.index = nil
	kit.capabilities.mu.Unlock()
}

func (kit *Kit) capabilityIndex() *capabilityIndex {
	if kit == nil || kit.routes == nil {
		return &capabilityIndex{
			permissioned:     map[string]bool{},
			approvalMux:      http.NewServeMux(),
			approvalFallback: http.NewServeMux(),
			skipAuthMux:      http.NewServeMux(),
		}
	}
	version := kit.routes.Version()
	cache := kit.capabilities
	if cache != nil {
		cache.mu.RLock()
		if cache.built && cache.version == version && cache.index != nil {
			idx := cache.index
			cache.mu.RUnlock()
			return idx
		}
		cache.mu.RUnlock()
	}

	routes := kit.routes.Routes()
	idx := compileCapabilityIndex(routes)
	if cache != nil {
		cache.mu.Lock()
		if cache.built && cache.version == version && cache.index != nil {
			existing := cache.index
			cache.mu.Unlock()
			return existing
		}
		if kit.routes.Version() == version {
			cache.built = true
			cache.version = version
			cache.index = idx
		}
		cache.mu.Unlock()
	}
	return idx
}

func safeMuxHandle(mux *http.ServeMux, pattern string, handler http.Handler) {
	defer func() {
		_ = recover()
	}()
	mux.Handle(pattern, handler)
}

func compileCapabilityIndex(routes []*route.Route) *capabilityIndex {
	permissionInfos := authmiddleware.PermissionInfo(routes)
	permissioned := make(map[string]bool, len(permissionInfos))
	for _, permission := range permissionInfos {
		if permission.ID != "" {
			permissioned[permission.ID] = true
		}
	}

	mux, fallback, skipAuth := http.NewServeMux(), http.NewServeMux(), http.NewServeMux()
	seenMux := make(map[string]struct{}, len(routes))
	seenFallback := make(map[string]struct{}, 8)
	seenSkipAuth := make(map[string]struct{}, 8)
	adminAPIs := make([]compiledAdminAPIRoute, 0, len(routes))

	for _, r := range routes {
		if r == nil || !strings.HasPrefix(r.Path, adminAPIPrefix) {
			continue
		}
		pattern := r.Path
		if r.Method != "ANY" {
			pattern = r.Method + " " + r.Path
		}
		if adminRouteSkipAuth(r) {
			if _, dup := seenSkipAuth[pattern]; !dup {
				seenSkipAuth[pattern] = struct{}{}
				safeMuxHandle(skipAuth, pattern, adminRouteApproval(true))
			}
		}
		if r.FallbackRoute {
			if _, dup := seenFallback[pattern]; !dup {
				seenFallback[pattern] = struct{}{}
				safeMuxHandle(fallback, pattern, adminRouteApproval(r.MetaAs[bool](AdminAPIRequireApproval)))
			}
		} else if _, dup := seenMux[pattern]; !dup {
			seenMux[pattern] = struct{}{}
			safeMuxHandle(mux, pattern, adminRouteApproval(r.MetaAs[bool](AdminAPIRequireApproval)))
		}
		if isBlockedAdminAPIPath(r.Path) || adminRouteSkipAuth(r) {
			continue
		}
		method := strings.ToUpper(strings.TrimSpace(r.Method))
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			continue
		}
		adminAPIs = append(adminAPIs, compiledAdminAPIRoute{
			route:          r,
			method:         method,
			path:           r.Path,
			name:           r.RouteName,
			skipPermission: adminRouteSkipPermission(r),
			entry: AdminAPIEndpoint{
				Method:      method,
				Path:        r.Path,
				Name:        r.RouteName,
				Summary:     r.SummaryText,
				Description: r.DescriptionText,
				Risk:        adminMethodRisk(method),
			},
			haystack: strings.ToLower(strings.Join([]string{
				r.Path,
				r.RouteName,
				r.SummaryText,
				r.DescriptionText,
				strings.Join(r.TagList, " "),
			}, " ")),
		})
	}

	sort.Slice(adminAPIs, func(i, j int) bool {
		if adminAPIs[i].path != adminAPIs[j].path {
			return adminAPIs[i].path < adminAPIs[j].path
		}
		return adminAPIs[i].method < adminAPIs[j].method
	})

	return &capabilityIndex{
		permissionInfos:  permissionInfos,
		permissioned:     permissioned,
		adminAPIs:        adminAPIs,
		approvalMux:      mux,
		approvalFallback: fallback,
		skipAuthMux:      skipAuth,
	}
}
