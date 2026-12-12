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
- **Relations & Default Ordering**: Declare relations as methods returning `oro.Relation` (`HasOne`, `HasMany`, `BelongsTo`, `ManyToMany`), never embedded struct fields. Always preload via `.With("Member", "Plan")` on list endpoints to avoid N+1 queries (never return bare foreign-key IDs without display fields). Default list ordering to `.OrderByDesc("ID")` for standard business records, and `.OrderBy("Sort", "ID")` (or `.OrderBy("ID")`) for categories, menus, and ordered collections (`oro.Asc`/`oro.Desc` constants do not exist).
- **Root-cause over caller patches**: Always prefer Oro's cross-dialect query primitives over caller-side dialect branches; when a general ORM primitive is missing, extend Oro cleanly instead of scattering workarounds across modules.
- **Safe composable conditions**: Build filters with `oro.Field("Status").Eq("active")`, `oro.Time("CreatedAt")`, and `oro.JSON("Meta")`. For cross-dialect case-insensitive search, use **`oro.Field("Name").ContainsFold(kw)`** / `StartsWithFold` / `EndsWithFold` / `ILike` / `NotILike` (automatically compiles to `ILIKE` on PostgreSQL and `LIKE` on SQLite/MySQL with wildcard escaping — NEVER hand-roll `likeOp()` dialect helpers in callers). Operators are allowlist-validated (`IsSafeConditionOperator` / `IsSafeColumnOperator`) — never interpolate raw operators or column names from user input.
- **UTC time & half-open ranges**: All timestamps are stored in UTC and read in `Config.Location` (default UTC). Calendar helpers compile to half-open `>= start AND < end` predicates (index-friendly; never wrap indexed columns in DB date functions).
- **Canonical dialect branching (`Dialect.Name()`)**: Only for genuine raw SQL (analytical time-bucketing, JSON `SELECT` projection, DDL upgrades, or standalone CLI driver selection). Oro's canonical dialect names are `oro.DialectSQLite` (`"sqlite"`), `oro.DialectMySQL` (`"mysql"`), and `oro.DialectPgSQL` (`"pgsql"`, **never** `"postgres"`). Always switch on `oro.NormalizeDialectName(d.Name())` using `oro.DialectSQLite` / `oro.DialectMySQL` / `oro.DialectPgSQL`, or use `oro.IsSQLite` / `oro.IsMySQL` / `oro.IsPostgres` — never compare raw `d.Name() == "postgres"`.

## 2. High-Performance & Production Patterns

- **Pagination, Analytics Aggregation & Large-Column Projection**:
  - **SQL-only pagination (`pageSize <= 100`, everywhere)**: NEVER load unbounded tables with `.Get()` and slice in Go memory—this applies to HTTP list endpoints, `crud/orostore`, AND internal/contract RPC list helpers. Always filter (`oro.Field(...).ContainsFold(kw)`), count, and paginate in SQL via `Count` + `Limit`/`Offset` (always cap `pageSize <= 100`), `SimplePaginate(ctx, page, perPage)` (skips `COUNT(*)` via `LIMIT+1` probe), or `CursorPaginate(ctx, cursor, size)` (O(1) keyset pagination with NULL-aware tie-breakers; keep `Select`/`Join` columns aligned with cursor order columns).
  - **Exclude heavy blobs on lists**: Never select large `Text()`/JSON columns (prompts, instructions, markdown, release notes, raw bodies) in list queries — use `.Select(...)` to project only list columns, or mark them `.Hidden()` in `Define(...)` and fetch via `.SelectHidden(...)` only on detail/edit queries.
  - Filter due timestamps in SQL. Push aggregates into SQL or select only required columns. Use `ChunkSeq` for stable sets. Use `ChunkByIDSeq` with the primary key selected when processing changes the matching set. Keep the cursor key immutable. Test more than one batch and concurrent claims.
- **Streaming (`iter.Seq2`, Go 1.23+ / 1.27+)**:
  - `ChunkSeq(ctx, size)` / `ChunkByIDSeq(ctx, size)` / `LazyByID(ctx, batchSize)` — stream large tables with bounded memory and early `break` cancellation.
