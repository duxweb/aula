package aula

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// PrepareDatabase tests an installation connection and creates a missing
// MySQL/PostgreSQL database when the supplied account permits it. Creation
// failures preserve the original connection error. Normal startup uses
// OpenDatabase and never creates a database implicitly.
func PrepareDatabase(ctx context.Context, root string, config setup.DatabaseConfig) (*oro.DB, error) {
	db, original := OpenDatabase(ctx, root, config)
	if original == nil || !missingDatabase(config.Driver, original) {
		return db, original
	}
	createCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var err error
	switch config.Driver {
	case "mysql":
		err = createMySQLDatabase(createCtx, config.DSN)
	case "postgres", "pgsql":
		err = createPostgresDatabase(createCtx, config.DSN)
	}
	if err != nil {
		return nil, original
	}
	return OpenDatabase(ctx, root, config)
}

func missingDatabase(driver string, err error) bool {
	switch driver {
	case "mysql":
		var cause *mysqldriver.MySQLError
		return errors.As(err, &cause) && cause.Number == 1049
	case "postgres", "pgsql":
		var cause *pgconn.PgError
		return errors.As(err, &cause) && cause.Code == "3D000"
	default:
		return false
	}
}

func createMySQLDatabase(ctx context.Context, dsn string) error {
	config, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		return err
	}
	name := config.DBName
	if !validDatabaseName(name) || utf8.RuneCountInString(name) > 64 {
		return errors.New("invalid MySQL database name")
	}
	config.DBName = ""
	config.MultiStatements = false
	connector, err := mysqldriver.NewConnector(config)
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	// Identifiers cannot be bound as values. Escape embedded backticks.
	identifier := "`" + strings.ReplaceAll(name, "`", "``") + "`"
	_, err = db.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS "+identifier+" CHARACTER SET utf8mb4")
	return err
}

func createPostgresDatabase(ctx context.Context, dsn string) error {
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return err
	}
	name := config.Database
	if !validDatabaseName(name) || len(name) > 63 {
		return errors.New("invalid PostgreSQL database name")
	}
	statement := "CREATE DATABASE " + pgx.Identifier{name}.Sanitize()
	for _, database := range []string{"postgres", "template1"} {
		maintenance := config.Copy()
		maintenance.Database = database
		connection, connectErr := pgx.ConnectConfig(ctx, maintenance)
		if connectErr != nil {
			err = connectErr
			continue
		}
		_, err = connection.Exec(ctx, statement)
		_ = connection.Close(ctx)
		var cause *pgconn.PgError
		if errors.As(err, &cause) && (cause.Code == "42P04" || (cause.Code == "23505" && cause.ConstraintName == "pg_database_datname_index")) {
			// Another installer may have created it after the initial test.
			return nil
		}
		return err
	}
	return err
}

func validDatabaseName(name string) bool {
	return name != "" && utf8.ValidString(name) && !strings.ContainsRune(name, 0)
}
