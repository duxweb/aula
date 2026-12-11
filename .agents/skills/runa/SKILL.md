---
name: runa
description: Build, extend, or review Go applications and modules using the Runa microkernel framework (github.com/duxweb/runa). Use when wiring HTTP routes, middleware, CRUD/resources, crypt, queues, schedules, auth/RBAC, AI/RAG, or installing Runa capability and driver submodules.
---

# Runa — Microkernel Go Framework

Runa (`github.com/duxweb/runa`, Go 1.27+) is a microkernel framework: the root module handles startup, DI, config, CLI commands, host units, modules, and lifecycle without forcing HTTP, DB, cache, or queue dependencies. Every capability and driver is installed on demand via `app.Install(...)`.

## 0. Never Reinvent — Use Built-In Capabilities First

Whenever Runa already provides a capability or helper, **always use it directly instead of hand-rolling your own wrapper**:
- HTTP routing & typed OpenAPI schemas → `route` (`Group`, `route.TypedSchema[In, Out]()`, `Context.Bind`, `Context.JSON`)
- Standard CRUD endpoints → `crud` + `crud/orostore`
- Encryption, HMAC signing, key rotation & purpose-isolated key derivation (including JWT keys) → `crypt` (`crypt.Provider()`, `Encrypt`/`Decrypt`/`Sign`/`Verify`/`Derive`/`DeriveKey`, `crypt:key`, `crypt:rotate`)
- Auth/JWT, RBAC, session, cache, queue, schedule, task, event, lock, rate, storage, openapi, validate, sanitize, ai → Runa's built-in capability packages

Before writing helper code or guessing method signatures, read **`references/api-cheatsheet.md`** for verified signatures and config structs.

## 1. Architecture & Module Layout

- **Core**: `github.com/duxweb/runa` — lifecycle, DI, config, commands, host units.
- **Transports**: `route` (HTTP), `jsonrpc`, `ws` (WebSocket).
- **Capabilities**: `auth`, `rbac`, `session`, `crypt`, `cache`, `database`, `crud`, `resource`, `queue`, `schedule`, `task`, `event`, `lock`, `rate`, `storage`, `view`, `lang`, `log`, `observe`, `openapi`, `validate`, `sanitize`, `ai`.
- **Drivers** (separate Go submodules): `database/oro`, `database/redis`, `cache/redis`, `queue/redis`, `queue/amqp`, `storage/s3`, `lock/redis`, `rate/redis`, `ws/redis`, `crud/orostore`, `crud/excelize`, `ai/model/{openai,claude,gemini,deepseek,qwen,ark,ollama}`.
- **Business modules**: Embed `provider.ModuleBase`. Keep only `module.go` at the module root; place `admin/`, `api/`, `service/`, `model/`, `handler/`, `command/`, `listener/`, `queue/`, `schedule/`, `middleware/` in subdirectories.
- **Naming conventions**:
  - Capability packages expose `New()`, `Provider(...)`, `Default()`, `Registry`.
  - Driver interfaces are named `Driver`; driver selection uses `Use(name)`; external driver submodules expose `Driver(...)`.

## 2. Routing, Responses, Crypt & Lifecycle

- **HTTP Router (`route`)**:
  - **Prefer typed handlers & declarative validation**: Use **`route.Get`/`Post`/`Put`/`Patch`/`Delete[In, Out](group, path, handler)`** (and `aula.Typed*` on admin resources) — they automatically call `ctx.Input[In]()` (binding `param`/`query`/`header`/`json`/`file`/`default` tags, flattening anonymous embedded structs), invoke `Validate(v *validate.Validator)` to emit standard HTTP 422 field errors, and derive complete OpenAPI 3.1 schemas. Avoid manual `ctx.Bind` + hand-written `if` validation boilerplate.
  - `Context.JSON` and `Context.XML` buffer payloads before writing status headers so marshal errors never leave partial responses.
  - Use `Context.Negotiate("text/html", "application/json")` for content negotiation and `.Fallback()` for exact-root fallback routes that yield to module routes.
  - `Registry.Version()` exposes a monotonic revision counter for route-cache invalidation.
  - **`body:"json"` dynamic map pitfall**: `struct { Values map[string]any \`body:"json"\` }` generates a nested `properties.json` OpenAPI schema while binding the top-level JSON object — unwrap `{"json": ...}` if present or document flat JSON in `.Summary(...)` so OpenAPI/AI callers never silently drop fields.
  - **In-process `ServeHTTP` dispatch**: When dispatching synthetic in-process requests that reuse `*auth.Info` from context, forward `X-Lang` and explicitly block `SkipAuth` and auth login/logout endpoints.
- **Crypt (`crypt`)**:
  - Install `crypt.Provider()` to inject `*crypt.Cipher` (reads `app.secret` & `app.previous_secrets` from `config/app.toml`, or `APP_SECRET` / `RUNA_SECRET`) and register `crypt:key` (`--show`, `--force`) and `crypt:rotate` (`--keep N`) CLI commands.
  - Use `cipher.Derive("purpose")` for domain-isolated encryption and `cipher.DeriveKey("jwt")` for `auth.JWTAuth` / `auth.JWTSign`.
  - **NO unsolicited key encryption**: Except for user login passwords (hashed with bcrypt/argon2), do NOT encrypt or one-way-hash API keys, channel secrets, or tokens unless the user explicitly requests encryption — keep them plaintext in DB behind RBAC for easy configuration, copying, and debugging.
- **Queue (`queue`)**:
  - Register queues (`registry.Queue("default", queue.Workers("default"))`), workers (`registry.Worker(...)`), and typed jobs (`registry.Job[Payload](...)`), then call `registry.Freeze()`.
  - Use `unit := queue.NewUnit(registry, "default")`. Call `unit.Drain(ctx)` to stop new reservations while letting in-flight jobs finish, and `unit.Stop(ctx)` for bounded shutdown.
- **CRUD & Resources**:
  - Use `crud` + `crud/orostore` for standard admin/API CRUD endpoints with automatic filter, sort, pagination, and OpenAPI metadata.

## 3. CLI Scaffolding & Key Commands

```sh
runa dev --cmd serve                          # Hot reload on Go/config changes
runa gen module <name>                        # Generate business module skeleton
runa gen resource <name> --module <module>    # Generate route resource handlers
runa gen crud <name> --module <module>        # Generate CRUD + store skeleton
runa gen capability <name>                    # Generate capability package
runa gen driver <cap> <name>                  # Generate driver submodule
go run . crypt:key [--show] [--force]         # Generate app.secret in config/app.toml
go run . crypt:rotate [--keep 3]              # Rotate app.secret & keep previous_secrets
```

## 4. Verification Gate

Before finishing any Runa change:
1. Format: `gofmt -l .` must be empty.
2. Test & vet every touched module with race detector:
   ```sh
   go test -race -count=1 ./... && go vet ./...
   ```
3. Never import optional capability or external driver modules from the core `github.com/duxweb/runa` package.
4. **Global English-first code standard**: All Go source code, comments, built-in prompts, tool descriptions, error messages, and test names/fixtures MUST be written in English.
