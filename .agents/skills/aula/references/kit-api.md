# Aula `Kit` & Backend Patterns Reference (Verified Signatures)

Consult this reference before writing Aula module code. Always use `Kit` built-ins instead of hand-rolling wrappers or custom `.key`/config/i18n helpers.

## 1. Module Registration Skeleton (`module.go` + `assets.go`)

```go
// assets.go
package orders

import "embed"

//go:embed all:pages all:locales
var moduleAssets embed.FS

// module.go
package orders

type Module struct{}

func (Module) Name() string { return "orders" }

func (Module) Register(ctx context.Context, kit *aula.Kit) error {
	if err := kit.Assets(moduleAssets); err != nil {
		return err
	}
	// Register models, services, admin/api/web routes, menus, events, queues, schedules, tools...
	return nil
}
```

## 2. Core `Kit` & `Provider` APIs (`github.com/duxweb/aula`)

```go
// Identity, Config, Logging & Errors
kit.ModuleName() string
kit.Config() *config.Store
kit.Logger() *slog.Logger
kit.Setup() *setup.Manager
kit.AccessLogSkipPaths(patterns ...string) // module-level static/public access-log skip (thread-safe)
aula.FieldErrors(message string, fields map[string]string) *aula.FieldError // HTTP 422 field errors

// App / Provider Entry Options
aula.Provider(
	aula.WithSetup(aula.SetupConfig{Root: root}),
	aula.WithFrontend(cfg),
	aula.WithPlugins(pluginCfg),
	aula.WithAccessLog(true),
	aula.WithAccessLogSkipPaths("/themes/", "/health"),
	aula.WithAutoSync(true),
	aula.WithModules(modules...),
)

// Database (Oro) & Unified Crypt
kit.DB() *oro.DB
kit.Crypt() *crypt.Cipher // Encrypt/Decrypt/Derive("purpose")/DeriveKey("jwt")

// Three Route Groups & OpenAPI
kit.Admin() *aula.AdminGroup        // /api/admin (admin auth + RBAC + Admin OpenAPI)
kit.API() *aula.APIGroup            // /api (HMAC-SHA256 app auth + RPM + API OpenAPI)
kit.Web() *route.Group              // / (public web / SSR, defaults to SkipDoc)
kit.RouteRegistry() *route.Registry
kit.APIRoutes() []aula.APIRouteOption
aula.APIAppFrom(ctx)                // authenticated API app
aula.SkipAPIAuth(r)                 // webhook opt-out
aula.OpenAPIConfig() / aula.APIOpenAPIConfig()

// Runa Infrastructure, Queues, Schedules & AI
kit.Auth() *auth.Registry
kit.Storage() *storage.Registry     // kit.Storage().Of("public")
kit.Cache() *cache.Registry         // kit.Cache().Of[T]("default")
kit.Locker() lock.Locker
kit.Events() *aula.Events
kit.Stats() *aula.Stats
kit.Tasks() *task.Registry
kit.Queues() *queue.Registry        // kit.AddQueue(...), kit.AddQueueWorker(...)
kit.Schedules() *schedule.Registry  // kit.AddScheduledTask(...), kit.UpsertScheduledJob(...)
kit.Tools() *tool.Registry          // expose domain tools to AI Agent
aula.AdminAPIRequireApproval        // route .Meta(aula.AdminAPIRequireApproval, true) for high-impact writes
aula.RedactedSentinel               // "[REDACTED]" marker for AI-boundary secret redaction
aula.RedactSensitiveJSON(raw []byte) []byte
aula.StripRedactedSentinel(body any) any
aula.MergePreservingRedactedConfig(existingJSON, incomingJSON string) (string, error)
kit.AddAssistantMention(mention aula.AssistantMention) error
kit.AddDashboardWidget(id, permission string, build func(context.Context, int) (*aula.DashboardWidget, error)) error
kit.DeclareDataScope(resource string, fields aula.DataScopeFields) error
kit.Settings() *aula.Settings
kit.Dictionaries() *aula.Dictionaries

// Assets, Menus, Dynamic Pages & Unified i18n
kit.Assets(filesystem fs.FS) error
kit.AssetRegistry() *moduleassets.Registry
kit.Menus() *aula.ModuleMenus
kit.AddDynamicPages(name string, build func(context.Context) ([]aula.DynamicPage, error))
kit.Locales() []string
kit.LocaleLabel(locale string) string
kit.Locale(acceptLanguage string) string
kit.DefaultLocale() string
kit.SetDefaultLocale(locale string)
kit.AddLangSource(sources ...route.LangSource)
kit.OnLoadLanguages(loader func(context.Context) error)
kit.T(ctx context.Context, key string, params ...core.Map) string
kit.Translate(locale, key string, params ...core.Map) string
kit.Translator(ctx *route.Context) func(key, fallback string) string
aula.WithLocale(ctx context.Context, locale string) context.Context
aula.LocaleFromContext(ctx context.Context) string
// Route-level auto-i18n (?lang -> X-Lang -> AddLangSource -> lang cookie -> Accept-Language -> DefaultLocale):
// ctx.Lang(), ctx.T("module.key", core.Map{...}), ctx.Error(http.StatusUnauthorized, "module.err.invalidCredentials")
kit.AuditI18n(ctx context.Context, opts aula.I18nAuditOptions) (aula.I18nAuditReport, error) // CLI: go run . i18n:audit
```

