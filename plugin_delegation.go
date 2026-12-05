package aula

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"sync"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

// Only live host dispatches can authorize a callback. A handle belongs to one
// process, one dispatch and its lifetime; it is not a persistent plugin grant.
const legacyDispatchScopeKey = "aula.internal.rpc_dispatch"

var activePluginDispatches sync.Map // pluginDispatchKey -> pluginDispatch

type pluginDispatchKey struct {
	process *pluginProcess
	handle  string
}
type pluginDispatch struct {
	ctx      context.Context
	identity wire.ContextData
}

func (process *pluginProcess) bindDispatch(ctx context.Context, keys []string) (wire.ContextData, func(), error) {
	identity := wire.CaptureContext(ctx, keys)
	delete(identity.Values, legacyDispatchScopeKey)
	identity.Delegation = "" // Never pass another process's handle to this one.
	if caller, ok := CallerFrom(ctx); ok {
		if !process.rpc.BoundDelegation {
			return wire.ContextData{}, nil, errors.New("aula: plugin cannot preserve delegated callers")
		}
		value := wire.Caller(caller)
		identity.Caller = &value
	}
	key := pluginDispatchKey{process, rand.Text()}
	live, cancel := context.WithCancel(ctx)
	activePluginDispatches.Store(key, pluginDispatch{live, identity})
	if process.rpc.BoundDelegation {
		identity.Delegation = key.handle
	} else {
		// Stock v1 SDKs echo declared scope keys in every callback. Do not
		// infer identity from their Auth payload or from process identity.
		identity.Values = maps.Clone(identity.Values)
		identity.Values[legacyDispatchScopeKey], _ = json.Marshal(key.handle)
	}
	return identity, func() { cancel(); activePluginDispatches.Delete(key) }, nil
}

func (process *pluginProcess) delegatedCall(ctx context.Context, method string, data json.RawMessage) (json.RawMessage, error) {
	identity, release, err := process.bindDispatch(ctx, process.rpc.ContextKeys)
	if err != nil {
		return nil, err
	}
	defer release()
	return process.rpc.Call(ctx, wire.Request{Method: method, Data: data, Context: &identity})
}

func (process *pluginProcess) callbackIdentity(ctx context.Context, incoming *wire.ContextData) (context.Context, func(), error) {
	if incoming != nil {
		handle := incoming.Delegation
		if handle == "" {
			_ = json.Unmarshal(incoming.Values[legacyDispatchScopeKey], &handle)
		}
		if value, ok := activePluginDispatches.Load(pluginDispatchKey{process, handle}); ok {
			bound := value.(pluginDispatch)
			if bound.ctx.Err() == nil {
				// Keep the RPC cancellation, but derive all identity and scope values
				// from the original host request, never from a callback payload.
				caller, err := attenuatePluginCaller(bound.identity.Caller, incoming.Caller)
				if err != nil {
					return nil, nil, err
				}
				ctx, cancel := context.WithCancel(ctx)
				stop := context.AfterFunc(bound.ctx, cancel)
				ctx = wire.RestoreContext(context.WithValue(ctx, callerContextKey{}, nil), bound.identity)
				if caller != nil {
					ctx = WithCaller(ctx, Caller(*caller))
				}
				return ctx, func() { stop(); cancel() }, nil
			}
		}
	}
	return nil, nil, errors.New("aula: plugin callback requires an active host delegation")
}

// A child can narrow the permission list but never substitute the subject,
// remove an existing limit, or supply identity/Extra for an unbound caller.
func attenuatePluginCaller(bound, requested *wire.Caller) (*wire.Caller, error) {
	if requested == nil {
		return bound, nil
	}
	if bound == nil || bound.Kind != requested.Kind || bound.UID != requested.UID || bound.TenantID != requested.TenantID || bound.SessionID != requested.SessionID || bound.AssistantID != requested.AssistantID {
		return nil, errors.New("aula: plugin callback caller is not the delegated subject")
	}
	if requested.Permissions == nil {
		return bound, nil
	}
	if bound.Permissions != nil {
		for _, permission := range requested.Permissions {
			if !slices.Contains(bound.Permissions, permission) && !slices.Contains(bound.Permissions, "*") {
				return nil, errors.New("aula: plugin callback exceeds delegated permissions")
			}
		}
	}
	limited := *bound
	limited.Permissions = slices.Clone(requested.Permissions)
	return &limited, nil
}

func (process *pluginProcess) callbackContext(ctx context.Context, req wire.Request) (context.Context, func(), error) {
	// A startup/background event is a plugin event, not an administrator. Accept
	// it without identity or untrusted scope values; a stale token is an error.
	if req.Method == "event" && (req.Context == nil || (req.Context.Delegation == "" && req.Context.Values[legacyDispatchScopeKey] == nil && req.Context.Auth == nil && req.Context.Caller == nil)) {
		var event wire.EventCall
		if err := json.Unmarshal(req.Data, &event); err != nil {
			return nil, nil, err
		}
		if event.Auth == nil {
			return wire.RestoreContext(context.WithValue(ctx, callerContextKey{}, nil), wire.ContextData{}), func() {}, nil
		}
	}
	return process.callbackIdentity(ctx, req.Context)
}

func checkPluginPermission(ctx context.Context, kit *Kit, permission string) error {
	if caller, ok := CallerFrom(ctx); ok && caller.Permissions != nil {
		limited := &auth.Info{Data: core.Map{"permissions": caller.Permissions}}
		if err := auth.DefaultPermissionChecker().Check(ctx, limited, permission); err != nil {
			return err
		}
	}
	return kit.Auth().Checker().Check(ctx, auth.InfoFromContext(ctx), permission)
}

// Authenticated HTTP handlers can also initiate event/tool RPC callbacks. Keep
// their delegation alive through the streaming response, not just its headers.
type pluginDispatchTransport struct {
	next    http.RoundTripper
	process *pluginProcess
	keys    []string
}

func (t pluginDispatchTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	identity, release, err := t.process.bindDispatch(req.Context(), t.keys)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(identity)
	if err != nil {
		release()
		return nil, err
	}
	out := req.Clone(req.Context())
	out.Header.Set("X-Aula-Context", base64.RawStdEncoding.EncodeToString(data))
	resp, err := t.next.RoundTrip(out)
	if err != nil {
		release()
		return nil, err
	}
	body := &pluginDispatchBody{resp.Body, release}
	if writer, ok := resp.Body.(io.Writer); ok {
		// ReverseProxy requires a writable response body for protocol upgrades.
		resp.Body = struct {
			io.ReadCloser
			io.Writer
		}{body, writer}
	} else {
		resp.Body = body
	}
	return resp, nil
}

type pluginDispatchBody struct {
	io.ReadCloser
	release func()
}

func (b *pluginDispatchBody) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}
