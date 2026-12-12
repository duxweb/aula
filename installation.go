package aula

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/duxweb/aula/internal/sqlitedsn"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/driver/mysql"
	"github.com/duxweb/oro/driver/pgsql"
	"github.com/duxweb/oro/driver/sqlite"
	_ "github.com/duxweb/oro/driver/sqlite/unicodefold"
	"github.com/duxweb/runa/command"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/storage"
	mysqldriver "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// SetupConfig configures the persistent project installation lifecycle.
type SetupConfig struct {
	Root            string
	DisableAutoSync bool
	DisableRestart  bool
	Restart         func(context.Context) error
	Locker          lock.Locker
	OpenDatabase    func(context.Context, setup.DatabaseConfig) (*oro.DB, error)
}

// Setup enables database configuration and the three installation states.
func (app *App) Setup(config SetupConfig) *App {
	app.setupConfig = config
	app.skipAutoSync = config.DisableAutoSync
	app.kit.setup = setup.New(config.Root)
	if config.Root != "" {
		app.kit.storage.RegisterDriver(storage.DefaultDriver, storage.LocalDriver(storage.Root(filepath.Join(config.Root, "storage"))))
	}
	if config.Locker != nil {
		app.kit.schema.locker = config.Locker
		app.kit.lockerCustom = true
	}
	return app
}

// Setup returns the installation manager when the project enables installation.
func (kit *Kit) Setup() *setup.Manager { return kit.setup }

func (kit *Kit) moduleEnabled(name string) (bool, error) {
	if kit.setup == nil {
		return true, nil
	}
	state, err := kit.setup.State()
	if err != nil {
		return false, fmt.Errorf("aula: read installation state for module %s: %w", name, err)
	}
	return state != setup.Unconfigured || name == "install", nil
}

func (app *App) prepare(ctx context.Context) error {
	routeOpts := []route.ProviderOption{route.UseRegistry(app.kit.routes)}
	if app.httpServer != nil {
		routeOpts = append(routeOpts, route.Server(*app.httpServer))
	}
	app.runa.Install(
		route.Provider(routeOpts...),
		Provider(withExistingApp(app)),
	)
	return nil
}

func (app *App) prepareDatabase(ctx context.Context) error {
	if app.frontendErr != nil {
		return app.frontendErr
	}
	if app.frontend != nil {
		if err := app.frontend.validateBase(); err != nil {
			return err
		}
	}
	if app.kit.setup == nil {
		return nil
	}
	if app.kit.schema.db != nil {
		return nil
	}
	state, err := app.kit.setup.State()
	if err != nil {
		return err
	}
	if state == setup.Unconfigured {
		return nil
	}
	config, err := app.kit.setup.Database()
	if err != nil {
		return err
	}
	collected := &DatabaseExtensions{Entries: append([]setup.DatabaseExtension(nil), config.Extensions...)}
	if err := app.kit.events.Emit(ctx, DatabaseExtensionsEvent, collected); err != nil {
		return err
	}
	config.Extensions = collected.Entries
	app.kit.dbExtensions = config.Extensions
	open := app.setupConfig.OpenDatabase
	if app.kit.schema.preview && open != nil {
		return fmt.Errorf("aula: cannot safely preview a custom database opener; supply an already-open database")
	}
	if open == nil {
		open = func(ctx context.Context, config setup.DatabaseConfig) (*oro.DB, error) {
			if app.kit.schema.preview {
				return openDatabase(ctx, app.kit.setup.Root(), config, app.kit.schema.previewSQLiteDSN)
			}
			return OpenDatabase(ctx, app.kit.setup.Root(), config)
		}
	}
	db, err := open(ctx, config)
	if err != nil {
		return err
	}
	app.ownedDB = true
	app.Database(db)
	return nil
}

// OpenDatabase opens and tests a supported installation database.
func OpenDatabase(ctx context.Context, root string, config setup.DatabaseConfig) (*oro.DB, error) {
	return openDatabase(ctx, root, config, nil)
}

