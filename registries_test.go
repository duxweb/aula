package aula

import (
	"context"
	"testing"

	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/event"
	runtime "github.com/duxweb/runa/runtime"
)

func TestKitSharesRunaInfrastructureRegistries(t *testing.T) {
	app := New()
	app.Runa().Install(cache.Provider(cache.RegisterPool("shared", cache.Use(cache.DefaultDriver))))
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer app.Runa().Shutdown(context.Background())
	if runtime.MustInvoke[*event.Registry](app.Runa()) != app.Kit().events {
		t.Fatal("Runa and Aula have separate event registries")
	}
	if runtime.MustInvoke[*cache.Registry](app.Runa()) != app.Kit().cache {
		t.Fatal("Runa and Aula have separate cache registries")
	}
	if _, err := app.Kit().Cache().Of[string]("shared"); err != nil {
		t.Fatal("Runa cache configuration did not reach the Kit")
	}
}
