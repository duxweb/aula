package aula

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/route"
)

// AdminAPIPermission is the outer tool permission identifier for built-in back-office API tools.
// Individual endpoint authorization is always enforced against the signed-in admin's RBAC permissions.
const AdminAPIPermission = "aula.admin.api"

// AdminAPIRequireApproval marks a route whose writes through admin.api.write
// require administrator confirmation even when the assistant runs in auto mode.
const AdminAPIRequireApproval = "aula.ai.require_approval"

const (
	adminAPIPrefix       = "/api/admin/"
	adminAPIMaxBodyBytes = 64 << 10
	adminAPITimeout      = 30 * time.Second
)

// AdminAPIListInput filters discoverable back-office API endpoints.
type AdminAPIListInput struct {
	Keyword       string `json:"keyword,omitempty" jsonschema:"description=Filter endpoints by keyword matching path, route name, summary, description, or tags"`
	Prefix        string `json:"prefix,omitempty" jsonschema:"description=Filter endpoints by path prefix (e.g. /api/admin/ai or /api/admin/system)"`
	Method        string `json:"method,omitempty" jsonschema:"description=Filter by HTTP method (GET, POST, PUT, PATCH, DELETE)"`
	IncludeSchema bool   `json:"include_schema,omitempty" jsonschema:"description=Include parameter and request body schemas when available"`
	Limit         int    `json:"limit,omitempty" jsonschema:"description=Maximum number of endpoints to return (default 50, max 200)"`
}

// AdminAPIParameter describes one path or query parameter on an admin API route.
type AdminAPIParameter struct {
	Name        string `json:"name"`
	In          string `json:"in"`
	Type        string `json:"type,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

// AdminAPIEndpoint describes one permitted back-office API endpoint.
type AdminAPIEndpoint struct {
	Method      string              `json:"method"`
	Path        string              `json:"path"`
	Name        string              `json:"name,omitempty"`
	Summary     string              `json:"summary,omitempty"`
	Description string              `json:"description,omitempty"`
	Risk        string              `json:"risk"`
	Parameters  []AdminAPIParameter `json:"parameters,omitempty"`
	RequestBody *route.TypeSchema   `json:"request_body,omitempty"`
}

// AdminAPIListOutput is returned by admin.api.list.
type AdminAPIListOutput struct {
	Total     int                `json:"total"`
	Returned  int                `json:"returned"`
	Endpoints []AdminAPIEndpoint `json:"endpoints"`
}

// AdminAPIGetInput invokes a read-only GET admin API endpoint.
type AdminAPIGetInput struct {
	Path  string            `json:"path" jsonschema:"required,description=Admin API path starting with /api/admin/ (e.g. /api/admin/ai/assistants)"`
	Query map[string]string `json:"query,omitempty" jsonschema:"description=Optional URL query parameters"`
}

// AdminAPIWriteInput invokes a POST, PUT, or PATCH admin API endpoint.
type AdminAPIWriteInput struct {
	Method string            `json:"method" jsonschema:"required,enum=POST,enum=PUT,enum=PATCH,description=HTTP write method: POST, PUT, or PATCH"`
	Path   string            `json:"path" jsonschema:"required,description=Admin API path starting with /api/admin/"`
	Query  map[string]string `json:"query,omitempty" jsonschema:"description=Optional URL query parameters"`
	Body   any               `json:"body,omitempty" jsonschema:"description=JSON request body payload"`
}

// AdminAPIDeleteInput invokes a DELETE admin API endpoint.
type AdminAPIDeleteInput struct {
	Path  string            `json:"path" jsonschema:"required,description=Admin API path starting with /api/admin/"`
	Query map[string]string `json:"query,omitempty" jsonschema:"description=Optional URL query parameters"`
	Body  any               `json:"body,omitempty" jsonschema:"description=Optional JSON request body for batch delete endpoints"`
}

// AdminAPIResponse is returned by admin.api.get, admin.api.write, and admin.api.delete.
type AdminAPIResponse struct {
	OK          bool   `json:"ok"`
	Status      int    `json:"status"`
	ContentType string `json:"content_type,omitempty"`
	Body        any    `json:"body,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
}

