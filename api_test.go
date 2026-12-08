package aula_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/route"
)

func TestKitAPIUnifiedHMACSigningRateLimitAndStats(t *testing.T) {
	app := aula.New()
	kit := app.Kit()
	store := newMemoryStatsStore()
	kit.SetStatsStore(store)

	expiredAt := time.Now().Add(-time.Hour)
	apps := map[string]*aula.APIApp{
		"ak_live": {
			ID:             1,
			Name:           "Mobile App",
			AppKey:         "ak_live",
			Secret:         "sk_super_secret_123",
			Enabled:        true,
			RateLimitRPM:   2,
			AllowedOrigins: []string{"https://app.example.com"},
			AllowedIPs:     []string{"192.0.2.0/24"},
			Scopes:         []string{"articles:*", "ping"},
		},
		"ak_disabled": {
			ID:      2,
			Name:    "Disabled App",
			AppKey:  "ak_disabled",
			Secret:  "sk_disabled",
			Enabled: false,
		},
		"ak_expired": {
			ID:        3,
			Name:      "Expired App",
			AppKey:    "ak_expired",
			Secret:    "sk_expired",
			Enabled:   true,
			ExpiresAt: &expiredAt,
		},
	}
	kit.SetAPIAppResolver(func(_ context.Context, appKey string) (*aula.APIApp, error) {
		return apps[appKey], nil
	})

	kit.API().Post("/articles", func(ctx *route.Context) error {
		client, ok := aula.APIAppFrom(ctx.Context())
		if !ok {
			return ctx.Error(http.StatusInternalServerError, "missing api app")
		}
		var body map[string]any
		_ = json.NewDecoder(ctx.Request().Body).Decode(&body)
		return ctx.JSON(map[string]any{
			"app":   client.AppKey,
			"title": body["title"],
		})
	}).Name("api.articles.create").Summary("Create article").Meta(aula.APIScopeMeta, "articles:write")

	kit.API().Get("/orders", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"ok": true})
	}).Name("api.orders.list").Summary("List orders")

	// Verify kit.APIRoutes() discovers authenticated kit.API() routes and excludes SkipAPIAuth/admin routes.
	apiTree := kit.APIRoutes()
	if len(apiTree) == 0 || len(apiTree[0].Children) < 2 {
		t.Fatalf("expected kit.APIRoutes() tree with >=2 routes, got %+v", apiTree)
	}

	aula.SkipAPIAuth(kit.API().Get("/webhook/ping", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"pong": true})
	}).Name("api.webhook.ping"))

	// Ensure /api/admin/* remains unaffected by kit.API() middleware.
	kit.Admin().Get("/ping", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"admin": true})
	}).Name("admin.ping").SkipAuth().SkipPermission()

	handler := kit.RouteRegistry().Handler()

	// 1. Admin route works without X-App-Key.
	{
		req := httptest.NewRequest(http.MethodGet, "/api/admin/ping", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("admin route affected by kit.API(): status=%d body=%s", rec.Code, rec.Body.String())
		}
	}

	// 1b. CORS preflight for /api allows X-App-* signature headers without triggering signature auth.
	{
		req := httptest.NewRequest(http.MethodOptions, "/api/articles", nil)
		req.Header.Set("Origin", "https://app.example.com")
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "X-App-Key, X-Timestamp, X-Nonce, X-Signature")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("expected 204 for CORS preflight, got %d body=%s", rec.Code, rec.Body.String())
		}
		allowHeaders := rec.Header().Get("Access-Control-Allow-Headers")
		if allowHeaders == "" || !bytes.Contains([]byte(allowHeaders), []byte(aula.APIHeaderSignature)) || !bytes.Contains([]byte(allowHeaders), []byte(aula.APIHeaderAppKey)) {
			t.Fatalf("CORS preflight missing X-App-* allow headers: %q", allowHeaders)
		}
	}

	// 2. SkipAPIAuth route works without signature.
	{
		req := httptest.NewRequest(http.MethodGet, "/api/webhook/ping", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("skip auth route failed: status=%d body=%s", rec.Code, rec.Body.String())
		}
	}

	// 3. Missing headers -> 401.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/articles", bytes.NewBufferString(`{"title":"hi"}`))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unsigned request, got %d", rec.Code)
		}
	}

	// 4. Valid signed POST request -> 200 and body preserved for handler!
	now := time.Now()
	{
		req := httptest.NewRequest(http.MethodPost, "/api/articles?b=2&a=1", bytes.NewBufferString(`{"title":"hello"}`))
		req.RemoteAddr = "192.0.2.10:1234"
		req.Header.Set("Origin", "https://app.example.com")
		if err := aula.ApplyAPISignature(req, "ak_live", "sk_super_secret_123", now, "nonce-fixed-0001"); err != nil {
			t.Fatalf("sign: %v", err)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("X-RateLimit-Limit") != "2" || rec.Header().Get("X-RateLimit-Remaining") != "1" {
			t.Fatalf("unexpected rate headers: limit=%q remaining=%q", rec.Header().Get("X-RateLimit-Limit"), rec.Header().Get("X-RateLimit-Remaining"))
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out["app"] != "ak_live" || out["title"] != "hello" {
			t.Fatalf("unexpected body: %+v", out)
		}
	}

	// 5. Replay same nonce -> 401.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/articles?a=1&b=2", bytes.NewBufferString(`{"title":"hello"}`))
		req.RemoteAddr = "192.0.2.10:1234"
		_ = aula.ApplyAPISignature(req, "ak_live", "sk_super_secret_123", now, "nonce-fixed-0001")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for replayed nonce, got %d", rec.Code)
		}
	}

	// 6. Tampered body -> 401.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/articles", bytes.NewBufferString(`{"title":"original"}`))
		req.RemoteAddr = "192.0.2.10:1234"
		_ = aula.ApplyAPISignature(req, "ak_live", "sk_super_secret_123", now, "nonce-tamper-0001")
		req.Body = http.NoBody
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for tampered body, got %d", rec.Code)
		}
	}

	// 7. Expired timestamp -> 401.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/articles", bytes.NewBufferString(`{"title":"old"}`))
		req.RemoteAddr = "192.0.2.10:1234"
		_ = aula.ApplyAPISignature(req, "ak_live", "sk_super_secret_123", now.Add(-10*time.Minute), "nonce-old-000001")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for expired timestamp, got %d", rec.Code)
		}
	}

	// 8. Disallowed Origin -> 403.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/articles", bytes.NewBufferString(`{"title":"evil"}`))
		req.RemoteAddr = "192.0.2.10:1234"
		req.Header.Set("Origin", "https://evil.example.com")
		_ = aula.ApplyAPISignature(req, "ak_live", "sk_super_secret_123", now, "nonce-origin-001")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for disallowed origin, got %d", rec.Code)
		}
	}

	// 9. Disallowed Scope -> 403.
	{
		req := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
		req.RemoteAddr = "192.0.2.10:1234"
		_ = aula.ApplyAPISignature(req, "ak_live", "sk_super_secret_123", now, "nonce-scope-0001")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for missing scope, got %d", rec.Code)
		}
	}

	// 10. Disabled & expired apps -> 403.
	for _, key := range []string{"ak_disabled", "ak_expired"} {
		req := httptest.NewRequest(http.MethodGet, "/api/orders", nil)
		_ = aula.ApplyAPISignature(req, key, apps[key].Secret, now, "nonce-status-"+key)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for %s, got %d", key, rec.Code)
		}
	}

	// 11. Second valid request passes, third hits RPM=2 rate limit -> 429.
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodPost, "/api/articles", bytes.NewBufferString(`{"title":"rate"}`))
		req.RemoteAddr = "192.0.2.10:1234"
		_ = aula.ApplyAPISignature(req, "ak_live", "sk_super_secret_123", now, "nonce-rate-0000"+string(rune('1'+i)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("rate test #%d: expected %d, got %d", i, want, rec.Code)
		}
	}

	// 12. Stats recorded automatically for domain="api" (request + rate_limited).
	if err := kit.Stats().Flush(context.Background()); err != nil {
		t.Fatalf("flush stats: %v", err)
	}
	pts, err := kit.Stats().Query(context.Background(), aula.StatQuery{Domain: "api", Metric: "rate_limited", Dim: "app", DimValue: "ak_live"})
	if err != nil || len(pts) != 1 || pts[0].PV != 1 {
		t.Fatalf("expected 1 rate_limited stat for ak_live, got %+v, err=%v", pts, err)
	}
}
