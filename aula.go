package aula

import (
	"context"
	"encoding/json"
	"os"
	"sync"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/provider"
	"github.com/duxweb/runa/route"
	runtime "github.com/duxweb/runa/runtime"
	"github.com/duxweb/runa/storage"
)

// App is an Aula application built on the Runa runtime.
type App struct {
	runa          *runtime.App
	kit           *Kit
	httpServerSet bool
	openAPISet    bool
	frontendSet   bool
	welcomeSet    bool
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

// New creates an Aula application.
func New(options ...runtime.Option) *App {
	kit := newKit()
	runaApp := runtime.New(options...)
	provider.ProvideValueOnce(runaApp, kit.auth)
	provider.ProvideValueOnce(runaApp, kit.events)
	provider.ProvideValueOnce(runaApp, kit.tools)
	provider.ProvideValueOnce(runaApp, kit.storage)
	provider.ProvideValueOnce(runaApp, kit.cache)
	kit.auth = runtime.MustInvoke[*auth.Registry](runaApp)
	kit.events = runtime.MustInvoke[*event.Registry](runaApp)
	kit.tools = runtime.MustInvoke[*tool.Registry](runaApp)
	kit.storage = runtime.MustInvoke[*storage.Registry](runaApp)
	kit.cache = runtime.MustInvoke[*cache.Registry](runaApp)
	kit.routes.Service(kit.auth)
	runaApp.Install(route.Provider(route.UseRegistry(kit.routes)))
	app := &App{runa: runaApp, kit: kit}
	kit.events.ContextPropagation(func(ctx context.Context) json.RawMessage {
		data, _ := json.Marshal(wire.CaptureContext(ctx, kit.PropagatedKeys()))
		return data
	}, func(ctx context.Context, data json.RawMessage) context.Context {
		var carried wire.ContextData
		if json.Unmarshal(data, &carried) != nil {
			return ctx
		}
		return wire.RestoreContext(ctx, carried)
	})
	runaApp.Service(&kitService{kit: kit, app: app})
	runaApp.Command(syncCommand{app: app}, eventListCommand{kit: kit})
	return app
}

// Module registers business modules with the application.
func (app *App) Module(modules ...Module) *App {
	for _, module := range modules {
		if module == nil {
			continue
		}
		if declaration, ok := module.(ModuleDatabaseExtensions); ok {
			app.kit.events.On(DatabaseExtensionsEvent, func(_ context.Context, item *event.EventOf[*DatabaseExtensions]) error {
				item.Payload.Entries = append(item.Payload.Entries, declaration.DatabaseExtensions()...)
				return nil
			}, event.ListenerName(module.Name()+".db.extensions"), event.Meta("aula.source_only", true))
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

// Run executes the Runa CLI, defaulting to the serve command.
func (app *App) Run(ctx context.Context) error { return app.Execute(ctx, os.Args[1:]) }

// Execute runs an application command.
func (app *App) Execute(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] == "db:sync" {
		app.skipAutoSync = true
	}
	if err := app.Freeze(ctx); err != nil {
		return err
	}
	return app.execute(ctx, args)
}
