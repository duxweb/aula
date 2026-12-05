package plugin

import (
	"context"
	"encoding/json"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/scope"
)

// ContextData contains only the identity and declared serializable scope values.
type ContextData struct {
	Delegation string                     `json:"delegation,omitempty"`
	Caller     *Caller                    `json:"caller,omitempty"`
	Auth       *auth.Info                 `json:"auth,omitempty"`
	Values     map[string]json.RawMessage `json:"values,omitempty"`
}

type delegationKey struct{}

// CaptureContext copies application values without transmitting arbitrary Go objects.
func CaptureContext(ctx context.Context, keys []string) ContextData {
	result := ContextData{Auth: auth.InfoFromContext(ctx), Values: map[string]json.RawMessage{}}
	result.Delegation, _ = ctx.Value(delegationKey{}).(string)
	if current := scope.FromContext(ctx); current != nil {
		for _, key := range append([]string{"language", "trace_id"}, keys...) {
			if value := current.Get(key); value != nil {
				if data, err := json.Marshal(value); err == nil {
					result.Values[key] = data
				}
			}
		}
	}
	return result
}

// RestoreContext reconstructs a request scope for a plugin or queue consumer.
func RestoreContext(ctx context.Context, data ContextData) context.Context {
	ctx = context.WithValue(ctx, delegationKey{}, data.Delegation)
	current := scope.New(ctx, scope.Task)
	ctx = scope.WithContext(auth.WithInfo(ctx, data.Auth), current)
	current.SetContext(ctx)
	current.Set("runa.auth", data.Auth)
	for key, raw := range data.Values {
		var value any
		if json.Unmarshal(raw, &value) == nil {
			current.Set(key, value)
		}
	}
	return ctx
}
