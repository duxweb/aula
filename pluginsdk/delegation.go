package pluginsdk

import (
	"context"

	"github.com/duxweb/aula"
	wire "github.com/duxweb/aula/plugin"
)

// Only the host sends an authoritative caller to a child. The return hop
// carries its opaque handle and, optionally, a further restriction.
func restoreDelegatedContext(ctx context.Context, data wire.ContextData) context.Context {
	ctx = wire.RestoreContext(ctx, data)
	if data.Caller != nil {
		ctx = aula.WithCaller(ctx, aula.Caller(*data.Caller))
	}
	return ctx
}

func callbackCaller(ctx context.Context) *wire.Caller {
	actor, ok := aula.CallerFrom(ctx)
	if !ok {
		return nil
	}
	caller := wire.Caller(actor)
	return &caller
}
