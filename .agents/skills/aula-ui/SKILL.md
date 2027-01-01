---
name: aula-ui
description: Design, build, validate, and review Aula / Lumi Admin pages (JSON specs and JS pages) following the unified Lumi layout, scenario-based component selection, overlay, typography, i18n, and lumi-check rules. Use whenever creating, redesigning, or reviewing any admin list, search, form, modal, drawer, or settings page.
---

# Aula Admin UI — Scenario-Driven Component & Design Rules

Follow these rules whenever creating, editing, or reviewing any Aula Admin page (`pages/*.json`, `settings/*.json`, or `pages/*.js`). For copy-paste JSON recipes, semantic icon maps, Tailwind safelist, and JS runtime split, read **`references/patterns.md`**.

## 1. JSON-First Ladder & Page File Naming

- **Never Reinvent**: Always use Lumi's 144 built-in Catalog components and 24 actions first (inspect via `npx -y @duxweb/lumi-check@0.3.0 describe <Component>`).
- **Authoring order**: Pure JSON Spec (`pages/*.json`) → JS module page (`pages/*.js`, only when custom orchestration cannot be expressed in JSON) → custom React component last.
- **Custom components & frontend customization (zero base rebuild)**: Never clone/rebuild `dux-js` just to add components. Drop plain ESM JS or a pre-compiled single-React ESM bundle into `<project-root>/public/admin/ext/index.js` (+ optional `index.css`, auto-discovered in `aula-starter` with zero Go edits) or `<module>/ext/index.js` (`kit.Assets`), using `runtime.jsonRender.useBoundProp` for two-way bound editors/inputs. Use `public/admin/assets/<module>/pages/<file>.json` for single-page overrides, and `FrontendConfig.Base` / `AULA_FRONTEND_DIR` only when self-building the full base. Full 4-way matrix & recipes: **`references/patterns.md` §8**.
- **Page file naming**:
  - `pages/<resource>.json` — primary `ListPage` / `DashboardPage` / `SettingsPage`
  - `pages/<resource>-form.json` — create/edit `FormPage` (opened via `openDrawer` modal/drawer)
  - `pages/<resource>-<action>.json` — action drawer/modal (e.g. `members-adjust.json`)
  - `settings/<section>.json` — settings fragment
  - **`openDrawer.params.src` MUST be an absolute module asset URL** (`"/admin/assets/<module>/pages/<file>.json"`), never relative `"pages/<file>.json"` (enforced by `aulatest`).

Prefer a single form for create and edit. If the two pages need distinct roots, actions or permissions, put their common element map in a sibling file such as `levels.elements`. Set `"sharedElements": "levels.elements"` beside `root` and `elements` on each page. Use unique IDs across shared and local maps. Aula expands the map before validation and serving. Validate the expanded pages with `aulatest`.

## 2. Scenario → Component Decision Matrix

### A. Page & Container Scenarios

