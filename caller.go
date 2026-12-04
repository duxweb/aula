package aula

import (
	"context"
	"maps"
	"slices"
)

const (
	// CallerAdmin identifies an authenticated back-office administrator.
	CallerAdmin = "admin"
	// CallerUser identifies an end user authenticated by a user center or caller resolver.
	CallerUser = "user"
	// CallerAPIKey identifies a server-to-server API key caller (which may still supply an end-user UID).
	CallerAPIKey = "api_key"
)

// Caller carries the authenticated actor into tool handlers and hooks.
// Both admin and user tools can read UID and Extra via CallerFrom(ctx).
type Caller struct {
	Kind        string         `json:"kind"`
	UID         string         `json:"uid"`
	TenantID    string         `json:"tenant_id,omitempty"`
	AssistantID uint64         `json:"assistant_id,omitempty"`
	SessionID   string         `json:"session_id,omitempty"`
	Permissions []string       `json:"permissions,omitempty"`
	Extra       map[string]any `json:"extra,omitempty"`
}

func (c Caller) clone() Caller {
	out := c
	if len(c.Permissions) > 0 {
		out.Permissions = slices.Clone(c.Permissions)
	}
	if len(c.Extra) > 0 {
		out.Extra = maps.Clone(c.Extra)
	}
	return out
}

type callerContextKey struct{}

// WithCaller returns a child context carrying an isolated copy of caller.
func WithCaller(ctx context.Context, caller Caller) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, callerContextKey{}, caller.clone())
}

// CallerFrom extracts the tool caller from ctx, if present.
func CallerFrom(ctx context.Context) (Caller, bool) {
	if ctx == nil {
		return Caller{}, false
	}
	value, ok := ctx.Value(callerContextKey{}).(Caller)
	if !ok {
		return Caller{}, false
	}
	return value.clone(), true
}

// CallerUID returns the caller's UID from ctx, or empty string when absent.
func CallerUID(ctx context.Context) string {
	caller, ok := CallerFrom(ctx)
	if !ok {
		return ""
	}
	return caller.UID
}
