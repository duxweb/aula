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
kit.AdminAllowed(ctx, permission) bool // checks the actor and any delegated tool scope
kit.Storage() *storage.Registry     // kit.Storage().Of("public")
kit.Cache() *cache.Registry         // kit.Cache().Of[T]("default")
kit.Locker() lock.Locker
kit.Events() *aula.Events
kit.Stats() *aula.Stats
kit.Tasks() *task.Registry
kit.Queues() *queue.Registry        // kit.AddWorkerQueue(queueDef, workerDef)
kit.Schedules() *schedule.Registry  // kit.AddScheduledTask(spec, handler), kit.EnsureScheduledJob(ctx, spec)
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

The registering module supplies the identifier and name metadata in the same event. For example, an account asset registration carries `Code: "loyalty_points"`, `LabelKey: "rewards.asset.points"` and `Label: "Loyalty points"`. The registering module ships that key in each locale. Do not translate once during boot or put product-specific codes in the receiving module.

Use the same request-scoped translation for option labels, list and detail display fields. Retain the original identifier for writes. When reading a historical row whose registration no longer exists, show a localized unknown-type label instead of the stored code.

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

## Reuse checklist

- For ordinary resources use `aula.Resource` or `aula.APIResource`. Select allowed actions explicitly. Use `Actions()` with no arguments to disable default operations when preserving custom handlers. Verify authorization, route names and JSON shape after migration.
- Bind typed `PageQuery` inputs or parse existing URL values via `aula.PageFromValues(values)`. Use `Checked()` before computing offsets, `QueryOf` for SQL filters and paging, and `aula.MapPage(page, convert)` to preserve metadata and order. `PaginateSlice` is for finite in-memory data. Use `ResolveCalendarWindow` for reporting windows and Oro for grouped SQL.
- Use `kit.RequestLocale(routeCtx)` for a resolved locale and `kit.Translator(routeCtx)` for labels. Keep query, header and cookie precedence consistent in dictionaries, menus, forms and access-controlled options. Read the public origin with `kit.PublicBaseURL(routeCtx)`. Configure `app.public_base_url` for stable external callbacks. Read the standard plugin verification settings with `aula.PluginConfigFromEnv(root)` and check the error before `aula.WithPlugins`. Use `setup.ReadDatabaseConfig(path)` and `aula.OpenDatabase(ctx, root, config)` in standalone commands.
- Reuse `kit.Rates().AllowMinute` for dynamic RPM. Give each service a shared Runa gate for in-flight work. Choose a key at the scope of the entitlement. Never share an unrelated workload's quota. Use `aula.NewCache[K,V](maxEntries, ttl).GetOrLoad` on a long-lived bounded cache for coalescing duplicate lookups in one process. Use `kit.Cache()` for managed cache drivers.
- Use `kit.EmitAfterCommit(ctx, name, payload)` with the active transaction context for notifications. It emits immediately outside a transaction. Keep veto hooks synchronous. For guaranteed delivery persist a message with the write and use an idempotent consumer.
- Declare `aula.SchemaFields` once per driver. Return `fields.Localized(kit.Translator(ctx))` and `fields.ConfigView(raw)`. Save via `fields.MergeConfig(existing, input, raw)`. Mark secrets with `Sensitive` or password type. Missing values, redaction markers and empty secret strings preserve secrets, explicit null clears them. List destination fields in the secret field’s `CredentialTargets` when changes must require replacing or clearing that credential. Start with an empty configuration on a driver change.
- Use `aula.FetchBytes(ctx, url, aula.FetchOptions{MaxBytes: limit, Attempts: 3})` for bounded GETs. The default client checks public destinations. An injected client owns that policy. Use `system/files.ResolvePublicS3`, `StreamUpload`, `InlineImage` and `ReadPublic` for official storage. Avoid duplicating system model definitions in application packages.

## Event and worker decisions

| Need | Implementation | Check |
|---|---|---|
| Same service across registration and boot | Construct once and pass the instance. For a registered exact type use `svc, ok := kit.RouteRegistry().LookupService[*service.Service]()`. Use `ctx.Service[T](name)` for named request dependencies. | Avoid copying the whole service map or constructing a second cache, worker or listener. Report an unavailable required service at boot. |
| Synchronous projection or command | Define `aula.RequestOf[Input, Output]("module.operation")` once. Register the owning service method with `aula.Handle`. Check registration and `aula.Request` errors. | Only an optional integration may fall back on `errors.Is(err, aula.ErrNoHandler)`. A failed query must stay distinguishable from a missing module. |
| Dynamic admin pages | Wire `kit.AddDynamicPages("module.pages", service.PublishedPages)` in `event/`. The service returns pages visible to the current viewer. Keep report and assistant collectors next to this registration. | Preserve stable listener names. Test the manifest for roles with and without access. Use one module-owned list of valid states for editor choices, write validation and report filters. Preserve each view's order and defaults. |
| Driver or callback registry | The owner calls `kit.DeclareSourceEvents(name)` in Register, even without listeners. Extensions use `kit.Events().OnSource(name, listener)`. Emit with a live registry at Boot. | Keep callbacks in process. Avoid empty listeners, JSON transport and queued callbacks. |
| Veto or validation | Use `kit.Events().On(name, listener, event.Isolate(false))` before the write and return the emit error. | Default Aula event listeners isolate errors. Test the rejection and storage failure paths. |
| Post-commit notification | Pass the transaction context to `kit.EmitAfterCommit`. Invalidate composed caches when any input changes. | A rollback emits nothing. Keep critical same-database writes in the transaction. For local extensions that must succeed together, use a separate synchronous source hook with the transaction context and propagate its error. Leave remote calls outside database locks. Use a transactional outbox when delivery must survive a crash. |
| Slow independent delivery | Register a serializable payload with `kit.Events().On(name, listener, event.ListenerName("module.delivery"), event.Queue(queue.DefaultQueue), event.Isolate(false))`. Configure a dispatcher and worker. | Verify retries and idempotency. Test that upstream failover can proceed before the worker runs. |
| Concurrent reads | Use `aula.NewLRUCache[K,V](capacity)` for bounded recency eviction, `NewCache` for TTL and `GetOrLoad` for coalescing. | Use the loader context and its own timeout. The last waiter cancels the load. Scope keys by tenant and permission. Avoid transaction-local results in shared caches. |

Before adding a helper, compare at least the callers' nil and zero semantics, ordering, cancellation, transaction boundaries and error handling. Keep application-specific formatting in a narrow shared application package. If a verified public method already fits, update its callers and guidance.
