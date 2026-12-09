---
name: lumi
description: Author, validate, or review Lumi JSON Spec pages, Admin manifests, themes, and custom React Catalog/Registry components (@duxweb/lumi, @duxweb/lumi-ui, @duxweb/lumi-admin, @duxweb/lumi-check). Use whenever writing JSON-driven UI pages, looking up Catalog components/actions, or running lumi-check.
---

# Lumi — Native json-render UI & Admin

Lumi renders plain JSON `json-render` Specs against a typed Catalog (zod props, slots, events, and actions). The Catalog is the single source of truth for runtime rendering, documentation, and CLI validation.

## 1. JSON-First Decision Ladder (Zero-Mistakes Rule)

**Never Reinvent**: Whenever Lumi's 143 built-in Catalog components or 24 built-in actions already cover the need, use them directly — never hand-roll custom JS/React widgets, custom modals/filter bars, or ad-hoc `fetch` wrappers.

1. **Always start with pure JSON Specs (`pages/*.json`)** using the exact built-in Catalog component below — **never** fall back to a plain text `Input` when a dedicated component exists (`Select`/`MultiSelect` with remote `source` for any registered/subscribed/injected list or foreign-key reference, `DatePicker`, `NumberInput`, `TagsInput`, `TreeSelect`, `Cascader`, `Switch`, `Repeater`, `IconPicker`, `ColorPicker`, `AvatarPicker`, `RichText`, `CodeEditor`). Always display localized labels rather than raw internal codes.
2. **Drop down to a JS module page (`pages/*.js`)** using `@duxweb/lumi-admin` / `@duxweb/lumi-ui` **only** when the page requires custom interactive orchestration (drag-and-drop canvas, live streaming, multi-step stateful builders) that JSON Specs cannot express.
3. **Build a custom React Catalog/Registry component last**, only when neither the 141 built-in components nor a JS page covers the requirement.
4. **Always inspect props & validate with `@duxweb/lumi-check`** before finishing (never guess prop names like `checked` vs `value` or `description` vs `help`):

```sh
# List every component and action (--kind components | actions)
npx -y @duxweb/lumi-check catalog [--catalog ./catalog.mjs]
# Inspect one component's exact JSON Schema props, slots, and events
npx -y @duxweb/lumi-check describe DatePicker [--catalog ./catalog.mjs]
# Inspect one action's exact params schema
npx -y @duxweb/lumi-check catalog --kind actions --name invalidate [--catalog ./catalog.mjs]
```

Omit `--catalog` to query the default Lumi Admin preset Catalog.

## 2. Complete Built-In JSON Catalog Inventory (143 Components + 24 Actions)

All JSON Catalog component types omit the `Lumi` prefix (e.g. `DatePicker`, `TreeSelect`, `ListPage`):

- **Page Shells & Layout (20)**: `Page`, `PageHeader`, `PageFrame`, `ListPage`, `FormPage`, `DetailPage`, `DashboardPage`, `SettingsPage`, `SettingsForm`, `AgentWorkspace`, `Card`, `Stack`, `Grid`, `Tabs`, `Accordion`, `ScrollArea`, `Separator`, `Fragment`, `Include`, `Example`
- **Form Inputs & Pickers (46)**:
  - Text / Code / Rich: `Input`, `Textarea`, `RichText` (lazy Tiptap v3 WYSIWYG editor: `format: "html" | "markdown"`, `preset: "minimal" | "standard" | "full"`, tables, resizable images, video, attachments, LaTeX math, Word `.docx` import, CodeMirror HTML/Markdown source, canvas width preview `full`/`page`/`mobile`, smart paste, `/` slash commands, OpenAI-compatible AI writing & 1K/2K/4K AI image generation), `Markdown`, `CodeEditor`, `InputOTP`, `InlineEdit`, `AutoComplete`, `Mention`
  - Numeric & Scale: `NumberInput`, `Slider`, `Rating`
  - Date & Time: `DatePicker` (`yyyy-MM-dd`), `TimePicker`, `DateTimePicker`, `DateRangePicker`, `Calendar`, `ScheduleCalendar`
  - Choice & Tags: `Select`, `MultiSelect`, `Switch` (uses `value`, not `checked`), `Checkbox`, `CheckboxGroup`, `CheckboxCards`, `RadioGroup`, `RadioCards`, `Segmented`, `Listbox`, `TagSelect`, `TagsInput` (`string[]` chips), `Transfer`, `RecordPicker`, `ChoiceMatrix`
  - Tree & Hierarchy: `Tree`, `TreeSelect` (`multiple`, `checkable`, `checkStrategy: "leaf"`, `source`), `TreeFilter`, `Cascader`, `CascaderPanel`
  - Media / Visual: `Upload`, `AvatarPicker`, `IconPicker`, `ColorPicker`, `ColorSwatches`, `SignaturePad`
  - Form Containers & Filters: `Form`, `FormField` (uses `help`, not `description`), `Repeater`, `RepeaterRow`, `SkuEditor`, `SchemaFields`, `Filters`, `FilterBar`
