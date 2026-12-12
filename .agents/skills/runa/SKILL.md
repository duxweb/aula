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

### Choose a concurrency mechanism

| Work | API and lifetime |
| --- | --- |
| One bounded batch | `parallel.Map(ctx, limit, items, fn)` returns results in input order. Check the batch error and each `Result.Err`, including `parallel.ErrNotStarted`. `parallel.ForEach` cancels on the first error and joins workers. Pass the callback context into I/O. |
| Process-local background work | `host.NewExecutor(host.ExecutorConfig{Name: name, Workers: n, Capacity: c, Timeout: timeout})` returns a unit and an error. Register once via `app.Host(unit)`. `Submit(ctx, fn)` waits for admission. `TrySubmit(fn)` returns false on rejection. Handle rejection and inspect `Info()`. Jobs use the executor context. Drain and stop via the host. |
| Jobs needing retries or recovery | Register task handlers, queues and workers. Check every registration error. Choose a persistent driver for recovery. Keep handlers idempotent. |
| Requests per calendar minute | Share `registry.AllowMinute(ctx, ruleName, limit, now, keys...)`. A named rule selects the driver. Check both the error and `result.Allowed`. Use `ForRule` for other window semantics. |
| Concurrent in-flight work | Share `rate.NewGate()` per service or inject `redis.NewGate(client, prefix, ttl)` from `rate/redis` across instances. `TryAcquire(ctx, key, limit)` returns a permit, admitted flag and error. For waiting use `Acquire` with a deadline. Run work with `permit.Context()` and defer release through the end of streaming. Handle lease loss and release errors. |
| Single-owner operation | `lock.TryWith(ctx, locker, key, fn, opts...)` returns an acquired flag and error. Use `locker.With` to wait. Persist idempotency in the same transaction as the business change. |

For form IDs that accept unsigned integers, decimal strings, null and blank strings, use `route.FormUint64`. Blank and null values map to zero. Keep explicit presence tracking for patches where clearing has a distinct meaning.

For complete bounded payloads use `core.ReadAllLimit(reader, limit)` and handle `core.ErrTooLarge`. Use a truncated reader only for intentional previews. For atomic cache reservations use `cache.ConditionalSetter[T].SetIfAbsent` where supported. Avoid separate reads and writes for admission.

### Shared route adapters

- Use `resource.Handle` or `resource.HandleTyped` for dynamic resource actions. Use `route.HandleTyped` for a dynamic HTTP method outside a resource. Keep path joining, typed input, schema and response rendering together. Preserve the difference between `ActionName` and the group-qualified `Permission`.
- Use `item.SkipsAuth()` and `item.SkipsPermission()` when projecting route metadata into a console or plugin. Only an explicit boolean false skips checks. Test optional auth, named permissions, missing metadata and middleware behavior.

### Stream and worker ownership

- Let the process entry point call `app.Run(ctx)`. The built-in `serve` command handles Interrupt and SIGTERM, drains HTTP requests and stops registered hosts in order. Embedded callers of `app.Execute(ctx, args)` own signal handling and cancellation. Avoid concurrent shutdown hooks for the same host.
- For RabbitMQ high availability, use `amqp.Quorum()` on new queues and `amqp.Failover(...)` for endpoints on the same cluster and virtual host. An injected connection remains caller-owned. Make jobs idempotent and test redelivery after channel loss. Migrate existing classic queues explicitly.
- Verify streaming with an HTTP fixture that flushes the first chunk before completion, truncates a later response and observes client cancellation. An ordinary EOF without a protocol completion marker must fail when the provider requires one.

- For bounded SSE framing use `core/sse.Events(reader, maxBytes)`. The protocol adapter owns terminal markers, usage and error frames. Bound header wait and idle reads separately. Stop on write or flush failure via `http.NewResponseController(w)`. After committing headers, stop failover and record interruptions. Test fragmented frames, heartbeat, missing terminal, cancellation and a provider that keeps its connection open.
- Use `uistream.PullEvents` or `PullMessages` with `defer stop()` scoped to one stream. Pass the request context to producers. A stop releases the waiting consumer, but a third-party read must honor cancellation. Keep `orostore.ListAll` and `FindByID` behind explicit administrator authorization.
- Use `registry.LookupService[T]()` for exact local dependencies. For custom queue drivers, `JobMessage.ForPush` prepares a fresh reservation. Acknowledge only after a successful handoff. Use `RequiresLeaseRenewal() bool` only for drivers whose lease behavior requires an override. Test rejected requeue, lost lease and shutdown while a worker is busy.
- Prefer managed batch cache reads and writes. Reuse shared Redis configuration in optional drivers. Preserve named connection defaults, module overrides and explicitly supplied client ownership.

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
