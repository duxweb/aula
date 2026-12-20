---
name: aula
description: Build, extend, or review Aula modular Go applications and modules (github.com/duxweb/aula, aula-modules, aula-starter). Use when scaffolding modules, wiring Kit routes/permissions/menus/i18n, running aula CLI or aulatest.CheckModule, or navigating the full Aula stack (Runa + Oro + Lumi).
---

# Aula — Modular Go Application Platform

Aula (`github.com/duxweb/aula`, Go 1.27+) composes **Runa** (microkernel HTTP/queue/capabilities), **Oro** (generic Go ORM), and **Lumi** (zero-build embedded JSON/JS admin shell) into modular Go applications.

## 1. Companion Skills in This Chain

Install the full chain via `npx skills add duxweb/aula`. Route specialized work to the matching skill:

| Task | Skill |
| :--- | :--- |
| Module architecture, file organization, `Kit` APIs, backend contracts, `aula` CLI, `aulatest` | **`aula`** (this skill) |
| Aula Admin UI scenario → component selection, layouts, overlays, visual/i18n rules | **`aula-ui`** |
| Framework-agnostic Lumi JSON Specs (`$state`/`Query`/`submitForm`), Catalog, `lumi-check` | **`lumi`** |
| Database models, generic queries, relations, pagination, streaming, transactions, encryption | **`oro`** |
| HTTP router, middleware, CRUD, crypt, queues, schedules, auth/RBAC, AI, capability drivers | **`runa`** |

> **Never Reinvent — Use Built-In APIs First**: Always use `Kit`, Runa, Oro, and Lumi built-ins (`kit.Crypt()`, `kit.Cache()`, `kit.Queues()`, `kit.Tasks()`, `kit.Schedules()`, `kit.Storage()`, `kit.Events()`, `kit.Stats()`, `kit.Auth()`, `kit.Tools()`, `kit.Translator(ctx)`, `kit.Locales()`, `aula.FieldErrors(...)`) instead of hand-rolling custom wrappers or `.key` files. Check **`references/kit-api.md`** for verified signatures and copy-paste backend patterns.

## 2. Standardized Module Structure & File Organization

Publish independent modules with their own `go.mod`. Application modules can share a parent `go.mod`. Run `aulatest.InspectStructure` at each module directory.

```text
<module>/
├── module.go                  # Module struct + Register(ctx, kit) / Boot(ctx, kit) wiring ONLY
├── assets.go                  # //go:embed all:pages all:locales (and optional settings/ext/views)
├── admin/                     # Admin HTTP controllers + tests
│   ├── <resource>.go          # One file per resource (list/show/create/update/delete/options)
│   └── pages_test.go          # Mandatory aulatest.CheckModule contract test
├── api/                       # Public/client API controllers (kit.API())
├── web/                       # Public SSR / webhook / static controllers (kit.Web())
├── contract/                  # Cross-module interfaces & DTOs (zero dependency on own module)
├── event/                     # Typed request handlers, listeners and registration hooks
├── internal/
│   ├── model/<entity>.go      # Oro models (one entity/aggregate per file)
│   ├── service/<domain>.go    # Pure business logic (NO runa/route imports)
│   ├── seed/                  # Idempotent initial seed data
│   └── upgrade/               # Versioned schema/data migrations
├── pages/                     # Lumi Admin pages
│   ├── <resource>.json        # Primary ListPage / SettingsPage / DashboardPage
│   ├── <resource>-form.json   # Create/Edit FormPage (modal or drawer)
│   ├── <resource>-<act>.json  # Action drawer/modal (e.g. members-adjust.json)
│   └── <custom>.js            # JS escape hatch ONLY when JSON cannot express it
├── settings/<section>.json    # Optional settings fragments
├── ext/index.js               # Optional JS extension (custom Lumi components/actions/drawers)
└── locales/                   # en-US.json & zh-CN.json (100% key parity)
```

- **Structure checks in `aulatest.InspectStructure`**:
  1. `module_root`: Only `module.go` and `assets.go` may sit at the module root.
  2. `service_transport`: `internal/service/` MUST NOT import `github.com/duxweb/runa/route`.
  3. `controller_root_import`: `admin/` and `api/` MUST NOT import the module root package (receive `*aula.Kit` / services via constructor).
  4. `contract_dependency`: `contract/` MUST NOT import its own module or subpackages.
