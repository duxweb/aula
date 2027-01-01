---
name: lumi
description: Author, validate, or review Lumi JSON Spec pages, Admin manifests, themes, and custom React Catalog/Registry components (@duxweb/lumi, @duxweb/lumi-ui, @duxweb/lumi-admin, @duxweb/lumi-check). Use whenever writing JSON-driven UI pages, looking up Catalog components/actions, or running lumi-check.
---

# Lumi — Native json-render UI & Admin

Lumi renders plain JSON `json-render` Specs against a typed Catalog (zod props, slots, events, and actions). The Catalog is the single source of truth for runtime rendering, documentation, and CLI validation. For the complete 144-component + 24-action inventory and `optionsSourceSchema` fields, read **`references/catalog.md`**.

## 1. JSON-First Decision Ladder

- **Never Reinvent**: Use Lumi's 144 built-in Catalog components and 24 actions directly — never hand-roll custom JS/React widgets, filter bars, dialogs, or ad-hoc `fetch` wrappers.
- **Authoring order**: Pure JSON Specs (`pages/*.json`) → JS module page (`pages/*.js`, only for custom interactive orchestration JSON cannot express) → custom React Catalog/Registry component last (only when neither the 144 built-in components nor a JS page fits).
- **Extending the prebuilt base (zero Lumi rebuild)**: Load a plain or pre-compiled ESM module via `config.modules` (or `window.LumiAdminSetup` / `LumiAdmin.use(...)`) default-exporting `(runtime, { config, http }) => AdminExtension` (`components`, `actions`, `handlers`, `drawers`, `routes`, `assistant`). Consume `runtime = { React, jsx, lumi, ui, admin, jsonRender, z }` (`window.LumiAdmin.runtime`) — never bundle a second React; bind two-way form controls/editors via `runtime.jsonRender.useBoundProp(props.value, bindings?.value)` + `useFieldValidation`.
- **Inspect exact props before writing** (never guess `checked` vs `value`, `description` vs `help`, etc.; high-frequency gotchas: `ui.LumiTag` renders `props.label`, NOT React `children` — passing children renders an empty pill; `Switch` binds `value`, NOT `checked`):

```sh
npx -y @duxweb/lumi-check@0.3.0 catalog [--catalog ./catalog.mjs]
npx -y @duxweb/lumi-check@0.3.0 describe DatePicker [--catalog ./catalog.mjs]
npx -y @duxweb/lumi-check@0.3.0 catalog --kind actions --name invalidate [--catalog ./catalog.mjs]
```

## 2. Spec Authoring & DataProvider Wire Protocol

- **Elements & State**: Every element has unique ID, `type`, `props`, and `children`. Read state with `{ "$state": "/path" }`; two-way bind inputs with `{ "$bindState": "/path" }`. Initialize array/boolean defaults in top-level `state` or `FormPage.initialValues`. Pure JSON only — no inline JS functions or string expressions.
- **Reads (`Query`)**: Use `Query` (`resource`, `operation`, `resultPath`) for initial and parameter-driven fetches; bind UI props to `{ "$state": "/result/data" }` and `{ "$state": "/result/loading" }`.
- **Writes (`submitForm` & `invalidate`)**: Save forms via `submitForm` (`resource`, `valuesPath`, optional `id`) so server 422 `fieldErrors` map onto `FormField` automatically and duplicate submits are blocked. Close modals/drawers via `closeDrawer` in `on.saved`; refresh lists after custom `request` via `{ "action": "invalidate", "params": { "resource": "<name>" } }`.
- **Standard DataProvider Wire Protocol**:
  - List: `GET {apiUrl}/{resource}?page=1&pageSize=20&sort=-id&keyword=...` (`sort` is comma-separated with leading `-` for descending).
  - Batch echo (`getMany` for `RecordPicker` / async selectors): `GET {apiUrl}/{resource}?ids=1,2,3`.
  - One / Create / Update / Delete: `GET|PUT|DELETE {resource}/{id}`, `POST {resource}`.
- **Unified RichText AI Config**: Declare `"ai": { "url", "imageUrl", "baseUrl"?, "model"?, "imageModel"? }` once in `config.json` (or `createLumi({ ai })`). JSON `RichText` pages inherit it automatically (pass `"ai": false` to opt out, or `"ai": { "source": "article" }` to override attribution); TSX pages call `useRichTextAi({ source })` from `@duxweb/lumi-admin`. Requests use standard OpenAI protocol through Lumi's HTTP client with `X-Lumi-Source` / `X-Lumi-Action` headers.