func openDatabase(ctx context.Context, root string, config setup.DatabaseConfig, previewSQLiteDSN func(string, string) (string, error)) (*oro.DB, error) {
	extensions, err := databaseExtensions(config.Extensions)
	if err != nil {
		return nil, err
	}
	var driver oro.Driver
	switch config.Driver {
	case "sqlite":
		dsn := config.DSN
		if dsn == "" {
			return nil, fmt.Errorf("aula: SQLite DSN is required")
		}
		if previewSQLiteDSN != nil {
			dsn, err = previewSQLiteDSN(root, dsn)
		} else {
			dsn, err = sqlitePath(root, dsn)
			if err == nil {
				dsn = sqliteDSN(dsn)
			}
		}
		if err != nil {
			return nil, err
		}
		config.DSN = dsn
		driver = sqlite.Open(dsn)
	case "mysql":
		driver = mysql.Open(mysqlDSN(config.DSN))
	case "postgres", "pgsql":
		driver = pgsql.Open(config.DSN)
	default:
		return nil, fmt.Errorf("aula: unsupported database driver %q", config.Driver)
	}
	db, err := oro.Open(oro.Config{
		Connections: map[string]oro.ConnectionConfig{"default": {Driver: driver}},
		TablePrefix: config.TablePrefix,
		Extensions:  extensions,
		Timeout:     oro.TimeoutConfig{Connect: 10 * time.Second, Query: 30 * time.Second},
	})
	if err != nil {
		return nil, err
	}
	if config.Driver == "sqlite" && sqlitedsn.Memory(config.DSN) {
		sqlDB, err := db.SQLDB()
		if err != nil {
			_ = db.Close(ctx)
			return nil, err
		}
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	}
	if _, err := db.Raw("select 1").Get(ctx); err != nil {
		_ = db.Close(ctx)
		return nil, err
	}
	return db, nil
}

func sqlitePath(root, dsn string) (string, error) {
	name, query, hasQuery := strings.Cut(dsn, "?")
	_, err := url.ParseQuery(query)
	if err != nil {
		return "", err
	}
	if sqlitedsn.Memory(dsn) {
		return dsn, nil
	}
	uri := strings.HasPrefix(name, "file:")
	if uri {
		value, err := url.Parse(name)
		if err != nil {
			return "", err
		}
		if value.Host != "" && value.Host != "localhost" {
			return "", fmt.Errorf("aula: SQLite requires a local file URI")
		}
		name = value.Path
		if value.Opaque != "" {
			name, err = url.PathUnescape(value.Opaque)
			if err != nil {
				return "", err
			}
		}
	}
	if name == "" {
		return "", fmt.Errorf("aula: SQLite filename is required")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		return "", err
	}
	if uri {
		absolute, err := filepath.Abs(name)
		if err != nil {
			return "", err
		}
		name = (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}).String()
	}
	if hasQuery {
		name += "?" + query
	}
	return name, nil
}

type eventListCommand struct{ kit *Kit }

func (eventListCommand) Name() string    { return "event:list" }
func (eventListCommand) Summary() string { return "List notification and request event listeners" }
func (cmd eventListCommand) Run(_ context.Context, output *command.Context) error {
	type listener struct {
		event.Info
		Request   bool `json:"Request"`
		Effective bool `json:"Effective"`
	}
	entries := cmd.kit.events.Info()
	items := make([]listener, 0, len(entries))
	selected := map[string]bool{}
	for _, entry := range entries {
		isRequest := entry.Meta["aula.request"] == true
		effective := isRequest && !selected[entry.Name]
		if isRequest {
			selected[entry.Name] = true
		}
		items = append(items, listener{Info: entry, Request: isRequest, Effective: effective})
	}
	return output.JSON(items)
}

// mysqlDSN ensures clientFoundRows=true so UPDATE RowsAffected counts matched
// rows consistently with SQLite and PostgreSQL even when column values are unchanged.
func mysqlDSN(dsn string) string {
	config, err := mysqldriver.ParseDSN(dsn)
	if err != nil {
		return dsn // let the driver report the original parse error
	}
	// ParseDSN represents both an absent option and an explicit false as false.
	// Only the suffix after the driver's database separator can contain options.
	_, query, _ := strings.Cut(dsn[strings.LastIndexByte(dsn, '/')+1:], "?")
	for option := range strings.SplitSeq(query, "&") {
		if strings.HasPrefix(option, "clientFoundRows=") {
			return dsn
		}
	}
	config.ClientFoundRows = true
	return config.FormatDSN()
}

// sqliteDSN configures each pooled connection, including checkpoint writers.
func sqliteDSN(dsn string) string {
	name, query, _ := strings.Cut(dsn, "?")
	values, err := url.ParseQuery(query)
	if err != nil {
		return dsn
	}
	if values.Get("_txlock") == "" {
		values.Set("_txlock", "immediate")
	}
	hasBusy, hasJournal := false, false
	for _, pragma := range values["_pragma"] {
		hasBusy = hasBusy || strings.HasPrefix(strings.ToLower(pragma), "busy_timeout")
		hasJournal = hasJournal || strings.HasPrefix(strings.ToLower(pragma), "journal_mode")
	}
	if !hasBusy {
		values.Add("_pragma", "busy_timeout(5000)")
	}
	if !hasJournal {
		values.Add("_pragma", "journal_mode(WAL)")
	}
	return name + "?" + values.Encode()
}