func (kit *Kit) registerAdminAPITools() error {
	if err := kit.RegisterTool(tool.Define[AdminAPIListInput, AdminAPIListOutput]{
		Name:        "admin.api.list",
		Description: "Discover back-office /api/admin/* endpoints permitted for the currently signed-in administrator, including HTTP method, path, summary, risk, and optional schemas.",
		Permission:  AdminAPIPermission,
		Risk:        tool.Read,
		Handler: func(ctx context.Context, input AdminAPIListInput) (AdminAPIListOutput, error) {
			return kit.listAdminAPIs(ctx, input)
		},
	}, ToolMeta{Audience: ToolAudienceAdmin, Group: "admin", System: true, Label: "List admin APIs"}); err != nil {
		return err
	}

	if err := kit.RegisterTool(tool.Define[AdminAPIGetInput, AdminAPIResponse]{
		Name:        "admin.api.get",
		Description: "Execute a read-only GET request against a permitted /api/admin/* endpoint using the signed-in administrator's permissions. Never requires approval.",
		Permission:  AdminAPIPermission,
		Risk:        tool.Read,
		Handler: func(ctx context.Context, input AdminAPIGetInput) (AdminAPIResponse, error) {
			return kit.dispatchAdminAPI(ctx, http.MethodGet, input.Path, input.Query, nil)
		},
	}, ToolMeta{Audience: ToolAudienceAdmin, Group: "admin", System: true, Label: "Query admin API"}); err != nil {
		return err
	}

	if err := kit.RegisterTool(tool.Define[AdminAPIWriteInput, AdminAPIResponse]{
		Name:        "admin.api.write",
		Description: "Execute a POST, PUT, or PATCH request against a permitted /api/admin/* endpoint using the signed-in administrator's permissions. Follows the assistant's approval policy.",
		Permission:  AdminAPIPermission,
		Risk:        tool.Write,
		Handler: func(ctx context.Context, input AdminAPIWriteInput) (AdminAPIResponse, error) {
			method := strings.ToUpper(strings.TrimSpace(input.Method))
			if method != http.MethodPost && method != http.MethodPut && method != http.MethodPatch {
				return AdminAPIResponse{}, fmt.Errorf("admin api: write method must be POST, PUT, or PATCH (got %q)", input.Method)
			}
			return kit.dispatchAdminAPI(ctx, method, input.Path, input.Query, input.Body)
		},
	}, ToolMeta{Audience: ToolAudienceAdmin, Group: "admin", System: true, Label: "Mutate admin API"}); err != nil {
		return err
	}

	if err := kit.RegisterTool(tool.Define[AdminAPIDeleteInput, AdminAPIResponse]{
		Name:        "admin.api.delete",
		Description: "Execute a DELETE request against a permitted /api/admin/* endpoint using the signed-in administrator's permissions. Always requires explicit approval.",
		Permission:  AdminAPIPermission,
		Risk:        tool.Destructive,
		Handler: func(ctx context.Context, input AdminAPIDeleteInput) (AdminAPIResponse, error) {
			return kit.dispatchAdminAPI(ctx, http.MethodDelete, input.Path, input.Query, input.Body)
		},
	}, ToolMeta{Audience: ToolAudienceAdmin, Group: "admin", System: true, Label: "Delete via admin API"}); err != nil {
		return err
	}

	return nil
}

func requireAdminContext(ctx context.Context) (*auth.Info, error) {
	info := auth.InfoFromContext(ctx)
	if info == nil {
		return nil, errors.New("admin api: authenticated admin context is required")
	}
	if caller, ok := CallerFrom(ctx); ok && caller.Kind != "" && caller.Kind != CallerAdmin {
		return nil, errors.New("admin api: only admin callers may access back-office APIs")
	}
	return info, nil
}

var blockedAdminAPIPaths = []string{
	"/api/admin/ai/chat",
	"/api/admin/events",
	"/api/admin/realtime",
	"/api/admin/auth/login",
	"/api/admin/auth/logout",
}

func isBlockedAdminAPIPath(cleanPath string) bool {
	for _, blocked := range blockedAdminAPIPaths {
		if cleanPath == blocked || strings.HasPrefix(cleanPath, blocked+"/") {
			return true
		}
	}
	return false
}

