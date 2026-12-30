package aula

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	runalog "github.com/duxweb/runa/log"
	"github.com/duxweb/runa/provider"
	"github.com/duxweb/runa/queue"
	"github.com/duxweb/runa/rate"
	"github.com/duxweb/runa/route"
	runtime "github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/schedule"
	"github.com/duxweb/runa/storage"
	"github.com/duxweb/runa/task"
)

// App is an Aula application built on the Runa runtime.
// For production apps, prefer runa.New(...) with aula.Provider(...) directly;
// aula.New(...) is a convenience builder primarily for tests and compact scripts.
type App struct {
	runa          *runtime.App
	kit           *Kit
	httpServer    *route.ServerConfig
	httpServerSet bool
	openAPISet    bool
	frontendSet   bool
	welcomeSet    bool
	servicesAdded bool
	docsURL       string
	frontend      *FrontendConfig
	frontendErr   error
	plugins       *pluginManager
	setupConfig   SetupConfig
	ownedDB       bool
	prepareOnce   sync.Once
	prepareErr    error
	skipAutoSync  bool
}

// New creates a convenience Aula application backed by Runa's native providers.
// Under go test, each app defaults to a private temporary data path. Explicit
// DataPath options take precedence. Call Runa().Shutdown after a manual Freeze.
func New(options ...runtime.Option) *App {
	kit := newKit()
	logs := runalog.New()
	lockers := lock.New()
	kit.logger = logs.Get(runalog.DefaultName)
	kit.schema.locker = lockers.MustOf("default")
	var tempPath string
	if testing.Testing() {
		tempPath = filepath.Join(os.TempDir(), "aula-test-"+rand.Text())
		options = append([]runtime.Option{runtime.DataPath(tempPath)}, options...)
	}
	runaApp := runtime.New(options...)
	if tempPath != "" && runaApp.DataPath() == tempPath {
		runaApp.Install(testDataProvider{path: tempPath})
	}
	kit.runa = runaApp
	provider.ProvideValueOnce(runaApp, logs)
	provider.ProvideValueOnce(runaApp, lockers)
	provider.ProvideValueOnce(runaApp, kit.auth)
	provider.ProvideValueOnce(runaApp, kit.events)
	provider.ProvideValueOnce(runaApp, kit.tools)
	provider.ProvideValueOnce(runaApp, kit.storage)
	provider.ProvideValueOnce(runaApp, kit.cache)
	provider.ProvideValueOnce(runaApp, kit.rates)
	provider.ProvideValueOnce(runaApp, kit.tasks)
	provider.ProvideValueOnce(runaApp, kit.queues)
	provider.ProvideValueOnce(runaApp, kit.schedules)
	kit.auth = runtime.MustInvoke[*auth.Registry](runaApp)
	kit.events = runtime.MustInvoke[*event.Registry](runaApp)
	kit.tools = runtime.MustInvoke[*tool.Registry](runaApp)
	kit.storage = runtime.MustInvoke[*storage.Registry](runaApp)
	kit.rates = runtime.MustInvoke[*rate.Registry](runaApp)
	kit.cache = runtime.MustInvoke[*cache.Registry](runaApp)
	kit.tasks = runtime.MustInvoke[*task.Registry](runaApp)
	kit.queues = runtime.MustInvoke[*queue.Registry](runaApp)
	kit.schedules = runtime.MustInvoke[*schedule.Registry](runaApp)
	kit.routes.Service(logs)
	kit.routes.Service(kit.auth)
	runaApp.Install(
		runalog.Provider(),
		auth.Provider(),
		event.Provider(),
		cache.Provider(),
		rate.Provider(),
		lock.Provider(),
		storage.Provider(),
		task.Provider(),
		queue.Provider(),
		schedule.Provider(),
	)
	app := &App{runa: runaApp, kit: kit}
	return app
}

// Reserve the directory only at freeze, before config creates its subdirectories.
// The injector shuts down on registration failure as well as normal shutdown.
type testDataProvider struct {
	provider.Base
	path string
}

