package aulatest

import (
	"context"
	"os"
	"testing"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
)

// CheckSchema boots a fresh module set, runs the upgrades again and rejects
// schema drift. The optional DSNs must point to disposable, empty databases.
func CheckSchema(t *testing.T, modules func() []aula.Module) {
	t.Helper()
	for _, driver := range []string{"sqlite", "mysql", "pgsql"} {
		t.Run(driver, func(t *testing.T) {
			dsn := "schema.sqlite"
			if driver != "sqlite" {
				key := map[string]string{"mysql": "AULA_TEST_MYSQL_DSN", "pgsql": "AULA_TEST_PGSQL_DSN"}[driver]
				dsn = os.Getenv(key)
				if dsn == "" {
					t.Skipf("set %s to an empty disposable database", key)
				}
			}
			ctx := t.Context()
			root := t.TempDir()
			cfg := setup.DatabaseConfig{Driver: driver, DSN: dsn}
			db, err := aula.OpenDatabase(ctx, root, cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			manager := setup.New(root)
			if err := manager.Configure(ctx, cfg, func(context.Context, setup.DatabaseConfig) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if err := manager.Complete(ctx, func(context.Context) error { return nil }); err != nil {
				t.Fatal(err)
			}
			app := aula.New().Setup(aula.SetupConfig{Root: root}).Database(db).Use(modules()...).Frontend(aula.FrontendConfig{})
			if err := app.Freeze(ctx); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := app.Runa().Shutdown(context.Background()); err != nil {
					t.Error(err)
				}
			})
			if err := app.Sync(ctx); err != nil {
				t.Fatal(err)
			}
			plan, err := app.SyncPlan(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan) > 0 {
				t.Fatalf("%d changes after repeated sync, first table %s (kind %v)", len(plan), plan[0].Table.Name, plan[0].Kind)
			}
		})
	}
}
