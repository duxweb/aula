---
name: aula-ui
description: Design, build, validate, and review Aula / Lumi Admin pages (JSON specs and JS pages) following the unified Lumi layout, FilterBar, overlay, typography, component, i18n, and lumi-check rules. Use whenever creating, redesigning, or reviewing any admin list, search, form, modal, drawer, or settings page.
---

# Aula / Lumi Admin UI Design & Validation Rules

Follow these rules strictly whenever creating, editing, or reviewing any Aula / Lumi Admin page (JSON Spec or JS module page).

## 1. JSON-First Rule & Mandatory Field → Component Mapping

**Never Reinvent — Use Built-In Catalog Components & Actions First**: Whenever Lumi's 143 built-in Catalog components or 24 built-in actions already cover the requirement (verify via `lumi-check catalog` / `describe`), **always use them directly** — never hand-roll custom React/JS widgets, custom filter bars, custom dialogs, or ad-hoc `fetch` wrappers.

Always author Admin pages as **pure Lumi JSON Specs (`pages/*.json`) first**; drop down to JS module pages (`pages/*.js`) only when custom interactivity cannot be expressed in JSON, and build custom React components last. **Never fall back to a plain text `Input` when a native Lumi Catalog component exists** (full 143-component & 24-action inventory is in the companion **`lumi`** skill):

| Data / Field Type | Mandatory JSON Component | Notes |
| :--- | :--- | :--- |
| **Registered / subscribed / injected lists & FK refs** (drivers, providers, channels, event topics, handlers, queues, tasks, disks, dictionaries, modules, roles) | **`Select` / `MultiSelect` / `Cascader` / `TreeSelect` / `RecordPicker`** (with remote `source` / options API) | **NEVER** downgrade to plain `Input` forcing manual code entry; always display localized human-readable labels (`label` / `{ "$t": "..." }`) instead of bare internal codes |
| **Backend-schema-driven dynamic config** (payment drivers, SMS/email drivers, subscription kind entitlements) | **`SchemaFields`** (`source` + `match` + `valueFormat: "json" \| "object"`, optional `dependsOn`) | Dynamically renders `string`/`password`/`textarea`/`number`/`boolean`/`select`/`multi_select`/`string_list`/`date`/`datetime`/`code` from backend field metadata; never fall back to a hand-written JS page or raw JSON textarea |
| **2D grouped toggle / routing matrix** (notification scene × channel matrix, permission/capability grids) | **`ChoiceMatrix`** (`rowsSource` × `columnsSource` or static `rows`/`columns`, `valueFormat: "list" \| "map"`, `searchable`, `collapsible`, `showSummary`, `slots.rowStatus` + `statusHeader`, `slots.rowActions` + `actionsHeader` + `activeRow`) | Supports grouped collapsible rows, indeterminate select-all, keyword search, unsupported-cell dashes (`columns` allowlist), dedicated status badge column (`slots.rowStatus`), and icon-only row actions (`slots.rowActions` + `activeRow`); use inside standalone `FormPage` for full-width rule pages |
| Date (`YYYY-MM-DD`) | `DatePicker` (`clearable: true`) | Never use a plain text input with `"YYYY-MM-DD"` placeholder |
| DateTime / Time / Range | `DateTimePicker` / `TimePicker` / `DateRangePicker` | Native calendar/time pickers |
| Number / Quota / Sort | `NumberInput` (`min`, `max`, `step`) | Never use plain text input |
| Boolean toggle | `Switch` (binds `value`, NOT `checked`) | Wrap inside `FormField` |
| String list (Origins, IPs, Tags) | `TagsInput` (binds `string[]`) | Enter adds chip, Backspace removes; never raw comma text |
| Route / Permission / Tree multi-select | `TreeSelect` (`multiple`, `checkable`, `checkStrategy: "leaf"`, `source`) | Reuse backend route/permission trees directly |
| Single hierarchical choice (Department, Category) | `Cascader` | Never flatten paths with `" / "` in `Select` |
| **Dynamic key-value / parameter mappings & structured arrays** (SMS param mapping, webhook headers, metadata pairs, order lines) | **`Repeater` + `RepeaterRow`** (`layout: "table" \| "card"`, `rowKey: "id"`, `repeat: { statePath, key }`, child inputs with `$bindItem`) | **NEVER** use raw JSON `CodeEditor` or `Textarea` for dynamic parameters or key-value maps; pair with structured backend arrays (e.g. `[]KeyValueItem` ↔ JSON column) |
| **Multi-dimension config forms** (multi-type × multi-locale templates, multi-channel overrides) | **`CheckboxGroup` + dynamic `Tabs`** (`visibleValues: { "$state": "/values/kinds" }`, nested `hideSingleBar: true`) | Let admins multi-select types/locales once and dynamically show only selected tabs with type-linked fields (and `Select.source.filters` filtered by type) instead of creating N separate `(type × locale)` CRUD rows |
| Small enum (≤6 options) | `Segmented` / `RadioGroup` / `TagSelect` | Use `Select` / `MultiSelect` for >6 or remote options |
| Icon / Color / Avatar / File | `IconPicker` / `ColorPicker` / `ColorSwatches` / `AvatarPicker` / `Upload` | Keep `IconPicker` and `ColorSwatches` on separate full-width rows |
| Rich text / Markdown / Code | `RichText` (Tiptap v3 WYSIWYG, `format: "html" \| "markdown"`, `preset: "minimal" \| "standard" \| "full"`, tables/images/videos/attachments/LaTeX math/`.docx` import/CodeMirror source/canvas width/`/` slash commands/OpenAI-compatible AI writing & 1K-4K image gen via global `config.json` `ai` or `ai: false`) / `Markdown` / `CodeEditor` | Use `RichText` for CMS/article/HTML or WYSIWYG Markdown; `Markdown` for raw Markdown preview/editing |

