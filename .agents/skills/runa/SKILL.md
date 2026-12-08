---
name: runa
description: Build, extend, or review Go applications and modules using the Runa microkernel framework (github.com/duxweb/runa). Use when wiring HTTP routes, middleware, CRUD/resources, queues, schedules, auth/RBAC, AI/RAG, or installing Runa capability and driver submodules.
---

# Runa — Microkernel Go Framework

Runa (`github.com/duxweb/runa`, Go 1.27+) is a microkernel framework: the root module handles startup, DI, config, CLI commands, host units, modules, and lifecycle without forcing HTTP, DB, cache, or queue dependencies. Every capability and driver is installed on demand via `app.Install(...)`.

## 1. Architecture & Module Layout

- **Core**: `github.com/duxweb/runa` — lifecycle, DI, config, commands, host units.
- **Transports**: `route` (HTTP), `jsonrpc`, `ws` (WebSocket).
- **Capabilities**: `auth`, `rbac`, `session`, `cache`, `database`, `crud`, `resource`, `queue`, `schedule`, `task`, `event`, `lock`, `rate`, `storage`, `view`, `lang`, `log`, `observe`, `openapi`, `validate`, `sanitize`, `ai`.
- **Drivers** (separate Go submodules): `database/oro`, `database/redis`, `cache/redis`, `queue/redis`, `queue/amqp`, `storage/s3`, `lock/redis`, `rate/redis`, `ws/redis`, `crud/orostore`, `crud/excelize`, `ai/model/{openai,claude,gemini,deepseek,qwen,ark,ollama}`.
- **Business modules**: Embed `provider.ModuleBase`. Keep only `module.go` at the module root; place `admin/`, `api/`, `service/`, `model/`, `handler/`, `command/`, `listener/`, `queue/`, `schedule/`, `middleware/` in subdirectories.
- **Naming conventions**:
  - Capability packages expose `New()`, `Provider(...)`, `Default()`, `Registry`.
  - Driver interfaces are named `Driver`; driver selection uses `Use(name)`; external driver submodules expose `Driver(...)`.

## 2. Routing, Responses & Lifecycle

- **HTTP Router (`route`)**:
  - `Context.JSON` and `Context.XML` buffer payloads before writing status headers so marshal errors never leave partial responses.
  - Use `Context.Negotiate("text/html", "application/json")` for content negotiation and `.Fallback()` for exact-root fallback routes that yield to module routes.
  - `Registry.Version()` exposes a monotonic revision counter for route-cache invalidation.
- **Queue (`queue`)**:
  - Register queues (`registry.Queue("default", queue.Workers("default"))`), workers (`registry.Worker(...)`), and typed jobs (`registry.Job[Payload](...)`), then call `registry.Freeze()`.
  - Use `unit := queue.NewUnit(registry, "default")`. Call `unit.Drain(ctx)` to stop new reservations while letting in-flight jobs finish, and `unit.Stop(ctx)` for bounded shutdown.
- **CRUD & Resources**:
  - Use `crud` + `crud/orostore` for standard admin/API CRUD endpoints with automatic filter, sort, pagination, and OpenAPI metadata.

## 3. CLI Scaffolding

```sh
runa dev --cmd serve                          # Hot reload on Go/config changes
runa gen module <name>                        # Generate business module skeleton
runa gen resource <name> --module <module>    # Generate route resource handlers
runa gen crud <name> --module <module>        # Generate CRUD + store skeleton
runa gen capability <name>                    # Generate capability package
runa gen driver <cap> <name>                  # Generate driver submodule
```

## 4. Verification Gate

Before finishing any Runa change:
1. Format: `gofmt -l .` must be empty.
2. Test & vet every touched module with race detector:
   ```sh
   go test -race -count=1 ./... && go vet ./...
   ```
3. Never import optional capability or external driver modules from the core `github.com/duxweb/runa` package.
