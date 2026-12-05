package aula

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/duxweb/aula/internal/sqlitedsn"
	"github.com/duxweb/aula/setup"
	mysqldriver "github.com/go-sql-driver/mysql"
)

func TestSQLiteRelativeURIUsesProjectRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project with spaces")
	db, err := OpenDatabase(context.Background(), root, setup.DatabaseConfig{Driver: "sqlite", DSN: "file:storage/project.sqlite?cache=shared"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	if _, err := os.Stat(filepath.Join(root, "storage", "project.sqlite")); err != nil {
		t.Fatalf("database was not placed under the project root: %v", err)
	}
}

func TestSQLiteMemoryDSNDetection(t *testing.T) {
	for _, dsn := range []string{":memory:", "file::memory:", "file::memory:?cache=shared", "file:memdb1?mode=memory&cache=shared"} {
		if !sqlitedsn.Memory(dsn) {
			t.Fatalf("expected %q to be detected as in-memory SQLite DSN", dsn)
		}
	}
	if sqlitedsn.Memory("storage/project.sqlite") {
		t.Fatal("persistent SQLite path matched memory DSN")
	}
}

func TestSQLiteInstallerRequiresPersistentDatabase(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	mgr := setup.New(root)
	for _, dsn := range []string{":memory:?cache=shared", "file:temp?mode=%6demory", "file:%3Amemory%3A", "file:/local?vfs=memdb"} {
		err := mgr.Configure(ctx, setup.DatabaseConfig{Driver: "sqlite", DSN: dsn}, func(context.Context, setup.DatabaseConfig) error {
			t.Fatal("opened a non-persistent installation database")
			return nil
		})
		if state, readErr := mgr.State(); err == nil || readErr != nil || state != setup.Unconfigured {
			t.Fatalf("%q: err=%v state=%q readErr=%v", dsn, err, state, readErr)
		}
	}
	// A filename containing 'mode=memory' is not an option. Close every pool
	// after each install step, as the default starter does on restart.
	config := setup.DatabaseConfig{Driver: "sqlite", DSN: "file:storage/mode=memory.db?cache=shared"}
	if err := mgr.Configure(ctx, config, func(ctx context.Context, cfg setup.DatabaseConfig) error {
		db, err := PrepareDatabase(ctx, root, cfg)
		if err != nil {
			return err
		}
		return db.Close(ctx)
	}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Complete(ctx, func(ctx context.Context) error {
		db, err := OpenDatabase(ctx, root, config)
		if err != nil {
			return err
		}
		defer db.Close(ctx)
		conn, err := db.SQLDB()
		if err != nil {
			return err
		}
		_, err = conn.ExecContext(ctx, `CREATE TABLE admins AS SELECT 'owner' AS name`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	config, err := setup.New(root).Database()
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenDatabase(ctx, root, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	conn, err := db.SQLDB()
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err := conn.QueryRowContext(ctx, `SELECT name FROM admins`).Scan(&name); err != nil || name != "owner" {
		t.Fatalf("reopened admin=%q, err=%v", name, err)
	}
}

func TestMySQLDSNPreservesCredentialsAndExplicitOptions(t *testing.T) {
	for _, tc := range []struct {
		options string
		found   bool
	}{{"", true}, {"?parseTime=true", true}, {"?clientFoundRows=false", false}, {"?clientFoundRows=true", true}} {
		const password = "local?clientFoundRows=false&p/a@ss"
		in := "tester:" + password + "@tcp(localhost:3306)/local%2Fdb" + tc.options
		got, err := mysqldriver.ParseDSN(mysqlDSN(in))
		if err != nil {
			t.Fatal(err)
		}
		if got.User != "tester" || got.Passwd != password || got.Net != "tcp" || got.Addr != "localhost:3306" || got.DBName != "local/db" || got.ClientFoundRows != tc.found || got.ParseTime != (tc.options == "?parseTime=true") {
			t.Fatalf("DSN components changed for options %q", tc.options)
		}
	}
}
