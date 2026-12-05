package aula

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// Local unary transport: exercise normal wire.Client serialization without
// sockets, external databases, or sharing Go context values across the hop.
type delegationConn struct {
	grpc.ClientConnInterface
	receive wire.ServiceFunc
}

func (c delegationConn) Invoke(_ context.Context, _ string, in, out any, _ ...grpc.CallOption) error {
	var request wire.Request
	if err := json.Unmarshal(in.(*wrapperspb.BytesValue).Value, &request); err != nil {
		return err
	}
	res, err := c.receive(context.Background(), request)
	out.(*wrapperspb.BytesValue).Value = res
	return err
}

func TestPluginDelegationRoundTrip(t *testing.T) {
	const permission = "sample.view"
	for _, tc := range []struct {
		name          string
		admin, caller []string
		allowed       bool
	}{
		{"inherit", []string{permission}, nil, true}, {"matching", []string{permission}, []string{permission}, true},
		{"empty", []string{permission}, []string{}, false}, {"unrelated", []string{permission}, []string{"other"}, false},
		{"underlying denial", []string{}, []string{permission}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := New()
			kit := app.Kit()
			manager := &pluginManager{app: app}
			first, second := &pluginProcess{}, &pluginProcess{}
			actor := Caller{Kind: CallerAdmin, UID: "7", TenantID: "tenant", SessionID: "session", AssistantID: 2, Permissions: tc.caller}
			base := &auth.Info{Data: map[string]any{"id": 7, "permissions": tc.admin}}
			hostCtx := WithCaller(auth.WithInfo(t.Context(), base), actor)
			visits := 0
			if err := kit.RegisterTool(tool.Define[struct{}, bool]{Name: "sample.check", Description: "Check delegated visibility", Permission: permission, Handler: func(ctx context.Context, _ struct{}) (bool, error) {
				visits++
				return kit.ReportAllowed(ctx, permission), nil
			}}); err != nil {
				t.Fatal(err)
			}
			for _, p := range []*pluginProcess{first, second} {
				p.rpc = &wire.Client{BoundDelegation: true, Connection: delegationConn{receive: func(ctx context.Context, req wire.Request) (json.RawMessage, error) {
					if req.Context == nil || req.Context.Caller == nil || !reflect.DeepEqual(Caller(*req.Context.Caller), actor) {
						t.Fatal("outgoing dispatch lost its delegated actor")
					}
					back := &wire.Client{Connection: delegationConn{receive: func(ctx context.Context, req wire.Request) (json.RawMessage, error) {
						return manager.callback(ctx, p, req)
					}}}
					childCtx := wire.RestoreContext(ctx, *req.Context)
					if p == first {
						data, err := json.Marshal(wire.EventCall{Name: "sample.forward", Payload: json.RawMessage(`false`)})
						if err != nil {
							return nil, err
						}
						return back.Call(childCtx, wire.Request{Method: "event", Data: data})
					}
					data, err := json.Marshal(wire.ToolCall{Name: "sample.check", Input: json.RawMessage(`{}`), Auth: base})
					if err != nil {
						return nil, err
					}
					return back.Call(childCtx, wire.Request{Method: "tool", Data: data})
				}}}
			}
			kit.Events().OnRaw("sample.forward", func(ctx context.Context, e *event.RawEvent) error {
				caller, ok := CallerFrom(ctx)
				if !ok || !reflect.DeepEqual(caller, actor) {
					t.Fatal("event callback lost its authoritative caller")
				}
				res, err := second.delegatedCall(ctx, "tool", json.RawMessage(`{}`))
				if err == nil {
					e.Payload = res
				}
				return err
			}, event.ListenerName("forward"), event.Isolate(false))
			res, err := first.delegatedCall(hostCtx, "event", json.RawMessage(`{}`))
			if tc.allowed {
				if err != nil || string(res) != "true" || visits != 1 {
					t.Fatalf("allowed: %s %v visits=%d", res, err, visits)
				}
			} else if err == nil || visits != 0 {
				t.Fatalf("denied: %s %v visits=%d", res, err, visits)
			}
		})
	}
}

// Check the HTTP entrypoint for nested callbacks using an in-memory round tripper.
type delegationRoundTrip func(*http.Request) (*http.Response, error)

