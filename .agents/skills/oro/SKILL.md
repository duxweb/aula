---
name: oro
description: Write, optimize, or review database models, queries, relations, pagination, streaming, transactions, and field encryption with the Oro Go 1.27+ generic ORM (github.com/duxweb/oro). Use whenever working with Oro models, SQLite/MySQL/PostgreSQL queries, migrations, or Oro extensions.
---

# Oro — Generic-First Go ORM

Oro (`github.com/duxweb/oro`, Go 1.27+) is a zero-codegen generic ORM using Go 1.27 generic methods (`db.Use[T]()`).

> **Never Reinvent — Use Oro Built-Ins First**: Always use Oro's built-in generic query builder, `SchemaBuilder`, composable conditions (`oro.Field`/`oro.Time`/`oro.JSON`), `SimplePaginate`/`CursorPaginate`, `ChunkByIDSeq`/`LazyByID`, `TransactionContext`, and `extensions/encrypted` instead of hand-rolling raw SQL pagination, manual `BEGIN/COMMIT` wrappers, or ad-hoc SQL string builders. Check **`references/query-cheatsheet.md`** before writing ORM code.

## 1. Core Entry Points & Conventions (Do Not Break)

- **Three entry points**:
  - `db.Use[T]()` — model-typed queries using **Go struct field names**.
  - `db.Table("users")` — untyped table queries using **DB column names**.
  - `db.Raw(sql, args...)` — raw SQL queries.
- **Explicit updates**: Always pass `oro.Map{"Name": "Ada", "Active": false}`. Oro never guesses whether a struct zero value should be updated.
- **Relations & Default Ordering**: Declare relations as methods returning `oro.Relation` (`HasOne`, `HasMany`, `BelongsTo`, `ManyToMany`), never embedded struct fields. Always preload via `.With("Member", "Plan")` on list endpoints to avoid N+1 queries (never return bare foreign-key IDs without display fields). Default list ordering to `OrderBy("ID", oro.Desc)` for standard business records, and `OrderBy("Sort", oro.Asc).OrderBy("ID", oro.Asc)` (or `ID ASC`) for categories, menus, and ordered collections.
- **Safe composable conditions**: Build filters with `oro.Field("Status").Eq("active")`, `oro.Time("CreatedAt")`, and `oro.JSON("Meta")`. Operators are allowlist-validated (`IsSafeConditionOperator` / `IsSafeColumnOperator`) — never interpolate raw operators or column names from user input.
- **UTC time & half-open ranges**: All timestamps are stored in UTC and read in `Config.Location` (default UTC). Calendar helpers compile to half-open `>= start AND < end` predicates (index-friendly; never wrap indexed columns in DB date functions).

## 2. High-Performance & Production Patterns

- **Pagination**:
  - `SimplePaginate(ctx, page, perPage)` — skips `COUNT(*)` (`LIMIT+1` probe) for high-throughput lists.
  - `CursorPaginate(ctx, cursor, size)` — keyset pagination (O(1) deep paging) with NULL-aware tie-breakers; keep `Select`/`Join` columns aligned with cursor order columns.
- **Streaming (`iter.Seq2`, Go 1.23+ / 1.27+)**:
  - `ChunkSeq(ctx, size)` / `ChunkByIDSeq(ctx, size)` / `LazyByID(ctx, batchSize)` — stream large tables with bounded memory and early `break` cancellation.
- **Context-Propagated Transactions & Nested Savepoints**:
  - `db.TransactionContext(ctx, func(txCtx context.Context) error { ... })` attaches the transaction via `oro.WithTx` / `oro.TxFromContext`.
  - Nested `TransactionContext` calls automatically use SQL `SAVEPOINT`s; runtime-isolated and fail-closed against cross-DB reuse.
- **Field Encryption (`extensions/encrypted`)**:
  - Configure `encrypted.KeyRing` (supports multi-key rotation) + AES-256-GCM with `table:column` AAD via `ModelTransformExtension` so sensitive columns are encrypted transparently on write and decrypted on read.
- **Scoping**: Soft-delete, tenant, and extension read scopes are applied once at `finalizeReadSpec` / `modelQuerySpec`; never duplicate scope predicates manually across call sites.

## 3. Verification Gate

Before finishing any Oro change:
1. `gofmt -l .` (must be empty).
2. `go build ./... && go vet ./...`
3. `go test -race -count=1 ./...` (in-memory SQLite tests always run; run MySQL/PostgreSQL integration tests when DSNs are configured).
4. **Global English-first code standard**: All Go source code, comments, error messages, and test names/fixtures MUST be written in English.