- **Data Display, Media & Charts (38)**: `Table`, `DataGrid`, `DescriptionList`, `Pagination`, `RecordList`, `Article`, `Kanban`, `Timeline`, `ActivityFeed`, `AuditLog`, `Pipeline`, `MetricCard`, `StatStrip`, `DashboardCard`, `Chart`, `BarChart`, `MatrixChart`, `Heatmap`, `ProportionList`, `FunnelChart`, `Badge`, `Tag`, `TagGroup`, `Avatar`, `AvatarGroup`, `Progress`, `Heading`, `Text`, `Prose`, `Html`, `CodeBlock`, `Kbd`, `Icon`, `Image`, `ImageGrid`, `Lightbox`, `Carousel`, `Iframe`, `Frame`
- **Overlays, Navigation & Feedback (15)**: `Button`, `Dialog`, `Drawer`, `Popover`, `Popconfirm`, `Tooltip`, `Menu`, `Alert`, `Empty`, `EmptyState`, `Skeleton`, `Spinner`, `Loading`, `Breadcrumb`, `Stepper`
- **Data, Permissions & AI Agent (16)**: `Query`, `CanAccess`, `AgentSession`, `ChatThread`, `PromptInput`, `ChatMessage`, `MessageActions`, `Thinking`, `ToolCall`, `Approval`, `AgentQuestion`, `AgentPlan`, `ChangeDiff`, `ContextChips`, `AgentMentionPicker`, `AgentSessionList`, `AssistantContext`
- **Catalog Actions (20)**: `login`, `logout`, `request`, `create`, `update`, `delete`, `invalidate`, `toast`, `notify`, `closeNotice`, `exportList`, `importList`, `submitForm`, `agentSend`, `agentStop`, `agentRetry`, `agentEvent`, `navigate`, `openDrawer`, `closeDrawer`
- **Built-in Actions (4)**: `setState`, `pushState`, `removeState`, `validateForm`

## 3. Authoring Rules for Native Specs

- Every element has `type`, `props`, and `children` (unique element IDs).
- Read state with `{ "$state": "/path" }`; two-way bind inputs with `{ "$bindState": "/path" }`. Initialize array/boolean defaults in top-level `state` or `FormPage.initialValues`.
- Reads: use `Query` (`resource`, `operation`, `resultPath`) for initial and parameter-driven fetches; bind UI props to `{ "$state": "/result/data" }` and `{ "$state": "/result/loading" }`.
- Forms & writes: save via `submitForm` (`resource`, `valuesPath`, optional `id`) so business validation runs, field errors are preserved, and duplicate submits are blocked. Close modals/drawers via `closeDrawer` inside `on.saved`. Refresh a list after a custom `request` via `{ "action": "invalidate", "params": { "resource": "<name>" } }`.
- Pure JSON only: no inline JS functions or string expressions. Custom logic belongs in a registered Catalog action.
- Unified RichText AI config: declare `"ai": { "url", "imageUrl", "baseUrl"?, "model"?, "imageModel"? }` once in `config.json` (or `createLumi({ ai })`). JSON `RichText` pages inherit it automatically through `adminRegistry` (pass `"ai": false` to opt out, or `"ai": { "source": "article" }` to override attribution); TSX pages call `useRichTextAi({ source })` from `@duxweb/lumi-admin`. Requests travel through Lumi's signed `dataProviderHttp` with `X-Lumi-Source` / `X-Lumi-Action` headers and `metadata.source` (standard OpenAI protocol, backend-agnostic).