func normalizeAdminAPIPath(rawPath string, extraQuery map[string]string) (string, string, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return "", "", errors.New("admin api: path is required")
	}
	if strings.ContainsAny(rawPath, "\\\r\n\t\x00") {
		return "", "", errors.New("admin api: invalid characters in path")
	}
	parsed, err := url.Parse(rawPath)
	if err != nil {
		return "", "", fmt.Errorf("admin api: invalid path: %w", err)
	}
	if parsed.Scheme != "" || parsed.Host != "" {
		return "", "", errors.New("admin api: path must be a relative /api/admin/ path")
	}
	for _, segment := range strings.Split(parsed.Path, "/") {
		if segment == ".." {
			return "", "", errors.New("admin api: path traversal is not allowed")
		}
	}
	cleanPath := path.Clean("/" + parsed.Path)
	if !strings.HasPrefix(cleanPath, adminAPIPrefix) {
		return "", "", fmt.Errorf("admin api: path %q must start with %s", cleanPath, adminAPIPrefix)
	}
	if isBlockedAdminAPIPath(cleanPath) {
		return "", "", fmt.Errorf("admin api: endpoint %q cannot be invoked by the agent", cleanPath)
	}
	// Clean literal separators while preserving escapes within segments. The
	// router matches segments before unescaping, so an escaped slash is data.
	targetURL := path.Clean("/" + parsed.EscapedPath())
	segments := strings.SplitN(targetURL, "/", 4)
	if len(segments) != 4 {
		return "", "", fmt.Errorf("admin api: path %q must start with %s", cleanPath, adminAPIPrefix)
	}
	prefix, err := url.PathUnescape(strings.Join(segments[:3], "/") + "/")
	if err != nil || prefix != adminAPIPrefix {
		return "", "", fmt.Errorf("admin api: path %q must start with %s", cleanPath, adminAPIPrefix)
	}
	query := parsed.Query()
	for k, v := range extraQuery {
		query.Set(k, v)
	}
	if encoded := query.Encode(); encoded != "" {
		targetURL += "?" + encoded
	}
	return cleanPath, targetURL, nil
}

func adminRouteSkipAuth(item *route.Route) bool {
	if item == nil || item.MetaData == nil {
		return false
	}
	value, ok := item.MetaData["auth"].(bool)
	return ok && !value
}

func adminRouteSkipPermission(item *route.Route) bool {
	return item != nil && item.MetaData != nil && item.MetaData["can"] != nil && !item.MetaAs[bool]("can")
}

func adminMethodRisk(method string) string {
	switch method {
	case http.MethodGet:
		return string(tool.Read)
	case http.MethodDelete:
		return string(tool.Destructive)
	default:
		return string(tool.Write)
	}
}

type adminRouteApproval bool

func (adminRouteApproval) ServeHTTP(http.ResponseWriter, *http.Request) {}

type approvalMuxCache struct {
	mu       sync.RWMutex
	built    bool
	count    int
	first    *route.Route
	last     *route.Route
	mux      *http.ServeMux
	fallback *http.ServeMux
}

func (kit *Kit) approvalMatchMux() (*http.ServeMux, *http.ServeMux) {
	routes := kit.routes.Routes()
	n := len(routes)
	var first, last *route.Route
	if n > 0 {
		first = routes[0]
		last = routes[n-1]
	}
	cache := kit.approvalMux
	if cache != nil {
		cache.mu.RLock()
		if cache.built && cache.count == n && cache.first == first && cache.last == last {
			mux, fallback := cache.mux, cache.fallback
			cache.mu.RUnlock()
			return mux, fallback
		}
		cache.mu.RUnlock()
	}

	mux, fallback := http.NewServeMux(), http.NewServeMux()
	seenMux := make(map[string]struct{}, n)
	seenFallback := make(map[string]struct{}, 8)
	for _, r := range routes {
		if r == nil || !strings.HasPrefix(r.Path, adminAPIPrefix) {
			continue
		}
		pattern := r.Path
		if r.Method != "ANY" {
			pattern = r.Method + " " + r.Path
		}
		if r.FallbackRoute {
			if _, dup := seenFallback[pattern]; dup {
				continue
			}
			seenFallback[pattern] = struct{}{}
			fallback.Handle(pattern, adminRouteApproval(r.MetaAs[bool](AdminAPIRequireApproval)))
			continue
		}
		if _, dup := seenMux[pattern]; dup {
			continue
		}
		seenMux[pattern] = struct{}{}
		mux.Handle(pattern, adminRouteApproval(r.MetaAs[bool](AdminAPIRequireApproval)))
	}

	if cache != nil {
		cache.mu.Lock()
		cache.built = true
		cache.count = n
		cache.first = first
		cache.last = last
		cache.mux = mux
		cache.fallback = fallback
		cache.mu.Unlock()
	}
	return mux, fallback
}

