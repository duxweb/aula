---
name: aula
description: Build, extend, or review Aula modular Go applications and modules (github.com/duxweb/aula, aula-modules, aula-starter). Use when scaffolding modules, wiring Kit routes/permissions/menus/i18n, running aula CLI or aulatest.CheckModule, or navigating the full Aula stack (Runa + Oro + Lumi).
---

# Aula — Modular Go Application Platform

Aula (`github.com/duxweb/aula`, Go 1.27+) composes **Runa** (microkernel HTTP/queue/capabilities), **Oro** (generic Go ORM), and **Lumi** (zero-build embedded JSON/JS admin shell) into modular Go applications.

## 1. Companion Skills in This Chain

Install the full chain in one command via `npx skills add duxweb/aula`. Route specialized work to the matching skill:

| Task | Skill |
| :--- | :--- |
| Module architecture, `Kit` wiring, permissions, menus, i18n, `aula` CLI, `aulatest` | **`aula`** (this skill) |
| Aula Admin UI layout, FilterBar, overlays, typography, components, JS module pages | **`aula-ui`** |
| Native json-render JSON Specs (`$state`/`Query`/`submitForm`), Catalog/Registry, `lumi-check` | **`lumi`** |
| Database models, generic queries, relations, pagination, streaming, transactions, encryption | **`oro`** |
| HTTP router, middleware, CRUD, crypt, queues, schedules, auth/RBAC, AI, capability drivers | **`runa`** |

> **Never Reinvent — Use Built-In APIs First**: Whenever `Kit`, Runa, Oro, or Lumi already provides a method or component (`kit.Crypt()`, `kit.Cache()`, `kit.Queues()`, `kit.Tasks()`, `kit.Storage()`, `kit.Events()`, `kit.Stats()`, `kit.Auth()`, `kit.Tools()`, `kit.Translator(ctx)`, `kit.Locales()`, `kit.Admin()`, `kit.API()`), **always use it directly** instead of hand-rolling custom AES/HMAC/JWT wrappers, custom `.key` files, custom cache/queue/i18n/router helpers, or manual UI widgets. Check **`references/kit-api.md`** before writing helper code.

## 2. Strict Module Structure (Enforced by `aulatest.InspectStructure`)

Every Aula module lives in its own Go module directory with strict boundaries:

```text
<module>/
├── module.go               # Module struct & Register(ctx, kit) wiring ONLY (no HTTP handlers/CRUD here)
├── assets.go               # //go:embed all:pages all:locales (and optional settings/views)
├── admin/                  # Admin HTTP controllers + *_test.go (incl. pages_test.go calling aulatest.CheckModule)
├── api/                    # Public/external API controllers
├── web/                    # Public web pages (e.g. install wizard, CMS routes)
├── contract/               # Cross-module interfaces & DTOs (MUST NOT import module implementation)
├── event/                  # Event listeners & registration
├── internal/
│   ├── model/              # Oro models
│   ├── service/            # Business logic (MUST NOT import github.com/duxweb/runa/route)
│   ├── seed/               # Initial seed data
│   └── upgrade/            # Schema/data migrations
├── pages/                  # Lumi JSON Specs (*.json) and JS module pages (*.js)
├── settings/               # Optional settings fragments (*.json)
└── locales/                # en-US.json & zh-CN.json (100% key parity)
```

- **Root rule**: Only `module.go` and `assets.go` may sit at the module root.
- **No handler logic in `module.go`**: Register HTTP endpoints and CRUD resources inside `admin/`, `api/`, or `web/`.
- **Clean boundaries**: `internal/service/` must not import `runa/route`; `admin/`/`api/` must not import the module root package; `contract/` must not depend on its own module implementation.

## 3. Core `Kit` APIs, Routes, Stats & Unified i18n

