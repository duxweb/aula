package aula

import (
	"context"
	"errors"
	"os"
	"sync/atomic"

	"github.com/duxweb/runa/route"
)

var ErrRestartRequired = errors.New("aula: installation changed; restart the application")

type restartSignal struct {
	requests chan struct{}
	active   atomic.Bool
}

// RestartAfterResponse requests a graceful restart after an installer response.
// Applications frozen only for tests or inspection never restart a process.
func (kit *Kit) RestartAfterResponse(ctx *route.Context) {
	if !kit.restart.active.Load() {
		return
	}
	ctx.Scope().OnClose(func(context.Context) error {
		if kit.runa != nil {
			kit.runa.RequestRestart()
		}
		select {
		case kit.restart.requests <- struct{}{}:
		default:
		}
		return nil
	})
}

func (app *App) installRestartHandler() {
	if app.runa == nil {
		return
	}
	app.kit.restart.active.Store(true)
	app.runa.OnRestart(func(ctx context.Context, args []string) error {
		if app.setupConfig.Restart != nil {
			return app.setupConfig.Restart(context.WithoutCancel(ctx))
		}
		if os.Getenv("AULA_RESTART_MODE") == "supervisor" {
			return ErrRestartRequired
		}
		return restartProcess(args)
	})
}

func (app *App) execute(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] != "serve" {
		return app.runa.Execute(ctx, args)
	}
	if app.setupConfig.DisableRestart {
		app.kit.restart.active.Store(false)
		return app.runa.Execute(ctx, args)
	}
	app.installRestartHandler()
	defer app.kit.restart.active.Store(false)
	return app.runa.Execute(ctx, args)
}
