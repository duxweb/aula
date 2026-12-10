package aula

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/runa/middleware/cors"
	"github.com/duxweb/runa/route"
)

const (
	// APIHeaderAppKey carries the public application key on /api requests.
	APIHeaderAppKey = "X-App-Key"
	// APIHeaderTimestamp carries the Unix timestamp in seconds.
	APIHeaderTimestamp = "X-Timestamp"
	// APIHeaderNonce carries a per-request random nonce (8-128 characters).
	APIHeaderNonce = "X-Nonce"
	// APIHeaderSignature carries the lowercase hex HMAC-SHA256 signature.
	APIHeaderSignature = "X-Signature"

	// APIDefaultMaxSkew is the allowed clock skew window for signed requests.
	APIDefaultMaxSkew = 5 * time.Minute
	// APIDefaultMaxBodyBytes caps the request body buffered for signature verification.
	APIDefaultMaxBodyBytes = 4 << 20

	// APIRouteMeta tags routes registered on kit.API() so kit.APIRoutes() can discover them.
	APIRouteMeta = "aula.api"
	// APISkipAuthMeta marks a route on kit.API() that bypasses AppKey/signature checks.
	APISkipAuthMeta = "aula.api.skip_auth"
	// APIScopeMeta optionally declares an explicit scope on a route; by default the route name itself is used.
	APIScopeMeta = "scope"
)