- **Three Route Groups (strict separation)**:
  - **`kit.Admin()`** (`/api/admin`): Back-office APIs protected by administrator auth + RBAC route-name permissions + Admin OpenAPI (`aula.OpenAPIConfig()` -> `/api/admin/openapi.json` & `/api/admin/docs`).
    - Every admin route **MUST** declare `.Summary(...)` and `.Schema(route.TypedSchema[In, Out]())` (enforced by OpenAPI schema tests).
    - Every custom non-CRUD action (anything besides `list`/`show`/`create`/`edit`/`delete`) **MUST** declare `.Meta("labelKey", "<module>.action.<name>")` (or `.SkipPermission()` if helper lookup like `/routes`).
  - **`kit.API()`** (`/api`): Universal public/client APIs for Web, MiniProgram, mobile App, and server clients (`docs/src/content/docs/core/api-and-stats.mdx`).
    - Independent OpenAPI via `aula.APIOpenAPIConfig()` (`/api/openapi.json` & `/api/docs`), with CORS preflight pre-configured for `X-App-*` headers and `X-RateLimit-*` exposed headers.
    - Unified HMAC-SHA256 signing (`X-App-Key`, `X-Timestamp`, `X-Nonce`, `X-Signature`; canonical string `METHOD\nPATH\nSORTED_QUERY\nTIMESTAMP\nNONCE\nSHA256_HEX(RAW_BODY)`), anti-replay nonce cache, IP/CIDR & Origin allowlists, and per-app RPM rate limiting (`429`).
    - **No manual scope registry**: `kit.APIRoutes()` automatically discovers every authenticated `/api` route grouped by module for Admin `TreeSelect` (`/system/api-apps`); empty selection allows all `/api` routes. Routes requiring API app authentication should explicitly declare `.Meta("auth", true)` (or use `aula.SkipAPIAuth(r)` for webhook opt-outs).
    - Use `aula.APIAppFrom(ctx)` to read the authenticated app, `aula.SkipAPIAuth(r)` for webhook opt-outs, and Runa's shared `kit.Auth().Auth("member", ...)` + `authmiddleware.Use("member")` when adding end-user login guards on top of `kit.API()`.
  - **`kit.Web()`** (`/`): Public web pages & SSR routes.
- **Universal Multi-Domain, Multi-Dimensional Stats (`kit.Stats()`)**:
  - Backed by `system_stats` (`aula-modules/system`): atomic in-memory merge + periodic/shutdown async flush + 30-day automatic hourly bucket pruning + UV deduplication via `kit.Cache()`.
  - Record orthogonal `Dims` (`total`, `app`, `route`, `target`, `region`, `device` — never Cartesian products!), set `Hourly: true` for trend charts (high-cardinality `"target"` skips hourly by default), and attach an optional offline GeoIP resolver via `kit.Stats().SetRegionResolver(fn)` for map charts.
- **Oro Models, Hidden Columns & Unified `kit.Crypt()`**:
  - Embed `oro.Model`, define schema in `Define(s *oro.SchemaBuilder)`, and mark sensitive columns `.Hidden()` in `Define` whenever querying with `SelectHidden(...)`.
  - Module business credentials (e.g. AI provider keys, storage keys, API app secrets) are stored directly in DB behind RBAC + `.Hidden()`/`SelectHidden(...)` + API response masking — **do NOT create per-module `.key` files**.
  - Whenever application-level encryption, HMAC signing, or purpose-isolated key derivation (including JWT keys via `kit.Crypt().DeriveKey("jwt")`) is needed, always use **`kit.Crypt()`** (`config/app.toml` `secret` & `previous_secrets`, auto-generated during `/install` or backfilled on installed startup, rotated via `crypt:key` / `crypt:rotate`).
- **Unified Scheduled Tasks & Queues (NO unnecessary `kit.Host(...)`)**:
  - Periodic background jobs MUST register via `kit.AddScheduledTask(spec, handler)` (in `Register`) + `kit.UpsertScheduledJob(ctx, aula.ManagedScheduledJob{..., PreserveSchedule: true})` (in `Boot`) so they are governed by `system.schedule` in「系统 → 运维 → 定时任务」with UI visibility, cron editing, manual runs, and run logs.
  - Async queues MUST register via `kit.AddQueueWorker(...)` + `kit.AddQueue(...)` (never manual `kit.Host(queue.NewUnit(...))`) so Aula's built-in `queue` host manages them uniformly.
  - **Do NOT register custom `kit.Host(...)` units** (no hand-rolled `time.NewTicker` loops) unless a module genuinely requires a long-lived persistent server/socket listener that cannot be modeled as a scheduled task or queue worker.
