# Admin pages in modules

Module pages are Lumi JSON Specs embedded in the module under `pages/`. This page covers the Aula conventions. The full component and visual rules live in the Lumi skill (`dux-js/.claude/skills/lumi/admin-ui-rules.md`).

## Module structure

```text
<module>/
  module.go          # Assembly, models, seeds and preset menu groups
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
page is reserved for behavior the JSON components cannot express. Standard list
pages MUST use the JSON `ListPage` component; when a list page must be written
in JavaScript, it MUST render `admin.LumiListPage` (using `views`, `search`,
`panel`, and `grid`) rather than stacking custom form inputs above a bare
`admin.LumiDataGrid`. Form controls inside forms, modals and drawers MUST use
the default (`md`) size and full (`100%`) width; segmented controls inside
modals/drawers MUST set `fullWidth`.

## Routes, menus, permissions: who owns what

| Concept | Owner | What it is |
| --- | --- | --- |
| Page route | Code | A frontend address with its page source, default title and icon. Registered by a module; an administrator cannot change it |
| Permission | Code | A permissioned API route. Its name, `<module>.<resource>.<action>`, is the permission |
| Menu | Database | A tree of groups, page routes, external links and iframes that administrators arrange |
| Role | Database | A list of permission names |
| Text | Code, then database | Each module's `locales/<locale>.json`, merged into one table per locale. Administrators may add languages and replace texts; see [Languages and language packs](#languages-and-language-packs) |

A page stays reachable when no menu points at it, so deleting or moving a menu
never changes which pages exist or who may use them. To stop someone using a
page, withdraw the permission from their role: the menu then disappears by
itself.

### Page routes

`kit.Pages().Add` registers a page. Routes in `/admin/manifest.json` come only
from here.

```go
kit.Pages().Add(aula.PageRoute{
    Name: "shop.report.show", Path: "/shop/report", Page: "pages/report.json",
    Title: "Sales report", TitleKey: "shop.report", Icon: "chart",
})
```

Set `Page` for a JSON page or `Module` for a JavaScript page, never both. When
`Name` is also the name of a permissioned API route, the page requires that
permission. A path with parameters, such as `/articles/{id}/edit`, is a valid
route but cannot be chosen for a menu.

### Resources

`aula.Resource[T]` composes Runa resource and CRUD registration, with
`page`/`pageSize` query fields and a `data` list field, and registers the
resource's pages, preset menu and permission text in one place:

```go
return aula.Resource[model.Role](kit, "system.role", "/roles").
    Label("Roles", "system.roles").Parent("system.access").
    FrontendPath("/system/roles").Page("pages/roles.json").
    CRUD(func(b *crud.Builder[model.Role, *oro.ModelQuery[model.Role]]) {
        // Keep this resource's actions, validation, formatters and hooks here.
    }).Register()