| Scenario | Mandatory Component / Pattern |
| :--- | :--- |
| Standard CRUD / log / search list | `ListPage` (Mode A: top `filterFields` + `columns`; `slots.summary` for KPI/`StatStrip` below title) |
| List needing persistent tree or workbench filter | `ListPage` (Mode B: native `aside` slot with `TreeFilter` + `columns`/`grid`) — NEVER custom split CSS Grid |
| Create/Edit ≤ 5 short fields | `openDrawer` (`mode: "modal"`) + `FormPage` |
| Create/Edit > 5 fields or any textarea | `openDrawer` (`mode: "drawer"`, stable `id`) + `FormPage` |
| Long-form content (articles, products) | Dedicated route (`Resource.Route`) + `FormPage` |
| System / module settings | Author as a `settings/<module>.json` `SettingsForm` fragment (explicit `id` for `GET/PUT /{resource}/{id}`) hosted inside the unified **System Settings** page — **NEVER** create a standalone `pages/settings.json` `FormPage` + sidebar menu for single-form settings |
| Top-level function rail | Prefer two Chinese characters per label. Only use three or four when a shorter name would be unclear. Never exceed four Chinese characters or rely on truncation. Keep the secondary menu and page title descriptive. Use `<directory-alias>.rail` for top-level directories and `<route-name>.rail` for top-level pages in both `en-US.json` and `zh-CN.json`. |
| Module sidebar navigation (>= 5 pages) | Group items by functional domain into 2–4 semantic 2nd-level `menu.Dir("<module>.<group>", ...)` subgroups (2–4 items each, with `LabelKey("<module>.group.<group>")`) — **NEVER** dump 5+ module pages into one flat list |
| 2D permission / routing / toggle matrix | `ChoiceMatrix` (`rowsSource` × `columnsSource`, `slots.rowStatus`, `slots.rowActions` + `activeRow`) inside `FormPage` or `SettingsForm` |
| Read-only record detail (drawer) | `openDrawer` (`mode: "drawer"`, `size: "md"`) + `Query` (`operation: "one"`) → `DetailPage` (`fields: []`, auto-lifts title to sticky drawer header with `×` + scrollable body) composing **summary card strip + grouped row lists**: optional error/status `Alert` → KPI `StatStrip` (3–4 metrics) → grouped `Heading` (`h4`) + `DescriptionList` (`layout: "rows"`, `bordered: true`, `span: "full"` for long values). Format timestamps locally (`YYYY-MM-DD HH:mm:ss`), never raw UTC ISO or cramped multi-column field grids |
| KPI / Analytics / Monitoring dashboard | 3-band `LumiPage` + `LumiPageHeader` (`LumiSegmented` time range + conditional `LumiDateRangePicker` for `custom` + optional `clearable` dimension filter + CSV `Export`, no manual refresh button unless explicitly requested) → 5-card `LumiMetricCard` strip (sparklines + success rate + paid vs bonus separation) → 2:1 equal-height trend and composition cards with a full-width ledger below → weighted bottom grid (`1.45fr : 1fr` when pairing a 6–7 column breakdown table with `LumiProportionList`). Always use silent visibility-aware auto-refresh; see **`references/patterns.md` §9** |
| AI workspace | `AgentWorkspace` |

### B. Form Inputs & Action Drawers (Strict No-Downgrade Rules)

| Data / Field Scenario | Mandatory Component | Forbidden Anti-Pattern |
| :--- | :--- | :--- |
| **ANY relational foreign key (`*_id`)** — users, members, plans, models, channels, categories, drivers (in create/edit forms, action drawers, OR filters) | Async searchable **`Select` / `MultiSelect`** (`source: { resource, valueField, labelField, searchField, pageSize, dependsOn }` + `filterable: true`, `clearable: true` when optional), **`RecordPicker`** (large multi-column tables), or **`TreeSelect` / `Cascader`** (trees) | **NEVER** `Input` or `NumberInput` asking admins to type raw IDs or internal codes |
| **Read-only summary/context inside an Action Drawer/Modal** (e.g. current points, balance, member info) | **`DescriptionList` / `StatStrip` / `MetricCard`** (or neutral `bg-subtle` summary block) | **NEVER** disabled `Input` fields with `"请输入..."` placeholders |
| **Dynamic flat / parallel field settings & key-value maps** (extra headers/params, metadata, webhook headers, overrides) | **`Repeater` + `RepeaterRow`** (`layout: "table" \| "card"`, `repeat: { statePath, key }`, `$bindItem`) | **NEVER** raw JSON `CodeEditor` or `Textarea` (reserve `CodeEditor` strictly for code/SQL/templates/YAML/nested DSLs) |
| **Backend-schema-driven driver/channel config** | **`SchemaFields`** (`source` + `match` + `valueFormat: "json" \| "object"`, optional `dependsOn`) | **NEVER** raw JSON `CodeEditor`/`Textarea` or hand-written JS page |
| **Multi-dimension config** (multi-type × multi-locale) | **`CheckboxGroup` + dynamic `Tabs`** (`visibleValues`, nested `hideSingleBar: true`) + linked `Select.source.filters` | Creating N separate `(type × locale)` CRUD rows |
| Small enum (≤ 6 options) | `Segmented` (requires `ariaLabel`) / `RadioGroup` / `TagSelect`; in advanced FilterBar use `widget: "chips"` | `Select` for tiny static enums in advanced filter panels |
| Date / DateTime / Time / Range | `DatePicker` / `DateTimePicker` / `TimePicker` / `DateRangePicker` | Plain `Input` with `"YYYY-MM-DD"` placeholder |
| Number / Boolean / String list | `NumberInput` / `Switch` (binds `value`, NOT `checked`) / `TagsInput` (`string[]`) | Plain text `Input` / comma-separated string |
| Icon / Color / Avatar / File / RichText | `IconPicker` & `ColorSwatches` (on separate full-width rows) / `ColorPicker` / `AvatarPicker` / `Upload` / `RichText` | Placing `IconPicker` & `ColorSwatches` side-by-side in 2 cols |

