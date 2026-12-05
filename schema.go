package aula

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/duxweb/oro"
	"github.com/duxweb/runa/command"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/provider"
)

// Upgrade is a named data upgrade scoped to one module.
type Upgrade struct {
	ID  string
	Run func(context.Context, *oro.DB) error
}

type moduleData struct {
	seed     func(context.Context, *oro.DB) error
	upgrades []Upgrade
}

type schemaRegistry struct {
	preview       bool // Command-scoped: distinct from the deployment auto-sync policy.
	checkSnapshot func() error
	db            *oro.DB
	modules       map[string]*moduleData
	order         []string
	mu            sync.Mutex
	locker        lock.Locker
}

type moduleVersion struct {
	Name     string
	Seeded   bool
	Upgrades string
}

func (moduleVersion) Define(schema *oro.SchemaBuilder) {
	schema.Table("aula_module_versions")
	schema.NoTenant()
	schema.Field("Name").String().Size(128).Primary()
	schema.Field("Seeded").Bool().Default(false)
	schema.Field("Upgrades").Text()
}

// Database connects an already-open database to Aula's model and upgrade registry.
func (app *App) Database(db *oro.DB) *App {
	app.kit.schema.db = db
	if db != nil {
		provider.ProvideValueOnce(app.runa, db)
		app.kit.routes.Service(db)
	}
	return app
}

// DB returns the project's configured database, or nil before configuration.
func (kit *Kit) DB() *oro.DB { return kit.schema.db }

// Models registers private module models for schema synchronization.
func (kit *Kit) Models(models ...oro.Definer) error {
	if kit.schema.db == nil {
		return fmt.Errorf("aula: database is not configured")
	}
	return kit.schema.db.Register(models...)
}

// Seed registers the module's one-time initial data callback.
func (kit *Kit) Seed(seed func(context.Context, *oro.DB) error) error {
	if kit.module == "" || seed == nil {
		return fmt.Errorf("aula: module and seed callback are required")
	}
	data := kit.schema.module(kit.module)
	if data.seed != nil {
		return fmt.Errorf("aula: module %s already registered a seed", kit.module)
	}
	data.seed = seed
	return nil
}

// Upgrade registers a data upgrade with an increasing module-local identifier.
func (kit *Kit) Upgrade(id string, run func(context.Context, *oro.DB) error) error {
	if kit.module == "" || id == "" || strings.TrimSpace(id) != id || run == nil {
		return fmt.Errorf("aula: module, upgrade identifier, and callback are required")
	}
	data := kit.schema.module(kit.module)
	for _, existing := range data.upgrades {
		if existing.ID == id {
			return fmt.Errorf("aula: duplicate upgrade %s in module %s", id, kit.module)
		}
	}
	data.upgrades = append(data.upgrades, Upgrade{ID: id, Run: run})
	return nil
}

func (registry *schemaRegistry) module(name string) *moduleData {
	if registry.modules == nil {
		registry.modules = make(map[string]*moduleData)
	}
	if registry.modules[name] == nil {
		registry.modules[name] = &moduleData{}
		registry.order = append(registry.order, name)
	}
	return registry.modules[name]
}

// SyncPlan returns all pending schema changes, including rejected changes.
func (app *App) SyncPlan(ctx context.Context) ([]oro.SchemaChange, error) {
	if app.kit.schema.db == nil {
		return nil, fmt.Errorf("aula: database is not configured")
	}
	changes, err := app.kit.schema.db.SyncPlan(ctx)
	if err == nil && app.kit.schema.checkSnapshot != nil {
		err = app.kit.schema.checkSnapshot()
		if err != nil {
			return nil, err
		}
	}
	return changes, err
}

// Sync applies safe schema changes and runs each module's seed or data upgrades.
func (app *App) Sync(ctx context.Context) error { return app.kit.schema.sync(ctx) }

func (registry *schemaRegistry) sync(ctx context.Context) error {
	if registry.preview {
		return fmt.Errorf("aula: cannot apply schema changes after preview-only initialization")
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if registry.db == nil {
		return nil
	}
	return registry.locker.With(ctx, "aula:schema", func(ctx context.Context) error {
		if err := registry.db.Register(moduleVersion{}); err != nil {
			return err
		}
		changes, err := registry.db.SyncPlan(ctx)
		if err != nil {
			return err
		}
		var unsafe []error
		for _, change := range changes {
			if change.Kind == oro.SchemaUnsafeChange {
				field := change.Column.ColumnName
				if field == "" {
					field = change.Current.ColumnName
				}
				unsafe = append(unsafe, fmt.Errorf("aula: unsafe schema change on %s.%s", change.Table.Name, field))
			}
		}
		if len(unsafe) > 0 {
			return errors.Join(unsafe...)
		}
		if err := registry.db.Sync(ctx); err != nil {
			return err
		}
		for _, name := range registry.order {
			data := registry.modules[name]
			sort.Slice(data.upgrades, func(i, j int) bool { return data.upgrades[i].ID < data.upgrades[j].ID })
			if err := registry.syncModule(ctx, name, data); err != nil {
				return fmt.Errorf("aula: sync module %s: %w", name, err)
			}
		}
		return nil
	}, lock.AutoRenew(true))
}

func (registry *schemaRegistry) syncModule(ctx context.Context, name string, data *moduleData) error {
	return registry.db.Transaction(ctx, func(tx *oro.DB) error {
		current, err := tx.Use[moduleVersion]().Where("Name", name).First(ctx)
		if err != nil {
			return err
		}
		completed := make([]string, 0, len(data.upgrades))
		if current == nil {
			if data.seed != nil {
				if err := data.seed(ctx, tx); err != nil {
					return err
				}
			}
			for _, upgrade := range data.upgrades {
				completed = append(completed, upgrade.ID)
			}
		} else {
			if strings.TrimSpace(current.Upgrades) != "" {
				if err := json.Unmarshal([]byte(current.Upgrades), &completed); err != nil {
					return err
				}
			}
			seen := make(map[string]bool, len(completed))
			for _, id := range completed {
				seen[id] = true
			}
			for _, upgrade := range data.upgrades {
				if seen[upgrade.ID] {
					continue
				}
				if err := upgrade.Run(ctx, tx); err != nil {
					return err
				}
				completed = append(completed, upgrade.ID)
			}
		}
		encoded, err := json.Marshal(completed)
		if err != nil {
			return err
		}
		if current == nil {
			_, err = tx.Use[moduleVersion]().Create(ctx, &moduleVersion{Name: name, Seeded: true, Upgrades: string(encoded)})
			return err
		}
		_, err = tx.Use[moduleVersion]().Where("Name", name).Update(ctx, oro.Map{"Seeded": true, "Upgrades": string(encoded)})
		return err
	})
}

type syncCommand struct{ app *App }

func (syncCommand) Name() string    { return "db:sync" }
func (syncCommand) Summary() string { return "Synchronize schemas and module data" }
func (syncCommand) Flags(flags *command.FlagSet) {
	flags.Bool("plan", false, "Preview schema changes without modifying data")
}
func (cmd syncCommand) Run(ctx context.Context, output *command.Context) error {
	if output.Get[bool]("plan") {
		if !cmd.app.kit.schema.preview {
			return fmt.Errorf("aula: app was not initialized for schema preview; use a fresh app and WithCommandArgs with native Runa Execute")
		}
		changes, err := cmd.app.SyncPlan(ctx)
		if err != nil {
			return err
		}
		return output.JSON(changes)
	}
	return cmd.app.Sync(ctx)
}