- **Atomic Counters, Batch Writes & Destructive Read Guards**:
  - Use **`oro.Increment(1)`** for counters (never non-atomic read-modify-write like `row.Views + 1`).
  - Use transactions + **`CreateMany`** for batch inserts (never `Create` in a loop).
  - Never ignore `err` (`_`) on reads preceding a destructive replace, rechunk, or delete — abort on error.
- **Context-Propagated Transactions & Nested Savepoints**:
  - `db.TransactionContext(ctx, func(txCtx context.Context) error { ... })` attaches the transaction via `oro.WithTx` / `oro.TxFromContext`.
  - Nested `TransactionContext` calls automatically use SQL `SAVEPOINT`s; runtime-isolated and fail-closed against cross-DB reuse.
- **Field Encryption (`extensions/encrypted`)**:
  - Configure `encrypted.KeyRing` (supports multi-key rotation) + AES-256-GCM with `table:column` AAD via `ModelTransformExtension` so sensitive columns are encrypted transparently on write and decrypted on read.
- **Scoping & 3-Tier Soft-Delete Discipline**: Soft-delete, tenant, and extension read scopes are applied once at `finalizeReadSpec` / `modelQuerySpec`; never duplicate scope predicates manually across call sites.
  - **Tier A (Subjects & Financial/Audit Core)**: Account subjects (e.g. `MemberUser`) embed `softdelete.SoftDeleteFields` (`WithDeleted()` / `OnlyDeleted()` / `Restore` / `ForceDelete`), anonymize unique identifiers (`username`/`email`/`phone`) on deletion so they can be re-registered, and are NEVER physically deleted once referenced by financial history; financial ledgers/orders/usage records are NEVER cascade-deleted — resolve historical subject names via `.WithDeleted()` (falling back gracefully to `"Deleted User #ID"`).
  - **Tier B (Private Credentials & Social State)**: Sessions, OAuth bindings, API keys, likes/collects/follows are revoked or deleted on `EventAccountDeleted` to protect privacy and release unique constraints.
  - **Tier C (Referenced Config/Plans/Channels)**: Refuse physical delete (`409 Conflict`) or disable/soft-delete while referenced by active records.

### Transaction and reporting boundaries

- Use `db.TransactionContext` and pass its callback context through every participating query and local service call. Check write errors and affected rows when claiming a record. Lock multiple rows in a stable order. Replaying an idempotency key must match the original operation.
- Inside a transaction, `db.OnCommitContext(ctx, func(after context.Context) { ... })` schedules work after the outer commit. Check its registration error. Use `after` for queries in the callback. It preserves request values and other database bindings while clearing the committed transaction. Outside a transaction registration returns `oro.ErrTransactionRequired`.
- For an indexed lookup over a page of foreign keys use `q.LoadByKeys(ctx, "ID", ids, func(row *User) uint64 { return row.ID })`. Include the key in projections and use a unique field. Apply authorization and tenant scopes before loading. The method deduplicates and batches inputs, skips empty lookups and omits missing rows. Use eager loading for declared relations.
- Use `oro.Time("created_at").BucketSQL(driver, unit, oro.TimeBucketOptions{UTC: true})` for hourly, daily, ISO weekly or monthly projections. Supported units are `hour`, `day`, `week` and `month`. Use a trusted physical column, handle dialect errors and keep the half-open range predicate on the indexed column. Choose calendar presets and presentation labels at the application layer.

- For repeated grants, back the business key with a unique constraint. Use the created flag from `FirstOrCreate` to decide whether to emit a grant. Claim state transitions with the expected status or prior timestamp and check affected rows. Prefer `Upsert` for replacing singleton settings and `Increment` for counters. Verify timestamps and generated values.
- Map aggregate rows into typed projections with `MapTo[T]()` and check conversion errors. Batch related IDs with `LoadByKeys`, then restore caller order where needed. Reuse an existing authorized snapshot during one operation. For a mutable price or balance, read again inside the transaction when the operation requires current state.

## 3. Verification Gate

Before finishing any Oro change:
1. `gofmt -l .` (must be empty).
2. `go build ./... && go vet ./...`
3. `go test -race -count=1 ./...` (in-memory SQLite tests always run; run MySQL/PostgreSQL integration tests when DSNs are configured).
4. **Global English-first code standard**: All Go source code, comments, error messages, and test names/fixtures MUST be written in English.
