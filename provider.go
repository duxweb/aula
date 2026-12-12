package aula

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/config"
	"github.com/duxweb/runa/crypt"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/middleware/cors"
	httplogger "github.com/duxweb/runa/middleware/logger"
	"github.com/duxweb/runa/middleware/realip"
	recovermw "github.com/duxweb/runa/middleware/recover"
	"github.com/duxweb/runa/middleware/requestid"
	runaprovider "github.com/duxweb/runa/provider"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/rate"
	"github.com/duxweb/runa/route"
	runtime "github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/schedule"
	"github.com/duxweb/runa/storage"
	"github.com/duxweb/runa/task"
	"github.com/samber/do/v2"
)

// Option configures Aula when installed as a Runa provider via aula.Provider(...).
type Option func(*providerConfig)

type providerConfig struct {
	app                *App
	setup              *SetupConfig
	db                 *oro.DB
	plugins            *PluginConfig
	frontend           *FrontendConfig
	modules            []Module
	autoSync           *bool
	welcome            *bool
	accessLog          *bool
	accessLogSkipPaths []string
	docsURL            string
}

// WithSetup configures Aula's installation lifecycle and persistent config root.
func WithSetup(cfg SetupConfig) Option {
	return func(c *providerConfig) {
		copied := cfg
		c.setup = &copied
	}
}

// WithDatabase attaches an already-open database to Aula's schema and module registry.
func WithDatabase(db *oro.DB) Option {
	return func(c *providerConfig) { c.db = db }
}

// WithPlugins enables signed process modules and plugin lifecycle endpoints.
func WithPlugins(cfg PluginConfig) Option {
	return func(c *providerConfig) {
		copied := cfg
		c.plugins = &copied
	}
}

// WithFrontend mounts Aula's Lumi admin SPA, manifest, and module asset routes.
func WithFrontend(cfg FrontendConfig) Option {
	return func(c *providerConfig) {
		copied := cfg
		c.frontend = &copied
	}
}

// WithModules registers Aula business modules.
func WithModules(modules ...Module) Option {
	return func(c *providerConfig) {
		c.modules = append(c.modules, modules...)
	}
}

// WithAutoSync controls startup schema synchronization.
func WithAutoSync(enabled bool) Option {
	return func(c *providerConfig) { c.autoSync = &enabled }
}

// WithWelcome controls Aula's fallback welcome page at /.
func WithWelcome(enabled bool) Option {
	return func(c *providerConfig) { c.welcome = &enabled }
}

// WithDocsURL sets an explicit OpenAPI docs link shown on the welcome page.
func WithDocsURL(path string) Option {
	return func(c *providerConfig) { c.docsURL = path }
}

// WithAccessLog enables or disables Aula's default HTTP access logger middleware.
func WithAccessLog(enabled bool) Option {
	return func(c *providerConfig) { c.accessLog = &enabled }
}

// WithAccessLogSkipPaths appends path patterns (exact paths, trailing-slash prefixes,
// or * wildcards) to skip in Aula's HTTP access logger in addition to built-in static/public skips.
func WithAccessLogSkipPaths(patterns ...string) Option {
	return func(c *providerConfig) {
		c.accessLogSkipPaths = append(c.accessLogSkipPaths, patterns...)
	}
}

func withExistingApp(app *App) Option {
	return func(c *providerConfig) { c.app = app }
}

type aulaProvider struct {
	runaprovider.Base
	cfg providerConfig
	app *App
}

// Provider installs Aula into a Runa application as a standard Runa provider.
// Install Runa's core providers (log, auth, event, cache, lock, storage, route, openapi)
// alongside aula.Provider(...) and launch with app.Run(ctx).
func Provider(options ...Option) runaprovider.Provider {
	item := &aulaProvider{}
	for _, option := range options {
		if option != nil {
			option(&item.cfg)
		}
	}
	return item
}

func (*aulaProvider) Name() string { return "aula" }

// Priority places Aula after Runa's core infrastructure providers (config -1000, route -900, others 0).
func (*aulaProvider) Priority() int { return 100 }