## 4. Admin UI Guardrails

- **Two list layouts only**:
  - **JSON Specs**: `ListPage` uses `filterFields` + `filterLayout` (`"inline"` / `"panel"`, or `toolbar` slot) + `columns` (`slots.summary` for KPI / `StatStrip` summary bands below the header and above filters/results — NEVER wrap `ListPage` inside `Page` with stats above the title; `slots.aside` for persistent tree/workbench filters). `ListPage` already provides a built-in `"All"` tab and keyword search box (do not duplicate `"name": "all"` in `views` or `"widget": "search"` for `keyword` in `filterFields`), and MUST bind `"activeRow": { "$bindState": "/list/row" }` whenever `slots.rowActions` is used. All `rowActions` buttons MUST be icon buttons (`label` + `icon`; `ListPage` auto-applies quiet square icon style + hover Tooltip via `RowActionsContext`; in `ChoiceMatrix.slots.rowActions`, pass `icon`, `label`, `shape: "square"`, `size: "sm"`, `appearance: "ghost"`). For relational columns (users, plans, models, channels, categories), NEVER render bare foreign-key IDs — enrich display fields on the backend and use `kind: "entity"` (`avatar: true`, `imageField`, `descriptionField` for people; `imageField`/`iconField` + `descriptionField` for entities).
  - **JS pages (`@duxweb/lumi-admin`)**: `LumiListPage` with top two-tier `LumiFilterBar` (`primary: true` on toolbar filters; `chips` for ≤6-option enums in advanced panel) + `grid`/`results`, OR `LumiListPage` with `aside` (`TreeFilter` / persistent workbench) + `grid`/`results`. Never hand-roll custom split grids. Remember `LumiSegmented`, `LumiListPage`, `LumiFormPage`, `LumiSchemaFields` live on `runtime.admin`, not `runtime.ui`.
