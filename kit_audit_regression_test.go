package aula

import (
	"net/http"
	"testing"

	"github.com/duxweb/runa/route"
)

func TestKitCapabilityCacheTracksRouteVersionAndInvalidate(t *testing.T) {
	app := New()
	kit := app.Kit()

	idx1 := kit.capabilityIndex()
	idx2 := kit.capabilityIndex()
	if idx1 != idx2 {
		t.Fatalf("expected capabilityIndex cache hit to return identical pointer")
	}

	r := kit.Admin().Get("/audit-check", func(ctx *route.Context) error { return ctx.Text("ok") }).Name("audit.check")
	idx3 := kit.capabilityIndex()
	if idx3 == idx1 {
		t.Fatalf("expected capabilityIndex to rebuild after route registration")
	}

	// Mutating route metadata in place + explicit InvalidateCapabilities must rebuild.
	r.Meta(AdminAPIRequireApproval, true)
	kit.InvalidateCapabilities()
	idx4 := kit.capabilityIndex()
	if idx4 == idx3 {
		t.Fatalf("expected capabilityIndex to rebuild after InvalidateCapabilities")
	}

	// Unregistering route bumps version and rebuilds.
	if !kit.routes.Unregister(r) {
		t.Fatalf("expected route unregister to succeed")
	}
	idx5 := kit.capabilityIndex()
	if idx5 == idx4 {
		t.Fatalf("expected capabilityIndex to rebuild after route unregister")
	}
}

func TestCompileCapabilityIndexConflictingWildcardsDoesNotPanic(t *testing.T) {
	routes := []*route.Route{
		{Method: http.MethodGet, Path: "/api/admin/{a}/items"},
		{Method: http.MethodGet, Path: "/api/admin/fixed/{b}"},
		{Method: http.MethodGet, Path: "/api/admin/{x}/fallback", FallbackRoute: true},
		{Method: http.MethodGet, Path: "/api/admin/other/{y}", FallbackRoute: true},
	}

	idx := compileCapabilityIndex(routes)
	if idx == nil || idx.approvalMux == nil || idx.approvalFallback == nil {
		t.Fatalf("expected non-nil capabilityIndex")
	}
}