### C. List Table Column Scenarios

- **Check the host first.** Aula embeds Lumi Admin v0.3.0 (`base/VERSION`). Use the matching `@duxweb/lumi-check@0.3.0` Catalog. An explicit `AULA_LUMI_CHECK` or a checker on `PATH` takes precedence over the `aulatest` fallback. Rebuild applications to update embedded assets; a newer CLI does not change the deployed runtime.
- **Image preview.** On `Table`, `DataGrid` and `ListPage`, enable `imagePreview: true` on an `entity` column with `imageField` to open loaded thumbnails or avatars in the lightbox without activating the row. Preview is off by default.
- **Lumi v0.2.2 pagination.** JSON `ListPage` starts at 20 rows. `pageSizeOptions` offers `[10, 20, 30, 50, 100]` plus a custom positive integer; `false` hides the chooser. Changing size resets to page one with filters intact. Use `syncWithLocation` to restore page, size and sort from the URL.
- **Lumi v0.2.2 totals.** On `ListPage`, `DataGrid` or `Table`, use `showSummary` with `columns[].summary` (`sum`, `avg`, `count`, `min`, `max`) for top-level page rows. Use `showGrandSummary` with `grandSummary` or a filtered JSON `ListPage` / React `useTable` `aggregate` request for all matching records. Omit a column's `summary` to skip page calculation but allow a supplied grand total; `summary: "none"` hides both values. Keep `slots.summary` for KPIs.
- **Aula table weights.** Lumi supports `headerBold` and `columns[].bold` but Aula leaves both off by default. Both total rows are opt-in and Lumi defaults `summaryBold` to `true`. On a supporting runtime, explicitly set `summaryBold: false` whenever showing either row. Use shared component props and semantic tokens, never hard-coded visual values or page-specific overrides.

- **Leading `id` column (`#`) & default sort**: Ask the user whether an `id` column is needed when designing a new admin list page (unless already specified). Whenever a list includes an `id` column, ALWAYS place `id` as the **first column** with header label `"#"` (compact width e.g. `"72px"`, `"sortable": true`). Default to **`id DESC`** for records/logs/orders/users, and **ascending** (`sort ASC, id ASC` or `id ASC`) for categories, menus, departments, dictionaries, and ordered lists.
- **Proactive sortable columns**: For naturally sortable fields—timestamps (`created_at`, `updated_at`, `paid_at`, `expires_at`), numeric amounts/prices/credits/tokens/durations, counts, `id`, and `sort` order—proactively set `"sortable": true` on the column AND honor the matching `?sort=<field>` / `?sort=-<field>` query parameter on the backend list endpoint.
- **Relational columns**: NEVER display raw `*_id`. Preload relations on the backend (Oro `HasOne`/`BelongsTo` + `.With(...)` or batched lookup) and render `kind: "entity"` (`avatar: true`, `imageField`, `descriptionField` for people; `descriptionField` + optional `imageField`/`iconField`+`colorField` for entities). Unbound rows MUST return `""` (never `"-"`) so `LumiTable` renders `—` without a generated avatar.
- **Media + text columns** (templates, products, articles): ALWAYS use `kind: "entity"` + `imageField` (+ `descriptionField`, `imageFit: "cover" | "contain"` defaulting to `"cover"` center-crop fill, `imageRatio: "square" | "landscape" | "portrait"`). Missing/broken images automatically render a uniform placeholder frame so every row aligns — NEVER hand-roll custom `<img>` cells or omit the media box.
- **Copyable keys / tokens / order numbers**: Use `kind: "code"` with `copyable: true` (and optional `copyField` when displayed text is masked/shortened).
- **Status / enums**: Use `kind: "badge"` with `valueMap` + `toneMap`.
- **Paired / multi-metric columns** (e.g. input/output/cache tokens, duration + TTFT): Merge related metrics into one `kind: "metrics"` column (`metrics` array with `row: 1 | 2`, `icon`, `tone`, `colorValue`, `hideEmpty`, plus optional `metricPopover` for hover/click breakdown) instead of splitting into multiple sparse columns, and show the full itemized breakdown inside the detail drawer.
- **Adaptive human-readable units (duration, byte size, large counts)**: NEVER display raw large milliseconds (`22496`), raw bytes (`5242880`), or raw large token limits. Auto-scale durations (`ms` → `s` → `m s` → `h m`, e.g. `320 ms`, `22.5s`, `2m 6s`), file/payload sizes (`B` → `KB` → `MB` → `GB`), and large capacities (`128K`, `1M`); omit fixed units like `(ms)` or `(KB)` from headers and keep the raw numeric field in the payload for sorting while displaying the right-aligned formatted `*_label`.