- **Registered / Subscribed Options Contract**:
  - Every registered, plugin-injected, or event-subscribed item (drivers, providers, handlers, channels, extensions, option providers) **MUST carry a human-readable display name & i18n key** (`label` / `labelKey`, plus optional `descriptionKey`) and expose an admin options endpoint returning `{ value, label }` resolved via `kit.Translator(ctx)` so Admin UI binds cleanly to `Select` / `MultiSelect` / `TreeSelect` instead of manual text `Input`.
- **OpenAPI Docs Protection**: Protect `/api/admin/docs` and `/api/docs` via `openapi.BasicAuth` / `openapi.BasicAuthUsers` or `config/app.toml` `[docs]` / `config/openapi.toml` (multi-account Basic Auth supported).
- **Unified i18n & Runtime Overrides**:
  - Register module assets via `kit.Assets(assetsFS)`. Core shared keys (`aula.action.*`, `aula.welcome.*`) live in `aula/ui/locales/{en-US,zh-CN}.json`.
  - Every UI string in JSON pages (including `placeholder` and `help`) **MUST** use `{ "$t": "key" }` with 100% `en-US.json` / `zh-CN.json` parity.
  - Always read enabled locales, display names, and merged overrides via `kit.Locales()`, `kit.LocaleLabel(locale)`, `kit.Locale(acceptLanguage)`, `kit.Translator(ctx)`, and `kit.AssetRegistry().Messages(locale)`.
- **Welcome & Setup**: `App.Welcome()` registers an exact-root fallback `/` that yields to any module route; `kit.Setup()` manages `unconfigured` → `installing` → `ready` transitions.
- **Docs & Skills Sync**: Whenever adding or changing public `Kit` APIs, modules, or Catalog rules, update `README*.md`, `docs/src/content/docs/**/*.mdx` (EN + `zh-cn/`), and `.agents/skills/*/SKILL.md` together so `npx skills add duxweb/aula` always stays in sync.

## 4. `aula` CLI Commands

```sh
aula gen module <name>                        # Scaffold a compliant Aula module
aula module list                              # Print installed modules as JSON
aula module add [--market <url|file>] <name>  # Add a module from a market index (flags before name)
aula module remove <name>                     # Remove a module
aula module eject <name>                      # Eject a module into local source
aula plugin keygen [--out .aula/signing.key]  # Generate Ed25519 plugin signing key
aula plugin build <dir> [--version v0.1.0]    # Build & sign a plugin package
```

## 5. Mandatory Verification Gate

Before finishing any module or core change:

1. **Module & Page Contract Suite**: Ensure the module has a `TestModulePages` calling `aulatest.CheckModule(t, root, assets, locales, aulatest.Options{Module: ..., Kit: kit})`. It validates:
   - Go package structure & import rules (`InspectStructure`)
   - Permission declarations & translations (`InspectPermissions`)
   - Page JSON syntax, drawer/modal rules (including mandatory `/admin/assets/<module>/pages/...` URLs), `ListPage` guards (`activeRow` with `rowActions`, no duplicate `all` view or `keyword` search filter), `SettingsPage` / `SettingsForm` guards (`settings_page_wrapper`, `settings_form_id`), state bindings, API links, and i18n keys (`InspectPages`)
   - Live `@duxweb/lumi-check` Catalog validation on all `pages/*.json` and `settings/*.json` (honors `AULA_LUMI_CHECK` env var, `lumi-check` on PATH, local `dux-js/packages/check/dist/cli.js`, or `npx --yes @duxweb/lumi-check`).
2. **Go Toolchain Checks**:
   ```sh
   gofmt -l .                      # Must be empty
   go test -race -count=1 ./...    # Must pass 100%
   go vet ./...                    # Must pass 100%
   ```
3. **JS Page Syntax** (when touching `pages/*.js`): `node --check pages/<file>.js`.
