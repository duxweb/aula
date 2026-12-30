package aula_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa"
	"github.com/duxweb/runa/runtime"
)

type previewModule struct {
	calls   []string
	upgrade bool
}

func (*previewModule) Name() string { return "sample" }
func (m *previewModule) Init(context.Context, *aula.Kit) error {
	m.calls = append(m.calls, "init")
	return nil
}
func (m *previewModule) Boot(context.Context, *aula.Kit) error {
	m.calls = append(m.calls, "boot")
	return nil
}
func (m *previewModule) Shutdown(context.Context, *aula.Kit) error {
	m.calls = append(m.calls, "shutdown")
	return nil
}
func (m *previewModule) Register(_ context.Context, k *aula.Kit) error {
	m.calls = append(m.calls, "register")
	if err := k.Models(schemaTestRecord{}); err != nil {
		return err
	}
	if err := k.Seed(func(ctx context.Context, db *oro.DB) error {
		m.calls = append(m.calls, "seed")
		_, err := db.Use[schemaTestRecord]().Create(ctx, &schemaTestRecord{ID: 1, Value: "seed"})
		return err
	}); err != nil {
		return err
	}
	if !m.upgrade {
		return nil
	}
	return k.Upgrade("new", func(ctx context.Context, db *oro.DB) error {
		m.calls = append(m.calls, "upgrade")
		_, err := db.Use[schemaTestRecord]().Where("ID", 1).Update(ctx, oro.Map{"Value": "upgraded"})
		return err
	})
}

func TestSchemaPreviewEntrypoints(t *testing.T) {
	for _, entry := range []string{"native-run", "wrapper-execute", "native-execute-with-args"} {
		t.Run(entry, func(t *testing.T) {
			ctx := t.Context()
			db, err := aula.OpenDatabase(ctx, t.TempDir(), setup.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close(context.Background()) })
			sqlDB, err := db.SQLDB()
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(t.TempDir(), "plugins")
			run := func(m *previewModule, args ...string) string {
				t.Helper()
				var out bytes.Buffer
				plugins := aula.PluginConfig{Dir: dir}
				switch entry {
				case "wrapper-execute":
					app := aula.New(runtime.Writer(&out)).Database(db).Module(m).Plugins(plugins)
					err = app.Execute(ctx, args)
				default:
					app := runa.New(runtime.Writer(&out), runa.DataPath(t.TempDir()))
					app.Install(aula.Provider(aula.WithDatabase(db), aula.WithModules(m), aula.WithPlugins(plugins), aula.WithAutoSync(true)))
					if entry == "native-run" {
						old := os.Args
						defer func() { os.Args = old }()
						os.Args = append([]string{"preview-test"}, args...)
						err = app.Run(ctx)
					} else {
						err = app.Execute(aula.WithCommandArgs(ctx, args), args)
					}
				}
				if err != nil {
					t.Fatalf("%s: %v", args, err)
				}
				return out.String()
			}
			m := &previewModule{}
			plan := run(m, "db:sync", "--plan")
			if !json.Valid([]byte(plan)) || !strings.Contains(plan, "aula_test_records") || !strings.Contains(plan, "aula_module_versions") {
				t.Fatalf("initial plan = %s", plan)
			}
			if !slices.Equal(m.calls, []string{"register"}) {
				t.Fatalf("preview calls = %v", m.calls)
			}
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				t.Fatalf("preview loaded plugins: stat %v", err)
			}
			var tables int
			if err := sqlDB.QueryRow("select count(*) from sqlite_master where type='table'").Scan(&tables); err != nil || tables != 0 {
				t.Fatalf("preview left %d tables, err %v", tables, err)
			}
			// An ordinary startup still initializes plugin storage and loads plugins.
			deployed := aula.New().Database(db).Plugins(aula.PluginConfig{Dir: dir})
			if err := deployed.Freeze(ctx); err != nil {
				t.Fatal(err)
			}
			if err := deployed.Runa().Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			controlledDir := filepath.Join(t.TempDir(), "managed-plugins")
			controlledModule := &previewModule{}
			controlled := aula.New().Database(db).AutoSync(false).Plugins(aula.PluginConfig{Dir: controlledDir}).Module(controlledModule)
			if err := controlled.Freeze(ctx); err != nil {
				t.Fatal(err)
			}
			if err := controlled.Runa().Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(controlledModule.calls, []string{"init", "register", "boot", "shutdown"}) {
				t.Fatalf("deployment with auto-sync disabled: calls=%v", controlledModule.calls)
			}
			if _, err := os.Stat(controlledDir); err != nil {
				t.Fatalf("deployment with auto-sync disabled did not load plugins: %v", err)
			}
			m.calls = nil
			run(m, "db:sync", "--plan=false")
			if !slices.Contains(m.calls, "seed") || !slices.Contains(m.calls, "boot") || !slices.Contains(m.calls, "init") || !slices.Contains(m.calls, "shutdown") {
				t.Fatalf("apply calls = %v", m.calls)
			}
			if _, err := os.Stat(dir); err != nil {
				t.Fatalf("normal startup skipped plugins: %v", err)
			}
			state := func() [2]string {
				t.Helper()
				var s [2]string
				if err := sqlDB.QueryRow("select value from aula_test_records where id=1").Scan(&s[0]); err != nil {
					t.Fatal(err)
				}
				if err := sqlDB.QueryRow("select upgrades from aula_module_versions where name='sample'").Scan(&s[1]); err != nil {
					t.Fatal(err)
				}
				return s
			}
			before := state()
			m.upgrade = true
			m.calls = nil
			run(m, "db:sync", "--plan=true")
			if after := state(); after != before || !slices.Equal(m.calls, []string{"register"}) {
				t.Fatalf("preview ran pending upgrade: %v -> %v, calls %v", before, after, m.calls)
			}
			m.calls = nil
			run(m, "db:sync")
			if after := state(); after[0] != "upgraded" || !strings.Contains(after[1], "new") || slices.Contains(m.calls, "seed") {
				t.Fatalf("normal upgrade state=%v calls=%v", after, m.calls)
			}
		})
	}
}