## 3. ListPage, Overlays & Form Chrome Rules

- **Text-only settings labels**. NEVER add icons to settings form titles, field labels or toggle names. Omit `icon` from SettingsForm, LumiSettingsRow and LumiToggleRow. Align each label with its description. Section navigation and action buttons may use icons.
- **Settings descriptions are required**. NEVER leave a setting without localized help. Give each section and card a description and every field, switch, upload or repeater a visible help line explaining its effect, limit or fallback. Aim for one line at normal desktop width in every locale. Allow wrapping on narrow screens and never truncate guidance.
- **No terminal punctuation in UI copy**. NEVER end interface text with sentence punctuation or an ellipsis, including headings, labels, descriptions, hints, placeholders, button text and feedback. Apply this to all locales and fallbacks. Preserve punctuation inside text, technical values and user content.
- **No idle settings footer**. Default to automatic saving on selection or on blur or Enter for text. NEVER show a permanent saved status, separator or empty footer. Show manual actions only for pending changes that require confirmation. Keep validation and failure feedback visible. Keep settings navigation dimensions stable when opening or switching sections.
- **Never replace an existing component without an explicit user request.** Check the project components and Lumi Catalog before writing UI. If an existing component supports the task, use it directly with its documented props, slots, variants and theme tokens. Do not recreate it in HTML, JSX or page CSS, or override its internals to imitate another version. A design reference or a general request to improve styling does not authorize a custom replacement. If a capability is missing, reuse the supported parts and implement only the missing behavior.
- **No manual refresh buttons by default**. NEVER add a manual refresh button to any page or component unless the user explicitly requests one. This includes text and icon-only buttons in JSON and JS/TS. Reload data on filter changes and after mutations, and use visibility-aware polling where needed.
- **`ListPage` built-ins**: Already renders `"All"` tab and keyword search — NEVER duplicate `"name": "all"` in `views` or `"widget": "search"` for `keyword` in `filterFields` (enforced by `aulatest`).
- **`ListPage` summary**: Put KPI / `StatStrip` summaries inside `slots.summary` (never wrap `ListPage` inside `Page` with stats above the title).
- **Unified Action / Toolbar / Footer Buttons**:
  - Compact action groups (table or list rows, card footers, inline controls and dense toolbars) MUST use icon-only buttons throughout. NEVER mix icon-only buttons with visible text-only or icon-plus-text buttons in the same group, even for the primary action or at narrow breakpoints. Use matching square targets, size and spacing, bundled icons, localized accessible names and hover/focus tooltips. For example, Sync, Edit and Delete must be three icon-only buttons. Keep destructive confirmation. Check this in both design previews and rendered pages.
  - **Concise labels + bundled icon** (non-compact groups only): Keep button text short and scannable (typically 2 Chinese chars / 1–2 English words, e.g. `添加`/`plus`, `获取`/`download`, `同步`/`refresh`, `导入`/`upload`, `导出`/`download`, `应用`, `保存`, `取消`); NEVER use verbose phrases like `同步官方价` or `解析并应用价格` (put detailed copy in drawer titles or field help).
  - **Uniform button size**: All text action buttons in headers, section toolbars, and drawer/modal footers use default `md` size (never mix `sm` and `md`).
  - **Hierarchy via inverted primary button only**: Use `appearance="solid"` (inverted button) exclusively for the single primary action per bar/footer, and `appearance="outline"` uniformly for every sibling secondary button — NEVER mix `ghost`/`soft` text buttons alongside `outline`/`solid` buttons in the same toolbar or footer.
  - **Dashboard charts**. Select `ui.LumiChart` with `type: 'column'` for vertical grouped series and `type: 'bar'` for horizontal amounts. Match repeated time labels by `series`, use `height: 'auto'` inside stretching cards, `precision: 2` for credits and money, and `showLegend: false` for a ring with its own breakdown. See §9 of `references/patterns.md`.
  - **Dashboard refresh**. Bind all filters to `query` in `runtime.lumi.useCustom({ url, method: 'GET', query, enabled, refetchInterval: 30000 })`. Use 60000 ms for business analytics. Disable incomplete custom ranges. The hook handles hidden tabs, visibility changes and stale requests. Render `result.data?.data` and show an initial loading state only while no data exists. Omit duplicate timers and visibility listeners.
