package aula

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"github.com/duxweb/oro"
	"github.com/duxweb/runa/event"
	runalog "github.com/duxweb/runa/log"
)

// SettingValuesInput selects saved values by key; an empty key list means all values.
type SettingValuesInput struct {
	Keys []string `json:"keys,omitempty"`
}

// SettingsGet reads settings persisted by the system module.
var SettingsGet = RequestOf[SettingValuesInput, map[string]string]("aula.settings.get")

// SettingsSave stores settings by key; the system module answers it.
var SettingsSave = RequestOf[map[string]string, bool]("aula.settings.save")

// DictionariesGet reads the stored entries of one dictionary, by its code:
// changes an administrator made to declared entries, matched by value, and
// entries an administrator added. The system module answers it.
var DictionariesGet = RequestOf[string, []DictionaryEntry]("aula.dicts.get")

var (
	// ErrInvalidKit is returned when an event operation has no application Kit.
	ErrInvalidKit = errors.New("aula: kit is required")
	// ErrInvalidCommitRegistrar is returned when a transaction registrar is missing.
	ErrInvalidCommitRegistrar = errors.New("aula: transaction is required")
)

// CommitRegistrar registers callbacks that run after a successful transaction commit.
type CommitRegistrar interface {
	OnCommit(func()) error
}

// Events exposes event operations to Aula modules.
type Events struct {
	registry  *event.Registry
	transport EventTransport
}

// DeclareSourceEvents reserves in-process extension points during registration.
// Declare them in the owning module even when there are no built-in listeners.
func (kit *Kit) DeclareSourceEvents(names ...string) {
	for _, name := range names {
		if name != "" {
			kit.sourceEvents.Store(name, struct{}{})
		}
	}
}

func (kit *Kit) sourceEvent(name string) bool {
	if kit.sourceEvents != nil {
		if _, ok := kit.sourceEvents.Load(name); ok {
			return true
		}
	}
	return kit.events.HasListenerFlag(name, "aula.source_only")
}

// OnSource registers a synchronous extension hook for Go callbacks or registries.
// An error aborts collection so a partially configured driver cannot go live.
func (events *Events) OnSource[T any](name string, listener event.Listener[T], options ...event.ListenerOption) {
	events.On(name, listener, append(options[:len(options):len(options)], event.Meta("aula.source_only", true), event.Queue(""), event.Isolate(false))...)
}

// On registers a typed event listener.
func (events *Events) On[T any](name string, listener event.Listener[T], options ...event.ListenerOption) {
	if events == nil || events.registry == nil {
		return
	}
	events.registry.On(name, listener, listenerOptions(name, options)...)
}

// OnRaw registers a listener that receives JSON event payloads.
func (events *Events) OnRaw(name string, listener event.RawListener, options ...event.ListenerOption) {
	if events == nil || events.registry == nil {
		return
	}
	events.registry.OnRaw(name, listener, listenerOptions(name, options)...)
}

func listenerOptions(name string, options []event.ListenerOption) []event.ListenerOption {
	if strings.HasPrefix(name, ScheduleExecuteEventPrefix) {
		// The scheduler owns queueing and records the handler's result. Apply these
		// options last, including when a process plugin exports its listener info.
		return append(options[:len(options):len(options)], event.Queue(""), event.Isolate(false))
	}
	return append([]event.ListenerOption{event.Isolate()}, options...)
}

// Off removes a listener by event and listener name.
func (events *Events) Off(name, listener string) bool {
	return events != nil && events.registry != nil && events.registry.Off(name, listener)
}

// Dispatcher configures asynchronous event delivery.
func (events *Events) Dispatcher(dispatcher event.AsyncDispatcher) {
	if events != nil && events.registry != nil {
		events.registry.Dispatcher(dispatcher)
	}
}

// HasDispatcher reports whether asynchronous event delivery is configured.
func (events *Events) HasDispatcher() bool {
	return events != nil && events.registry != nil && events.registry.HasDispatcher()
}

// Emit publishes a typed event.
func (events *Events) Emit[T any](ctx context.Context, name string, payload T, options ...event.EmitOption) error {
	if events == nil || events.registry == nil {
		return ErrInvalidKit
	}
	if events.transport != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw := json.RawMessage(data)
		if err := events.transport(ctx, name, &raw, options...); err != nil {
			return err
		}
		value := reflect.ValueOf(payload)
		if value.IsValid() && value.Kind() == reflect.Pointer && !value.IsNil() {
			return json.Unmarshal(raw, payload)
		}
		return nil
	}
	return events.registry.Emit(ctx, name, payload, options...)
}

// EmitRaw publishes a JSON event payload through local typed and raw listeners.
func (events *Events) EmitRaw(ctx context.Context, name string, payload *json.RawMessage, options ...event.EmitOption) error {
	if events == nil || events.registry == nil {
		return ErrInvalidKit
	}
	if events.transport != nil {
		return events.transport(ctx, name, payload, options...)
	}
	return events.registry.EmitRaw(ctx, name, payload, options...)
}

// EmitAfterCommit emits immediately outside a transaction. Inside an Oro
// transaction it defers delivery until the outer commit. Listener failures
// after commit are logged and cannot roll back the transaction.
func (kit *Kit) EmitAfterCommit[T any](ctx context.Context, name string, payload T, options ...event.EmitOption) error {
	if kit == nil || kit.events == nil {
		return ErrInvalidKit
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if kit.schema == nil || kit.DB() == nil {
		return kit.Events().Emit(ctx, name, payload, options...)
	}
	err := kit.Events().EmitOnCommitContext(ctx, kit.DB(), name, payload, options...)
	if errors.Is(err, oro.ErrTransactionRequired) {
		return kit.Events().Emit(ctx, name, payload, options...)
	}
	return err
}

// EmitOnCommit publishes an event after a transaction commits.
func (events *Events) EmitOnCommit[T any](tx CommitRegistrar, name string, payload T, options ...event.EmitOption) error {
	return events.EmitOnCommitContext(context.Background(), tx, name, payload, options...)
}

// EmitOnCommitContext publishes an event after a transaction commits using ctx.
func (events *Events) EmitOnCommitContext[T any](ctx context.Context, tx CommitRegistrar, name string, payload T, options ...event.EmitOption) error {
	if events == nil || events.registry == nil {
		return ErrInvalidKit
	}
	if tx == nil {
		return ErrInvalidCommitRegistrar
	}
	if ctx == nil {
		ctx = context.Background()
	}
	emit := func(ctx context.Context) {
		if err := events.Emit(ctx, name, payload, options...); err != nil {
			runalog.Channel(nil, runalog.DefaultName).ErrorContext(ctx, "commit event emit failed", "event", name, "err", err)
		}
	}
	if db, ok := tx.(*oro.DB); ok {
		return db.OnCommitContext(ctx, emit)
	}
	return tx.OnCommit(func() { emit(ctx) })
}

// Info returns event listener snapshots.
func (events *Events) Info() []event.Info {
	if events == nil || events.registry == nil {
		return nil
	}
	return events.registry.Info()
}

// InvokeRawListener forwards a call to one module listener, preserving mutations.
func (events *Events) InvokeRawListener(ctx context.Context, name, listener string, payload *json.RawMessage, meta map[string]any) error {
	if events == nil || events.registry == nil {
		return ErrInvalidKit
	}
	return events.registry.InvokeRawListener(ctx, name, listener, payload, meta)
}
