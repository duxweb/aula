// Package monitor connects Aula setup and database readiness to Runa Observe.
package monitor

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/observe"
	"github.com/duxweb/runa/observe/prometheus"
	"github.com/duxweb/runa/provider"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/runtime"
)

// Install enables probes only when a nonblank metrics token is configured.
// Restrict the entire /_ops prefix to the deployment network.
func Install(app *runtime.App, token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	var kit *aula.Kit
	var exporter observe.Exporter
	app.Install(observe.Provider(observe.Config{Mount: "/_ops"},
		observe.Trace(observe.InstallerFunc(func(ctx provider.Context) error {
			var err error
			kit, err = provider.Invoke[*aula.Kit](ctx)
			if err != nil {
				return err
			}
			exporter = prometheus.Exporter(ctx)
			return nil
		})),
		observe.Trace(prometheus.HTTPCollector()),
		observe.Ready("application", observe.CheckerFunc(func(ctx context.Context) observe.Result {
			return readiness(ctx, kit)
		})),
		observe.Metrics(observe.ExporterFunc(func(ctx *route.Context) error {
			if subtle.ConstantTimeCompare([]byte(ctx.Request().Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				ctx.Response().Header().Set("WWW-Authenticate", "Bearer")
				return ctx.Status(http.StatusUnauthorized).Text("Unauthorized")
			}
			return exporter.Serve(ctx)
		})),
	))
}

func readiness(ctx context.Context, kit *aula.Kit) observe.Result {
	unavailable := observe.Result{Status: observe.Fail, Message: "Application is not ready"}
	if kit == nil || kit.DB() == nil {
		return unavailable
	}
	if manager := kit.Setup(); manager != nil {
		state, err := manager.State()
		if err != nil || state != setup.Ready {
			return unavailable
		}
	}
	db, err := kit.DB().SQLDB()
	if err != nil || db == nil || db.PingContext(ctx) != nil {
		return unavailable
	}
	return observe.Result{Status: observe.Pass}
}