```

- `Label` is required. It names the resource in the role editor, and is the
  default title of its pages and menu.
- `Page` registers the list page route, `<name>.list`, at `FrontendPath`
  (which defaults to the API path) and a preset menu for it.
- `Parent` and `Sort` say where that preset menu goes.
- `Route("edit", "/articles/{id}/edit", "pages/articles-edit.json")` registers
  an addressable page for a large form. It has no menu.
- JSON decides whether create and edit open in a modal or a drawer; Go does not
  declare the form container.

The page under `pages/` reads and writes the API resource path, relative to
`/api/admin`: system roles use `resource: "roles"` and open at `/system/roles`.
`kit.Resources()` exposes the associations for module checks. `Store` can keep
domain-specific persistence while retaining the same CRUD endpoints and hooks.

The low-level route resource returned by `kit.Admin().Resource(...)` is named
`aula.AdminResource`; its fluent methods and the `aula.Typed*` helpers retain
their behavior. Runa CRUD's two type parameters include the query type.

### Preset menus

Modules declare where their pages sit by default. Declarations are not the
navigation: they seed it.

```go
kit.Menus().Add(menu.Dir("shop", "Shop").LabelKey("shop.title").Icon("store").Sort(300).Children(
    menu.Dir("shop.sales", "Sales").LabelKey("shop.group.sales").Sort(10),
))
kit.Menus().Add(menu.Preset("shop.report.show").Parent("shop.sales").Sort(20))
```

The first level is the module, shown in the first sidebar column; a directory
below it is a titled group in the second column.

- Preset menus are written to the stored tree when a module is **installed**
  and when an administrator chooses **Sync menus**. An ordinary start adds
  nothing, so a menu an administrator deleted stays deleted.
- A stored menu keeps no title or icon until an administrator enters one. It
  inherits them from its page route, or from its `menu.Dir`, so a changed
  default in code reaches every menu that was not edited.
- Stopping a plugin hides its menus, because its pages are gone, and keeps the
  rows; starting it again restores them in place. Uninstalling it deletes them.
- The installer's page is served alone until installation completes and is
  never stored as a menu.

The system module stores the tree in `system_menus` and answers the
`aula.MenuTree` request; without a handler, navigation is the preset tree.

### Permissions

A permission is the name of a permissioned route. CRUD produces `list`, `show`,
`create`, `edit` and `delete`; any other route under the resource is a custom
action. Nothing is configured by hand in a database, so code and stored
permissions cannot drift apart.

- Roles store permission names only. A new action is granted to nobody until
  an administrator ticks it.
- Saving a role drops names that no longer exist, and adds a resource's `list`
  whenever another of its actions is granted.
- Routes marked `SkipPermission` are not offered. Superusers skip checks.
- A route name starts with its module: `<module>.<resource>.<action>`. A name
  with no resource segment, such as `knowledge.search`, is its own resource
  with the single action "Access".

The role editor shows module → group → resource → action. Groups follow the
**preset** menu in code, not the stored one, so rearranging menus does not
reshape the tree. Each level takes its text from:

| Level | Text |
| --- | --- |
| Module | The `LabelKey` of its top-level `menu.Dir`; otherwise `<module>.title` |
| Group | The `LabelKey` of the preset group |
| Resource | `aula.Resource(...).Label`, or `kit.Permissions().Resource(name, label, labelKey)` for routes registered by hand |
| Standard action | `aula.action.<action>`, defined once in Aula for every module |
| Custom action | `.Meta("labelKey", "<module>.action.<name>")` on the route, then its summary |

```go
kit.Permissions().Resource("shop.report", "Sales report", "shop.report")
kit.Admin().Resource("/shop/orders").Name("shop.order").
    Post("refund", "/{id}/refund", refund).Meta("labelKey", "shop.action.refund")
```

A missing translation shows the English text declared in code, never a key.
Do not define keys starting with `aula.` in a module: the merged table rejects
duplicates.

In a page, show a control only to administrators who may use it:

```json
{ "type": "Button", "props": { "label": { "$t": "system.action.create" } }, "visible": { "$can": "system.role.create" } }
```

The API checks the permission on every request regardless.

## Lists

A list page searches, switches views and edits simple values in place; the
resource declares what its API accepts for each.

```go
return aula.Resource[model.Administrator](kit, "system.administrator", "/administrators").
    Label("Administrators", "system.administrators").
    Search("Username", "Name").                 // answers ?keyword=
    Filters(filter.Eq[bool]("enabled"),         // answers ?enabled=true
        filter.Eq[int64]("role_id")).           // answers ?role_id=2
    DateRange("created_at", "CreatedAt").       // answers ?created_at[gte]=…&created_at[lte]=…
    Page("pages/administrators.json").Register()
