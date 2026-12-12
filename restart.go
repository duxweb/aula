package aula

import (
	"context"
	"errors"
	"os"

	"github.com/duxweb/runa/route"
)

var ErrRestartRequired = errors.New("aula: installation changed; restart the application")

// RestartAfterResponse requests a graceful restart after an installer response.
// Applications frozen only for tests or inspection never restart a process.
func (kit *Kit) RestartAfterResponse(ctx *route.Context) {
	if !kit.restartEnabled.Load() {
		return
	}
	ctx.Scope().OnClose(func(context.Context) error {
		if kit.runa != nil {
			kit.runa.RequestRestart()
		}
		return nil
	})
}

func (app *App) installRestartHandler() {
	if app.runa == nil {
		return
	}
	app.kit.restartEnabled.Store(true)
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