// APIApp represents an authorized external/client application calling /api routes.
type APIApp struct {
	ID             uint64     `json:"id"`
	Name           string     `json:"name"`
	AppKey         string     `json:"app_key"`
	Secret         string     `json:"-"`
	Enabled        bool       `json:"enabled"`
	RateLimitRPM   int        `json:"rate_limit_rpm"`
	AllowedOrigins []string   `json:"allowed_origins,omitempty"`
	AllowedIPs     []string   `json:"allowed_ips,omitempty"`
	Scopes         []string   `json:"scopes,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
}

// APIAppResolver resolves an APIApp by its public AppKey.
// Returning (nil, nil) indicates the AppKey does not exist.
type APIAppResolver func(ctx context.Context, appKey string) (*APIApp, error)

type apiAppContextKey struct{}

// WithAPIApp stores an isolated copy of app on ctx.
func WithAPIApp(ctx context.Context, app *APIApp) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if app == nil {
		return ctx
	}
	copied := *app
	copied.Secret = ""
	return context.WithValue(ctx, apiAppContextKey{}, &copied)
}

// APIAppFrom retrieves the authenticated APIApp from ctx, if present.
func APIAppFrom(ctx context.Context) (*APIApp, bool) {
	if ctx == nil {
		return nil, false
	}
	app, ok := ctx.Value(apiAppContextKey{}).(*APIApp)
	if !ok || app == nil {
		return nil, false
	}
	copied := *app
	return &copied, true
}

// APIGroup is the module-facing universal API route group mounted under /api.
type APIGroup struct {
	*route.Group
	module string
}

// apiCORSConfig returns the default CORS configuration for kit.API() so browser
// preflight requests allow the unified HMAC signature headers and expose rate-limit headers.
func apiCORSConfig() cors.Config {
	return cors.Config{
		AllowHeaders: []string{
			"Authorization",
			"Content-Type",
			"X-Requested-With",
			"Accept-Language",
			APIHeaderAppKey,
			APIHeaderTimestamp,
			APIHeaderNonce,
			APIHeaderSignature,
		},
		ExposeHeaders: []string{
			"X-RateLimit-Limit",
			"X-RateLimit-Remaining",
			"X-RateLimit-Reset",
			"Retry-After",
			"X-Request-Id",
		},
	}
}

func (kit *Kit) registerAPIPreflight() {
	if kit == nil || kit.api == nil {
		return
	}
	kit.api.Options("/{path...}", func(ctx *route.Context) error {
		ctx.Response().WriteHeader(http.StatusNoContent)
		return nil
	}).Name("aula.api.preflight").SkipDoc().Meta("module", "aula").Meta(APISkipAuthMeta, true)
}

// APIRouteOption is a tree node returned by kit.APIRoutes() for admin TreeSelect pickers.
type APIRouteOption struct {
	Value    string           `json:"value"`
	Label    string           `json:"label"`
	Method   string           `json:"method,omitempty"`
	Path     string           `json:"path,omitempty"`
	Module   string           `json:"module,omitempty"`
	Summary  string           `json:"summary,omitempty"`
	Children []APIRouteOption `json:"children,omitempty"`
}

// APIRoutes builds a module-grouped tree of all authenticated routes registered on kit.API().
// Admin forms can bind this tree directly to a TreeSelect so operators pick routes visually
// without maintaining separate scope registries.
func (kit *Kit) APIRoutes() []APIRouteOption {
	if kit == nil || kit.routes == nil {
		return nil
	}
	byModule := make(map[string][]APIRouteOption)
	for _, r := range kit.routes.Routes() {
		if r == nil || r.MetaData == nil {
			continue
		}
		if isAPI, _ := r.MetaData[APIRouteMeta].(bool); !isAPI {
			continue
		}
		if routeSkipAPIAuth(r) {
			continue
		}
		value := strings.TrimSpace(r.RouteName)
		if value == "" {
			value = strings.ToUpper(strings.TrimSpace(r.Method)) + " " + r.FullPath
		}
		mod := ""
		if m, ok := r.MetaData["module"].(string); ok {
			mod = strings.TrimSpace(m)
		}
		if mod == "" {
			if dot := strings.IndexByte(value, '.'); dot > 0 {
				mod = value[:dot]
			} else {
				mod = "api"
			}
		}
		endpoint := strings.ToUpper(strings.TrimSpace(r.Method)) + " " + r.FullPath
		label := endpoint
		if summary := strings.TrimSpace(r.SummaryText); summary != "" {
			label = summary + " (" + endpoint + ")"
		}
		byModule[mod] = append(byModule[mod], APIRouteOption{
			Value:   value,
			Label:   label,
			Method:  strings.ToUpper(strings.TrimSpace(r.Method)),
			Path:    r.FullPath,
			Module:  mod,
			Summary: strings.TrimSpace(r.SummaryText),
		})
	}
	modules := make([]string, 0, len(byModule))
	for mod := range byModule {
		modules = append(modules, mod)
	}
	sort.Strings(modules)
	tree := make([]APIRouteOption, 0, len(modules))
	for _, mod := range modules {
		children := byModule[mod]
		sort.Slice(children, func(i, j int) bool {
			if children[i].Path != children[j].Path {
				return children[i].Path < children[j].Path
			}
			return children[i].Method < children[j].Method
		})
		tree = append(tree, APIRouteOption{
			Value:    "module:" + mod,
			Label:    mod,
			Module:   mod,
			Children: children,
		})
	}
	return tree
}

// SkipAPIAuth marks a route on kit.API() to bypass AppKey/signature verification
// (for example, third-party payment webhooks).
func SkipAPIAuth(r *route.Route) *route.Route {
	if r != nil {
		r.Meta(APISkipAuthMeta, true).Security()
	}
	return r
}

// CanonicalAPIString constructs the canonical string signed by HMAC-SHA256:
//
//	METHOD\nPATH\nSORTED_QUERY\nTIMESTAMP\nNONCE\nSHA256_HEX(RAW_BODY)
func CanonicalAPIString(method, path, rawQuery, timestamp, nonce string, body []byte) string {
	sum := sha256.Sum256(body)
	return strings.Join([]string{
		strings.ToUpper(strings.TrimSpace(method)),
		path,
		canonicalAPIQuery(rawQuery),
		strings.TrimSpace(timestamp),
		strings.TrimSpace(nonce),
		hex.EncodeToString(sum[:]),
	}, "\n")
}

func canonicalAPIQuery(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return rawQuery
	}
	return values.Encode()
}

// SignAPIRequest computes the lowercase hex HMAC-SHA256 signature for an API request.
func SignAPIRequest(secret, method, path, rawQuery, timestamp, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(CanonicalAPIString(method, path, rawQuery, timestamp, nonce, body)))
	return hex.EncodeToString(mac.Sum(nil))
}

// ApplyAPISignature signs req in place with X-App-Key, X-Timestamp, X-Nonce, and X-Signature.
func ApplyAPISignature(req *http.Request, appKey, secret string, now time.Time, nonce string) error {
	if req == nil || req.URL == nil {
		return errors.New("aula: request is required")
	}
	if now.IsZero() {
		now = time.Now()
	}
	if strings.TrimSpace(nonce) == "" {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return err
		}
		nonce = hex.EncodeToString(raw[:])
	}
	var body []byte
	if req.Body != nil {
		var err error
		body, err = io.ReadAll(req.Body)
		if err != nil {
			return err
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	sig := SignAPIRequest(secret, req.Method, req.URL.Path, req.URL.RawQuery, ts, nonce, body)
	req.Header.Set(APIHeaderAppKey, appKey)
	req.Header.Set(APIHeaderTimestamp, ts)
	req.Header.Set(APIHeaderNonce, nonce)
	req.Header.Set(APIHeaderSignature, sig)
	return nil
}

type apiState struct {
	mu       sync.RWMutex
	resolver APIAppResolver
	nonces   map[string]time.Time
	limits   map[string]*apiWindow
}

type apiWindow struct {
	minute int64
	count  int
}

func newAPIState() *apiState {
	return &apiState{
		nonces: make(map[string]time.Time),
		limits: make(map[string]*apiWindow),
	}
}

func (s *apiState) setResolver(resolver APIAppResolver) {
	s.mu.Lock()
	s.resolver = resolver
	s.mu.Unlock()
}

func (s *apiState) getResolver() APIAppResolver {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolver
}

func (s *apiState) allowRate(appKey string, rpm int, now time.Time) (allowed bool, remaining int, resetAt int64) {
	if rpm <= 0 {
		return true, 0, 0
	}
	minute := now.Unix() / 60
	resetAt = (minute + 1) * 60

	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.limits[appKey]
	if !ok || w.minute != minute {
		w = &apiWindow{minute: minute, count: 0}
		s.limits[appKey] = w
	}
	if w.count >= rpm {
		return false, 0, resetAt
	}
	w.count++
	return true, rpm - w.count, resetAt
}

func (kit *Kit) checkAndStoreNonce(ctx context.Context, appKey, nonce string, now time.Time) bool {
	sum := sha256.Sum256([]byte(nonce))
	key := "aula:api:nonce:" + appKey + ":" + hex.EncodeToString(sum[:16])
	ttl := 2 * APIDefaultMaxSkew

	if kit.cache != nil {
		if pool, err := kit.cache.Of[string]("default"); err == nil && pool != nil {
			if _, exists, err := pool.Get(ctx, key); err == nil {
				if exists {
					return false
				}
				_ = pool.Set(ctx, key, "1", ttl)
				return true
			}
		}
	}

	kit.apiState.mu.Lock()
	defer kit.apiState.mu.Unlock()
	if exp, ok := kit.apiState.nonces[key]; ok && now.Before(exp) {
		return false
	}
	if len(kit.apiState.nonces) >= 50_000 {
		for k, exp := range kit.apiState.nonces {
			if !now.Before(exp) {
				delete(kit.apiState.nonces, k)
			}
		}
	}
	kit.apiState.nonces[key] = now.Add(ttl)
	return true
}

func (kit *Kit) apiMiddleware() route.Middleware {
	return func(next route.Handler) route.Handler {
		return func(ctx *route.Context) error {
			started := time.Now()
			req := ctx.Request()
			clientIP := strings.TrimSpace(ctx.IP())
			routeLabel := apiRouteLabel(ctx)

			if routeSkipAPIAuth(ctx.Route()) {
				err := next(ctx)
				kit.recordAPIStats(ctx.Context(), "public", routeLabel, clientIP, started, ctx.StatusCode(http.StatusOK), err)
				return err
			}

			resolver := kit.apiState.getResolver()
			if resolver == nil {
				kit.recordAPIErrorStat(ctx.Context(), "unconfigured", routeLabel, clientIP, started)
				return ctx.Error(http.StatusServiceUnavailable, "API authorization is not configured")
			}

			appKey := strings.TrimSpace(req.Header.Get(APIHeaderAppKey))
			timestamp := strings.TrimSpace(req.Header.Get(APIHeaderTimestamp))
			nonce := strings.TrimSpace(req.Header.Get(APIHeaderNonce))
			signature := strings.TrimSpace(req.Header.Get(APIHeaderSignature))
			if appKey == "" || timestamp == "" || nonce == "" || signature == "" {
				kit.recordAPIErrorStat(ctx.Context(), appKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusUnauthorized, "Missing API signature headers")
			}
			if len(nonce) < 8 || len(nonce) > 128 {
				kit.recordAPIErrorStat(ctx.Context(), appKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusUnauthorized, "Invalid API nonce")
			}

			tsSec, err := strconv.ParseInt(timestamp, 10, 64)
			if err != nil {
				kit.recordAPIErrorStat(ctx.Context(), appKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusUnauthorized, "Invalid API timestamp")
			}
			skew := time.Duration(math.Abs(float64(started.Unix()-tsSec))) * time.Second
			if skew > APIDefaultMaxSkew {
				kit.recordAPIErrorStat(ctx.Context(), appKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusUnauthorized, "API request timestamp expired")
			}

			app, err := resolver(ctx.Context(), appKey)
			if err != nil {
				kit.Logger().WarnContext(ctx.Context(), "API app lookup failed", "channel", "api", "app_key", appKey, "err", err)
				kit.recordAPIErrorStat(ctx.Context(), appKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusInternalServerError, "Failed to verify API application")
			}
			if app == nil {
				kit.recordAPIErrorStat(ctx.Context(), appKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusUnauthorized, "Unknown API application")
			}
			if !app.Enabled {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusForbidden, "API application is disabled")
			}
			if app.ExpiresAt != nil && started.After(*app.ExpiresAt) {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusForbidden, "API application has expired")
			}
			if !matchAllowedIPs(clientIP, app.AllowedIPs) {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusForbidden, "Client IP is not allowed")
			}
			if origin := strings.TrimSpace(req.Header.Get("Origin")); origin != "" && !matchAllowedOrigins(origin, app.AllowedOrigins) {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusForbidden, "Origin is not allowed")
			}
			if len(app.Scopes) > 0 && !matchRouteAccess(ctx.Route(), req.Method, req.URL.Path, app.Scopes) {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusForbidden, "API application is not authorized for this route")
			}

			body, tooLarge, err := readAndRestoreBody(req, APIDefaultMaxBodyBytes)
			if err != nil {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusBadRequest, "Failed to read request body")
			}
			if tooLarge {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusRequestEntityTooLarge, "Request body exceeds signature limit")
			}

			expected := SignAPIRequest(app.Secret, req.Method, req.URL.Path, req.URL.RawQuery, timestamp, nonce, body)
			if !hmac.Equal([]byte(strings.ToLower(signature)), []byte(expected)) {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusUnauthorized, "Invalid API signature")
			}

			if !kit.checkAndStoreNonce(ctx.Context(), app.AppKey, nonce, started) {
				kit.recordAPIErrorStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
				return ctx.Error(http.StatusUnauthorized, "API request nonce already used")
			}

			if app.RateLimitRPM > 0 {
				allowed, remaining, resetAt := kit.apiState.allowRate(app.AppKey, app.RateLimitRPM, started)
				ctx.Set("X-RateLimit-Limit", strconv.Itoa(app.RateLimitRPM))
				ctx.Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
				ctx.Set("X-RateLimit-Reset", strconv.FormatInt(resetAt, 10))
				if !allowed {
					retryAfter := max(int64(1), resetAt-started.Unix())
					ctx.Set("Retry-After", strconv.FormatInt(retryAfter, 10))
					kit.recordAPIRateLimitStat(ctx.Context(), app.AppKey, routeLabel, clientIP, started)
					return ctx.Error(http.StatusTooManyRequests, "API rate limit exceeded")
				}
			}

			reqCtx := WithAPIApp(ctx.Context(), app)
			if _, hasCaller := CallerFrom(reqCtx); !hasCaller {
				reqCtx = WithCaller(reqCtx, Caller{
					Kind:        CallerAPIKey,
					UID:         app.AppKey,
					Permissions: app.Scopes,
					Extra: map[string]any{
						"app_id":   app.ID,
						"app_name": app.Name,
					},
				})
			}
			ctx.SetContext(reqCtx)

			callErr := next(ctx)
			kit.recordAPIStats(ctx.Context(), app.AppKey, routeLabel, clientIP, started, ctx.StatusCode(http.StatusOK), callErr)
			return callErr
		}
	}
}

func (kit *Kit) buildAPIDims(ctx context.Context, appKey, routeLabel, clientIP string) map[string]string {
	dims := map[string]string{
		"total": "",
		"route": routeLabel,
	}
	if appKey != "" {
		dims["app"] = appKey
	}
	if region := kit.stats.ResolveRegion(ctx, clientIP); region != "" {
		dims["region"] = region
	}
	return dims
}

func (kit *Kit) recordAPIStats(ctx context.Context, appKey, routeLabel, clientIP string, started time.Time, status int, callErr error) {
	if kit.stats == nil {
		return
	}
	latencyMs := time.Since(started).Milliseconds()
	dims := kit.buildAPIDims(ctx, appKey, routeLabel, clientIP)
	kit.stats.Record(ctx, StatHit{
		Domain:    "api",
		Metric:    "request",
		Dims:      dims,
		Value:     latencyMs,
		HasValue:  true,
		UniqueKey: clientIP,
		Hourly:    true,
		At:        started,
	})
	if callErr != nil || status >= 400 {
		kit.stats.Record(ctx, StatHit{
			Domain:    "api",
			Metric:    "error",
			Dims:      dims,
			Value:     latencyMs,
			HasValue:  true,
			UniqueKey: clientIP,
			Hourly:    true,
			At:        started,
		})
	}
}

func (kit *Kit) recordAPIErrorStat(ctx context.Context, appKey, routeLabel, clientIP string, started time.Time) {
	if kit.stats == nil {
		return
	}
	latencyMs := time.Since(started).Milliseconds()
	dims := kit.buildAPIDims(ctx, appKey, routeLabel, clientIP)
	kit.stats.Record(ctx, StatHit{
		Domain:    "api",
		Metric:    "request",
		Dims:      dims,
		Value:     latencyMs,
		HasValue:  true,
		UniqueKey: clientIP,
		Hourly:    true,
		At:        started,
	})
	kit.stats.Record(ctx, StatHit{
		Domain:    "api",
		Metric:    "error",
		Dims:      dims,
		Value:     latencyMs,
		HasValue:  true,
		UniqueKey: clientIP,
		Hourly:    true,
		At:        started,
	})
}

func (kit *Kit) recordAPIRateLimitStat(ctx context.Context, appKey, routeLabel, clientIP string, started time.Time) {
	if kit.stats == nil {
		return
	}
	latencyMs := time.Since(started).Milliseconds()
	dims := kit.buildAPIDims(ctx, appKey, routeLabel, clientIP)
	kit.stats.Record(ctx, StatHit{
		Domain:    "api",
		Metric:    "request",
		Dims:      dims,
		Value:     latencyMs,
		HasValue:  true,
		UniqueKey: clientIP,
		Hourly:    true,
		At:        started,
	})
	kit.stats.Record(ctx, StatHit{
		Domain:    "api",
		Metric:    "rate_limited",
		Dims:      dims,
		Value:     latencyMs,
		HasValue:  true,
		UniqueKey: clientIP,
		Hourly:    true,
		At:        started,
	})
}

func readAndRestoreBody(req *http.Request, limit int64) ([]byte, bool, error) {
	if req.Body == nil {
		return nil, false, nil
	}
	data, err := io.ReadAll(io.LimitReader(req.Body, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return nil, true, nil
	}
	req.Body = io.NopCloser(bytes.NewReader(data))
	return data, false, nil
}

func routeSkipAPIAuth(r *route.Route) bool {
	if r == nil || r.MetaData == nil {
		return false
	}
	flag, _ := r.MetaData[APISkipAuthMeta].(bool)
	return flag
}

func routeAPIScope(r *route.Route) string {
	if r == nil || r.MetaData == nil {
		return ""
	}
	s, _ := r.MetaData[APIScopeMeta].(string)
	return strings.TrimSpace(s)
}

func apiRouteLabel(ctx *route.Context) string {
	method := ctx.Request().Method
	if r := ctx.Route(); r != nil {
		if name := strings.TrimSpace(r.RouteName); name != "" {
			return name
		}
		if pattern := strings.TrimSpace(r.FullPath); pattern != "" {
			return method + " " + pattern
		}
	}
	return method + " " + ctx.Request().URL.Path
}

func matchRouteAccess(r *route.Route, method, path string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	candidates := make([]string, 0, 3)
	if r != nil {
		if name := strings.TrimSpace(r.RouteName); name != "" {
			candidates = append(candidates, name)
		}
		if pattern := strings.TrimSpace(r.FullPath); pattern != "" {
			candidates = append(candidates, strings.ToUpper(strings.TrimSpace(method))+" "+pattern)
		}
		if explicit := routeAPIScope(r); explicit != "" {
			candidates = append(candidates, explicit)
		}
	}
	candidates = append(candidates, strings.ToUpper(strings.TrimSpace(method))+" "+path)
	for _, candidate := range candidates {
		if matchAPIScope(candidate, allowed) {
			return true
		}
	}
	return false
}

func matchAPIScope(required string, scopes []string) bool {
	if len(scopes) == 0 {
		return true
	}
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if s == "*" || s == required {
			return true
		}
		if strings.HasSuffix(s, "*") && strings.HasPrefix(required, strings.TrimSuffix(s, "*")) {
			return true
		}
	}
	return false
}

func matchAllowedOrigins(origin string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	origin = strings.TrimRight(strings.ToLower(strings.TrimSpace(origin)), "/")
	for _, entry := range allowed {
		entry = strings.TrimRight(strings.ToLower(strings.TrimSpace(entry)), "/")
		if entry == "" {
			continue
		}
		if entry == "*" || entry == origin {
			return true
		}
	}
	return false
}

func matchAllowedIPs(clientIP string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(clientIP))
	if err != nil {
		return false
	}
	for _, entry := range allowed {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if entry == "*" {
			return true
		}
		if strings.Contains(entry, "/") {
			if prefix, err := netip.ParsePrefix(entry); err == nil && prefix.Contains(addr) {
				return true
			}
			continue
		}
		if candidate, err := netip.ParseAddr(entry); err == nil && candidate == addr {
			return true
		}
	}
	return false
}
