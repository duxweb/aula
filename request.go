package aula

import (
	"context"
	"errors"
	"fmt"

	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/event"
)

// ErrNoHandler is returned when no listener handles a request event.
var ErrNoHandler = errors.New("aula: no handler for request event")

// RequestContract identifies a typed request event.
type RequestContract[Input, Output any] struct {
	name string
}

// RequestOf defines a typed request event contract.
func RequestOf[Input, Output any](name string) RequestContract[Input, Output] {
	return RequestContract[Input, Output]{name: name}
}

// Name returns the event name.
func (request RequestContract[Input, Output]) Name() string { return request.name }

type requestCall[Input, Output any] struct {
	Input   Input  `json:"input"`
	Output  Output `json:"output"`
	Handled bool   `json:"handled"`
}

// Handle registers a typed request handler. The highest-priority handler that
// returns successfully handles the request.
func Handle[Input, Output any](kit *Kit, request RequestContract[Input, Output], handler func(context.Context, Input) (Output, error), options ...event.ListenerOption) error {
	if kit == nil || kit.events == nil {
		return fmt.Errorf("aula: kit is required")
	}
	if request.name == "" {
		return fmt.Errorf("aula: request event name is required")
	}
	if handler == nil {
		return fmt.Errorf("aula: request handler is required")
	}
	kit.events.On(request.name, func(ctx context.Context, item *event.EventOf[*requestCall[Input, Output]]) error {
		call := item.Payload
		if call.Handled {
			return nil
		}
		output, err := handler(ctx, call.Input)
		if err != nil {
			if errors.Is(err, ErrNoHandler) {
				return nil
			}
			return err
		}
		call.Output = output
		call.Handled = true
		return nil
	}, append(options[:len(options):len(options)], event.Meta("aula.request", true), event.Queue(""), event.Isolate(false))...)
	return nil
}

// Request dispatches a request event and returns its first successful result.
func Request[Input, Output any](ctx context.Context, kit *Kit, request RequestContract[Input, Output], input Input) (Output, error) {
	var zero Output
	if kit == nil || kit.events == nil {
		return zero, fmt.Errorf("aula: kit is required")
	}
	if request.name == "" {
		return zero, fmt.Errorf("aula: request event name is required")
	}
	call := &requestCall[Input, Output]{Input: input}
	if err := kit.Events().Emit(ctx, request.name, call); err != nil {
		return zero, err
	}
	if !call.Handled {
		if fallback := reportQueryFallback(request.name, input); fallback != "" {
			if err := kit.Events().Emit(ctx, fallback, call); err != nil {
				return zero, err
			}
		}
	}
	if !call.Handled {
		return zero, fmt.Errorf("%w: %s", ErrNoHandler, request.name)
	}
	return call.Output, nil
}

// ToolRequestOptions configures a tool adapter for a typed request contract.
type ToolRequestOptions struct {
	Description string
	Permission  string
	Risk        tool.Risk
}

// ToolFromRequest registers a request event as a tool using the same handler
// and permission boundary as the corresponding API operation.
func ToolFromRequest[Input, Output any](kit *Kit, request RequestContract[Input, Output], options ToolRequestOptions) error {
	if kit == nil || kit.tools == nil {
		return ErrInvalidKit
	}
	return kit.tools.Register(tool.Define[Input, Output]{
		Name:        request.name,
		Description: options.Description,
		Permission:  options.Permission,
		Risk:        options.Risk,
		Handler: func(ctx context.Context, input Input) (Output, error) {
			return Request(ctx, kit, request, input)
		},
	})
}
