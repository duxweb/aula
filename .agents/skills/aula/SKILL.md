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
| HTTP router, middleware, queues, schedules, auth/RBAC, AI, capability drivers | **`runa`** |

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

## 3. Core `Kit` APIs & Unified i18n

- **Routes & Resources**: `kit.Admin()`, `kit.Web()`, `kit.RouteRegistry()`, `kit.Permissions().Resource(...)`, `kit.Menus()`, `kit.Pages().Add(...)`.
- **Unified i18n & Runtime Overrides**:
  - Register module assets via `kit.Assets(assetsFS)`. Core shared keys (`aula.action.*`, `aula.welcome.*`) live in `aula/ui/locales/{en-US,zh-CN}.json`.
  - Always read enabled locales, display names, and merged overrides via `kit.Locales()`, `kit.LocaleLabel(locale)`, `kit.Locale(acceptLanguage)`, `kit.Translator(ctx)`, and `kit.AssetRegistry().Messages(locale)` — never hardcode `en-US`/`zh-CN` lists in pages or handlers so Admin **Languages** (`/system/languages`) additions and overrides take effect everywhere (Welcome, Install, Admin, API).
- **Welcome & Setup**: `App.Welcome()` registers an exact-root fallback `/` that yields to any module route; `kit.Setup()` manages `unconfigured` → `installing` → `ready` transitions.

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
   - Page JSON syntax, drawer/modal rules, state bindings, API links, and i18n keys (`InspectPages`)
   - Live `@duxweb/lumi-check` Catalog validation on all `pages/*.json` and `settings/*.json` (honors `AULA_LUMI_CHECK` env var, `lumi-check` on PATH, local `dux-js/packages/check/dist/cli.js`, or `npx --yes @duxweb/lumi-check`).
2. **Go Toolchain Checks**:
   ```sh
   gofmt -l .                      # Must be empty
   go test -race -count=1 ./...    # Must pass 100%
   go vet ./...                    # Must pass 100%
   ```
3. **JS Page Syntax** (when touching `pages/*.js`): `node --check pages/<file>.js`.