Before writing or editing any JSON page (`pages/*.json` or `settings/*.json`), look up exact Catalog props and validate with `@duxweb/lumi-check`:

```sh
npx -y @duxweb/lumi-check catalog --kind components
npx -y @duxweb/lumi-check describe <Component>
npx -y @duxweb/lumi-check catalog --kind actions --name <Action>
npx -y @duxweb/lumi-check pages/<page>.json --kind spec --json
```

In a local workspace with `dux-js` checked out, `aulatest.CheckModule` auto-discovers `dux-js/packages/check/dist/cli.js` (or set `AULA_LUMI_CHECK`).

## 2. List & Search Pages — Strictly Two Layouts Only

Every list, log, or search/retrieval page MUST use `LumiListPage` (`admin.LumiListPage` in JS) or `ListPage` (in JSON Specs) in **one of two layouts only**. Never hand-roll custom top filter boxes or custom CSS Grid split layouts.

### Mode A: Top `FilterBar` + Results (Default)
- **JSON Specs (`ListPage`)**: use `filterFields` + `filterLayout` (`"inline"` / `"panel"`, or `toolbar` slot) + `columns` (always verify exact Catalog props with `lumi-check describe ListPage`).
- **JS pages (`admin.LumiListPage`)**: use `filters` (two-tier `LumiFilterBar`) or `panel` (`inline` / `panel`), paired with `grid` (`LumiDataGrid`) or `results`.
- **Two-tier `FilterBar` rules:**
  - Mark everyday filters (search box, primary category/status/base selects) with `primary: true` so they stay on the single 32px toolbar row.
  - Secondary filters automatically fold behind the native `Filters` toggle button with an active count badge.
  - Inside the advanced panel, **≤ 6-option enums MUST use `widget: 'chips'`** (horizontal 28px option buttons), NOT `widget: 'select'`. Reserve `select` for high-cardinality or searchable lists in the primary toolbar.
- **Results surface (JS `results` slot):**
  - Tabular records → `grid` (`LumiDataGrid`).
  - Independent cards / search hits → `results` slot inside `LumiListPage`'s surface card:
    - **Card list:** responsive grid (`minmax(240px, 1fr)`).
    - **Search / retrieval list:** standalone card list (strip outer `.lumi-list-page__surface` border/bg so there are no nested double boxes): each hit is a two-band card (tinted header band with source badges + score + context action, and spacious body band with 4-line clamped selectable text + flush-left expand/collapse toggle).

### Mode B: Left Sidebar Filter + Right List
- Use ONLY when filtering requires a persistent category tree (`TreeFilter`) or a persistent multi-parameter workbench form viewed alongside live results.
- Always use `ListPage` / `LumiListPage`'s native `aside` slot (fixed-width left panel that stacks automatically on narrow screens) paired with `columns` (JSON) or `grid` / `results` (JS).
- Never build a custom two-column CSS Grid page shell, and never stack glowing `variant="card"` switches inside a filter sidebar.

## 3. Create, Edit & Overlays

| Form size | Container |
| :--- | :--- |
| Up to ~5 short fields | Modal (`mode: "modal"` / `LumiDialog`) |
| Larger forms or any textarea | Drawer (`mode: "drawer"` / `LumiDrawer` with a stable `id`) |
| Long content (articles, products) | Dedicated page route (`Resource.Route`) |

