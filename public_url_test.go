package aula

import (
	"net/http/httptest"
	"testing"

	"github.com/duxweb/runa/route"
)

func TestPublicBaseURL(t *testing.T) {
	kit := newKit()
	request := httptest.NewRequest("GET", "https://service.example:8443/api/test", nil)
	request.Header.Set("X-Forwarded-Host", "ignored.example")
	request.Header.Set("X-Forwarded-Proto", "http")
	ctx := route.NewContext(httptest.NewRecorder(), request, nil, nil)
	if got, err := kit.PublicBaseURL(ctx); err != nil || got != "https://service.example:8443" {
		t.Fatalf("request origin %q: %v", got, err)
	}
	ctx.Request().Host = "invalid.example/path"
	if _, err := kit.PublicBaseURL(ctx); err == nil {
		t.Fatal("accepted invalid host")
	}
	ctx.Locals(route.LocalHost, "trusted.example")
	ctx.Locals(route.LocalScheme, "http")
	if got, err := kit.PublicBaseURL(ctx); err != nil || got != "http://trusted.example" {
		t.Fatalf("resolved request origin %q: %v", got, err)
	}
	ctx.Locals(route.LocalScheme, "https://unexpected.example/")
	if _, err := kit.PublicBaseURL(ctx); err == nil {
		t.Fatal("accepted invalid scheme")
	}
	if err := kit.Config().Set("app.public_base_url", "https://public.example/service/"); err != nil {
		t.Fatal(err)
	}
	if got, err := kit.PublicBaseURL(ctx); err != nil || got != "https://public.example/service" {
		t.Fatalf("configured origin %q: %v", got, err)
	}
	for _, raw := range []string{"//example.com", "ftp://example.com", "https://user@example.com", "https://example.com?x", "https://example.com/#fragment"} {
		if err := kit.Config().Set("app.public_base_url", raw); err != nil {
			t.Fatal(err)
		}
		if _, err := kit.PublicBaseURL(ctx); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