// ToolRequiresApproval checks the module's declaration for a tool call, including
// the target HTTP route when the model uses the generic back-office API tool.
func (kit *Kit) ToolRequiresApproval(name string, arguments json.RawMessage) bool {
	if kit.ToolMeta(name).RequireApproval {
		return true
	}
	if name != "admin.api.write" {
		return false
	}
	var call struct {
		Method string `json:"method"`
		Path   string `json:"path"`
	}
	if json.Unmarshal(arguments, &call) != nil {
		return false
	}
	_, target, err := normalizeAdminAPIPath(call.Path, nil)
	if err != nil {
		return false
	}
	req, err := http.NewRequest(strings.ToUpper(strings.TrimSpace(call.Method)), target, nil)
	if err != nil {
		return false
	}
	// Runa routes use net/http patterns. Use the same matcher for wildcard IDs
	// and escaped paths as the HTTP dispatch that follows approval.
	mux, fallback := kit.approvalMatchMux()
	handler, pattern := mux.Handler(req)
	if pattern == "" {
		handler, _ = fallback.Handler(req)
	}
	required, _ := handler.(adminRouteApproval)
	return bool(required)
}

func (kit *Kit) listAdminAPIs(ctx context.Context, input AdminAPIListInput) (AdminAPIListOutput, error) {
	info, err := requireAdminContext(ctx)
	if err != nil {
		return AdminAPIListOutput{}, err
	}
	checker := kit.Auth().Checker()
	methodFilter := strings.ToUpper(strings.TrimSpace(input.Method))
	prefixFilter := strings.TrimSpace(input.Prefix)
	if prefixFilter != "" && !strings.HasPrefix(prefixFilter, "/") {
		prefixFilter = "/" + prefixFilter
	}
	keyword := strings.ToLower(strings.TrimSpace(input.Keyword))

	type candidate struct {
		route *route.Route
		entry AdminAPIEndpoint
	}
	matches := make([]candidate, 0)
	for _, r := range kit.routes.Routes() {
		if r == nil || r.FallbackRoute || !strings.HasPrefix(r.Path, adminAPIPrefix) {
			continue
		}
		if isBlockedAdminAPIPath(r.Path) || adminRouteSkipAuth(r) {
			continue
		}
		method := strings.ToUpper(strings.TrimSpace(r.Method))
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			continue
		}
		if !adminRouteSkipPermission(r) {
			if r.RouteName == "" || checker.Check(ctx, info, r.RouteName) != nil {
				continue
			}
		}
		if methodFilter != "" && method != methodFilter {
			continue
		}
		if prefixFilter != "" && !strings.HasPrefix(r.Path, prefixFilter) {
			continue
		}
		if keyword != "" {
			haystack := strings.ToLower(strings.Join([]string{
				r.Path,
				r.RouteName,
				r.SummaryText,
				r.DescriptionText,
				strings.Join(r.TagList, " "),
			}, " "))
			if !strings.Contains(haystack, keyword) {
				continue
			}
		}
		matches = append(matches, candidate{
			route: r,
			entry: AdminAPIEndpoint{
				Method:      method,
				Path:        r.Path,
				Name:        r.RouteName,
				Summary:     r.SummaryText,
				Description: r.DescriptionText,
				Risk:        adminMethodRisk(method),
			},
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].entry.Path != matches[j].entry.Path {
			return matches[i].entry.Path < matches[j].entry.Path
		}
		return matches[i].entry.Method < matches[j].entry.Method
	})

	total := len(matches)
	limit := input.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if len(matches) > limit {
		matches = matches[:limit]
	}

	includeSchema := input.IncludeSchema || total <= 15
	endpoints := make([]AdminAPIEndpoint, 0, len(matches))
	for _, item := range matches {
		entry := item.entry
		if includeSchema && item.route.SchemaDef != nil {
			for _, field := range item.route.SchemaDef.InputFields {
				loc := field.Source
				if loc == "param" {
					loc = "path"
				}
				if loc != "path" && loc != "query" {
					continue
				}
				fieldType := field.Type
				if fieldType == "" {
					fieldType = "string"
				}
				entry.Parameters = append(entry.Parameters, AdminAPIParameter{
					Name:        field.Name,
					In:          loc,
					Type:        fieldType,
					Required:    loc == "path",
					Description: field.Description,
				})
			}
			entry.RequestBody = item.route.SchemaDef.RequestBody
		}
		endpoints = append(endpoints, entry)
	}

	return AdminAPIListOutput{
		Total:     total,
		Returned:  len(endpoints),
		Endpoints: endpoints,
	}, nil
}

