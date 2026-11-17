# Local verification

Verified on 2026-11-17 with Go 1.27.3. Cross-repository builds use temporary
modfiles through `scripts/dev-go.sh`. Published module files contain no local
replacements or workspace paths.

Covered behavior:

- Core lifecycle/dependencies, nested permission-filtered menus, defaults,
  request events, commit callbacks, schema sync and OpenAPI.
- Runa event/route/auth/CRUD changes and the Oro suite with race detection.
- AI model/tool/session/vector/RAG/MCP modules, durable approvals, verified
  browser results, token ownership/expiry/revocation and encrypted credentials.
- A real signed PostgreSQL child process: schema/seed, HTTP/SSE, assets, host
  storage/cache/config/logging, events, permissions, upgrade preview,
  unsafe-upgrade rejection, disable/re-enable and crash recovery.
- SQLite knowledge creation/dimensions, collection isolation, multipart ingest,
  search, file/vector cleanup and collection deletion.
- Native validation of 41 JSON pages and JavaScript syntax checks.
- Browser installation from an empty project directory, two automatic restarts,
  first-administrator creation and sign-in.
- Browser system/AI/knowledge/plugin pages, data requests and provider forms.
- HTTP OpenAPI 3.1 with route names retained as operation IDs.
- Project-owned frontend builds, embedding, relocated assets, CDN configuration,
  missing-entry checks and lazy-loaded chunks.
- Multiple local/S3 storage configurations, plain-text credential readback,
  default selection, backend/direct upload tickets, ownership, expiration,
  file limits, immutable published objects and conditional S3 publication.
- Browser local uploads, S3 backend uploads and cross-origin direct S3 uploads
  using the native Lumi service and a protocol fixture, including plain-text
  credential display and reading old files after changing the default.
- Exact-root welcome fallback, CMS homepage/catch-all precedence, preserved
  404/405 responses, weighted Accept negotiation and unchanged explicit JSON.
- Desktop/mobile browser welcome pages, installation entry, both restarts,
  sign-in, ready-state welcome and HTML/JSON API error responses.
- Real MySQL/PostgreSQL installation database creation and denied-creation
  fallback, including quoted database names and existing restricted accounts.
  A clean standalone MySQL browser installation also covered database creation,
  both real process restarts, first-administrator creation and sign-in.

The final review also passed `go vet` for Aula, the starter and all four official
modules, Go formatting checks, and Oro's build, vet, race and documentation
build checks. A fresh browser run verified the environment checks, both automatic
restarts and sign-in with no page errors. Disposable services and test data were
removed afterward.

```sh
./scripts/dev-go.sh ../runa ../dux-orm -- test -race ./...
```

Run official modules and nested Runa modules from their own directories with
the checkouts they consume. The process test accepts
`AULA_TEST_POSTGRES_DSN` for an owned disposable PostgreSQL database and uses a
unique table prefix.

## Release boundary

Local integration does not establish public release availability. Direct
download still reports an unavailable Aula repository and an unknown
`runa/ai/tool/v0.1.4` revision. Publish changed Oro/Runa APIs under new versions,
update consumers, publish Aula and all four official module versions, and
verify the starter without replacements.

See [development and release dependencies](development.md). Local verification
does not publish tags, upload packages or deploy production services.

Live model vendors, PostgreSQL pgvector and an external queue driver were
not exercised in this run. Model behavior was checked with protocol fixtures;
the real PostgreSQL process test does not require pgvector. The starter Docker
image still requires published dependencies before a clean image build can be
verified.