func (p *aulaProvider) Init(commandCtx context.Context, ctx runaprovider.Context) error {
	runaApp, ok := ctx.App().(*runtime.App)
	if !ok {
		return fmt.Errorf("aula: provider requires a Runa runtime.App")
	}

	// Resolve all Runa infrastructure singletons from DI, falling back to ProvideDefault
	// only when a minimal test did not install an optional provider.
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*route.Registry, error) { return route.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*auth.Registry, error) { return auth.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*event.Registry, error) { return event.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*rate.Registry, error) { return rate.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*cache.Registry, error) { return cache.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*lock.Registry, error) { return lock.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*storage.Registry, error) {
		return storage.New(storage.Root(runaApp.DataPath("storage"))), nil
	})
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*runalog.Registry, error) { return runalog.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*task.Registry, error) { return task.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*queue.Registry, error) { return queue.New(), nil })
	runaprovider.ProvideDefault(ctx, func(do.Injector) (*crypt.Cipher, error) { return crypt.NewEphemeral(), nil })

	routes, err := runaprovider.Invoke[*route.Registry](ctx)
	if err != nil {
		return err
	}
	authReg, err := runaprovider.Invoke[*auth.Registry](ctx)
	if err != nil {
		return err
	}
	eventReg, err := runaprovider.Invoke[*event.Registry](ctx)
	if err != nil {
		return err
	}
	rateReg, err := runaprovider.Invoke[*rate.Registry](ctx)
	if err != nil {
		return err
	}
	cacheReg, err := runaprovider.Invoke[*cache.Registry](ctx)
	if err != nil {
		return err
	}
	lockReg, err := runaprovider.Invoke[*lock.Registry](ctx)
	if err != nil {
		return err
	}
	storageReg, err := runaprovider.Invoke[*storage.Registry](ctx)
	if err != nil {
		return err
	}
	logReg, err := runaprovider.Invoke[*runalog.Registry](ctx)
	if err != nil {
		return err
	}
	taskReg, err := runaprovider.Invoke[*task.Registry](ctx)
	if err != nil {
		return err
	}
	queueReg, err := runaprovider.Invoke[*queue.Registry](ctx)
	if err != nil {
		return err
	}
	schedReg, _ := runaprovider.Invoke[*schedule.Registry](ctx)
	cfgStore, _ := runaprovider.Invoke[*config.Store](ctx)
	cryptCipher, _ := runaprovider.Invoke[*crypt.Cipher](ctx)

	app := p.cfg.app
	if app == nil {
		kit := newKitShell(routes, authReg, eventReg, cacheReg, storageReg, lockReg, logReg, cfgStore)
		kit.rates = rateReg
		kit.tasks = taskReg
		kit.queues = queueReg
		if schedReg != nil {
			kit.schedules = schedReg
		}
		if cryptCipher != nil {
			kit.crypt = cryptCipher
		}
		app = &App{runa: runaApp, kit: kit}
	} else {
		kit := app.kit
		kit.routes = routes
		kit.auth = authReg
		kit.events = eventReg
		kit.cache = cacheReg
		kit.storage = storageReg
		kit.rates = rateReg
		kit.tasks = taskReg
		kit.queues = queueReg
		if schedReg != nil {
			kit.schedules = schedReg
		}
		if cryptCipher != nil {
			kit.crypt = cryptCipher
		}
		if cfgStore != nil {
			for key, value := range kit.config.Values() {
				_ = cfgStore.Set(key, value)
			}
			kit.config = cfgStore
		}
		if kit.schema.locker == nil || !kit.lockerCustom {
			kit.schema.locker = lockReg.MustOf("default")
		}
		if !kit.loggerCustom {
			kit.logger = logReg.Get(runalog.DefaultName)
		}
	}
	if preview, ok := commandCtx.Value(schemaCommandKey{}).(bool); ok {
		app.kit.schema.preview = preview
	} else if p.cfg.app == nil {
		// Native Runa Run freezes providers before parsing os.Args. Direct
		// Execute with different arguments must pass WithCommandArgs explicitly.
		app.kit.schema.preview = schemaPreviewArgs(os.Args[1:])
	}
	p.app = app
	app.kit.runa = runaApp
	if p.cfg.accessLog != nil {
		app.AccessLog(*p.cfg.accessLog)
	}
	if len(p.cfg.accessLogSkipPaths) > 0 {
		app.AccessLogSkipPaths(p.cfg.accessLogSkipPaths...)
	}

	if !app.kit.routesConfigured {
		app.kit.routesConfigured = true
		routes.Error(route.NegotiatedErrorRenderer{Default: "application/json"})
		app.kit.configureRouteI18n(routes)
		routes.Use(
			requestid.New(requestid.Config{Next: func(*route.Context) bool { return app.kit.skipRequestID }}),
			httplogger.New(httplogger.Config{Next: app.kit.shouldSkipAccessLog}),
			recovermw.New(),
		)
		routes.Service(logReg)
		routes.Service(authReg)
		if app.kit.admin == nil {
			app.kit.admin = routes.Group("/api/admin").Doc("admin").Tags("core").Security("adminBearer").Use(authmiddleware.Use(), authmiddleware.Permission())
		}
		if app.kit.api == nil {
			app.kit.api = routes.Group("/api").Doc("api").Tags("core").Security("apiKey:header:X-App-Key:appKey").Meta(APIRouteMeta, true).SkipAuth().SkipPermission().Use(realip.New(), cors.New(apiCORSConfig()), app.kit.apiMiddleware())
			app.kit.registerAPIPreflight()
		}
	}
	runaprovider.ProvideValueOnce(ctx, app.kit)
	return nil
}

