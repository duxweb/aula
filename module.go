package aula

import (
	"context"

	"github.com/duxweb/runa/provider"
)

// Module registers one Aula feature using the application Kit.
type Module interface {
	Name() string
	Register(context.Context, *Kit) error
}

// ModuleDepends declares hard module dependencies by name.
type ModuleDepends interface {
	Depends() []string
}

// ModuleInitializer is an optional initialization hook.
type ModuleInitializer interface {
	Init(context.Context, *Kit) error
}

// ModuleBooter is an optional boot hook.
type ModuleBooter interface {
	Boot(context.Context, *Kit) error
}

// ModuleShutdown is an optional shutdown hook.
type ModuleShutdown interface {
	Shutdown(context.Context, *Kit) error
}

// PluggableModule declares whether the module uses only plugin-compatible APIs.
type PluggableModule interface {
	Pluggable() bool
}

type moduleAdapter struct {
	provider.ModuleBase
	module Module
	kit    *Kit
	active bool
}

var _ provider.Module = (*moduleAdapter)(nil)

func (adapter *moduleAdapter) Name() string { return adapter.module.Name() }

func (adapter *moduleAdapter) Depends() []string {
	active, err := adapter.kit.moduleEnabled(adapter.module.Name())
	if err != nil || !active {
		return nil
	}
	if module, ok := adapter.module.(ModuleDepends); ok {
		return append([]string(nil), module.Depends()...)
	}
	return nil
}

func (adapter *moduleAdapter) Init(ctx context.Context, _ provider.Context) error {
	active, err := adapter.kit.moduleEnabled(adapter.module.Name())
	if err != nil {
		return err
	}
	adapter.active = active
	if !active || adapter.kit.schema.preview {
		return nil
	}
	if module, ok := adapter.module.(ModuleInitializer); ok {
		return module.Init(ctx, adapter.kit.forModule(adapter.module.Name()))
	}
	return nil
}

func (adapter *moduleAdapter) Register(ctx context.Context, _ provider.Context) error {
	if !adapter.active {
		return nil
	}
	adapter.kit.schema.module(adapter.module.Name())
	return adapter.module.Register(ctx, adapter.kit.forModule(adapter.module.Name()))
}

func (adapter *moduleAdapter) Boot(ctx context.Context, _ provider.Context) error {
	if !adapter.active || adapter.kit.schema.preview {
		return nil
	}
	if module, ok := adapter.module.(ModuleBooter); ok {
		return module.Boot(ctx, adapter.kit.forModule(adapter.module.Name()))
	}
	return nil
}

func (adapter *moduleAdapter) Shutdown(ctx context.Context, _ provider.Context) error {
	if !adapter.active || adapter.kit.schema.preview {
		return nil
	}
	if module, ok := adapter.module.(ModuleShutdown); ok {
		return module.Shutdown(ctx, adapter.kit.forModule(adapter.module.Name()))
	}
	return nil
}