- Form controls inside modals, drawers, and `FormPage`/`SettingsForm` ALWAYS use default `md` size and `100%` width — never `size="sm"`.
- **`openDrawer.params.src` MUST be an absolute module asset URL** (`"/admin/assets/<module>/pages/<file>.json"`). Never use relative `"pages/<file>.json"` (it resolves against `/admin/...` in the browser and 404s; enforced by `aulatest`).
- **`ListPage` built-ins, `summary` slot, `activeRow`, & unified icon-only `rowActions`**: `ListPage` automatically renders a built-in `"All"` view tab and keyword search box — NEVER add a duplicate view with `"name": "all"` or a duplicate `"widget": "search"` for `keyword` in `filterFields`. **List-page KPI / `StatStrip` summaries MUST go inside `ListPage`'s `slots.summary`** (with `ListPage` as page root, so stats sit below the page title and above the filter bar/table — NEVER wrap `ListPage` inside a `Page` with stats above the header). Whenever `slots.rowActions` is present, ALWAYS bind `"activeRow": { "$bindState": "/list/row" }` on `ListPage.props` (all three are enforced by `aulatest`). **ALL table/matrix `rowActions` buttons MUST be icon buttons** (never plain text buttons, and never mix status badges into the `actions` column — use a dedicated column or `ChoiceMatrix` `slots.rowStatus`): in `ListPage`, pass `"label": { "$t": "..." }` + `"icon": "<bundled-icon>"` (`RowActionsContext` auto-renders quiet square icon buttons with hover Tooltip + `aria-label`); in `ChoiceMatrix.slots.rowActions`, pass `"label"`, `"icon"`, `"shape": "square"`, `"size": "sm"`, `"appearance": "ghost"`. **Unified semantic icon mapping**: Edit (`编辑`) → `edit` (pen); Configure / Settings / Templates / Rules (`配置 / 设置`) → `settings-01` (gear); Delete (`删除`) → `delete-02` (trash); View / Detail (`查看`) → `eye`; Test / Run (`测试`) → `play`; Approve / Confirm (`通过`) → `check`; Reject / Cancel (`驳回`) → `cancel-01`; Reply (`回复`) → `message-01`; Payout / Settle (`打款`) → `credit-card`; Reset / Revoke (`重置 / 注销`) → `refresh` / `logout-03`.
- **Relational list columns MUST use `kind: "entity"` (NEVER raw foreign-key IDs)**: In list tables, NEVER display bare relational IDs (`owner_id`, `member_id`, `target_member_id`, `plan_id`, `category_id`, `level_id`, `provider_id`). Always batch-enrich relational fields on the backend list endpoint (e.g., via `membercontract.ResolveMembersMap` + `FormatMemberDisplay`, or a batched map lookup) and render with `kind: "entity"`:
  - People / members: `{ "field": "owner_name", "kind": "entity", "avatar": true, "imageField": "owner_avatar", "descriptionField": "owner_sub" }`.
  - Domain entities (plans, models, channels, products): `{ "field": "plan_name", "kind": "entity", "descriptionField": "plan_code" }` (optionally with `imageField` or `iconField` + `colorField`).
- **`SettingsForm` MUST live inside `SettingsPage` and set `id` (with `GET/PUT /{resource}/{id}`)**: Standalone settings pages (`pages/*.json`) MUST use `SettingsPage` (`sections` with `layout: "rows"`, `showHeader: false`, and `visible: { "$state": "/section", "eq": "<sec>" }`) as root — never dump `SettingsForm` into a bare `Page` (breaks Aula settings CSS layout; enforced by `aulatest`). Always set `props.id` (e.g. `"default"` or a section key like `"code"`), otherwise `SettingsForm` skips initial `GET` and submits `POST` → 405 (`Method Not Allowed`; enforced by `aulatest`). Pair with `icon`, `columns: 2`, and `saveMode: "manual"`.
- **JS runtime namespace split** (only when a JS escape hatch is truly needed): `LumiSegmented`, `LumiListPage`, `LumiFormPage`, `LumiSchemaFields`, `LumiSettingsForm`, `LumiEmptyState` live on **`runtime.admin`** (NOT `runtime.ui`). Accessing `ui.LumiSegmented` crashes with React error #130.
- In JS pages, `admin.LumiSegmented` inside modals/drawers must set `fullWidth` (note: JSON Catalog `Segmented` is strict `{ options, value, ariaLabel }` and has no `fullWidth` prop).
- Hierarchical choices (menus, departments, categories, folders) MUST use `ui.LumiCascader` / `Cascader` with tree `{ value, label, children }` options (ignores unmatched values by falling back to placeholder and renders an empty state automatically when options are empty) — never flatten paths with `" / "` in `LumiSelect`.
- `ui.LumiSelect` natively renders localized empty and loading states inside its dropdown popover; never build ad-hoc empty overlays around selects.
- Prefer `Repeater` + `RepeaterRow` (JSON Spec) / `ui.LumiRepeater` (JS) over raw JSON `CodeEditor`/textareas or hand-rolled `.map(...)` lists for ALL dynamic parameters, key-value mappings, and repeatable structured rows: use `layout="table"` (default) for inline tabular rows, and `layout="card"` (wrapped in `FormField`, with `span: 2` on full-width inputs/textareas) for repeatable form-card blocks.
- In multi-type forms (`kind` / `driver` / `type`), ALWAYS link fields dynamically: conditionally hide irrelevant fields via `visible` (or type-scoped `Tabs` with `visibleValues`) and filter dependent `Select` `source.filters` by the active type. For per-row actions on `ChoiceMatrix`, use `slots.rowActions` + `activeRow` (same pattern as `ListPage`) instead of modifying the matrix component.
- Place `LumiIconPicker` and `LumiColorSwatches` on two separate full-width rows — never side-by-side in a 2-column grid (which wraps the `+` custom swatch onto a stray second line).
- Confirm destructive deletes with `ui.LumiPopconfirm`.

