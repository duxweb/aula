# Oro ORM Query & Schema Cheatsheet (Verified Signatures)

Consult this reference before writing Oro models, queries, pagination, streaming, or transactions. Always use Oro's built-in generic APIs instead of hand-rolling raw SQL pagination or manual transaction boilerplate.

## 1. Model Definition (`oro.SchemaBuilder` & `oro.FieldBuilder`)

```go
type Article struct {
	oro.Model
	Title     string `json:"title"`
	Status    string `json:"status"`
	SecretKey string `json:"-"`
}

func (*Article) Define(s *oro.SchemaBuilder) {
	s.Table("articles")
	s.Field("Title").String().Size(200).NotNull()
	s.Field("Status").String().Size(32).Default("draft").Index()
	s.Field("SecretKey").String().Size(512).Hidden() // excluded by default; load via SelectHidden("SecretKey")
	s.Unique("uniq_title_status", "Title", "Status")
}
```

Common `FieldBuilder` methods:
- Types: `.String()`, `.Int()`, `.BigInt()`, `.Bool()`, `.Float()`, `.Double()`, `.Decimal(p, s)`, `.Date()`, `.JSON()`, `.Binary()`, `.Enum(vals...)`, `.IntArray()`
- Constraints & metadata: `.Primary()`, `.Size(n)`, `.NotNull()`, `.Nullable()`, `.Default(v)`, `.DefaultExpr(expr)`, `.Column(name)`, `.Comment(text)`, `.Hidden()`, `.Ignore()`, `.Index(name...)`, `.FullText(name...)`, `.SoftDelete()`, `.OptimisticLock()`

## 2. Generic Queries (`db.Use[T]()`)

```go
q := db.Use[Article]()

// Read
row, err := q.Find(ctx, id)
row, err := q.Where("Status", "published").OrderBy("-ID").First(ctx)
rows, err := q.Select("ID", "Title").Where(oro.Field("Status").Eq("published")).Limit(20).Get(ctx)
row, err := q.SelectHidden("SecretKey").Where("ID", id).First(ctx)
count, err := q.Where("Status", "published").Count(ctx)
ok, err := q.Where("ID", id).Exists(ctx)

// Create & Explicit Update / Delete
created, err := q.Create(ctx, &Article{Title: "Hello"})
_, err = q.Where("ID", id).Update(ctx, oro.Map{"Title": "Updated", "Status": "published"})
_, err = q.Where("ID", id).Delete(ctx)       // soft-deletes if SoftDelete() field exists
_, err = q.Where("ID", id).ForceDelete(ctx)  // hard delete
```

## 3. Pagination & Streaming (Zero-Allocation / Bounded Memory)

```go
// Offset pagination with COUNT(*)
page, err := q.OrderBy("-ID").Paginate(ctx, pageNum, perPage)

// Fast pagination without COUNT(*) (LIMIT+1 probe)
simple, err := q.OrderBy("-ID").SimplePaginate(ctx, pageNum, perPage)

// O(1) keyset pagination for deep lists
cursorPage, err := q.OrderBy("-ID").CursorPaginate(ctx, cursor, 50)

// Go iter.Seq2 streaming (supports early break)
for batch, err := range q.ChunkByIDSeq(ctx, 500) { ... }
for item, err := range q.LazyByID(ctx, 200) { ... }
```

## 4. Context-Propagated Transactions & Savepoints

```go
// Nested TransactionContext calls automatically use SQL SAVEPOINTs.
err := db.TransactionContext(ctx, func(txCtx context.Context) error {
	if _, err := db.Use[Article]().Create(txCtx, &a); err != nil {
		return err
	}
	return createAuditLog(txCtx, db) // automatically joins tx via txCtx
})
```
