package aula

import (
	"context"
	"errors"
	"testing"
)

func TestPluginDataScopeOwnership(t *testing.T) {
	app := New()
	host := app.Kit()
	first, other := &pluginProcess{}, &pluginProcess{}
	fields := DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}
	declare := func(module, resource string, plugin *pluginProcess) error {
		return host.forModule(module).registerDataScope(resource, dataScopeResource{fields: fields, plugin: plugin})
	}
	if err := host.SetDataScopeResolver(func(ctx context.Context, resource string) (DataScopeGrant, error) {
		return DataScopeGrant{ActorID: 1, Read: ScopeSelf, Write: ScopeNone}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := declare("sample", "sample.records", first); err != nil {
		t.Fatal(err)
	}
	if err := declare("other", "sample.records", other); err == nil {
		t.Fatal("foreign module resource accepted")
	}
	if err := declare("sample", "sample.records", other); err == nil {
		t.Fatal("duplicate registration accepted")
	}
	ctx := context.Background()
	if _, err := host.resolveDataScope(ctx, "sample.records", other); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("foreign process scope resolution: %v", err)
	}
	manager := &pluginManager{app: app}
	manager.unregister("sample", other)
	if grant, err := host.resolveDataScope(ctx, "sample.records", first); err != nil || grant.Read != ScopeSelf {
		t.Fatalf("existing process lost its scope after failed registration: %+v, %v", grant, err)
	}
	manager.unregister("sample", first)
	if _, err := host.ResolveDataScope(ctx, "sample.records"); !errors.Is(err, ErrDataScopeDenied) {
		t.Fatalf("inactive resource remained accessible: %v", err)
	}
}