## 3. Registered / Subscribed Options Pattern (Static/Plugin Lists)

```go
type OptionItem struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

tr := kit.Translator(ctx)
items := make([]OptionItem, 0, len(registered))
for _, item := range registered {
	items = append(items, OptionItem{
		Value: item.Code,
		Label: tr(item.LabelKey, item.Label),
	})
}
return ctx.JSON(items)
```

## 4. Async Searchable `/options` + `ids` Echo Pattern (Relational Selectors)

Expose a searchable options endpoint for every foreign-key target (`members`, `plans`, `categories`, etc.) so Admin forms use `Select`/`MultiSelect` (`source` + `searchField` + `filterable: true`) instead of manual `Input`:

```go
// GET /api/admin/<module>/<resource>/options?keyword=...&page=1&pageSize=20&ids=1,2
// Supports: (1) keyword search, (2) pagination, (3) ids batch echo for editing existing values.
kit.Admin().Get("/members/options", func(ctx *route.Context) error {
	kw := strings.TrimSpace(ctx.Query("keyword"))
	ids := parseUint64List(ctx.Query("ids")) // echo pre-selected IDs when editing
	page, pageSize := parsePage(ctx, 1, 20, 100)

	q := kit.DB().Use[model.Member]()
	if len(ids) > 0 {
		q = q.Where(oro.Field("ID").In(ids))
	} else if kw != "" {
		q = q.Where(oro.Or(
			oro.Field("Nickname").Like("%"+kw+"%"),
			oro.Field("Email").Like("%"+kw+"%"),
		))
	}
	rows, total, err := q.OrderBy("ID", oro.Desc).Paginate(ctx.Context(), page, pageSize)
	if err != nil {
		return err
	}
	data := make([]map[string]any, 0, len(rows))
	for _, m := range rows {
		data = append(data, map[string]any{
			"id":          m.ID,
			"label":       m.DisplayName(),
			"description": m.Email,
			"avatar":      m.Avatar,
		})
	}
	return ctx.JSON(map[string]any{"data": data, "total": total})
}).Summary("Search member options").SkipPermission()
```

## 5. Oro Relation Preload, Default Sort & 422 Field Errors

```go
// List with Oro HasOne/BelongsTo preload (never N+1, never return bare *_id for display):
rows, total, err := kit.DB().Use[model.Order]().
	With("Member", "Plan").
	OrderBy("ID", oro.Desc). // standard records: ID DESC; categories/menus: Sort ASC, ID ASC
	Paginate(ctx.Context(), page, pageSize)

// Unbound relation rows MUST return "" (never "-") so LumiTable renders "—" cleanly:
// owner_name: "", owner_avatar: "", owner_sub: ""

// Return 422 field errors so Lumi submitForm highlights exact FormField controls:
if strings.TrimSpace(in.Name) == "" {
	return aula.FieldErrors("Validation failed", map[string]string{
		"name": tr("orders.error.nameRequired", "Name is required"),
	})
}
```

## 6. Mandatory Module Contract Test (`admin/pages_test.go`)

```go
func TestModulePages(t *testing.T) {
	kit := aulatest.NewKit(t)
	aulatest.CheckModule(t, "..", moduleAssets, []string{"en-US", "zh-CN"}, aulatest.Options{
		Module: "orders",
		Kit:    kit,
	})
}
```
