# Runa API Cheatsheet (Verified Signatures)

Consult this reference before writing Runa routes, CRUD endpoints, crypto/JWT helpers, OpenAPI docs, queues, caches, or storage code. Always use these built-in APIs instead of hand-rolling equivalents.

## 1. HTTP Routing (`github.com/duxweb/runa/route`)

```go
// Provider & Registry
route.Provider(options ...route.ProviderOption) provider.Provider
route.New() *route.Registry

// Grouping & Middleware
group.Group(prefix string, fn ...func(*route.Group)) *route.Group
group.Use(middlewares ...route.Middleware) *route.Group
group.Doc(names ...string) *route.Group

// Endpoints (return *route.Route for chaining .Name/.Summary/.Schema/.Meta/.SkipAuth/.SkipPermission)
group.Get(path string, handler route.Handler) *route.Route
group.Post(path string, handler route.Handler) *route.Route
group.Put(path string, handler route.Handler) *route.Route
group.Patch(path string, handler route.Handler) *route.Route
group.Delete(path string, handler route.Handler) *route.Route

// Typed OpenAPI schema metadata
r.Summary("Create item").Schema(route.TypedSchema[CreateInput, ItemOutput]())

// Request / Response on *route.Context
id := ctx.Param[uint64]("id")           // generic path param with optional fallback
err := ctx.Bind(&input)                 // binds JSON/query/form + validates struct tags
return ctx.JSON(payload)                // buffered JSON response
```

## 2. CRUD (`github.com/duxweb/runa/crud` & `crud/orostore`)

```go
// Build standard List/Show/Create/Edit/Delete endpoints on a resource.Resource
b := crud.New[model.Post, PostQuery](res, crudorostore.New[model.Post, PostQuery](db))
// Register lifecycle hooks via b.Before(fn, crud.CreateAction, crud.EditAction) / b.After(...)
// Finish with b.Register()
```

## 3. Unified Encryption, Signing & Key Derivation (`github.com/duxweb/runa/crypt`)

```go
// Provider (reads config/app.toml secret & previous_secrets, or APP_SECRET / RUNA_SECRET;
// automatically registers `crypt:key` and `crypt:rotate` CLI commands)
crypt.Provider(options ...crypt.Option) provider.Provider
crypt.Secret(secret string) crypt.Option
crypt.PreviousSecrets(secrets ...string) crypt.Option
crypt.ConfigureFromStore(c *crypt.Cipher, store *config.Store) error
crypt.UpdateConfigFile(path, secret string, previous []string) error

// Stateless helpers
key, err := crypt.GenerateKey()                    // 64-hex (32-byte random)
crypt.IsEncrypted(value string) bool               // checks "v1:" prefix
ct, err := crypt.Encrypt(plaintext, key string)    // AES-256-GCM
pt, err := crypt.Decrypt(ciphertext, key string)
sig := crypt.Sign(message, key string)             // HMAC-SHA256 hex
ok := crypt.Verify(message, signature, key string)

// Stateful Cipher (key rotation + domain isolation)
c, err := crypt.New(primaryKey string, previousKeys ...string)
c = crypt.NewEphemeral()
err = c.SetKeys(primaryKey string, previousKeys ...string)
sub := c.Derive("webhook")                         // child *Cipher isolated by purpose
jwtKey := c.DeriveKey("jwt")                       // 32-byte []byte for auth.JWTAuth / JWTSign
ct, err = c.Encrypt(plaintext string)
pt, err = c.Decrypt(ciphertext string)             // tries primary, then previousKeys
ct, err = c.EncryptWithAAD(plaintext string, aad []byte)
pt, err = c.DecryptWithAAD(ciphertext string, aad []byte)
sig = c.Sign(message string)
ok = c.Verify(message, signature string)           // tries primary, then previousKeys
```

## 4. Auth & JWT (`github.com/duxweb/runa/auth`)

```go
auth.Provider() provider.Provider
auth.New() *auth.Registry

// JWT authenticator & signer — derive secret from crypt.Cipher instead of raw app.secret
jwtSecret := cipher.DeriveKey("jwt")
authenticator := auth.JWTAuth(jwtSecret, sources ...auth.TokenSource)
token, err := auth.JWTSign(jwtSecret, core.Map{"sub": userID, "exp": expUnix})
```

## 5. OpenAPI Docs & Basic Auth (`github.com/duxweb/runa/openapi`)

```go
openapi.Provider(
    openapi.Register("admin",
        openapi.Title("Admin API"),
        openapi.Version("1.0.0"),
        openapi.JSON("/api/admin/openapi.json"),
        openapi.UI("/api/admin/docs"),
        openapi.BasicAuth("admin", "pass"),                      // single account
        // or openapi.BasicAuthUsers(map[string]string{"a": "1", "b": "2"})
        // or openapi.Middleware(customMW...)
        // or configure in config/openapi.toml or config/app.toml [docs]
    ),
)
```

## 6. Cache, Queue & Storage

```go
// Cache (github.com/duxweb/runa/cache)
cache.Provider(options ...cache.ProviderOption) provider.Provider
pool, err := reg.Of[MyValue]("default")            // or reg.MustOf[MyValue]("default")

// Queue (github.com/duxweb/runa/queue)
queue.Provider(options ...queue.ProviderOption) provider.Provider
reg.Queue("default", queue.Workers("default"))
reg.Worker("default", options...)
reg.Job[MyPayload]("emails.send", handler, options...)
err := reg.Freeze()
unit := queue.NewUnit(reg, "default")              // unit.Drain(ctx), unit.Stop(ctx)

// Storage (github.com/duxweb/runa/storage)
storage.Provider(options ...storage.ProviderOption) provider.Provider
reg.Disk("public", options...)
disk, err := reg.Of("public")                      // or reg.MustOf("public")
```