```

- `Search(fields...)` answers the `keyword` query parameter: a row matches when
  any of the fields contains the text. A `ListPage` shows its search box unless
  the page sets `"search": false`, so a list without `Search` should set that.
- `Filters(...)` takes Runa CRUD filters. A page turns them into tabs with
  `views`, e.g. Enabled and Disabled over `filter.Eq[bool]("enabled")`.
- `filterFields` on the page sets filters beside the search box; more than four,
  or `"filterLayout": "panel"`, put them behind a Filters toggle. A field with
  `source: { "resource": "roles", "labelField": "name" }` loads its options from
  that resource. Each filter needs its `Filters` or `DateRange` entry here.
- `Names(field, nameField, load)` adds a related record's name to each list
  row, for a column with `"labelField": nameField`. `NamesOf[model.Role](kit, "Name")`
  loads a module's own table; to display names from another module, query its
  `contract/` request event through an `aula.NameLoader` instead of reading its
  database table. Give such id fields `json:",omitzero"` so an empty one reads
  back as absent and the form's select shows its placeholder; a cleared select
  sends null, which saves as zero.
- `DateRange(name, field)` answers `name[gte]` and `name[lte]`; a bare date
  covers its whole day in the server's time zone.
- A `kind: "switch"` column, or any column with `editable`, saves the one
  changed field with `PUT <resource>/<id>`. CRUD's edit action applies only the
  fields that are sent, so nothing else is needed; a route written by hand must
  accept a partial update before its page offers this.

## Create and edit

A list page has one page route. Create and edit are not routes: the list opens them with `openDrawer`.

```json
{ "action": "openDrawer", "params": { "src": "/admin/assets/system/pages/roles-create.json", "mode": "modal", "size": "md" } }
{ "action": "openDrawer", "params": { "src": "/admin/assets/system/pages/roles-edit.json", "id": { "$state": "/$item/id" }, "mode": "modal", "size": "md" } }
```

| Form size | Container |
| --- | --- |
| Up to about 5 short fields | `mode: "modal"` |
| Larger forms, or any form with a textarea | `mode: "drawer"` |
| Articles, products and other long content | A separate page route, added with `Resource.Route` |

The edit page reads `{ "$state": "/drawer/id" }` and closes with `on.saved: { "action": "closeDrawer" }`. Give each form a specific translated title, such as `<module>.page.<resource>.create.title`.

Return field errors as `errors: [{ "path": "title", "message": "…" }]`, using
the field's name relative to the form values. Lumi shows them beside the bound
`FormField`. Settings group writes validate before saving and commit in one
transaction; an empty site title returns HTTP 422.

## Dictionaries

A dictionary is a list of options that records store by value, such as a
customer's source or a ticket's type. Use one when administrators should be
able to rename, recolour, reorder or add options. A value that program logic
branches on is still declared in code, as a declared dictionary, so it cannot
be deleted. Booleans are a `Switch`, and records of another table are a
`source` with a `resource`, never a dictionary.

A module declares the dictionaries its code relies on:

```go
kit.Dictionaries().Register(aula.DictionaryDefinition{
    Code: "crm.customer_source", Label: "Customer source", LabelKey: "crm.dict.source",
    Entries: []aula.DictionaryEntry{
        {Value: "web", Label: "Website", LabelKey: "crm.dict.source.web", Tone: "info", Sort: 10},
        {Value: "ads", Label: "Advertising", LabelKey: "crm.dict.source.ads", Tone: "warning", Sort: 20},
    },
})
```

- A code is lowercase segments joined by dots, prefixed with the module name
  (`crm.customer_source`). A value is letters, digits and `_ . : -`; records
  store it, so it never changes. Tones are `neutral`, `primary`, `success`,
  `warning`, `danger` and `info`.
- In **System → Dictionaries** administrators add their own dictionaries and
  entries. In a declared dictionary they can rename, recolour, reorder or
  disable an entry, and restore its defaults, but not delete it or the
  dictionary. Labels are entered per language.
- `kit.Dictionaries().Get(ctx, code)` returns the entries with those changes;
  `Has(ctx, code, value)` checks that a submitted value is an enabled entry.
  Validate dictionary fields with it in the resource's `Before` hook.
- `GET /api/admin/dictionaries/{code}` returns `{ value, label, tone, disabled }`
  rows in the reader's language. Every signed-in administrator may read it,
  so a form needs no dictionary permission.

Pages read a dictionary by code. Options and labels are cached once per page,
however many fields and columns use them.

```json
{ "type": "Select", "props": { "value": { "$bindState": "/values/source" }, "source": { "dictionary": "crm.customer_source" }, "clearable": true } }
{ "field": "source", "label": { "$t": "crm.field.source" }, "dictionary": "crm.customer_source" }
{ "field": "source", "label": { "$t": "crm.field.source" }, "widget": "select", "source": { "dictionary": "crm.customer_source" } }
```

- `Select`, `MultiSelect`, `RadioGroup` and `CheckboxGroup` take
  `"source": { "dictionary": "…" }`. Disabled entries are not offered, but the
  one a record already holds keeps its label. For a numeric column add
  `"valueType": "number"`.
- A table column with `dictionary` shows the label as a coloured badge (`tags`
  for a list of values); an `editable` column offers the enabled entries.
- A filter field's `source` takes a dictionary the same way.
- In a JS page use `runtime.lumi.useDictionary(code)`, which returns `options`
  and `find(value)`.

## Settings

Module settings belong on the system settings page. The system module's `pages/settings.json` is an empty `SettingsPage` frame. Every section is added by a module, the system's own Site, Uploads and Notices included. The page is assembled per reader from the `aula.settings.sections` event, so a plugin process adds a section the same way a built-in module does.

```go
kit.AddSettingsSection(aula.SettingsSection{
    Name: "ai", LabelKey: "ai.settings.section", Icon: "sparkles", Sort: 100,
    Page: "settings/ai.json", // or Fragment: inline JSON
    Settings: []aula.SettingDefinition{
        {Key: "ai.enabled", Default: "true", Type: aula.SettingBool},
        {Key: "ai.assistant", Type: aula.SettingNumber},
    },
})
kit.ValidateSettings("ai", func(ctx context.Context, values map[string]string) map[string]string {
    return nil // messages by field
})
```

- **The fragment.** It lives under the module's `settings/` directory and has the shape `{"state", "elements", "children"}`. The children are the section's cards, which are shown while the section is chosen. Element ids must not clash with another section's ids.
- **Saving.** A card is a `SettingsForm` with resource `system/preferences` and id `<group>`. It reads and saves `GET`/`PUT /system/preferences/{group}` for every setting whose key starts with `<group>.`. Only groups that some section declares are served.
- **Types.** `Type` sets how a value travels: text, bool, number, or image (a list of at most one URL).
- **Checks.** `ValidateSettings` runs through the `aula.settings.validate` event before a group is saved.
- **Permission.** A section's `Permission` hides it and refuses its groups to readers without that permission.
- **Branding.** `site.*` and `login.*` also brand the admin title and the sign-in page.
- **Own endpoints.** A section may still use its own endpoint, as Uploads does with `system/config`.

## Text

Every label is a locale key (`{ "$t": "<module>.…" }`) defined in each `locales/*.json` file. Locale files are part of the module and are served from `/admin/i18n/{locale}`.

## Automated module checks

Call `aulatest.CheckModule(t, moduleRoot, moduleFS, locales,
aulatest.Options{Module: "system", Kit: app.Kit()})` from a module test. The
helper checks source placement, assembly-only roots, service transport imports,
controller dependencies, API/page associations, drawer sources, translated UI
text and every referenced key in every locale. It also checks that permissions
can be read: permissioned route names start with the module, every resource is
declared, resource, group, page and custom-action label keys exist in every
locale, a non-standard action declares a `labelKey`, no key starts with
`aula.`, and each preset menu names a registered page route. Related-list navigation may use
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

All empty states must use Lumi empty components — never bare `<p>` or `<div>`
centered text. Standalone page-level empty states (outside a bordered table or
card) use `admin.LumiEmptyState` with `surface: 'dashed'` for empty collections
(or `'card'` for recoverable status/error states), a concise single-line
`reason`, and action buttons passed via `actions`. Empty states inside an
already-bordered card, inspector, or popover use `ui.LumiEmpty` with
`surface: 'plain'` (`size: 'sm'` in cards/inspectors, `size: 'xs'` in
popovers) to avoid nested borders. Multi-level/hierarchical choices (menu
groups, departments, categories, folders, regions) return tree options
(`{ value, label, children }`) and use `ui.LumiCascader` (with
`changeOnSelect: true` when non-leaf groups are selectable) rather than
flattening paths with `" / "` inside `LumiSelect`. For structured key-value or
list configuration fields, use `ui.LumiRepeater` + `ui.LumiRepeaterRow` instead
of
raw JSON textareas, and serialize rows to JSON on submit.

## Language and API-backed data

There is one set of translation files: each module's `locales/<locale>.json`.
Aula merges them into one table per locale, cached until a module is added or
removed or the languages are set, and a duplicate key is an error; prefix
every key with its module.

| Where text appears | Translated by | How |
| --- | --- | --- |
| Page JSON (`$t`) | Browser | The merged table from `/admin/i18n/{locale}` |
| Navigation | Browser | The manifest carries `labelKey`, plus `labels` by locale when an administrator entered titles |
| Data an API returns, such as the permission tree and the menu editor's tree | Server | `kit.Translator(ctx)` |

The chain for server-translated data is: Lumi sends the interface language as
`Accept-Language` on every data request → `kit.Locale` matches it against the
registered locales, falling back to `en-US` → `kit.Translator(ctx)` returns
`func(key, fallback string) string` over the merged table.

```go
translate := kit.Translator(ctx)
label := translate("shop.report", "Sales report")
```

A menu title an administrator enters is stored per language. The title shown
is the one entered for the current language, then the translated default of a
page or preset group, then a title entered for another language, English first.

The initial locale matches `Accept-Language` against the locales on offer,
with `en-US` as fallback. Explicit `FrontendConfig.I18n` values take precedence.

Dashboard endpoints return numeric values, timestamps and translation keys.
Keep fixed metric and system labels as `$t` expressions in JSON. A dynamic
`RecordList` row may provide `titleKey`, `titleParams`, `status.labelKey` and an ISO
`timestamp`; the frontend translates and formats these again when the user
changes language. Do not translate dashboard text in Go.

Admin branding uses a shared one-minute memory cache. After a settings transaction
commits, call `kit.InvalidateBranding()`. The system preferences and generic setting
controllers already do this; failed reads are logged and are retried.

### Languages and language packs

Module files are the base of every text. On top of them the asset registry
keeps one replaceable layer, set as a whole with
`kit.AssetRegistry().SetLanguages(assets.Languages{...})`:

| Field | Effect |
| --- | --- |
| `Overrides` | `locale → key → text`. An override wins over the module's text; an empty one is ignored |
| `Added` | Locales that exist without a module file. A locale with overrides is listed too |
| `Disabled` | Locales that are kept but not offered. `en-US` is the fallback and is never disabled |
| `Names` | Display names for the language switcher. A locale without one keeps its built-in label |

`Locales()` lists what is on offer, `AllLocales()` includes disabled locales,
`BuiltinLocale` tells a locale with a module file from an added one, and
`ModuleMessages`/`ModuleText` read the module text beneath the overrides.
`Messages`, `Translate`, `kit.Locale` and `kit.Translator` all see the layer.
The registry knows nothing about storage: the module that owns the data
loads it at boot and sets it again after every write.

The system module is that owner. **System → Languages** stores languages in
`system_languages` and texts in `system_translations`:

- **Add a language** with a code such as `fr`, `fr-FR` or `zh-Hant` and a
  name. It is offered at once and starts empty. A key it lacks is not filled
  in on the server: Lumi falls back to `en-US` in the browser, and
  `kit.Translator` returns the English text the caller passed.
- **Change a text** of any language in place. Clearing it, or entering the
  module's own text, removes the override.
- **Disable** a language to hide it from the switcher, `/admin/i18n` and
  request matching. A built-in language can be disabled but not deleted;
  deleting an added language deletes its texts.
- A built-in language has a row only once it was renamed or disabled.

A language pack is one JSON object of `key: text`, the format of a module
locale file:

```json
{ "system.title": "Système", "system.roles": "Rôles" }
```

- **Export** downloads the texts in effect for a language, module files and
  overrides together. **Export missing** downloads the keys it lacks, each
  with the English text, as a template for a translator.
- **Import** stores a pack as overrides in one transaction and reports
  `{ imported, unchanged, unknown }`. A key must exist in `en-US`: keys no
  module defines are skipped and counted as unknown. An entry is unchanged
  when it is empty, equals the module text, or still holds the template's
  English. A pack is at most 2 MiB.

`/admin/i18n/{locale}` is sent with `Cache-Control: no-cache` and an `ETag`
of its content, so the browser asks on every load and receives `304` while
nothing changed; a changed text shows after a reload. A disabled or unknown
locale answers `404`. The layer lives in each process: another instance of
the application picks a change up when it next starts.

## Custom styling with Lumi public utility classes

Aula's bundled `lumi-admin.css` includes a curated set of pre-compiled, theme-aware Tailwind utility classes and semantic surface containers so JSON Spec pages, JS page modules, and plugins can style layouts without rebuilding the frontend:

- **Surfaces & status colours**: `bg-body`, `bg-card`, `bg-subtle`, `bg-muted`, `border-border`, `{bg,border}-{brand,success,warning,danger,error,info}` (with `/{10,15,20,50}` tints), and contrast-safe text classes `text-foreground`, `text-muted-foreground`, `text-success`, `text-warning`, `text-danger`, `text-error`, `text-info`.
- **Layout & spacing**: `flex`, `inline-flex`, `{sm:,md:,lg:,}flex-{row,col}`, `flex-wrap`, `items-*`, `justify-*`, `grid`, `{sm:,md:,lg:,}grid-cols-{1..6}`, `col-span-{1..6,full}`, `{p,px,py,pt,pb,pl,pr,m,mx,my,mt,mb,ml,mr,gap,gap-x,gap-y}-{0,1,2,3,4,5,6,8,10,12}`, `w-full`, `min-w-0`.
- **Typography & borders**: `text-{caption,label,body,title,section,page,metric}`, `font-{normal,medium,semibold,bold,mono}`, `truncate`, `tabular-nums`, `border`, `border-dashed`, `rounded-{item,control,panel,overlay,full}`.
- **Semantic boxes**: `lumi-box` (framed card), `lumi-box-subtle` (muted info/hint box), and `lumi-box-dashed` (dashed upload/placeholder box), all defaulting to 14px (`var(--lumi-fs-body)`).
- **Font weight rule**: All non-body UI chrome — navigation menus (active and inactive), menu badges, tabs, segmented controls, breadcrumbs, buttons, badges, keyboard hints, table headers, field/panel labels, sidebar list items, filter chips, and toasts — MUST remain regular weight (`font-normal` / `var(--lumi-font-weight-normal)`, 400) unless explicitly specified. Indicate active/selected states with surface fill, border, and foreground contrast rather than bolding; reserve heavier weights strictly for prose emphasis, primary page/card/dialog headings, and KPI metric values.
- **No middle-dot (`·`) separators**: Never use middle dots (`·`, `•`) to concatenate metadata, metrics, badges, headings, or inline labels. Separate inline metadata using **icon + text** pairs, badges, or clean layout spacing (`gap-*` / `--lumi-space-*`).
- **No counts in tabs**: Never put numbers or count badges inside tabs, view preset tabs (`LumiTabs`, `LumiPresetTabs`, `LumiListPage.views`), or segmented controls (`LumiSegmented`). Keep tab labels plain text only.