func (f delegationRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPluginDelegationLifetime(t *testing.T) {
	p, other := &pluginProcess{rpc: &wire.Client{BoundDelegation: true}}, &pluginProcess{}
	ctx := WithCaller(auth.WithInfo(t.Context(), &auth.Info{Data: map[string]any{"id": 7}}), Caller{Kind: CallerAdmin, UID: "7", Permissions: []string{}})
	var carried wire.ContextData
	next := delegationRoundTrip(func(r *http.Request) (*http.Response, error) {
		bytes, err := base64.RawStdEncoding.DecodeString(r.Header.Get("X-Aula-Context"))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(bytes, &carried); err != nil {
			return nil, err
		}
		return &http.Response{Body: io.NopCloser(strings.NewReader("stream"))}, nil
	})
	resp, err := (pluginDispatchTransport{next: next, process: p}).RoundTrip(httptest.NewRequestWithContext(ctx, "GET", "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, tc := range []struct {
		process *pluginProcess
		context *wire.ContextData
		want    bool
	}{{p, &carried, true}, {other, &carried, false}, {p, nil, false}, {p, &wire.ContextData{Auth: carried.Auth}, false}} {
		bound, release, err := tc.process.callbackIdentity(t.Context(), tc.context)
		if tc.want {
			if err != nil {
				t.Fatal(err)
			}
			actor, ok := CallerFrom(bound)
			release()
			if !ok || actor.Permissions == nil || len(actor.Permissions) != 0 {
				t.Fatal("HTTP lost the caller limit")
			}
		} else if err == nil {
			release()
			t.Fatal("callback without a matching dispatch accepted")
		}
	}
	if err := resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if _, release, err := p.callbackIdentity(t.Context(), &carried); err == nil {
		release()
		t.Fatal("completed request retained its grant")
	}
}

func TestPluginDelegationLegacyAndBackground(t *testing.T) {
	app := New()
	manager := &pluginManager{app: app}
	kit := app.Kit()
	p := &pluginProcess{}
	const permission = "sample.view"
	base := &auth.Info{Data: map[string]any{"id": 7, "permissions": []string{permission}}}
	ctx := auth.WithInfo(t.Context(), base)
	body, err := json.Marshal(wire.EventCall{Name: "sample.visibility", Payload: json.RawMessage(`false`)})
	if err != nil {
		t.Fatal(err)
	}
	kit.Events().OnRaw("sample.visibility", func(ctx context.Context, e *event.RawEvent) error {
		e.Payload, _ = json.Marshal(kit.ReportAllowed(ctx, permission))
		return nil
	}, event.ListenerName("visible"))
	visits := 0
	p.rpc = &wire.Client{Connection: delegationConn{receive: func(ctx context.Context, request wire.Request) (json.RawMessage, error) {
		visits++
		if request.Context.Delegation != "" || request.Context.Caller != nil {
			t.Fatal("legacy peer got delegated fields")
		}
		// Old SDKs only know Auth and Values, and echo declared scope keys.
		legacy := wire.ContextData{Auth: request.Context.Auth, Values: request.Context.Values}
		child := wire.RestoreContext(ctx, legacy)
		reply := wire.CaptureContext(child, []string{legacyDispatchScopeKey})
		return manager.callback(ctx, p, wire.Request{Method: "event", Context: &reply, Data: body})
	}}}
	for _, method := range []string{"event", "tool"} {
		if got, err := p.delegatedCall(ctx, method, body); err != nil || string(got) != "true" {
			t.Fatalf("ordinary v1 %s: %s, %v", method, got, err)
		}
		if _, err := p.delegatedCall(WithCaller(ctx, Caller{Kind: CallerAdmin, UID: "7", Permissions: []string{}}), method, body); err == nil {
			t.Fatalf("delegated v1 %s accepted", method)
		}
	}
	if visits != 2 {
		t.Fatalf("legacy peer received %d dispatches; want 2", visits)
	}
	for _, peer := range []*pluginProcess{p, {rpc: &wire.Client{BoundDelegation: true}}} {
		if got, err := manager.callback(t.Context(), peer, wire.Request{Method: "event", Data: body}); err != nil || string(got) != "false" {
			t.Fatalf("background event: %s, %v", got, err)
		}
		if _, err := manager.callback(t.Context(), peer, wire.Request{Method: "event", Data: body, Context: &wire.ContextData{Auth: base}}); err == nil {
			t.Fatal("unbound identity accepted")
		}
	}
}

func TestPluginDelegationAttenuation(t *testing.T) {
	p := &pluginProcess{rpc: &wire.Client{BoundDelegation: true}}
	const perm = "sample.view"
	caller := Caller{Kind: CallerAdmin, UID: "7", Permissions: []string{perm}}
	ctx := WithCaller(auth.WithInfo(t.Context(), &auth.Info{Data: map[string]any{"id": 7, "permissions": []string{perm}}}), caller)
	dispatch, release, err := p.bindDispatch(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, tc := range []struct {
		name                     string
		requested                []string
		allowCallback, allowRead bool
	}{{"omitted limit cannot widen", nil, true, true}, {"narrow to none", []string{}, true, false}, {"outside grant", []string{"other"}, false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			requested := wire.Caller(caller)
			requested.Permissions = tc.requested
			bound, done, err := p.callbackIdentity(t.Context(), &wire.ContextData{Delegation: dispatch.Delegation, Caller: &requested})
			if !tc.allowCallback {
				if err == nil {
					done()
					t.Fatal("unexpected callback authorization")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			if got := New().Kit().ReportAllowed(bound, perm); got != tc.allowRead {
				t.Fatalf("report allowed = %v", got)
			}
		})
	}
}
