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
		select {
		case kit.restart.requests <- struct{}{}:
		default:
		}
		return nil
	})
}

func (app *App) execute(ctx context.Context, args []string) error {
	if len(args) > 0 && args[0] != "serve" {
		return app.runa.Execute(ctx, args)
	}
	if app.setupConfig.DisableRestart {
		return app.runa.Execute(ctx, args)
	}
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	requests := app.kit.restart.requests
	var requested atomic.Bool
	app.kit.restart.active.Store(true)
	defer app.kit.restart.active.Store(false)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-requests:
			requested.Store(true)
			cancel()
		case <-done:
		}
	}()
	if err := app.runa.Execute(callCtx, args); err != nil {
		return err
	}
	if !requested.Load() {
		return nil
	}
	if app.setupConfig.Restart != nil {
		return app.setupConfig.Restart(context.WithoutCancel(ctx))
	}
	if os.Getenv("AULA_RESTART_MODE") == "supervisor" {
		return ErrRestartRequired
	}
	return restartProcess(args)
}
