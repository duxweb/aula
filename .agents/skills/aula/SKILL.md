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

Every Aula module is its own Go module with strict boundaries enforced by `aulatest.InspectStructure`:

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
├── event/                     # Event names, payloads & listener registration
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

- **Four hard structure rules (`aulatest.InspectStructure`)**:
  1. `module_root`: Only `module.go` and `assets.go` may sit at the module root.
  2. `service_transport`: `internal/service/` MUST NOT import `github.com/duxweb/runa/route`.
  3. `controller_root_import`: `admin/` and `api/` MUST NOT import the module root package (receive `*aula.Kit` / services via constructor).
  4. `contract_dependency`: `contract/` MUST NOT import its own module or subpackages.
- **No handler logic in `module.go`**: Keep `module.go` strictly for wiring (`kit.Assets`, models, services, `admin.Register`, `api.Register`, menus, events, scheduled tasks, queues, tools).

## 3. Core Backend Contracts

- **Three Route Groups & OpenAPI Domain Isolation**:
  - **`kit.Admin()`** (`/api/admin`): Admin auth + RBAC + Admin OpenAPI (`aula.OpenAPIConfig()`). Every admin route MUST declare `.Summary(...)` and `.Schema(route.TypedSchema[In, Out]())`; custom non-CRUD actions MUST declare `.Meta("labelKey", "<module>.action.<name>")` (or `.SkipPermission()` for helper lookups like `/options` or `/routes`).
  - **`kit.API()`** (`/api`): Public/client APIs with HMAC-SHA256 app auth (`X-App-Key`/`Timestamp`/`Nonce`/`Signature`), RPM rate limiting, CORS, and `aula.APIOpenAPIConfig()`. `kit.APIRoutes()` auto-discovers authenticated `/api` routes for Admin `TreeSelect`; use `aula.APIAppFrom(ctx)` and `aula.SkipAPIAuth(r)` (webhooks).
  - **`kit.Web()`** (`/`): Public web/SSR routes (defaults to `.SkipDoc()`).
  - **Isolation**: NEVER register routes directly on `kit.RouteRegistry().Group(...)` without `.Doc("<domain>")` or `.SkipDoc()`, or they leak into every OpenAPI doc. Protect docs via `openapi.BasicAuth` / `config/app.toml` `[openapi]`.
- **List Pagination, Default Sorting & 422 Validation**:
  - Honor Lumi's DataProvider query contract: `page`, `pageSize`, `sort` (comma-separated, leading `-` = `DESC`, e.g. `sort=-id`), `keyword`, filter params, and `ids` (for `getMany` batch echo). Prefer `crud` + `crud/orostore` for standard CRUD.
  - **Default sort**: Standard business records/logs/orders/users MUST default to **`id DESC`** (newest first); categories, menus, departments, dictionaries, and ordered collections MUST default to **ascending** (`sort ASC, id ASC`, or `id ASC`).
  - **Field errors**: Return `aula.FieldErrors("Invalid input", map[string]string{"field": "reason"})` (HTTP 422) so Lumi `submitForm` highlights exact `FormField` errors automatically.
- **Relational Data Contract (Forms & Lists)**:
  - **Forms**: NEVER require typing raw foreign-key IDs (`*_id`). Expose a searchable async `/options` (or list) endpoint supporting `keyword`, `page`/`pageSize`, and `ids` batch echo so UI binds `Select`/`MultiSelect` (`source` + `filterable: true`), `RecordPicker`, or `TreeSelect`/`Cascader`.
  - **Lists**: NEVER expose bare foreign-key IDs in list tables. Preload relations via Oro `HasOne`/`BelongsTo` (`.With(...)`) or batched `IN`/contract lookup (never N+1) and return display fields for `kind: "entity"` (unbound rows return `""`, never `"-"`).
- **Registered Options & Dynamic Flat Configs**:
  - Every registered/plugin/event item (drivers, providers, channels, handlers) MUST carry `label`/`labelKey` and expose a localized `{ value, label }` options endpoint via `kit.Translator(ctx)`.
  - For dynamic flat/parallel configs (headers, params, metadata) or driver schemas, exchange structured arrays (`[]KeyValueItem` ↔ JSON column) or field-schema metadata for `Repeater` / `SchemaFields` — NEVER ask admins to edit raw JSON.
