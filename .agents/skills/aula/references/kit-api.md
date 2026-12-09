# Aula `Kit` & Module API Reference (Verified Signatures)

Consult this reference before writing Aula module code. Always use `Kit` built-in methods instead of hand-rolling wrappers or custom `.key`/config/i18n helpers.

## 1. Module Registration Skeleton

```go
type Module struct{}

func (Module) Name() string { return "orders" }

func (Module) Register(ctx context.Context, kit *aula.Kit) error {
	if err := kit.Assets(assetsFS); err != nil {
		return err
	}
	// Register Oro models, admin/api/web routes, menus, events, tools...
	return nil
}
```

## 2. Core `Kit` Methods (`github.com/duxweb/aula`)

```go
// Identity & Configuration
kit.ModuleName() string
kit.Config() *config.Store
kit.Logger() *slog.Logger
kit.Setup() *setup.Manager

// Database (Oro)
kit.DB() *oro.DB

// Unified Crypt (AES-256-GCM, HMAC-SHA256, key rotation, purpose isolation)
// Reads config/app.toml `secret` & `previous_secrets` (or APP_SECRET / RUNA_SECRET).
kit.Crypt() *crypt.Cipher
// Examples:
//   ct, err := kit.Crypt().Encrypt(plain)
//   pt, err := kit.Crypt().Decrypt(ct)
//   sub := kit.Crypt().Derive("webhook")
//   jwtKey := kit.Crypt().DeriveKey("jwt") // 32-byte key for runa/auth.JWTAuth & JWTSign

// Three Route Groups (strict separation)
kit.Admin() *aula.AdminGroup        // /api/admin (admin auth + RBAC + Admin OpenAPI)
kit.API() *aula.APIGroup            // /api (HMAC-SHA256 app auth + RPM + API OpenAPI)
kit.Web() *route.Group              // / (public web / SSR)
kit.RouteRegistry() *route.Registry

// Runa Infrastructure Registries
kit.Auth() *auth.Registry
kit.Tools() *tool.Registry          // expose backend actions to AI Agent
kit.Storage() *storage.Registry     // kit.Storage().Of("public")
kit.Cache() *cache.Registry         // kit.Cache().Of[T]("default")
kit.Tasks() *task.Registry
kit.Queues() *queue.Registry
kit.Locker() lock.Locker
kit.Events() *aula.Events
kit.Host(units ...host.Unit)        // background host units started during serve

// Multi-Domain Analytics & Stats
kit.Stats() *aula.Stats             // atomic in-memory merge + async flush + UV dedup

// Assets, Menus, Dynamic Pages & Unified i18n
kit.Assets(filesystem fs.FS) error  // embed all:pages all:locales (and settings)
kit.AssetRegistry() *moduleassets.Registry
kit.Menus() *aula.ModuleMenus
kit.AddDynamicPages(name string, build func(ctx context.Context) ([]aula.DynamicPage, error))
kit.Locales() []string
kit.LocaleLabel(locale string) string
kit.Locale(acceptLanguage string) string
kit.Translator(ctx context.Context) func(key, fallback string) string
```

## 3. Registered / Subscribed Options Pattern (Required for Select UI)

When modules register drivers, channels, handlers, or extensions (directly or via events), always attach a `LabelKey` + fallback `Label`, and expose a localized options endpoint for Admin `Select` / `MultiSelect` / `TreeSelect`:

```go
type OptionItem struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Inside admin handler:
tr := kit.Translator(ctx.Context())
items := make([]OptionItem, 0, len(registered))
for _, item := range registered {
	items = append(items, OptionItem{
		Value: item.Code,
		Label: tr(item.LabelKey, item.Label),
	})
}
return ctx.JSON(items)
```

## 4. Mandatory Module Contract Test (`admin/pages_test.go`)

```go
func TestModulePages(t *testing.T) {
	kit := aulatest.NewKit(t)
	aulatest.CheckModule(t, "..", moduleAssets, []string{"en-US", "zh-CN"}, aulatest.Options{
		Module: "orders",
		Kit:    kit,
	})
}
```