- **Icon-only `rowActions`**: Bind `"activeRow": { "$bindState": "/list/row" }` on `ListPage` (enforced by `aulatest`). Pass `label` + bundled `icon` (never plain text buttons; never mix status badges into the `actions` column). See **`references/patterns.md`** for unified semantic icon mapping.
- **Default component sizing (never shrink proactively)**: Keep every component (inputs, selects, pickers, buttons, tabs, segmented controls, switches, tables, overlays) at its default size (`md`, `100%` width for form controls in overlays) unless there is a specific reason — NEVER proactively pass `size="sm"` / `size="xs"` to shrink components; reserve `size="sm"` + `shape="square"` + `appearance="ghost"` strictly for icon-only table row actions.
- **Explicit `clearable: true`**: Lumi pickers default `clearable` to `false`; EVERY **optional** `Select`, `MultiSelect`, `AutoComplete`, `TreeSelect`, `Cascader`, `Date*Picker`, `IconPicker`, and `ColorPicker` MUST set `"clearable": true`.
- **Mutually exclusive scopes**: Pair with `Segmented` (`ariaLabel`) + `visible` conditions instead of showing conflicting pickers simultaneously.
- **Destructive deletes**: Always confirm with `Popconfirm` (`ui.LumiPopconfirm`).

## 4. Visual, Typography & i18n Guardrails

- **Monochrome shell**: Color marks status only; one solid primary button per view; use borderless `rounded-panel bg-subtle` inside cards/drawers (no nested bordered cards).
- **Typography (14px floor; page title is the only weight exception)**:
  - **Minimum 14px for all content & descriptions**: Body copy, page/card/form descriptions, field help text, secondary copy, and table headers MUST use at least `var(--lumi-fs-body)` (14px / `text-sm`) — use `text-sm text-foreground` for primary text and `text-sm text-muted-foreground` for descriptions/secondary text (**never** use `.text-body`, which compiles to invisible `color: var(--background)`). Reserve 12px (`var(--lumi-fs-caption)` / `text-caption`) strictly for badges, pills, compact counts, and shortcut hints — never for descriptions or prose.
  - **Only the primary page title may be bold.** Use `font-normal` (400) for all other admin UI text, including list/entity names, table headers, card and section titles, dialog/drawer titles, KPI values, navigation, selected states, controls and messages. Never use `font-medium`, `font-semibold`, `font-bold`, `<b>`, `<strong>` or numeric weights above 400 for emphasis outside the page title. Use size, spacing and colour instead. Verify computed weights, including built-in component defaults. Preserve formatting in user-authored content.
- **Workspace width**: Fill the available width by default. Respect explicit user preferences, including a saved `fullWidth: false`; do not hard-code a maximum width on individual pages.
- **Clean chrome**: Never use middle-dot (`·`/`•`) separators; never put counts in tabs; keep Chinese tab labels equal-length & concise (`全部 / 业务 / 单页 / 表单`); valid `LumiButton` sizes are `'sm' | 'md' | 'lg'` only; always use `EmptyState` / `Empty` (never bare `<p>`/`<div>` empty text).
- **Safelist, bundled icons & JS namespace**: Use only compiled `public-utilities.css` utilities and verified bundled HugeIcons (full lists + `runtime.admin` vs `runtime.ui` split in **`references/patterns.md`**).
- **i18n & Global English-First Code**: Every user-facing string MUST use `{ "$t": "key" }` / `t('key', 'fallback')` with 100% `zh-CN.json` / `en-US.json` parity. All page source code, comments, English fallback labels, and test names/fixtures MUST be written in English; non-English UI strings belong strictly in `locales/<locale>.json`.

