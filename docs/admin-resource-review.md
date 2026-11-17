# Admin resource migration verification

The accepted scope is stages A–E. Field-generated forms (stage F / P4) are deferred.
The user subsequently selected the existing `/Volumes/Web/aula-starter` on port
8080 for verification. No module manifests are changed and no Git operations
are performed against the existing Lumi working tree.

## Stage A — module structure

- Moved controllers to `admin/`, AI transports to `api/`, installer rendering to
  `web/`, and request/driver handlers to `event/`.
- Moved AI conversation orchestration to `internal/service` with `context.Context`,
  values and an explicit stream callback; it does not import `runa/route`.
- Each of system, ai, knowledge and install has only `module.go` and `assets.go`
  as Go files at its root. Tests live below the root beside their subject.
- The 108-entry route snapshot and authenticated HTTP manifest are byte-identical
  to the baseline. JSON pages and their routes have not changed.
- Passed full Go tests in Aula, all four modules, starter, Runa root, route,
  resource, CRUD and Oro store. Passed Lumi Admin tests and TypeScript checking.
- Captured English/Chinese and light/dark role list and form screenshots on the
  real starter. Waited for overlay opacity to settle before visual inspection.

Local evidence is retained in the task directory
`/var/folders/6h/2xk4m_gj7l74pkhhxv0sdp280000gn/T/aula-admin-review-jvxpgbmk`.

## Stage B — resources and grouped settings

- Replaced all 15 repeated resource/CRUD constructions with `aula.Resource`.
  The API retains the query type, adds list-page metadata and explicit hidden
  page routes, and leaves modal/drawer selection in JSON.
- Knowledge base writes use CRUD with a custom store. SQL edits are transactional;
  creation compensation and retryable vector/file deletion retain their prior
  domain guarantees without an invalid transaction across external stores.
- Site settings reject blank titles with 422 and structured field errors. Each
  group uses one transaction and a bulk upsert, including unchanged saves.
- Added regressions for grouped rollback, unchanged saves and a null vector
  configuration returned to an edit form.
- Fixed Lumi's missing server-error bridge for JSON fields and the native-check
  gate for settings forms. Added three regression tests. Admin tests and types
  pass; rebuilt both CSS bundles and the base and synced it into Aula.
- Verified create/edit, overlay closure and list refresh in the browser for
  administrators, roles, departments, dictionaries, storage, providers, models,
  assistants and knowledge bases. Menu overrides are seeded from registered
  aliases, so verified editing an existing row and restored its original title.
- Both route and manifest snapshots remain byte-identical to stage A. Verified
  required-title errors on the actual starter and captured the error state.

## Stage C — automated checks

- Added `aulatest.CheckModule` / `CheckPages`, with static structure, API/page,
  resource, drawer, navigation and translation checks plus the real Lumi Catalog
  CLI. Node absence skips only the Catalog step and is reported.
- Negative fixtures cover each structural and page rule, including generic route
  calls. New generated modules now use the same controller/assets layout.
- Full checks passed for Aula, system, install, starter and Runa. AI and knowledge
  failed only the two old standalone form navigations explicitly scheduled for
  stage D; no exemption hides these failures. Admin tests and types passed.
- Corrected an untranslated copyright placeholder and refreshed the local CLI's
  stale Catalog. Rebuilt/synced the base and captured all four locale/theme
  combinations on the actual starter before starting stage D.

## Stage D — role permissions and layered forms

- Role editors use a searchable, checked tree grouped by module/resource/action.
  Only registered route names are accepted; synthetic grouping IDs are rejected.
  Array inputs round-trip as arrays, with legacy JSON-string input compatibility.
- Verified a role created through the tree with a real account: only its granted
  department menu is present. Permission choices require role create/edit access.
- MCP creation is a JSON modal. The one-time secret stays in layer state; the
  result is read-only, closing discards it, and listing never returns the secret.
- Document ingestion is a JSON upload drawer using its own multipart endpoint.
  Verified ingestion/indexing, automatic closure and list refresh against a local
  embedding mock. Removed both old JS forms and their hidden menu routes.
- Real MySQL testing exposed legacy time-of-day columns and zero-date token
  writes. Corrected nullable timestamp models and added a versioned MySQL/Postgres
  upgrade. Legacy time-only expirations cannot retain their dates and remain
  expired; revocations remain revoked. Audits retain their creation timestamp.
  Verified the MySQL upgrade and token create/list/revoke on the actual starter.
