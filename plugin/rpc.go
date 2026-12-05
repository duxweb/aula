package plugin

import (
	"context"
	"encoding/json"
	"errors"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const rpcMethod = "/aula.plugin.Bridge/Call"

var Handshake = goplugin.HandshakeConfig{
	ProtocolVersion:  ProtocolVersion,
	MagicCookieKey:   "AULA_PLUGIN",
	MagicCookieValue: "aula-plugin-v1",
}

type Request struct {
	Method  string          `json:"method"`
	Data    json.RawMessage `json:"data"`
	Context *ContextData    `json:"context,omitempty"`
}

type Service interface {
	Call(context.Context, Request) (json.RawMessage, error)
}

type ServiceFunc func(context.Context, Request) (json.RawMessage, error)

func (fn ServiceFunc) Call(ctx context.Context, request Request) (json.RawMessage, error) {
	return fn(ctx, request)
}

// RPCPlugin uses gRPC for lifecycle and brokered host callbacks.
type RPCPlugin struct {
	goplugin.NetRPCUnsupportedPlugin
	NewService func(*goplugin.GRPCBroker) Service
}

func (plugin *RPCPlugin) GRPCServer(broker *goplugin.GRPCBroker, server *grpc.Server) error {
	if plugin.NewService == nil {
		return errors.New("aula plugin: server implementation is missing")
	}
	RegisterServer(server, plugin.NewService(broker))
	return nil
}

func (*RPCPlugin) GRPCClient(_ context.Context, broker *goplugin.GRPCBroker, connection *grpc.ClientConn) (interface{}, error) {
	return &Client{Connection: connection, Broker: broker}, nil
}

type Client struct {
	Connection      grpc.ClientConnInterface
	Broker          *goplugin.GRPCBroker
	ContextKeys     []string
	BoundDelegation bool // Negotiated separately from the v1 handshake.
	// CallbackCaller supplies an optional child-side attenuation, never a grant.
	CallbackCaller func(context.Context) *Caller
}

func (client *Client) Call(ctx context.Context, request Request) (json.RawMessage, error) {
	if request.Context == nil {
		value := CaptureContext(ctx, client.ContextKeys)
		if client.CallbackCaller != nil {
			value.Caller = client.CallbackCaller(ctx)
			if value.Caller != nil && !client.BoundDelegation {
				switch request.Method {
				case "event", "tool", "permission", "data_scope":
					return nil, errors.New("aula plugin: host cannot preserve delegated callbacks")
				}
			}
		}
		request.Context = &value
	}
	data, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	var response wrapperspb.BytesValue
	if err := client.Connection.Invoke(ctx, rpcMethod, wrapperspb.Bytes(data), &response, grpc.MaxCallRecvMsgSize(32<<20), grpc.MaxCallSendMsgSize(32<<20)); err != nil {
		return nil, err
	}
	return response.Value, nil
}

func (client *Client) Invoke(ctx context.Context, method string, input, output any) error {
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}
	response, err := client.Call(ctx, Request{Method: method, Data: data})
	if err != nil {
		return err
	}
	if output != nil {
		return json.Unmarshal(response, output)
	}
	return nil
}

func RegisterServer(server *grpc.Server, implementation Service) {
	server.RegisterService(&grpc.ServiceDesc{
		ServiceName: "aula.plugin.Bridge",
		HandlerType: (*Service)(nil),
		Methods: []grpc.MethodDesc{{MethodName: "Call", Handler: func(impl any, ctx context.Context, decode func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			var envelope wrapperspb.BytesValue
			if err := decode(&envelope); err != nil {
				return nil, err
			}
			invoke := func(ctx context.Context, _ any) (any, error) {
				var request Request
				if err := json.Unmarshal(envelope.Value, &request); err != nil {
					return nil, err
				}
				data, err := impl.(Service).Call(ctx, request)
				if err != nil {
					return nil, err
				}
				return wrapperspb.Bytes(data), nil
			}
			if interceptor != nil {
				return interceptor(ctx, &envelope, &grpc.UnaryServerInfo{Server: impl, FullMethod: rpcMethod}, invoke)
			}
			return invoke(ctx, &envelope)
		}}},
	}, implementation)
}