### Localized type names

- Every type identifier shown in Admin needs a localized display name. Use the same request-localized name in lists, badges, details, drawers, filters, selected values, forms and human-readable exports; translating only the column heading is insufficient.
- Render the backend-provided display field (for example `asset_label`) and option `label`. Keep `asset_code` or option `value` only for filtering, selection and submission. Never hard-code downstream code-to-name mappings in a shared page; use translated `valueMap` entries for closed enums.
- For missing or retired registrations, use the registered English name, then a localized unknown-type label—never a raw code, translation key or prettified identifier. Verify `en-US` and `zh-CN` with known and retired types, including edit-form echo and unchanged submitted codes.

### Admin navigation and selection

- Never render breadcrumb navigation in admin shells or pages, even when tabs are disabled. Do not append a parent path, separator or redundant return control to the page title. Use sidebar navigation and open tabs; keep necessary filters independently clearable.
- Use the shared table selection style. Mix the brand color into the table surface once at 4% for selected rows and 7% for selected hover. Fixed cells and actions must match the row, never stack translucent fills. Keep checkboxes, text weight and separators unchanged. No left accent stripe or per-page overrides.

### Search and retrieval

`LumiSearchBar`, `LumiSearchResults`, `LumiBookshelf` and `LumiContentList` are React-only Admin components, not JSON Catalog types. Keep `LumiPagination.hasNextPage` and callbacks in JS modules. Standalone JSON `Pagination` requires `page`, `pageSize` and `total`.

For ranked full-text search use `runtime.admin.LumiSearchBar` above `LumiSearchResults` in a stacked `LumiPage`. Use one mounted bar. Before search, stretch the page and set `landing` for a centered title, shared illustration, query and suggestions. Drop `landing` on submission, restore it on clear. For knowledge search put `minimumScore` next to `scope` in the bar. Keep title weighting automatic; omit extra filter rows, tags, drawers and top-K inputs. Use `LumiPagination` with `hasNextPage` below cursor results, not an invented total. Only no matches and no searchable collections use a full-width `LumiEmptyState` with `surface: 'dashed'` and distinct recovery actions. Never render raw highlight HTML, hard-code sample scores or show a BM25 score as a percentage. Keep retrieval, permissions and latest-request handling in the host.

### Collections and reading panes

In JS modules render `runtime.admin.LumiBookshelf` or `runtime.admin.LumiContentList` directly in `LumiListPage.results`. The host owns stable IDs, queries, navigation, permissions and mutations, not layout.

- Bookshelf: supply the title, brief imprint, icon name and `onOpen`. The single attached footer contains only a plain `getCountLabel`, `getStatus` (label and active flag) and a single overflow menu. No clickable counts, internal IDs, metric rows, switches or button groups.
- Reader: pass `search` and `pager` only once, to the reader. The component owns the title, overflow menu and metadata (processing status, availability, source and size). Use `renderBody` for content only. Never repeat the header, actions, collection name, technical identifiers or a details drawer in the body. Keep table mode for bulk operations.
- Use the shared `LumiMenu` without a group title. Every `getActions` entry requires a bundled icon, key, localized label and onSelect. Return only permitted actions and confirm destructive ones. No actions means no trigger. Do not add layout switches, free-form header/footer slots or page overrides. Check long names, large counts, read-only users and narrow containers before delivery.

### React panel tables

For a dashboard table use `admin.LumiDashboardCard` with `flush` and `ui.LumiTable` with `bordered: false`. Use built-in `datetime` and `badge` columns with `valueMap` and `toneMap`. Leave table headers, cell spacing, overflow and status rendering to Lumi.

Use `ui.LumiTable` with a stable `rowKey`, `ui.LumiSelect` for filters and `ui.LumiPagination` for paged data. On flat tables, `renderExpandedRow(row, index)` renders a detail row across the visible columns. Use `expandedKeys` and `onExpandedChange` for controlled expansion. Tree tables expand child records. Keep the React callback in the host module and out of JSON specs.

### Single sidebar