- **No handler logic in `module.go`**: Keep `module.go` strictly for wiring (`kit.Assets`, models, services, `admin.Register`, `api.Register`, menus, events, scheduled tasks, queues, tools).

### Decide where reuse belongs

- Use `app.Run(ctx)` at process entry and leave signal handling for the built-in server to Runa. Use `Execute` when the embedding program owns cancellation. For named time zones in a minimal Linux application, import `time/tzdata` in the main package or ship the required zone files. Test a compiled release with no repository, local workspace or host configuration mounted.
- Reuse `orostore.Database(ctx, kit.DB())` in CRUD hooks. Check references and authorization against the primary in the active transaction. Test with one open connection and a lagging replica. Publish invalidations after commit and test rollback.
- Keep `[system] local_auth_cache` disabled with multiple processes or external writers. Verify a login on one replica, reads on another and immediate revocation across both. An in-process event reaches only its own process.

- Trace the existing Kit, Runa, Oro and Lumi methods before extracting anything. When the capability exists, migrate the caller and update the example that led to duplication. Add a public method only when independent callers share the same semantics and failure handling.
- Keep transport-independent concurrency, locks and rate drivers in Runa. Keep dialects, query composition and transaction state in Oro. Put browser behavior in Lumi. Aula owns the integration between these libraries and the HTTP, module and asset contracts.
- Official module capabilities live in their public packages. Import `github.com/duxweb/aula-modules/system/files` for storage settings and file handling. Keep plan entitlements, account keys, billing policy, service-specific fallbacks, and CLI flag precedence in the consuming project.
- For multi-repository work inspect `go env GOWORK` and `go list -m -json all`. Check actual module directories, including nested Runa modules. Run the consumer with the local workspace. Verify pinned versions separately with `GOWORK=off` before release. Match each official module version in `aula.modules.json` to its own `go.mod` requirement. From the Aula checkout run `scripts/check-application.sh ../my-app --metadata-only` to catch stale entries before building.
- See [backend recipes](references/kit-api.md#reuse-checklist) for page conversion, concurrency, transaction events, settings and files.

### Module interaction

- Put public event names, DTOs and typed request contracts in the owning module's `contract/`. Wire listeners and handlers in `event/`. Keep role checks in the authorized controller and project only the fields callers need. Avoid importing peer implementations, reading their tables or reaching into their service registry.
- Use `aula.Handle` and `aula.Request` for a single answer, synchronous hooks for vetoes, `kit.Events().OnSource` for executable extensions, and `kit.EmitAfterCommit` for notifications. See [event and worker decisions](references/kit-api.md#event-and-worker-decisions).
- Each reusable module must document its callable operations, extension points and lifecycle events for downstream modules. Define queries and commands with `aula.RequestOf` and register their handlers, not just event constants or private service methods. Callers use `aula.Request` in process, not HTTP loopbacks. Distinguish handlers the module provides from policy hooks the host implements. Dependencies point from the product to the shared module, never back to the product.
- Keep balance adjustments, subscription grants and similar mutations behind typed domain commands. Require validated inputs, stable business idempotency keys, conflict detection, audit records and transaction-safe side effects. Reuse the owning service's invariants; never simulate a payment or update another module's tables. Internal calls do not grant permission to expose a new HTTP route or AI tool.
- Test a separate host using only public contracts, including missing optional handlers, failure, rollback and replay. For changing a shared helper check its consumers in the same workspace. Add a regression test to the layer owning the failure.

## 3. Core Backend Contracts

- **Three Route Groups & OpenAPI Domain Isolation**:
  - **`kit.Admin()`** (`/api/admin`): Admin auth + RBAC + Admin OpenAPI (`aula.OpenAPIConfig()`). Every admin route MUST declare `.Summary(...)` and `.Schema(route.TypedSchema[In, Out]())` — NEVER declare empty `struct{}` for routes that read JSON body, `{id}` path params, or query params (always use typed structs with `param`/`query`/`json` + `desc` tags and document valid enum IDs in `.Summary(...)` so `admin.api.list(include_schema=true)` feeds accurate schemas to the AI assistant). Custom non-CRUD actions MUST declare `.Meta("labelKey", "<module>.action.<name>")`; mark high-impact writes (financial adjustments/refunds/withdrawals, credit adjustments, redeem-code generation, role/admin changes, system/module settings) with `.Meta(aula.AdminAPIRequireApproval, true)`. Restrict `.SkipPermission()` strictly to side-effect-free dictionaries/options — any helper doing outbound HTTP (SSRF), member PII lookup, global stats, or role queries MUST enforce `aula.Allowed(kit, ctx, ...)` inside the handler.
  - **`kit.API()`** (`/api`): Public/client APIs with HMAC-SHA256 app auth (`X-App-Key`/`Timestamp`/`Nonce`/`Signature`), RPM rate limiting, CORS, and `aula.APIOpenAPIConfig()`. `kit.APIRoutes()` auto-discovers authenticated `/api` routes for Admin `TreeSelect`; use `aula.APIAppFrom(ctx)` and `aula.SkipAPIAuth(r)` (webhooks). Prefer **`route.Get`/`Post`/`Put`/`Patch`/`Delete[In, Out]`** (automatic `ctx.Input[In]()` bind + `Validate(v *validate.Validator)` HTTP 422 validation + OpenAPI 3.1 schema) over manual `ctx.Bind(&in)` boilerplate.
  - **Standard `/api` Pagination & Common Filtering**:
    - Standard list/show/CRUD `/api` endpoints: use **`aula.APIResource[Model](kit, group, name, path)`** (`.Actions(...)`, `.Page(20, 100)` / `.Scroll(20, 100)`, `.Search(...)`, `.Filters(filter.*)`, `.DateRange("created_at", "CreatedAt")`, `.Sort(...)`, `.Owner(field, resolver)`) — no admin menus/RBAC, automatic SQL pagination and OpenAPI 3.1 query params.
    - Custom/aggregated `/api` list endpoints: embed **`aula.PageQuery`** (`page`, `pageSize <= 100`, `keyword`, `sort`, `created_at[gte/lte]`) into the typed input struct and return **`*aula.PageResult[T]`** via **`aula.QueryOf(q, in.PageQuery).Eq(...).In(...).Search(...).DateRange(...).AllowedSorts(...).Paginate(ctx)`** (or `.SimplePaginate(ctx)`) — never hand-roll `parseAPIPageParams`.
- **Root-Cause Fixes Over Caller Patches**: When hitting a bug, leak, or missing capability, fix it at the root (core framework, Oro ORM, shared helper, or UI component) instead of scattering workarounds, redundant null-check wrappers, or dialect patches across callers.
- **Automatic Request Locale & Unified i18n**: Aula wires Runa's `routes.Lang` (`?lang=` → `X-Lang` → `kit.AddLangSource` → `lang` cookie → `Accept-Language` → `kit.DefaultLocale()`) and `routes.Translator` backed by module `locales/*.json` + runtime overrides (`kit.OnLoadLanguages`), injecting the negotiated locale into `ctx.Context()` (`aula.LocaleFromContext(ctx)`). Route handlers use `ctx.Lang()`, `ctx.T(key, params)`, and **`ctx.Error(status, "<module>.err.<name>", params)`** (auto-translated — NEVER return raw English debug strings, bare `err.Error()`, or double-wrap `kit.Translator(ctx)` inside `ctx.Error`); service/queue/job code uses **`kit.T(ctx, key, params...)`** or **`kit.Translate(locale, key, params...)`** (NEVER call `AssetRegistry().Translate(...)` directly in services). Use `kit.RequestLocale(ctx)` for a matched locale, preserving route overrides and the default fallback, and do not add nil-check wrappers around `kit.Translator(ctx)` (always non-nil). Audit global coverage and Go handlers via **`go run . i18n:audit [--locale zh-CN] [--module <name>] [--json] [--strict]`**.
  - **`kit.Web()`** (`/`): Public web/SSR routes (defaults to `.SkipDoc()`).
  - **Isolation**: NEVER register routes directly on `kit.RouteRegistry().Group(...)` without `.Doc("<domain>")` or `.SkipDoc()`, or they leak into every OpenAPI doc. Protect docs via `openapi.BasicAuth` / `config/app.toml` `[openapi]`.
- **List Pagination, Standardized CRUD, Lean List Payloads, Default Sorting & 422 Validation**:
  - Honor Lumi's DataProvider query contract: `page`, `pageSize`, `sort` (comma-separated, leading `-` = `DESC`, e.g. `sort=-id`), `keyword`, filter params, and `ids` (for `getMany` batch echo). **Standardize standard admin resources on `crud` + `crud/orostore`** (`TransformMap(..., crud.ListAction)`, `.Select(...)`, `filter.*`, `aula.Resource(...)`) instead of hand-rolling boilerplate CRUD handlers.
  - **SQL-only pagination & lean list fields (mandatory everywhere)**: Across ALL list paths—`crud/orostore`, custom admin/public HTTP `.List(...)` handlers, AND internal/contract RPC list methods (e.g. `ListMembers`)—**NEVER** pull unbounded tables via `.Get()` and slice in Go memory (`paginate(rows, qp)`). Always filter (`oro.Field(...).ContainsFold(kw)`), count, and paginate in SQL (`Count` + `Limit`/`Offset` / `SimplePaginate` / `CursorPaginate`), cap **`pageSize <= 100`**, and **NEVER** serialize large `Text()`/JSON blobs (prompts, instructions, skills arrays, release notes, raw request/response bodies) in list responses — exclude them at SQL level via `.Select(...)` (or Oro `.Hidden()`) and return full payloads only on `Show` (`GET /{id}`).
  - **Default sort**: Standard business records/logs/orders/users MUST default to **`id DESC`** (newest first); categories, menus, departments, dictionaries, and ordered collections MUST default to **ascending** (`sort ASC, id ASC`, or `id ASC`).
  - **Field errors**: Return `aula.FieldErrors("Invalid input", map[string]string{"field": "reason"})` (HTTP 422) so Lumi `submitForm` highlights exact `FormField` errors automatically.
- **Relational Data Contract (Forms & Lists)**:
  - **Forms**: NEVER require typing raw foreign-key IDs (`*_id`). Expose a searchable async `/options` (or list) endpoint supporting `keyword`, `page`/`pageSize`, and `ids` batch echo so UI binds `Select`/`MultiSelect` (`source` + `filterable: true`), `RecordPicker`, or `TreeSelect`/`Cascader`.
  - **Lists**: NEVER expose bare foreign-key IDs in list tables. Preload relations via Oro `HasOne`/`BelongsTo` (`.With(...)`) or batched `IN`/contract lookup (never N+1) and return display fields for `kind: "entity"` (unbound rows return `""`, never `"-"`).
- **Registered Options & Dynamic Flat Configs**:
  - Every type identifier exposed in Admin needs a localized name. Register the stable code, a namespaced `LabelKey` and a human-readable English `Label` together, including event and plugin registrations (account and asset types, owner types, business kinds, drivers, providers, channels and handlers). The registering module owns the `en-US` and `zh-CN` translations; a shared module must not hard-code downstream types. If the contract lacks name metadata, extend it compatibly rather than maintaining a second UI dictionary.
  - Resolve names per request with `kit.Translator(ctx)`, never at startup. Return localized `{ value, label }` options and matching display fields on list/detail rows (for example `asset_code` plus `asset_label`). Preserve codes in storage, API values, filters and submissions. Never expose a code or translation key as a name. Fall back to the registered English name, then a localized unknown-type label for missing or retired registrations.
  - Verify both locales with a downstream registration and an unregistered historical value. Check that options, list rows and details agree and that changing locale never changes the submitted identifier.
  - For dynamic flat/parallel configs (headers, params, metadata) or driver schemas, exchange structured arrays (`[]KeyValueItem` ↔ JSON column) or field-schema metadata for `Repeater` / `SchemaFields` — NEVER ask admins to edit raw JSON.
- **Oro Models, Soft-Delete, Plaintext Keys & `kit.Crypt()`**:
  - Embed `oro.Model`, define schema in `Define(s *oro.SchemaBuilder)`, mark password hashes `.Hidden()`. Account subjects embed `softdelete.SoftDeleteFields` (anonymizing unique keys on deactivation, resolving historical financial/order owners via `.WithDeleted()`), and cross-module cleanup uses `EventAccountBeforeDelete` / `EventAccountDeleted` without ever cascade-deleting financial ledgers/orders.
  - **NO unsolicited key encryption & AI-boundary redaction**: Except user login passwords (bcrypt/argon2), NEVER encrypt or one-way-hash API keys, channel secrets, or tokens unless explicitly requested — keep them plaintext in DB behind RBAC so human Admin UI can view/copy/edit them. Secrets are automatically redacted at the AI boundary (`admin.api.*` responses & `ai_tool_audits`) via `aula.RedactSensitiveJSON` (`aula.RedactedSentinel = "[REDACTED]"`). Any `Update*` handler accepting plaintext keys or channel JSON configs MUST skip `aula.RedactedSentinel` or merge via `aula.MergePreservingRedactedConfig(existingJSON, incomingJSON)` so AI edits to non-secret fields never overwrite stored credentials. When encryption/HMAC/JWT key derivation is explicitly needed, use `kit.Crypt()` (never custom `.key` files).
- **Unified Module Settings (`kit.AddSettingsSection`) & 2nd-Level Menu Grouping**:
  - **Text-only settings labels**. NEVER add icons to settings form titles, field labels or toggle names. Omit `icon` from SettingsForm, LumiSettingsRow and LumiToggleRow. Align each label with its description. Section navigation and action buttons may use icons.
  - **Settings descriptions are required**. NEVER leave a setting without localized help. Give each section and card a description and every field, switch, upload or repeater a visible help line explaining its effect, limit or fallback. Aim for one line at normal desktop width in every locale. Allow wrapping on narrow screens and never truncate guidance.
  - **No terminal punctuation in UI copy**. NEVER end interface text with sentence punctuation or an ellipsis, including headings, labels, descriptions, hints, placeholders, button text and feedback. Apply this to all locales and fallbacks. Preserve punctuation inside text, technical values and user content.
  - **No idle settings footer**. Default to automatic saving on selection or on blur or Enter for text. NEVER show a permanent saved status, separator or empty footer. Show manual actions only for pending changes that require confirmation. Keep validation and failure feedback visible. Keep settings navigation dimensions stable when opening or switching sections.
  - **Never replace an existing component without an explicit user request.** Check the project components and Lumi Catalog before writing UI. If an existing component supports the task, use it directly with its documented props, slots, variants and theme tokens. Do not recreate it in HTML, JSX or page CSS, or override its internals to imitate another version. A design reference or a general request to improve styling does not authorize a custom replacement. If a capability is missing, reuse the supported parts and implement only the missing behavior.
  - **No manual refresh buttons by default**. NEVER add a manual refresh button to any page or component unless the user explicitly requests one. This includes text and icon-only buttons in JSON and JS/TS. Reload data on filter changes and after mutations, and use visibility-aware polling where needed.
  - NEVER register standalone `kit.Pages()` routes or sidebar `kit.Menus()` for single-form module settings. Embed `all:settings` in `assets.go`, register `settings/<module>.json` into System Settings via `kit.AddSettingsSection(aula.SettingsSection{...})`, and expose `GET`/`PUT /{module}/settings/{id}` with typed `param:"id"` documentation. `PUT /{module}/settings/{id}` MUST validate known section `{id}` (return HTTP 400 on unknown ID, never fall through) and merge incoming JSON keys over the current settings view so partial updates never zero out omitted fields.
  - **Module rail labels** — Prefer a two-character Chinese name for each top-level function. Use three or four characters only when a shorter label loses essential meaning. Never exceed four Chinese characters. Keep full descriptions in the secondary menu or page heading. Use `<directory-alias>.rail` for top-level directories and `<route-name>.rail` for top-level pages in both `en-US.json` and `zh-CN.json`.
  - **2nd-Level Sidebar Menu Grouping (mandatory for >= 5 items)**: When a top-level module menu has 5 or more entries, NEVER pile them into one flat list. Organize them by functional domain into 2–4 semantic 2nd-level subgroups via `menu.Dir("<module>", ...).Children(menu.Dir("<module>.<group>", ...).LabelKey("<module>.group.<group>").Sort(...), ...)` (2–4 items per group, e.g. `accounts` / `service` / `security`, mirroring `system` and `ai`), and point each `menu.Preset(...)` at its subgroup alias via `.Parent("<module>.<group>")`.
- **Unified Schedules, Queues, Stats, Tools & Access Logs**:
  - Define one `aula.ScheduledTask`. Call `kit.AddScheduledTask(spec, handler)` in Register and `kit.EnsureScheduledJob(ctx, spec)` in Boot when a default schedule is needed. Preserve existing job keys via `DefaultJobKey`. Use `UpsertScheduledJob` for multiple jobs or custom settings.
  - Reconcile managed schedules by a stable key. Preserve disabled schedules and pending occurrences. In multi-instance jobs, claim each due occurrence atomically before dispatch, keep external effects outside retryable transactions, and make handlers idempotent. Test two independent registries against one database, including rollback, stale callbacks, and manual runs.
  - Call `kit.AddWorkerQueue(queueDef, workerDef)` for a dedicated pair with implicit bindings. Use separate `AddQueueWorker` and `AddQueue` for shared groups. Propagate registration errors. Keep retry policy in one place. Use the scheduler for business recurrence and leave queue selection to it. Reserve host timers for lifecycle work such as lease renewal and buffer flushing.
  - Runa counts deliveries from one and `MaxAttempt` counts retries. Test the final retry, timeout, panic, redelivery and late completion. Keep observer writes bounded and prevent old attempts from replacing newer history.
  - For an administrator tool with several actions, declare its base permission and check any additional action with `kit.AdminAllowed(ctx, permission)`. Respect both delegated grants and the current administrator. Check `AIAllowed` for saved jobs as well as new ones.
  - Analytics: `kit.Stats()` with orthogonal `Dims` (`total`, `app`, `route`, `target`, `region`, `device`).
  - AI Agent tools: expose safe domain actions via `kit.Tools()` and context providers via `kit.AddAssistantMention(...)`.
  - Access log static skip: Aula skips `GET`/`HEAD` on `/admin/lumi/`, `/admin/assets/`, `/admin/ext/`, `/admin/i18n/`, `/admin/uploads/`, `/public/`, `/assets/`, `/static/`, `/uploads/`, `/favicon.*`, `/robots.txt` automatically; add custom paths at app entry via `aula.WithAccessLogSkipPaths(...)` / `app.AccessLogSkipPaths(...)` or inside modules via `kit.AccessLogSkipPaths(...)`.
- **Production Safety: Bounded Caches, Locks, Uploads & Streaming HTTP**:
  - **Bounded caches (no OOM maps)**: Prefer `kit.Cache()` / `aula.NewCache` (return early on hit — never double-write a local map). Any fallback/in-process map or rate-limit bucket MUST enforce a hard entry cap + expired-entry sweep, and NEVER key unbounded maps on untrusted input (random app keys, unknown locales, raw headers, minute-suffixed timestamps).
  - **Locks, CLI concurrency & transactional re-reads**: Always wrap locked DB transactions in a closure using `defer mu.Unlock()` (releasing before post-commit event emission) so panics cannot deadlock the process; always re-read mutable financial/quota/order rows inside the locked transaction. Embedded exclusive-lock engines (e.g. Bleve/bbolt) MUST lazy-open with short lock timeouts and skip background sync on lock timeout during `Boot`, so CLI commands (`i18n:audit`, `db:sync`) never hang while the server is running.
  - **Multipart cleanup**: Immediately after `r.FormFile(...)`, add `if r.MultipartForm != nil { defer r.MultipartForm.RemoveAll() }`.
  - **Streaming HTTP proxies**: Never set whole-body `http.Client.Timeout` on clients serving SSE/long streams; use `Transport.ResponseHeaderTimeout` and apply per-provider `context.WithTimeout` on non-streaming calls.
- **Frontend Customization & Custom Components**: Auto-discovered host drop-in at `<project-root>/public/admin/ext/index.{js,css}` (zero `modules.gen.go` edits; or `FrontendConfig.Modules` / `Styles` / `//go:embed` in `FrontendConfig.Public`), host per-page override at `public/admin/assets/<module>/pages/<file>.json`, module-embedded `<module>/ext/index.js` via `kit.Assets` (validate custom components via `aulatest.Options{Catalog: "..."}`), or full self-compiled base via `FrontendConfig.Base` / `AULA_FRONTEND_DIR` / `AULA_FRONTEND_URL`. See **`aula-ui`** (`references/patterns.md` §8) for JS/Vite recipes.
- **Unified i18n, Global English-First Code & Docs/Skills Sync**:
  - **Global English-first code standard**: All Go/JS source code, comments, built-in AI system prompts, assistant presets, tool names/descriptions, error messages, and test names/fixtures MUST be written in English. Non-English UI strings belong strictly in locale files (`locales/<locale>.json`, e.g. `locales/zh-CN.json`) or localized docs (`*.zh-CN.md`, `docs/.../zh-cn/`).
  - Register assets via `kit.Assets(assetsFS)`, maintain 100% `en-US.json` / `zh-CN.json` parity, read locales via `kit.Locales()` / `kit.Translator(ctx)`. AI tool display names in the admin chat timeline resolve via `lumi.agent.tool.<toolName>` (and auto-synthesize from `ToolMeta.LabelKey` / `ToolMeta.Label` in `/admin/i18n/<locale>`). Keep `README*.md`, `docs/`, and `.agents/skills/` in sync when public contracts change.

### Mandatory CSS token policy (takes precedence over styling examples)

- Before styling, inspect the existing Lumi components, their variants and the shipped theme definitions. Use the shared component first. For remaining styles, use existing semantic CSS variables or approved utilities backed by those tokens. This applies to CSS, inline styles, JS/TS, JSON specs and previews.
- Use tokens for foregrounds, backgrounds, borders (color and width), radii, typography, spacing, control sizes and elevation. Panel shadows must use `var(--lumi-shadow-panel)`. Use semantic hover, active, selected, disabled and focus states. Light and dark modes must follow the theme automatically.
- Never hard-code visual values in a page, including HEX/RGB/HSL/OKLCH colors, arbitrary utility values or literal `var()` fallbacks. Do not redefine shared tokens, invent local substitutes or override component internals. If a semantic token is missing, add it at the shared theme layer for both modes or report the gap when outside scope.
- Only necessary structural dimensions without an existing equivalent, such as a breakpoint or reading width, may use documented literals. Measured acceptance thresholds are not styling overrides. Review the style diff for hard-coded values, verify referenced tokens exist in the shipped build and check computed styles in both themes before sign-off.

### Existing installations and visual checks

- Check the existing service owner, listener, installation root and install marker before running anything. Reuse the configured address, installation and database configuration without printing secrets. Do not start a second backend, change ports, reinstall, reset data or stop another process for a preview. If embedded assets changed, rebuild first and replace only an authorized, owned instance on the same address. Verify served assets match the intended build.
- Use isolated fixtures and the production components for UI checks. Do not read real conversations, bypass authentication, write live records or create search logs. Apply the `aula-ui` screenshot and interaction checks. For read-only history, enforce permissions server-side and expose no mutation paths through the viewer.

### Cross-repository release checks

- Only publish when authorized. Check the upstream branch and existing tags, inspect staged paths and include required new sources and tests. Exclude local configuration changes, databases, secrets and design or QA artifacts. Keep shared skills identical across repositories. Do not move published tags.
- Release in dependency order: Lumi packages, Aula with the published Admin build, provider modules before their consumers, then Starter. Verify each upstream release before tagging its dependents. A root tag does not replace Go submodule tags such as `knowledge/vX.Y.Z`.
- Check package peer ranges and generated docs. Download exact published npm packages, verify `dist.integrity`, sync the complete Admin asset tree with `scripts/update-base.sh` and align the `aulatest` catalog version. Compare shipped files including lazy chunks, licenses and version metadata. Test without local frontend overrides. A registry delay is not proof of failure: check the workflow and registry before taking further action; do not blindly republish.
- Resolve published Go dependencies with `GOWORK=off`, without local replacements. Verify `go.mod`, `go.sum` and `aula.modules.json` agree, run `go mod verify` and `go mod tidy -diff`, then test and build with `-mod=readonly`. Check `go version -m` on the resulting binary, remote tag targets, release status and CI for the exact commits. Report pending or failed checks separately from successful publication.

## 4. `aula` CLI & Mandatory Verification Gate

```sh
aula gen module <name>                        # Scaffold a compliant Aula module
aula module list | add | remove | eject       # Manage modules
aula plugin keygen | build <dir>              # Sign & build plugin packages
```

Before finishing any module or core change:
1. Ensure `admin/pages_test.go` runs `aulatest.CheckModule(t, "..", assets, locales, aulatest.Options{Module: ..., Kit: kit})` (checks structure, permissions, page JSON contracts, `lumi-check` Catalog schema, and i18n keys).
2. Run:
   ```sh
   gofmt -l . && go vet ./... && go test -race -count=1 ./...
   ```
3. For any modified JS page: `node --check pages/<file>.js`.
4. When changing i18n keys or API/admin error handlers in a host app: `go run . i18n:audit --strict`.