## 3. Core Component & UI Contracts

- **Two `ListPage` layouts only**:
  - Top `filterFields` + `filterLayout` (`"inline"` / `"panel"`, or `toolbar` slot) + `columns`, OR persistent `aside` (`TreeFilter` / workbench) + `columns`.
  - Use `slots.summary` for KPI / `StatStrip` summary bands below the title and above filters/results (never wrap `ListPage` in `Page` with stats above the title).
  - **Version check**: Aula embeds Lumi Admin v0.3.0 (`base/VERSION`) and uses `@duxweb/lumi-check@0.3.0` as its fallback (`aulatest/catalog.go`). Match any explicit `AULA_LUMI_CHECK` or installed checker to the deployed runtime. Do not assume newer props or defaults are available in an older host.
  - **Pagination**: JSON `ListPage` starts at 20 rows. `pageSizeOptions` defaults to `[10, 20, 30, 50, 100]` plus a custom positive integer; `false` hides the chooser. Changing size returns to page one with filters intact. Use `syncWithLocation` to restore page, size and sort from the URL.
  - **Table appearance**: Set `striped` (alternate row shading), `columnDividers` (vertical lines between columns) and `headerBold` (bold column labels) independently beside `columns` in JSON `ListPage`, `DataGrid` or `Table` props. All three are optional booleans, default `false`. Pass them directly to `LumiListPage`, `LumiDataGrid` or `LumiTable` in React. Page props override matching `grid` options, even when `false`. Use `defaultAlign` (`left`, `center`, `right`) unless the column supplies `align`. Do not override table CSS.
  - **Numeric columns**: Use `kind: "percent"` for ratios and `kind: "number"` with `suffix: "%"` for values already scaled by 100. Use `precision` (0–20), `thousands`, `prefix` and `suffix` instead of formatting raw values in the API. Preserve exact decimals as strings.
  - **Row hover**: Set `hoverHighlight` beside `headerBold` for high-contrast data rows only. Light mode uses white text on the brand color; dark mode uses black text on white. Headers and footers stay unchanged. The default `false` keeps normal hover.
  - **Table totals**: Use `showSummary` with `columns[].summary` for page calculations. Use `showGrandSummary` with `grandSummary` or the `ListPage` Spec's filtered `aggregate` request for all matching records. Omit a column's `summary` to skip page calculation but allow a supplied grand total; `summary: "none"` suppresses both values. Neither row replaces the `summary` slot. See [table columns and totals](references/catalog.md#table-columns-and-totals).
  - Do not duplicate built-in `"All"` view (`"name": "all"`) or `keyword` search filter; always bind `"activeRow": { "$bindState": "/list/row" }` whenever `slots.rowActions` is present; keep `rowActions` icon-only (`label` + `icon`).
  - When a list includes an `id` column, place it first with header label `"#"` (compact width, `"sortable": true`); default to `id DESC` for standard records/logs/orders/users and ascending (`sort ASC, id ASC` / `id ASC`) for categories, menus, and ordered collections. Proactively set `"sortable": true` on naturally sortable columns (timestamps like `created_at`/`updated_at`, amounts, prices, credits, durations, counts, `id`, `sort`) and handle `?sort=<field>` / `?sort=-<field>` on the backend.
- **Table Columns (`entity` & `copyable`)**:
  - **Relational columns**: NEVER render bare foreign-key IDs — preload display fields on the backend and render `kind: "entity"` (`avatar: true`, `imageField`, `descriptionField` for people; `descriptionField` + optional `imageField`/`iconField`+`colorField` for entities; return `""` — never `"-"` — for unbound rows so `LumiTable` renders `—`).
  - **Media + text columns**: ALWAYS use `kind: "entity"` + `imageField` (`imageFit: "cover" | "contain"`, default `"cover"` center-crop fill; `imageRatio: "square" | "landscape" | "portrait"`). Missing/broken images automatically render a uniform placeholder frame so every row aligns. Set `imagePreview: true` on the column to open a loaded thumbnail or avatar in the native lightbox without activating the row. It defaults to off.
  - **Copyable keys/tokens/IDs**: Use `kind: "code"` with `copyable: true` (and optional `copyField`).
  - **Paired / multi-metric columns** (e.g. input/output/cache tokens, latency + TTFT): Combine related metrics into one `kind: "metrics"` column using `metrics` (`field`, `icon`, `label`, `tone`, `colorValue`, `row: 1 | 2`, `hideEmpty`) and an optional `metricPopover` (`title`, `items`, `description`) for hover/click breakdown instead of splitting into multiple sparse columns; rows where all metrics are empty/0 automatically render `-`.
  - **Adaptive human-readable units**: Format durations (`ms` → `s` → `m s` → `h m`), byte sizes (`B` → `KB` → `MB` → `GB`), and large capacities (`K` / `M`) with adaptive units rather than raw numbers (e.g. `22.5s`, `3.2 MB`, `128K`); omit fixed unit suffixes like `(ms)` from headers and keep raw numeric values for sorting.
- **Forms, Async Selectors & Dynamic Data Components**:
  - **Relational foreign keys (`*_id`)**: NEVER use `Input` or `NumberInput` — ALWAYS use async remote selectors (`Select`/`MultiSelect` with remote `source` + `filterable: true`, `RecordPicker` for large multi-column tables, or `TreeSelect`/`Cascader` for hierarchies).
  - **Read-only summary in Action Drawers/Modals**: Use `DescriptionList` / `StatStrip` / `MetricCard` — NEVER disabled `Input` fields with placeholders.
  - **Dynamic flat/parallel fields & configs**: NEVER use raw JSON `CodeEditor` or `Textarea` — ALWAYS use `Repeater` + `RepeaterRow` (`layout: "table" | "card"`, `$bindItem`) for key-value/structured rows, or `SchemaFields` (`source` + `match` + `valueFormat: "json" | "object"`) for backend-schema-driven config.
  - **Optional pickers**: Explicitly set `"clearable": true` on every optional `Select`, `MultiSelect`, `AutoComplete`, `TreeSelect`, `Cascader`, `Date*Picker`, `IconPicker`, and `ColorPicker` (default is `false`).
  - **Text-only settings labels**. NEVER add icons to settings form titles, field labels or toggle names. Omit `icon` from SettingsForm, LumiSettingsRow and LumiToggleRow. Align each label with its description. Section navigation and action buttons may use icons.
  - **Settings descriptions are required**. NEVER leave a setting without localized help. Give each section and card a description and every field, switch, upload or repeater a visible help line explaining its effect, limit or fallback. Aim for one line at normal desktop width in every locale. Allow wrapping on narrow screens and never truncate guidance.
  - **No terminal punctuation in UI copy**. NEVER end interface text with sentence punctuation or an ellipsis, including headings, labels, descriptions, hints, placeholders, button text and feedback. Apply this to all locales and fallbacks. Preserve punctuation inside text, technical values and user content.
  - **No idle settings footer**. Default to automatic saving on selection or on blur or Enter for text. NEVER show a permanent saved status, separator or empty footer. Show manual actions only for pending changes that require confirmation. Keep validation and failure feedback visible. Keep settings navigation dimensions stable when opening or switching sections.
  - **Never replace an existing component without an explicit user request.** Check the project components and Lumi Catalog before writing UI. If an existing component supports the task, use it directly with its documented props, slots, variants and theme tokens. Do not recreate it in HTML, JSX or page CSS, or override its internals to imitate another version. A design reference or a general request to improve styling does not authorize a custom replacement. If a capability is missing, reuse the supported parts and implement only the missing behavior.
  - **No manual refresh buttons by default**. NEVER add a manual refresh button to any page or component unless the user explicitly requests one. This includes text and icon-only buttons in JSON and JS/TS. Reload data on filter changes and after mutations, and use visibility-aware polling where needed.
  - **Matrix, Dynamic Tabs & Settings**: Use `ChoiceMatrix` (`slots.rowStatus`, `slots.rowActions` + `activeRow`) for 2D toggle matrices; `Tabs.visibleValues` + `hideSingleBar: true` for multi-select linked tabs; author configuration/settings forms with `SettingsPage` + `SettingsForm` (explicit `id` for `GET/PUT /{resource}/{id}`) rather than standalone bare `FormPage` pages.
- **Overlays, Visual Chrome, Package Boundaries & i18n**:
  - ≤ 5 short fields → modal (`mode: "modal"`); larger forms or textarea → drawer (`mode: "drawer"`); long content → route. Always keep every component at its default size (`md`, `100%` width for form controls in overlays) unless there is a specific reason — NEVER proactively shrink components to `sm`/`xs` (reserve `size="sm"` strictly for icon-only row actions).
  - **Detail Drawers (`DetailPage` in `openDrawer`)**: `DetailPage` automatically lifts `title`, `description`, and `actions` into `LumiDrawer`'s sticky header/footer (same row as `×`) with an internally scrollable body. Structure drawer details top-to-bottom as **top summary cards + grouped row lists**: optional status/error `Alert` → compact KPI `StatStrip` (3–4 headline metrics) → grouped `Heading` (`h4`) + `DescriptionList` (`layout: "rows"`, `bordered: true`, `span: "full"` for long text/JSON). Never dump 10+ flat fields into a cramped narrow multi-column grid.
  - Compact action groups (table or list rows, card footers, inline controls and dense toolbars) MUST use icon-only buttons throughout. NEVER mix icon-only buttons with visible text-only or icon-plus-text buttons in the same group, even for the primary action or at narrow breakpoints. Use matching square targets, size and spacing, bundled icons, localized accessible names and hover/focus tooltips. For example, Sync, Edit and Delete must be three icon-only buttons. Keep destructive confirmation. Check this in both design previews and rendered pages.
  - **Unified Buttons** (non-compact groups only): Keep action/toolbar/footer button labels concise (1–2 English words / ~2 CJK chars, e.g. `Add`, `Fetch`, `Sync`, `Import`, `Save`, `Cancel`; no verbose phrases), use Lumi's uniform default `md` size for all text buttons, and differentiate hierarchy **exclusively** via one inverted primary button (`appearance="solid"`) alongside uniform `appearance="outline"` secondary buttons (never mix `ghost`/`soft` text buttons in the same bar; reserve `size="sm"` + `shape="square"` + `appearance="ghost"` strictly for icon-only row actions).
  - Monochrome shell (color marks status only); **14px minimum (`var(--lumi-fs-body)` / `text-sm`)** for all content, descriptions, help text, and table headers (`text-sm text-foreground` / `text-sm text-muted-foreground`; reserve 12px `var(--lumi-fs-caption)` / `text-caption` strictly for badges/pills/compact counts; **never use `.text-body`**, which is invisible); no middle-dot (`·`) separators, no counts in tabs, only `public-utilities.css` safelist classes, only bundled HugeIcons, wrap all UI strings in `{ "$t": "key" }`.
  - **Only the primary page title may be bold by default.** Use `font-normal` (400) for other admin UI text, including list/entity names, table headers, card and section titles, dialog/drawer titles, KPI values, navigation, selected states, controls and messages. Lumi supports `headerBold` and `columns[].bold` for explicitly requested emphasis. Its opt-in total rows default to `summaryBold: true`. In Aula, leave header and column bold off by default and explicitly set `summaryBold: false` whenever showing either total row on a supporting runtime. Never add `font-medium`, `font-semibold`, `font-bold`, `<b>`, `<strong>` or numeric weights above 400 for emphasis outside the page title. Use size, spacing and colour for other emphasis. Verify computed weights, including built-in component defaults. Preserve formatting in user-authored content.
  - **Workspace width**: Fill the available width by default. Respect explicit user preferences, including a saved `fullWidth: false`; do not hard-code a maximum width on individual pages.
  - Keep zod Catalog definitions in framework-free `/catalog` subpaths (`@duxweb/lumi/catalog`, `@duxweb/lumi-ui/catalog`, `@duxweb/lumi-admin/catalog`) free of React.
  - **Global English-first code standard**: All source code, comments, built-in prompts, tool descriptions, fallback labels, and test names/fixtures MUST be written in English; non-English UI strings belong strictly in locale files (`messages.ts` locale maps, `locales/<locale>.json`). AI tool display names resolve via `lumi.agent.tool.<toolName>`.

### Admin navigation and selection

- Never render breadcrumb navigation in admin shells or pages, even when tabs are disabled. Do not append a parent path, separator or redundant return control to the page title. Use sidebar navigation and open tabs; keep necessary filters independently clearable.
- Use the shared table selection style. Mix the brand color into the table surface once at 4% for selected rows and 7% for selected hover. Fixed cells and actions must match the row, never stack translucent fills. Keep checkboxes, text weight and separators unchanged. No left accent stripe or per-page overrides.

### Search and retrieval

`LumiSearchBar`, `LumiSearchResults`, `LumiBookshelf` and `LumiContentList` are React-only Admin exports, not JSON Catalog types. Do not strip `Lumi` to invent JSON names. Keep callbacks and `LumiPagination.hasNextPage` in JS/TS; standalone JSON `Pagination` requires `page`, `pageSize` and `total`.

For ranked full-text search use `runtime.admin.LumiSearchBar` above `LumiSearchResults` in a stacked `LumiPage`. Use one mounted bar. Before search, stretch the page and set `landing` for a centered title, shared illustration, query and suggestions. Drop `landing` on submission, restore it on clear. For knowledge search put `minimumScore` next to `scope` in the bar. Keep title weighting automatic; omit extra filter rows, tags, drawers and top-K inputs. Use `LumiPagination` with `hasNextPage` below cursor results, not an invented total. Only no matches and no searchable collections use a full-width `LumiEmptyState` with `surface: 'dashed'` and distinct recovery actions. Never render raw highlight HTML, hard-code sample scores or show a BM25 score as a percentage. Keep retrieval, permissions and latest-request handling in the host.

### Collections and reading panes

In JS modules render `runtime.admin.LumiBookshelf` or `runtime.admin.LumiContentList` directly in `LumiListPage.results`. The host owns stable IDs, queries, navigation, permissions and mutations, not layout.

- Bookshelf: supply the title, brief imprint, icon name and `onOpen`. The single attached footer contains only a plain `getCountLabel`, `getStatus` (label and active flag) and a single overflow menu. No clickable counts, internal IDs, metric rows, switches or button groups.
- Reader: pass `search` and `pager` only once, to the reader. The component owns the title, overflow menu and metadata (processing status, availability, source and size). Use `renderBody` for content only. Never repeat the header, actions, collection name, technical identifiers or a details drawer in the body. Keep table mode for bulk operations.
- Use the shared `LumiMenu` without a group title. Every `getActions` entry requires a bundled icon, key, localized label and onSelect. Return only permitted actions and confirm destructive ones. No actions means no trigger. Do not add layout switches, free-form header/footer slots or page overrides. Check long names, large counts, read-only users and narrow containers before delivery.

### React panel tables

Use `ui.LumiTable` with a stable `rowKey`, `ui.LumiSelect` for filters and `ui.LumiPagination` for paged data. On flat tables, `renderExpandedRow(row, index)` renders a detail row across the visible columns. Use `expandedKeys` and `onExpandedChange` for controlled expansion. Tree tables expand child records. Keep the React callback in the host module and out of JSON specs.

### Sidebar and module rail

- Use `app.layout: "single"` with `app.title`, `app.subtitle` and `app.logo`. Desktop toggles between a 240px panel (42px rows) and a 64px rail. Give entries distinct icons. Lumi provides tooltips, directory popovers, shell-scoped preferences and the mobile drawer. Set `app.sidebar.collapsible: false` for a fixed desktop sidebar. Dual navigation keeps its existing module rail.
- For the dual-layout module rail, prefer two Chinese characters per function name. Allow three or four only when abbreviation would lose meaning. Never exceed four Chinese characters. Use the built-in account preferences for module names and page width. Keep secondary navigation and page titles descriptive.
- Use the existing `sidebarFooter` slot for footer content. Keep brand artwork in the host. Derive colours and gradients from semantic variables such as `--brand`, `--sidebar`, `--lumi-brand-tint` and `--lumi-brand-tint-strong`. Use a mask for themed SVG decoration. Avoid overriding menu geometry or adding labels via CSS.

### Choosing charts

- Use `Chart` with `type: "column"` for vertical comparisons over time. Supply one point per reading, with the same `label` for a time bucket and distinct `series` names. Use `type: "bar"` for horizontal amounts, `line` or `area` for trends, and `donut` for a composition.
- In a stretching dashboard card set `height: "auto"`. Set `precision: 2` for two fixed decimals and keep numeric values in the points. Set `showLegend: false` if an adjacent breakdown already presents the same data. Preserve the same order across the breakdown and ring.
- Use `runtime.admin.LumiBarChart` when a single series needs keyed highlights or per-column tones. Verify zero, fractional and multiple series data, narrow layouts and theme changes.

### Refreshing data and editing configuration

- For a runtime dashboard call `runtime.lumi.useCustom({ url, method: 'GET', query, enabled, refetchInterval: 30000 })`. Intervals are milliseconds. Include every filter in `query`, and disable incomplete ranges. Read `result.data?.data`, `isLoading` and `error`. The hook handles visibility, foreground refresh and stale responses. Keep the last successful data visible on a background error.
- Render driver-defined fields with `SchemaFields` and `valueFormat: "json"` for serialized configuration. Keep labels, dependencies, types, options and secret flags in the server schema. Redaction and preservation of secrets must be enforced on the server.

### Streaming and lazy features

- Keep DOM and focus behavior in browser adapters. In Lumi core reuse `parseSseJson` with a payload guard for compatible JSON event streams. Keep protocol completion checks with the adapter. Forward AbortSignal through fetch, refresh and retries. Cancel the reader on early return.
- Tie history, tools and draft updates to the active identity, conversation and request. An older completion must leave the current request intact. Test overlapping sends, failed history, logout, explicit stop and a stale tool result.
- In Admin reuse `cacheModule` and `createLazyComponent` for shared dynamic imports. A rejected load must be retryable. Check the initial bundle, lazy chunks, isolated install and embedded asset references after a build.

### Mandatory CSS token policy (takes precedence over styling examples)

- Before styling, inspect the existing Lumi components, their variants and the shipped theme definitions. Use the shared component first. For remaining styles, use existing semantic CSS variables or approved utilities backed by those tokens. This applies to CSS, inline styles, JS/TS, JSON specs and previews.
- Use tokens for foregrounds, backgrounds, borders (color and width), radii, typography, spacing, control sizes and elevation. Panel shadows must use `var(--lumi-shadow-panel)`. Use semantic hover, active, selected, disabled and focus states. Light and dark modes must follow the theme automatically.
- Never hard-code visual values in a page, including HEX/RGB/HSL/OKLCH colors, arbitrary utility values or literal `var()` fallbacks. Do not redefine shared tokens, invent local substitutes or override component internals. If a semantic token is missing, add it at the shared theme layer for both modes or report the gap when outside scope.
- Only necessary structural dimensions without an existing equivalent, such as a breakpoint or reading width, may use documented literals. Measured acceptance thresholds are not styling overrides. Review the style diff for hard-coded values, verify referenced tokens exist in the shipped build and check computed styles in both themes before sign-off.

### Shared Admin interaction and visual regression checks

- Use `var(--lumi-shadow-panel)` for panel elevation. Do not add custom heavy shadows or stack panel shadows. Separate panes with a divider.
- Preserve complete identity labels. Reserve room for the username, wrap the adjacent name under its own text and let the row grow. Test long translated names and unbroken strings; never make a tooltip the only way to read a name.
- Align adjacent toolbar inputs and buttons using the same height, corner radius, border width and color tokens. Check search and column settings in both themes. Measure rendered hit areas: leave at least 6 CSS px between select-all and the adjacent sort button, keep its arrow inside the button and align the label with its data. Verify sorting and selection independently, including keyboard input, pagination, URL state and reload.
- Underline inline links such as account and recovery links at rest. Do not use color alone to signal interaction. Verify visible keyboard focus and accessible names.
- Keep read-only history separate from live actions. Reuse the message renderer without mutation controls or handlers, including on pending approvals and previously answered questions. Test permission denial, stale responses, copy, find, detail expansion and absence of writes.
- Render the actual component build with isolated fixtures. Inspect desktop and mobile screenshots against the approved design before presenting them. Exercise narrow containers, long content, light/dark themes, scroll ownership and persisted layout preferences. Fix unexpected differences rather than relaxing thresholds or replacing baselines without review.

### Package and consumer verification

- For authorized releases, align public package versions and minimum peer dependencies, regenerate API docs and indexes, and check packed tarballs, size budgets, isolated installation and browser tests on the final commit. After publication, fetch the exact versions from the public registry, verify `dist.integrity` and compare the shipped Admin assets with the embedded distribution. A successful workflow or a local workspace build alone is not installation evidence. Check registry propagation before retrying; never republish an uncertain result.

## 4. Validate Before Finishing (Mandatory)

```sh
npx -y @duxweb/lumi-check@0.3.0 <page.json> --kind spec --json
npx -y @duxweb/lumi-check@0.3.0 <manifest.json> --kind manifest --json
npx -y @duxweb/lumi-check@0.3.0 <theme.json> --kind theme --json
npx -y @duxweb/lumi-check@0.3.0 <config.json> --kind config --json
```

Exit code `0` = valid, `1` = schema/contract violation, `2` = file/catalog error. Fix every reported JSON path until exit `0`.