- **Oro Models, Plaintext Keys & `kit.Crypt()`**:
  - Embed `oro.Model`, define schema in `Define(s *oro.SchemaBuilder)`, mark password hashes `.Hidden()`.
  - **NO unsolicited key encryption**: Except user login passwords (bcrypt/argon2), NEVER encrypt or one-way-hash API keys, channel secrets, or tokens unless explicitly requested — keep them plaintext in DB behind RBAC. When encryption/HMAC/JWT key derivation is explicitly needed, use `kit.Crypt()` (never custom `.key` files).
- **Unified Module Settings (`kit.AddSettingsSection`)**: NEVER register standalone `kit.Pages()` routes or sidebar `kit.Menus()` for single-form module settings. Embed `all:settings` in `assets.go`, register `settings/<module>.json` into System Settings via `kit.AddSettingsSection(aula.SettingsSection{...})`, and expose `GET`/`PUT /{module}/settings/{id}`.
- **Unified Schedules, Queues, Stats, Tools & Access Logs**:
  - Periodic jobs: `kit.AddScheduledTask(...)` (in `Register`) + `kit.UpsertScheduledJob(..., PreserveSchedule: true)` (in `Boot`). Async queues: `kit.AddQueueWorker(...)` + `kit.AddQueue(...)`. Do NOT register custom `kit.Host(...)` ticker loops.
  - Analytics: `kit.Stats()` with orthogonal `Dims` (`total`, `app`, `route`, `target`, `region`, `device`).
  - AI Agent tools: expose safe domain actions via `kit.Tools()` and context providers via `kit.AddAssistantMention(...)`.
  - Access log static skip: Aula skips `GET`/`HEAD` on `/admin/lumi/`, `/admin/assets/`, `/admin/ext/`, `/admin/i18n/`, `/admin/uploads/`, `/public/`, `/assets/`, `/static/`, `/uploads/`, `/favicon.*`, `/robots.txt` automatically; add custom paths at app entry via `aula.WithAccessLogSkipPaths(...)` / `app.AccessLogSkipPaths(...)` or inside modules via `kit.AccessLogSkipPaths(...)`.
- **Frontend Customization & Custom Components**: Auto-discovered host drop-in at `<project-root>/public/admin/ext/index.{js,css}` (zero `modules.gen.go` edits; or `FrontendConfig.Modules` / `Styles` / `//go:embed` in `FrontendConfig.Public`), host per-page override at `public/admin/assets/<module>/pages/<file>.json`, module-embedded `<module>/ext/index.js` via `kit.Assets` (validate custom components via `aulatest.Options{Catalog: "..."}`), or full self-compiled base via `FrontendConfig.Base` / `AULA_FRONTEND_DIR` / `AULA_FRONTEND_URL`. See **`aula-ui`** (`references/patterns.md` §8) for JS/Vite recipes.
- **Unified i18n, Global English-First Code & Docs/Skills Sync**:
  - **Global English-first code standard**: All Go/JS source code, comments, built-in AI system prompts, assistant presets, tool names/descriptions, error messages, and test names/fixtures MUST be written in English. Non-English UI strings belong strictly in locale files (`locales/<locale>.json`, e.g. `locales/zh-CN.json`) or localized docs (`*.zh-CN.md`, `docs/.../zh-cn/`).
  - Register assets via `kit.Assets(assetsFS)`, maintain 100% `en-US.json` / `zh-CN.json` parity, read locales via `kit.Locales()` / `kit.Translator(ctx)`. AI tool display names in the admin chat timeline resolve via `lumi.agent.tool.<toolName>` (and auto-synthesize from `ToolMeta.LabelKey` / `ToolMeta.Label` in `/admin/i18n/<locale>`). Keep `README*.md`, `docs/`, and `.agents/skills/` in sync when public contracts change.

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