// adminAPIResponseRecorder consumes the entire write but retains only the
// prefix returned by the tool, including when handlers use io.WriteString.
type adminAPIResponseRecorder struct {
	*httptest.ResponseRecorder
	truncated bool
}

func (rec *adminAPIResponseRecorder) writeSize(size int) int {
	available := adminAPIMaxBodyBytes - rec.Body.Len()
	if size > available {
		rec.truncated = true
		size = available
	}
	if size > 0 && rec.Body.Cap() == 0 {
		rec.Body.Grow(adminAPIMaxBodyBytes)
	}
	return size
}

func (rec *adminAPIResponseRecorder) Write(data []byte) (int, error) {
	_, _ = rec.ResponseRecorder.Write(data[:rec.writeSize(len(data))])
	return len(data), nil
}

func (rec *adminAPIResponseRecorder) WriteString(data string) (int, error) {
	_, _ = rec.ResponseRecorder.WriteString(data[:rec.writeSize(len(data))])
	return len(data), nil
}

func (kit *Kit) dispatchAdminAPI(ctx context.Context, method, rawPath string, query map[string]string, body any) (AdminAPIResponse, error) {
	if _, err := requireAdminContext(ctx); err != nil {
		return AdminAPIResponse{}, err
	}
	cleanPath, targetURL, err := normalizeAdminAPIPath(rawPath, query)
	if err != nil {
		return AdminAPIResponse{}, err
	}

	var bodyReader *bytes.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return AdminAPIResponse{}, fmt.Errorf("admin api: encode request body: %w", err)
		}
		bodyReader = bytes.NewReader(encoded)
	} else {
		bodyReader = bytes.NewReader(nil)
	}

	reqCtx, cancel := context.WithTimeout(ctx, adminAPITimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, method, targetURL, bodyReader)
	if err != nil {
		return AdminAPIResponse{}, fmt.Errorf("admin api: build request: %w", err)
	}
	// Supply the server-side fields used for the in-process HTTP dispatch.
	req.RequestURI = req.URL.RequestURI()
	req.Host = "example.com"
	req.RemoteAddr = "192.0.2.1:1234"
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	handler, err := kit.routes.Build()
	if err != nil {
		return AdminAPIResponse{}, fmt.Errorf("admin api: router build failed: %w", err)
	}
	rec := &adminAPIResponseRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(rec, req)

	trimmed := bytes.TrimSpace(rec.Body.Bytes())

	if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden {
		return AdminAPIResponse{}, fmt.Errorf("admin api %s %s denied (HTTP %d): %s", method, cleanPath, rec.Code, string(trimmed))
	}

	var parsedBody any
	if len(trimmed) > 0 {
		if !rec.truncated && json.Valid(trimmed) {
			parsedBody = json.RawMessage(append([]byte(nil), trimmed...))
		} else {
			parsedBody = string(trimmed)
		}
	}

	return AdminAPIResponse{
		OK:          rec.Code >= 200 && rec.Code < 300,
		Status:      rec.Code,
		ContentType: rec.Header().Get("Content-Type"),
		Body:        parsedBody,
		Truncated:   rec.truncated,
	}, nil
}
