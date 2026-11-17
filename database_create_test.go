package aula

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula/setup"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDatabaseCreationRequiresAnExactMissingDatabaseError(t *testing.T) {
	for _, item := range []struct {
		driver  string
		cause   error
		missing bool
	}{
		{"mysql", &mysqldriver.MySQLError{Number: 1049}, true},
		{"mysql", &mysqldriver.MySQLError{Number: 1044}, false},
		{"mysql", &mysqldriver.MySQLError{Number: 1045}, false},
		{"mysql", errors.New("Unknown database"), false},
		{"postgres", &pgconn.PgError{Code: "3D000"}, true},
		{"pgsql", &pgconn.PgError{Code: "3D000"}, true},
		{"postgres", &pgconn.PgError{Code: "42501"}, false},
		{"postgres", &pgconn.PgError{Code: "28P01"}, false},
		{"mysql", &pgconn.PgError{Code: "3D000"}, false},
		{"sqlite", errors.New("file not found"), false},
	} {
		if got := missingDatabase(item.driver, fmt.Errorf("wrapped connection error: %w", item.cause)); got != item.missing {
			t.Fatalf("driver=%s cause=%T missing=%v", item.driver, item.cause, got)
		}
	}
}

func TestPrepareMySQLDatabaseCreatesOnlyWhenPermitted(t *testing.T) {
	dsn := os.Getenv("AULA_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set AULA_TEST_MYSQL_DSN to an owned disposable MySQL server")
	}
	ctx := context.Background()
	base, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	base.DBName = ""
	connector, err := mysqldriver.NewConnector(base)
	if err != nil {
		t.Fatal(err)
	}
	admin := sql.OpenDB(connector)
	defer admin.Close()
	prefix := fmt.Sprintf("aula_create_%x", time.Now().UnixNano())
	quoted := func(name string) string { return "`" + strings.ReplaceAll(name, "`", "``") + "`" }
	exists := func(name string) bool {
		t.Helper()
		var count int
		if err := admin.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?", name).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count > 0
	}
	name := prefix + "_`quoted"
	defer admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+quoted(name))
	configuration := base.Clone()
	configuration.DBName = name
	value := setup.DatabaseConfig{Driver: "mysql", DSN: configuration.FormatDSN()}
	if _, err := OpenDatabase(ctx, "", value); !missingDatabase("mysql", err) {
		t.Fatalf("missing database was not reported: %v", err)
	}
	if exists(name) {
		t.Fatal("OpenDatabase created a database outside installation")
	}
	database, err := PrepareDatabase(ctx, "", value)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if !exists(name) {
		t.Fatal("installation did not create the requested quoted database")
	}
	var charset string
	if err := admin.QueryRowContext(ctx, "SELECT DEFAULT_CHARACTER_SET_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?", name).Scan(&charset); err != nil || charset != "utf8mb4" {
		t.Fatalf("database charset=%q error=%v", charset, err)
	}
	role := fmt.Sprintf("aula_no_%x", time.Now().UnixNano())
	account := "'" + role + "'@'localhost'"
	if _, err := admin.ExecContext(ctx, "CREATE USER "+account+" IDENTIFIED BY 'aula-local-test-only'"); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, "DROP USER IF EXISTS "+account)
	denied := prefix + "_denied"
	defer admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+quoted(denied))
	for _, target := range []string{name, denied} {
		if _, err := admin.ExecContext(ctx, "GRANT SELECT ON "+quoted(target)+".* TO "+account); err != nil {
			t.Fatal(err)
		}
	}
	limited := configuration.Clone()
	limited.User = role
	limited.Passwd = "aula-local-test-only"
	// Existing databases work for accounts without CREATE DATABASE permission.
	database, err = PrepareDatabase(ctx, "", setup.DatabaseConfig{Driver: "mysql", DSN: limited.FormatDSN()})
	if err != nil {
		t.Fatal(err)
	}
	_ = database.Close(ctx)
	limited.DBName = denied
	value.DSN = limited.FormatDSN()
	_, original := OpenDatabase(ctx, "", value)
	if !missingDatabase("mysql", original) {
		t.Fatalf("limited fixture did not receive unknown database: %v", original)
	}
	_, err = PrepareDatabase(ctx, "", value)
	if err == nil || err.Error() != original.Error() {
		t.Fatalf("creation denial did not preserve the connection error: %v", err)
	}
	if exists(denied) {
		t.Fatal("an account without create permission created a database")
	}
}

func postgresTestDSN(base, name, user string) string {
	if strings.HasPrefix(base, "postgres://") || strings.HasPrefix(base, "postgresql://") {
		value, _ := url.Parse(base)
		value.Path = "/" + name
		value.RawPath = ""
		if user != "" {
			value.User = url.UserPassword(user, "aula-local-test-only")
		}
		return value.String()
	}
	quote := func(value string) string { return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(value) + "'" }
	result := base + " dbname=" + quote(name)
	if user != "" {
		result += " user=" + quote(user) + " password='aula-local-test-only'"
	}
	return result
}

func TestPreparePostgresDatabaseCreatesOnlyWhenPermitted(t *testing.T) {
	dsn := os.Getenv("AULA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set AULA_TEST_POSTGRES_DSN to an owned disposable PostgreSQL server")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	prefix := fmt.Sprintf("aula_create_%x", time.Now().UnixNano())
	name := prefix + `_"quoted`
	defer admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize())
	exists := func(name string) bool {
		t.Helper()
		var present bool
		if err := admin.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)", name).Scan(&present); err != nil {
			t.Fatal(err)
		}
		return present
	}
	value := setup.DatabaseConfig{Driver: "postgres", DSN: postgresTestDSN(dsn, name, "")}
	if _, err := OpenDatabase(ctx, "", value); !missingDatabase("postgres", err) {
		t.Fatalf("missing database was not reported: %v", err)
	}
	if exists(name) {
		t.Fatal("OpenDatabase created a database outside installation")
	}
	database, err := PrepareDatabase(ctx, "", value)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if !exists(name) {
		t.Fatal("installation did not create the requested quoted database")
	}
	role := prefix + "_user"
	if _, err := admin.Exec(ctx, "CREATE ROLE "+pgx.Identifier{role}.Sanitize()+" LOGIN NOCREATEDB PASSWORD 'aula-local-test-only'"); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{role}.Sanitize())
	// The restricted account can use an existing database without creating one.
	database, err = PrepareDatabase(ctx, "", setup.DatabaseConfig{Driver: "postgres", DSN: postgresTestDSN(dsn, name, role)})
	if err != nil {
		t.Fatal(err)
	}
	_ = database.Close(ctx)
	denied := prefix + "_denied"
	defer admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{denied}.Sanitize())
	value.DSN = postgresTestDSN(dsn, denied, role)
	_, original := OpenDatabase(ctx, "", value)
	if !missingDatabase("postgres", original) {
		t.Fatalf("limited fixture did not receive invalid catalog: %v", original)
	}
	_, err = PrepareDatabase(ctx, "", value)
	if err == nil || err.Error() != original.Error() {
		t.Fatalf("creation denial did not preserve the connection error: %v", err)
	}
	if exists(denied) {
		t.Fatal("an account without CREATEDB created a database")
	}
}
