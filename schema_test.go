package aula_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/sqlite"
)

type schemaTestRecord struct {
	ID    uint64
	Value string
}

func (schemaTestRecord) Define(schema *oro.SchemaBuilder) {
	schema.Table("aula_test_records")
	schema.Field("ID").UnsignedBigInt().Primary()
	schema.Field("Value").String()
}

func TestSchemaSeedsOnceAndRunsOnlyNewUpgrades(t *testing.T) {
	db, err := oro.Open(oro.Config{Connections: map[string]oro.ConnectionConfig{"default": {Driver: sqlite.Open(":memory:")}}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	t.Cleanup(func() { _ = db.Close(ctx) })
	var calls []string
	module := func(upgrades ...string) *testModule {
		return &testModule{name: "sample", register: func(_ context.Context, kit *aula.Kit) error {
			if err := kit.Models(schemaTestRecord{}); err != nil {
				return err
			}
			if err := kit.Seed(func(context.Context, *oro.DB) error { calls = append(calls, "seed"); return nil }); err != nil {
				return err
			}
			for _, id := range upgrades {
				if err := kit.Upgrade(id, func(context.Context, *oro.DB) error { calls = append(calls, id); return nil }); err != nil {
					return err
				}
			}
			return nil
		}}
	}
	first := aula.New().Database(db).Module(module("20261101_initial"))
	if err := first.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, first)
	if !reflect.DeepEqual(calls, []string{"seed"}) {
		t.Fatalf("initial callbacks = %v", calls)
	}
	if err := first.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	second := aula.New().Database(db).Module(module("20261101_initial", "20261117_backfill"))
	if err := second.Freeze(ctx); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, second)
	if !reflect.DeepEqual(calls, []string{"seed", "20261117_backfill"}) {
		t.Fatalf("callbacks after upgrade = %v", calls)
	}
}

func TestUnconfiguredProjectRegistersOnlyInstaller(t *testing.T) {
	var registered []string
	app := aula.New().Setup(aula.SetupConfig{Root: t.TempDir()})
	for _, name := range []string{"system", "install", "sample"} {
		app.Module(&testModule{name: name, register: func(context.Context, *aula.Kit) error {
			registered = append(registered, name)
			return nil
		}})
	}
	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)
	if !reflect.DeepEqual(registered, []string{"install"}) {
		t.Fatalf("registered modules = %v", registered)
	}
	if state, err := app.Kit().Setup().State(); err != nil || state != setup.Unconfigured {
		t.Fatalf("installation state = %q, %v", state, err)
	}
}