- **Dynamic backend-schema forms (`SchemaFields`)**: Use `SchemaFields` (`source: { resource, keyField, fieldsField, descriptionField, dependsOn }`, `match: { "$state": "/values/driver" }`, `value: { "$bindState": "/values/config_raw" }`, `valueFormat: "json" | "object"`, `columns: 1 | 2`) to render driver/kind config fields directly in pure JSON `FormPage`s without dropping to JS pages.
- **2D grouped checkbox matrix (`ChoiceMatrix`)**: Use `ChoiceMatrix` (`rowsSource`, `columnsSource`, `value: { "$bindState": "/values/matrix" }`, `valueFormat: "list" | "map"`, `variant: "card" | "embedded"`, `rowHeader`, `statusHeader`, `actionsHeader`, `activeRow: { "$bindState": "/matrix/row" }`, `selectAll`, `searchable`, `collapsible`, `showSummary`, `slots: { rowStatus: [...], rowActions: [...] }`) inside `FormPage` (full-width standalone rule page; auto-flush single card when sole child) or `SettingsForm` for notification routing rules or permission matrices in pure JSON. Put status badges in `slots.rowStatus` (own column) and icon-only action buttons in `slots.rowActions`.
- **Dynamic key-value / parameter mappings (`Repeater` + `RepeaterRow`)**: Always use `Repeater` (`layout: "table" | "card"`, `rowKey: "id"`, `columns`, `newRow`, `repeat: { statePath, key }`) + `RepeaterRow` (child inputs bound with `$bindItem`) for dynamic parameters, header maps, and repeatable structured rows — never raw JSON `CodeEditor` or `Textarea`.
- **Multi-select → dynamic `Tabs` (`visibleValues` + `hideSingleBar`)**: Bind `Tabs.props.visibleValues` to a `CheckboxGroup` / `MultiSelect` state array (e.g. `kinds` or `locales`) so tabs dynamically appear/disappear with auto-fallback when the active tab is unchecked; set `hideSingleBar: true` on nested tabs (e.g. locales) to hide redundant chrome when only one value is selected.
- **`SettingsPage` + `SettingsForm` contract**: Standalone settings pages MUST use `SettingsPage` (`sections` + `layout: "rows"` + `visible`) as root around `SettingsForm` (never a bare `Page`). Always set `props.id` (e.g. `"default"` or a section key) backed by `GET /api/admin/{resource}/{id}` and `PUT /api/admin/{resource}/{id}` (omitting `id` disables initial loading and sends `POST` → 405). Use `icon`, `columns: 2`, and `saveMode: "manual"` (or `"auto"`).
- **Overlays**: ≤5 short fields → modal (`mode: "modal"`); larger forms or any textarea → drawer (`mode: "drawer"`); long-form content → dedicated page route. In Aula modules, `openDrawer.params.src` MUST use an absolute module asset URL (`"/admin/assets/<module>/pages/<file>.json"`). Controls inside modals/drawers always use default `md` size and `100%` width; in JS pages `admin.LumiSegmented` sets `fullWidth` (JSON Catalog `Segmented` has no `fullWidth` prop).
- **Monochrome shell & typography**:
  - Color marks status only; one solid primary button per view; no nested bordered cards.
  - Keep non-body UI chrome (`nav`, tabs, buttons, badges, labels, headers, chips, options, toasts) at `font-normal` (400). Table headers uniformly use `var(--lumi-fs-body)` (14px / `0.875rem`).
  - **Never use `.text-body`**: it compiles to `color: var(--background)` (invisible on page surfaces in both light and dark themes). Use `text-sm` + `text-foreground` / `text-muted-foreground` for body text, and `text-caption text-muted-foreground` for muted metadata.
  - Never use middle-dot (`·` / `•`) separators, never put counts in tabs, and use only utilities from Lumi's `public-utilities.css` safelist (`gap-{0..6,8,10,12}`, `p-{0..6,8,10,12}`, `rounded-panel`, `bg-subtle`, `bg-card`, `{bg,border}-{brand,primary,muted,success,warning,danger,error,info}/{10,15,20,50}`).
- **Bundled icon names only**: Lumi bundles a curated subset of HugeIcons (`packages/ui/src/icons.tsx` + `icons-extended.ts` + `packages/admin/src/react/icons.tsx`). Never guess `-01` suffixes (e.g. use `credit-card`, `shield`, `bell`, `users`, `cpu`, `git-branch`, `server-stack-01`, `message-01` — NOT `credit-card-01`, `shield-01`, `bell-01`, `users-01`, `cpu-charge`, `server-01`, `route`, which render blank).
- **Package boundaries**: Keep zod Catalog definitions in framework-free `/catalog` subpaths (`@duxweb/lumi/catalog`, `@duxweb/lumi-ui/catalog`, `@duxweb/lumi-admin/catalog`) free of React so `lumi-check` and Node tooling can import them cleanly.
- **i18n**: Wrap **every** user-facing string (labels, placeholders, help text, titles, confirm prompts, toasts) in `{ "$t": "key" }`.

## 5. Validate Before Finishing (Mandatory)

```sh
npx -y @duxweb/lumi-check <page.json> --kind spec --json
npx -y @duxweb/lumi-check <manifest.json> --kind manifest --json
npx -y @duxweb/lumi-check <theme.json> --kind theme --json
npx -y @duxweb/lumi-check <config.json> --kind config --json
```

Exit code `0` = valid, `1` = schema/contract violation, `2` = file/catalog error. Fix every reported JSON path and re-validate until exit `0`.