func TestSchemaPreviewRefusesCustomOpenerAndChangingFile(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	config := setup.DatabaseConfig{Driver: "sqlite", DSN: "app.db"}
	if err := setup.New(root).Configure(ctx, config, func(context.Context, setup.DatabaseConfig) error { return nil }); err != nil {
		t.Fatal(err)
	}
	custom := aula.New().Setup(aula.SetupConfig{Root: root, OpenDatabase: func(context.Context, setup.DatabaseConfig) (*oro.DB, error) {
		t.Fatal("preview invoked custom opener")
		return nil, nil
	}})
	if err := custom.Execute(ctx, []string{"db:sync", "--plan"}); err == nil || !strings.Contains(err.Error(), "custom database opener") {
		t.Fatalf("custom opener: %v", err)
	}
	path := filepath.Join(root, config.DSN)
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	app := aula.New(runtime.Writer(&output)).Setup(aula.SetupConfig{Root: root}).Module(&testModule{name: "changed", register: func(context.Context, *aula.Kit) error {
		// Simulate another process changing the file after the readonly open.
		stamp := time.Unix(1000, 0)
		return os.Chtimes(path, stamp, stamp)
	}})
	if err := app.Execute(ctx, []string{"db:sync", "--plan"}); err == nil || !strings.Contains(err.Error(), "changed during schema preview") || output.Len() != 0 {
		t.Fatalf("changed source: plan=%s err=%v", output.String(), err)
	}
}

func TestSchemaPreviewSQLiteOpen(t *testing.T) {
	for _, journal := range []string{"missing", "delete", "wal", "active-wal"} {
		t.Run(journal, func(t *testing.T) {
			ctx := t.Context()
			root := t.TempDir()
			dir := filepath.Join(root, "db files")
			path := filepath.Join(dir, "app.db")
			config := setup.DatabaseConfig{Driver: "sqlite", DSN: "file:db%20files/app.db?_pragma=user_version(77)"}
			if err := setup.New(root).Configure(ctx, config, func(context.Context, setup.DatabaseConfig) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if journal != "missing" {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				db, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec("pragma journal_mode=" + strings.TrimPrefix(journal, "active-") + "; create table aula_test_records (id integer primary key)"); err != nil {
					t.Fatal(err)
				}
				if journal == "active-wal" {
					t.Cleanup(func() { _ = db.Close() })
				} else if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
			snapshot := func() map[string]string {
				t.Helper()
				files := map[string]string{}
				entries, err := os.ReadDir(dir)
				if os.IsNotExist(err) {
					return nil
				}
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range entries {
					b, err := os.ReadFile(filepath.Join(dir, f.Name()))
					if err != nil {
						t.Fatal(err)
					}
					files[f.Name()] = string(b)
				}
				return files
			}
			before := snapshot()
			var out bytes.Buffer
			app := aula.New(runtime.Writer(&out)).Setup(aula.SetupConfig{Root: root}).Module(&previewModule{})
			err := app.Execute(ctx, []string{"db:sync", "--plan"})
			after := snapshot()
			if !reflect.DeepEqual(before, after) {
				t.Fatal("preview changed the database directory or files")
			}
			if journal == "active-wal" {
				if err == nil || !strings.Contains(err.Error(), "pending WAL") || out.Len() != 0 {
					t.Fatalf("preview of a live WAL returned plan=%s err=%v", out.String(), err)
				}
				return
			}
			if err != nil || !strings.Contains(out.String(), "aula_test_records") {
				t.Fatalf("plan=%s err=%v", out.String(), err)
			}
			type change struct {
				Kind  oro.SchemaChangeKind
				Table struct{ Name string }
			}
			var changes []change
			if err := json.Unmarshal(out.Bytes(), &changes); err != nil {
				t.Fatal(err)
			}
			createRecords := slices.ContainsFunc(changes, func(c change) bool { return c.Table.Name == "aula_test_records" && c.Kind == oro.SchemaCreateTable })
			if createRecords != (journal == "missing") {
				t.Fatalf("preview did not inspect configured database: %s", out.String())
			}
		})
	}
}