func (p *aulaProvider) Register(ctx runaprovider.Context) error {
	app := p.app
	kit := app.kit
	runaApp := app.runa

	if logReg, err := runaprovider.Invoke[*runalog.Registry](ctx); err == nil && !kit.loggerCustom {
		kit.logger = logReg.Get(runalog.DefaultName)
	}

	if !kit.coreRegistered {
		kit.coreRegistered = true
		if err := kit.registerCoreUI(); err != nil {
			return err
		}
		kit.registerDictionaryRoutes()
		if err := kit.registerRealtime(); err != nil {
			return err
		}
		if err := kit.registerAdminAPITools(); err != nil {
			return err
		}
	}

	if p.cfg.setup != nil {
		app.Setup(*p.cfg.setup)
	}
	if !hasConfiguredAppSecret(kit.config) && kit.Setup() != nil {
		if state, err := kit.Setup().State(); err == nil && state == setup.Ready {
			secretVal, ensureErr := kit.Setup().EnsureAppSecret()
			if ensureErr == nil && strings.TrimSpace(secretVal) != "" {
				_ = kit.config.Set("app.secret", secretVal)
			} else if ensureErr != nil {
				kit.Logger().Warn("aula: failed to persist auto-generated app.secret; set APP_SECRET or make config/ writable", "error", ensureErr)
			}
		}
	}
	if err := crypt.ConfigureFromStore(kit.Crypt(), kit.config); err != nil {
		return err
	}
	if p.cfg.db != nil {
		app.Database(p.cfg.db)
	}
	if p.cfg.plugins != nil {
		app.Plugins(*p.cfg.plugins)
	}
	if p.cfg.docsURL != "" {
		app.docsURL = p.cfg.docsURL
	}
	if p.cfg.frontend != nil {
		app.Frontend(*p.cfg.frontend)
	}
	if p.cfg.autoSync != nil {
		app.AutoSync(*p.cfg.autoSync)
	}
	if len(p.cfg.modules) > 0 {
		app.Module(p.cfg.modules...)
	}
	if (p.cfg.welcome != nil && *p.cfg.welcome) || (p.cfg.welcome == nil && (app.frontendSet || len(runaApp.HostInfo()) > 0)) {
		app.Welcome()
	}

	if !app.setupConfig.DisableRestart {
		app.installRestartHandler()
	}

	if err := app.prepareDatabase(context.Background()); err != nil {
		return err
	}

	if !app.servicesAdded {
		app.servicesAdded = true
		runaApp.Service(&kitService{kit: kit, app: app})
		runaApp.Host(newQueueHost(kit))
		runaApp.Host(schedule.NewUnit(kit.schedules, kit.tasks))
		runaApp.Command(syncCommand{app: app}, eventListCommand{kit: kit}, i18nAuditCommand{kit: kit})
	}
	return nil
}

func hasConfiguredAppSecret(store *config.Store) bool {
	if store != nil {
		for _, key := range []string{"app.secret", "runa.secret"} {
			if strings.TrimSpace(store.GetString(key, "")) != "" {
				return true
			}
		}
	}
	for _, env := range []string{"APP_SECRET", "RUNA_SECRET"} {
		if strings.TrimSpace(os.Getenv(env)) != "" {
			return true
		}
	}
	return false
}