func (testDataProvider) Name() string { return "aula.test-data" }

func (p testDataProvider) Init(_ context.Context, ctx provider.Context) error {
	if err := os.Mkdir(p.path, 0o700); err != nil {
		return err
	}
	provider.ProvideValue(ctx, ownedTestData(p.path))
	return nil
}

type ownedTestData string

func (path ownedTestData) Shutdown() error { return os.RemoveAll(string(path)) }

// AccessLog enables or disables the default HTTP access logger middleware (enabled by default).
func (app *App) AccessLog(enabled bool) *App {
	app.kit.skipAccessLog = !enabled
	return app
}

// AccessLogSkipPaths appends path patterns (exact paths, trailing-slash prefixes,
// or * wildcards) to skip in the default HTTP access logger in addition to Aula's
// built-in static/public asset skips.
func (app *App) AccessLogSkipPaths(patterns ...string) *App {
	app.kit.AccessLogSkipPaths(patterns...)
	return app
}

// RequestID enables or disables the default X-Request-Id middleware (enabled by default).
func (app *App) RequestID(enabled bool) *App {
	app.kit.skipRequestID = !enabled
	return app
}

// Module registers business modules with the application.
func (app *App) Module(modules ...Module) *App {
	for _, module := range modules {
		if module == nil {
			continue
		}
		if declaration, ok := module.(ModuleDatabaseExtensions); ok {
			app.kit.Events().OnSource(DatabaseExtensionsEvent, func(_ context.Context, item *event.EventOf[*DatabaseExtensions]) error {
				item.Payload.Entries = append(item.Payload.Entries, declaration.DatabaseExtensions()...)
				return nil
			}, event.ListenerName(module.Name()+".db.extensions"))
		}
		app.runa.Module(&moduleAdapter{module: module, kit: app.kit})
	}
	return app
}

// Use is an alias for Module.
func (app *App) Use(modules ...Module) *App { return app.Module(modules...) }

// Runa returns the underlying Runa runtime for infrastructure configuration.
func (app *App) Runa() *runtime.App { return app.runa }

// Kit returns the application-wide Kit.
func (app *App) Kit() *Kit { return app.kit }

// AutoSync controls startup schema synchronization for deployment and inspection.
func (app *App) AutoSync(enabled bool) *App { app.skipAutoSync = !enabled; return app }

// Freeze registers and boots the application without executing a command.
func (app *App) Freeze(ctx context.Context) error {
	app.prepareOnce.Do(func() { app.prepareErr = app.prepare(ctx) })
	if app.prepareErr != nil {
		return app.prepareErr
	}
	return app.runa.Freeze(ctx)
}

// Run delegates process signals and the CLI entry point to Runa.
func (app *App) Run(ctx context.Context) error {
	return app.dispatch(ctx, os.Args[1:], app.runa.Run)
}

// Execute runs an embedded command. Its caller owns the process lifecycle.
func (app *App) Execute(ctx context.Context, args []string) error {
	return app.dispatch(ctx, args, func(ctx context.Context) error {
		return app.runa.Execute(ctx, args)
	})
}

func (app *App) dispatch(ctx context.Context, args []string, run func(context.Context) error) error {
	cmdArgs := args
	if len(cmdArgs) > 0 && cmdArgs[0] == "--" {
		cmdArgs = cmdArgs[1:]
	}
	if len(cmdArgs) > 0 && cmdArgs[0] == "db:sync" {
		app.skipAutoSync = true
	}
	ctx = WithCommandArgs(ctx, args)
	if err := app.Freeze(ctx); err != nil {
		return err
	}
	if len(cmdArgs) == 0 || cmdArgs[0] == "serve" {
		if app.setupConfig.DisableRestart {
			app.kit.restartEnabled.Store(false)
		} else {
			app.installRestartHandler()
			defer app.kit.restartEnabled.Store(false)
		}
	}
	return run(ctx)
}