- Passed every Go suite and Admin tests/types. Added response-state, custom upload
  transport and ISO timestamp regressions; Lumi core/UI tests and types pass.
  Rebuilt/synced the base. Captured all three forms in four locale/theme
  combinations, plus permission-tree, limited-account and masked-result views.

## Stage E — language and branding

- Initial config matches weighted browser languages against module locales, with
  English fallback and explicit frontend i18n precedence. Config varies by language.
- Dashboard metrics/system labels use JSON translations. Activity rows return
  keys/parameters and ISO timestamps, translated/formatted by Admin in the current
  locale without another translated server response.
- The HTTP client already sends the current locale per request; added a regression
  for changing it. Added an async-query regression and fixed charts/records that
  otherwise crashed while their bound collections were still absent.
- Branding misses are coalesced, callers receive independent maps, failed reads
  are logged/retried, and module Kits share invalidation. Preferences invalidate
  after their group transaction; CRUD settings register an Oro OnCommit callback.
- Verified fresh English/Chinese sign-in pages, live dashboard language switching,
  current-locale request headers and all four theme/locale combinations. Saved a
  temporary site name through the UI, confirmed the refreshed tab/config title,
  and restored the original settings.
- Full Go suites and Admin tests/types pass. Full Lumi core (341 tests) and UI
  (362 tests) suites pass. Rebuilt/synced the base; final review checks follow.

## Final review and delivery

- Kept module registration in `register.go`, protocol choices beside providers,
  upload routes beside uploads, and tests beside their controllers. Dashboard
  aggregation and document indexing/deletion now live in transport-free services.
- Added a wrapper-aware page-resource regression, hid dormant menu overrides from
  the active editor without deleting them, removed unused helpers and normalized
  imports and resource chains.
- Found and corrected Runa CRUD dropping its resource's middleware and metadata.
  `resource.ApplyTo` now preserves those defaults; a denial/allow regression checks
  middleware, module metadata, document tags and auth flags. Verified a real CRUD
  write reaches the audit log. Knowledge-base locks now apply to CRUD writes.
- Final structural review leaves the 109 named API routes and manifest unchanged
  from stage E. A/B remain byte-identical to the original 108-route baseline;
  stage D deliberately adds permission choices and removes two hidden form pages.
- Passed all module/framework Go suites, Admin tests and type checking, plus the
  branding concurrency race tests. Root Lumi lint/typecheck/schema/generated
  checks pass; all 1,030 unit tests, 52 React Admin browser tests and 11 smoke
  tests pass. Updated an obsolete empty-state assertion and two visually reviewed
  Darwin dark-mode baselines to the current UI.
- Verified the actual starter in both locales/themes and at 390px. Verified its
  OpenAPI 3.1 document (65 paths, including permission choices).
- Removed this task's data fixtures, private documents, vector collections,
  generated accounts, roles, sessions and tokens. Preserved the original
  administrator and restored original site settings. The starter remains on 8080.
- No existing `go.mod` / `go.sum` changed, verified against initial SHA-256 hashes.
  No commits, stash or reverts were performed.

| Item | Status | Result |
| --- | --- | --- |
| P1 | Complete | Layered modules; one CRUD controller per resource |
| P2 | Complete | Unified `aula.Resource` and pagination/list conventions |
| P3 | Complete | API/page/resource/drawer/navigation contracts checked automatically |
| P4 | Deferred | Field-generated forms are stage F, explicitly excluded from this delivery |
| P5 | Complete | Registered-route permission tree and role drawer |
| P6 | Complete | JSON token modal and document upload drawer |
| P7 | Complete / retained | Knowledge writes use CRUD; storage writes intentionally retain locking/credential handling |
| P8 | Complete | Required site title, 422 field errors and grouped transactions |
| P9 | Complete | Browser locale matching with explicit configuration precedence |
| P10 | Complete | Language-neutral dashboard API and live frontend translation |
| P11 | Complete | Shared branding cache, commit invalidation and read-error logging |
| P12 | Complete | Module/page checks and negative fixtures; updated generator/docs |

The legacy timestamp upgrade was exercised against the actual MySQL database.
SQLite lifecycle tests pass; no live PostgreSQL instance was used for this task.