Pass `"layout": "single"` via `aula.FrontendConfig.App` or the panel manifest's `app`. Use `title`, `subtitle`, `logo` and meaningful menu icons. The standard desktop sidebar has a persisted 240px/64px toggle, 42px menu rows and directory flyouts. Use `"sidebar": map[string]any{"collapsible": false}` for fixed member navigation. The mobile drawer and dual layout work independently. Use Lumi semantic colour variables for brand gradients and SVG masks. Leave spacing and navigation state to Lumi.

### AI workspace and extensions

- Use the built-in `AgentWorkspace` and the configured Lumi transport. Register backend tools and mentions through Aula. Keep streaming, cancellation, token refresh and history ownership with the existing client.
- Verify switching sessions or identities during a stream, stopping a tool call, resending a draft and reopening a lazy panel after a load failure. Verify the empty, loading and error states with localization.
- When changing the embedded Admin client, rebuild the base from its workspace, check size budgets and compare the complete asset tree. Verify every generated import resolves. Keep generated filenames and hashes under the build tool's control.

### Mandatory CSS token policy (takes precedence over styling examples)

- Before styling, inspect the existing Lumi components, their variants and the shipped theme definitions. Use the shared component first. For remaining styles, use existing semantic CSS variables or approved utilities backed by those tokens. This applies to CSS, inline styles, JS/TS, JSON specs and previews.
- Use tokens for foregrounds, backgrounds, borders (color and width), radii, typography, spacing, control sizes and elevation. Panel shadows must use `var(--lumi-shadow-panel)`. Use semantic hover, active, selected, disabled and focus states. Light and dark modes must follow the theme automatically.
- Never hard-code visual values in a page, including HEX/RGB/HSL/OKLCH colors, arbitrary utility values or literal `var()` fallbacks. Do not redefine shared tokens, invent local substitutes or override component internals. If a semantic token is missing, add it at the shared theme layer for both modes or report the gap when outside scope.
- Only necessary structural dimensions without an existing equivalent, such as a breakpoint or reading width, may use documented literals. Measured acceptance thresholds are not styling overrides. Review the style diff for hard-coded values, verify referenced tokens exist in the shipped build and check computed styles in both themes before sign-off.

### Admin layout and interaction checks

- Panels use `var(--lumi-shadow-panel)` through the shared panel component. Do not add heavy custom shadows, stack shadows on nested surfaces or use shadows to separate panes. Use a divider inside a single workspace.
- Keep identifying names readable. Reserve space for the username before allocating the adjacent assistant or entity name. Wrap long names under their own first character, allow unbroken text to wrap and let the row grow. Do not rely on ellipses or hover text to recover an identity. A separate title may truncate if the design calls for it; keep its timestamp visible.
- Match input and button height, corner radius, border width and color within a toolbar using shared tokens. Check column settings beside search in both themes. Measure actual hit areas, not just glyphs: leave at least 6 CSS px between select-all and the adjacent sort button. Keep the arrow inside its button and labels aligned with cells. Click each target independently and verify selection never sorts and sorting never selects.
- Distinguish inline links from prose without relying on color. Underline account, login and recovery links at rest and keep visible keyboard focus.
- Read-only history is not a live editor. Allow navigation, find, copy and detail expansion, but no send, retry-send, edit, delete, approve, reject or answer controls. Show pending and settled items as records. Check permissions before loading details and verify no mutation requests occur, including on keyboard activation.

## 5. Verification Gate

1. `npx -y @duxweb/lumi-check@0.3.0 <changed-json-file> --kind spec --json` (exit 0)
2. `node --check <changed-js-files>` (when editing JS pages)
3. `go test -race -count=1 ./...` (ensuring `TestModulePages` / `aulatest.CheckModule` passes cleanly)
4. For visual changes, use the actual Admin build and module assets with isolated sample data. Reuse the existing installation and listener; do not start another backend or generate live search logs. Capture and inspect desktop and mobile screenshots, compare them with the approved design at matching widths and correct discrepancies. Share only screenshots you inspected and label fixture data. A mockup, successful build or HTTP 200 does not prove visual parity.
5. Exercise narrow containers (including 320px and 390px phones), tablet and desktop, light and dark themes, long names, unbroken strings, empty/error states and keyboard navigation. Verify intended panes scroll independently, no unintended horizontal or nested page scrolling occurs, and returning from mobile detail preserves the list position. Verify saved preferences after reload. Report any checks not run.