## 4. Visual, Component & Typography Guardrails

- **Monochrome shell:** Color marks status only. Use borderless rounded tinted containers (`rounded-panel bg-subtle`) for secondary cards/lists inside modals, drawers, and result surfaces; avoid double-bordered nested cards. One solid primary button per view.
- **Never bold non-body UI chrome & unified 14px table headers:** Navigation items, tabs, segmented controls, breadcrumbs, buttons, badges, table headers, field labels, filter chips, dropdown options, and toasts stay `font-normal` (400). Table headers uniformly use `var(--lumi-fs-body)` (14px / `0.875rem`). Reserve heavier weights for headings, titles, and KPI metrics.
- **Never use `.text-body`:** It compiles to `color: var(--background)` (invisible on page surfaces in both light and dark themes). Always use `text-sm text-foreground` for body text and `text-caption text-muted-foreground` for muted metadata.
- **Never use middle-dot (`·` / `•`) separators:** Separate metadata with `gap-*` spacing, badges, or icon + text pairs.
- **Never put counts in tabs:** Keep `LumiTabs`, `LumiPresetTabs`, `LumiListPage.views`, and `LumiSegmented` labels plain text only.
- **Equal-length concise tab labels:** In Chinese UI, keep labels within any `LumiSegmented`, `LumiTabs`, `LumiPresetTabs`, or `LumiListPage.views` group concise and uniform in character count (e.g., use `全部` instead of `全部类型`, and `全部 / 业务 / 单页 / 表单` instead of `全部类型 / 业务模型 / 单页配置 / 表单`).
- **Valid `LumiButton` sizes only:** `'sm' | 'md' | 'lg'` (never `'xs'`).
- **Empty states:** Always use `admin.LumiEmptyState` (standalone page/surface) or `ui.LumiEmpty` (inside cards/drawers/popovers) — never bare `<p>`/`<div>` text.
- **Public Tailwind safelist only:** In JS/JSON pages, only utilities compiled in `public-utilities.css` exist (`{0,1,2,3,4,5,6,8,10,12}` spacing, `border`, `border-{t,b,l,r}`, `rounded-*`, `bg-subtle`, `bg-card`, `gap-*`, and soft tints `{bg,border}-{brand,primary,muted,success,warning,danger,error,info}/{10,15,20,50}`). Never use fractional utilities (`px-3.5`, `py-2.5`, `gap-1.5`), `divide-*`, un-safelisted opacity modifiers like `border-border/60`, or arbitrary brackets (`max-h-[60vh]`) — use scoped CSS with `--lumi-*` variables instead.
- **Verified bundled icons only:** Lumi bundles a curated HugeIcons subset; unknown icon names render as blank squares. Never guess `-01` suffixes — use verified names like `credit-card`, `shield`, `bell`, `users`, `cpu`, `git-branch`, `server-stack-01`, `message-01` (NOT `credit-card-01`, `shield-01`, `bell-01`, `users-01`, `cpu-charge`, `server-01`, `route`).
- **i18n parity:** Every user-facing string must use `t('key', 'fallback')` or `{ "$t": "key" }`, keeping `zh-CN.json` and `en-US.json` in 100% key parity and compatible with `AssetRegistry` runtime overrides.

## 5. Verification Gate

Before finishing any module page change:
1. Run `node --check <changed-js-files>` on every modified JS page.
2. Run `npx -y @duxweb/lumi-check <changed-json-file> --kind spec --json` on modified JSON Specs.
3. Run the module's Go test suite (`go test -race -count=1 ./...`) and ensure `TestModulePages` (`aulatest.CheckModule`) passes with zero warnings or errors.
