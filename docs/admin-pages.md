# Admin pages in modules

Module pages are Lumi JSON Specs embedded in the module under `pages/`. This page covers the Aula conventions. The full component and visual rules live in the Lumi skill (`dux-js/.claude/skills/lumi/admin-ui-rules.md`).

## Module structure

```text
<module>/
  module.go          # Assembly, models, seeds and menu groups
  assets.go          # Embedded pages, locales, data and extensions
  go.mod
  go.sum
  admin/             # Admin controllers: one resource per plural-named file
    register.go      # Register(kit) calls the resource registration functions
    roles.go
    roles_test.go
  api/               # Public API transports, when needed
  web/               # Server-rendered pages, when needed
  event/             # Event listeners and request handlers, when needed
  contract/          # Public cross-module request/event types
  internal/
    model/           # Models, schema definitions and simple model methods
    service/         # Business logic using context.Context and ordinary values
    seed/            # Initial data
    upgrade/         # Versioned database corrections, when needed
  pages/
  locales/
  data/
  ext/
```

The dependency direction is `module → admin/api/web/event → internal/service →
internal/model`. Controllers do not import their module root. Services do not
import `runa/route` or accept `route.Context`; pass context, values and explicit
callbacks instead. Cross-module calls use `contract/`, which does not depend on
its module's implementation. Dependencies are passed through registration or
controller constructors rather than mutable package globals.

Keep only `module.go`, `assets.go`, `go.mod`, `go.sum` and directories at the
module root. Keep tests beside the implementation. Name pages after their
resource: `roles.json`, `roles-create.json`, `roles-edit.json`. A JavaScript
page is reserved for behavior the JSON components cannot express.

## API and page: who owns what

- **API.** `aula.Resource[T]` composes Runa resource and CRUD registration, with `page`/`pageSize` query fields and a `data` list field. Its configuration callback keeps the actual Runa builder and typed Oro query available.
- **Page.** The JSON page under `pages/` reads and writes the API resource path, relative to `/api/admin`. Existing paths are retained: for example, system roles use `resource: "roles"` and the frontend list opens at `/system/roles`.
- **Permissions.** The menu entry's name is the route name it guards. Aula hides the menu, and the page, when the administrator lacks that permission.

Register a parent directory first, then bind each resource in its own controller:

```go
return aula.Resource[model.Role](kit, "system.role", "/roles").
    Label("Roles", "system.roles").Parent("system").
    FrontendPath("/system/roles").Page("pages/roles.json").
    CRUD(func(b *crud.Builder[model.Role, *oro.ModelQuery[model.Role]]) {
        // Keep this resource's actions, validation, formatters and hooks here.
    }).Register()
```

`Parent` selects a directory alias at any depth. `FrontendPath` defaults to the
API resource path. `Page` adds only the list menu. JSON decides whether create
and edit open in a modal or a drawer; Go does not declare the form container.
For large forms with independent addresses, explicitly add
`.Route("create", "/articles/create", "pages/articles-create.json")` or
`.Route("edit", "/articles/{id}/edit", "pages/articles-edit.json")`. These page
routes stay hidden in navigation. `kit.Resources()` exposes the associations for
module checks. `Store` can retain domain-specific persistence and compensation
while keeping the same CRUD endpoints and hooks.

The low-level route resource returned by `kit.Admin().Resource(...)` is named
`aula.AdminResource`; its fluent methods and the `aula.Typed*` helpers retain
their behavior. Runa CRUD's two type parameters include the query type.

## Create and edit

A list page has one menu entry. Create and edit are not menu entries: the list opens them with `openDrawer`.

```json
{ "action": "openDrawer", "params": { "src": "/admin/assets/system/pages/roles-create.json", "mode": "modal", "size": "md" } }
{ "action": "openDrawer", "params": { "src": "/admin/assets/system/pages/roles-edit.json", "id": { "$state": "/$item/id" }, "mode": "modal", "size": "md" } }
```

| Form size | Container |
| --- | --- |
| Up to about 5 short fields | `mode: "modal"` |
| Larger forms, or any form with a textarea | `mode: "drawer"` |
| Articles, products and other long content | A separate route with a hidden menu entry |

The edit page reads `{ "$state": "/drawer/id" }` and closes with `on.saved: { "action": "closeDrawer" }`. Give each form a specific translated title, such as `<module>.page.<resource>.create.title`.

Return field errors as `errors: [{ "path": "title", "message": "…" }]`, using
the field's name relative to the form values. Lumi shows them beside the bound
`FormField`. Settings group writes validate before saving and commit in one
transaction; an empty site title returns HTTP 422.

## Settings

Module settings belong on the system settings page, which is a `SettingsPage` with one tab per group. Each group is a `SettingsForm` that reads and saves `GET`/`PUT /system/preferences/{group}`. Values are stored as settings named `<group>.<field>`. `site.*` and `login.*` also brand the admin title and the sign-in page.

## Text

Every label is a locale key (`{ "$t": "<module>.…" }`) defined in each `locales/*.json` file. Locale files are part of the module and are served from `/admin/i18n/{locale}`.

## Automated module checks

Call `aulatest.CheckModule(t, moduleRoot, moduleFS, locales,
aulatest.Options{Module: "system", Kit: app.Kit()})` from a module test. The
helper checks source placement, assembly-only roots, service transport imports,
controller dependencies, API/page associations, drawer sources, translated UI
text and every referenced key in every locale. Related-list navigation may use
an existing list menu; independent form navigation requires `Resource.Route`.

It also runs the real Lumi Catalog checker. Install `lumi-check`, set
`AULA_LUMI_CHECK` to its executable or JavaScript entry, or use the neighboring
Lumi checkout's built checker. It otherwise uses `npx @duxweb/lumi-check`.
Without Node.js, it logs that Catalog checking was skipped and still runs all
static checks. `aulatest.CheckPages` is available for filesystem-only checks.

A credential form may keep its layer open after saving to show a one-time result.
Set `FormPage.resultPath` to a page-state path; `on.saved` can then switch to a
read-only result bound to that response. Keep secrets inside the layer's state,
never in `openDrawer` parameters or navigation URLs. Closing the layer discards
that state. Ordinary create/edit forms still close on `saved`.

Document ingestion uploads immediately rather than submitting a second form.
Use native `Form`/`FormField` layout with `Upload.upload.url` pointing to the
resource's multipart endpoint, then invalidate that resource and close the layer
on `change`. An explicit multipart URL replaces the host's default signing flow;
ordinary media uploads continue to use the configured storage flow. For a date
that the API stores as an instant, use `DateTimePicker.valueFormat: "iso"`.

## Language and API-backed dashboards

The initial locale matches `Accept-Language` against registered module locales,
with `en-US` as fallback. Explicit `FrontendConfig.I18n` values take precedence.
Lumi's HTTP client already reads the current locale per request and sends it as
`Accept-Language`.

Dashboard endpoints return numeric values, timestamps and translation keys.
Keep fixed metric and system labels as `$t` expressions in JSON. A dynamic
`RecordList` row may provide `titleKey`, `titleParams`, `status.labelKey` and an ISO
`timestamp`; the frontend translates and formats these again when the user
changes language. Do not translate dashboard text in Go.

Admin branding uses a shared one-minute memory cache. After a settings transaction
commits, call `kit.InvalidateBranding()`. The system preferences and generic setting
controllers already do this; failed reads are logged and are retried.
