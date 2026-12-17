# Aula Admin UI — Verified JSON Patterns, Icons & Safelist

Reference recipes for `aula-ui`. Always validate final JSON files with `npx -y @duxweb/lumi-check <page.json> --kind spec --json`.

## 1. Standard `ListPage` (Summary + Leading `id` + Entity/Media + Copyable + Icon Actions)

```json
{
  "type": "ListPage",
  "props": {
    "title": { "$t": "items.title" },
    "resource": "items",
    "activeRow": { "$bindState": "/list/row" },
    "columns": [
      { "field": "id", "label": "#", "width": "72px", "sortable": true },
      { "field": "name", "label": { "$t": "items.name" }, "kind": "entity", "imageField": "cover", "imageFit": "cover", "imageRatio": "square", "descriptionField": "summary", "truncate": true },
      { "field": "owner_name", "label": { "$t": "items.owner" }, "kind": "entity", "avatar": true, "imageField": "owner_avatar", "descriptionField": "owner_sub" },
      { "field": "code", "label": { "$t": "items.code" }, "kind": "code", "copyable": true },
      { "field": "status", "label": { "$t": "items.status" }, "kind": "badge", "valueMap": { "active": "Active" }, "toneMap": { "active": "success" } },
      { "field": "created_at", "label": { "$t": "items.createdAt" }, "kind": "datetime", "width": "170px", "sortable": true }
    ]
  },
  "slots": {
    "actions": ["btn-add"],
    "summary": ["summary-query"],
    "rowActions": ["row-edit", "row-delete"]
  }
}
```

## 2. Async Relational Selector (`Select` with remote `source` + `filterable` + `clearable`)

NEVER use `Input` or `NumberInput` for `member_id` / `plan_id` / `category_id` — use an async searchable `Select`:

```json
{
  "type": "Select",
  "props": {
    "value": { "$bindState": "/values/member_id" },
    "placeholder": { "$t": "members.selectPlaceholder" },
    "filterable": true,
    "clearable": true,
    "source": {
      "resource": "members/options",
      "valueField": "id",
      "labelField": "label",
      "descriptionField": "description",
      "avatarField": "avatar",
      "searchField": "keyword",
      "pageSize": 20
    }
  }
}
```

For large multi-column tables where admins need tabular filtering before picking, use `RecordPicker` (`resource`, `columns`, `searchField`, `labelField`, `multiple`). For trees/categories, use `TreeSelect` or `Cascader` with `source`.

## 3. Action Drawer with Read-Only Summary + Async Selector

- **Wrong**: Rendering read-only context fields (`可用总积分`, `周期积分`, `充值积分`) as disabled `Input` controls with `"请输入..."` placeholders, or rendering `会员` as a text `Input`.
- **Right**: Show read-only summary with `DescriptionList` (or `StatStrip` / `MetricCard`), and select the target member with async `Select` (when opened globally) or display the bound member in `DescriptionList` (when opened from a row action):

```json
{
  "type": "Stack",
  "props": { "gap": 4 },
  "children": ["member-summary", "adjust-form"]
}
```
Where `member-summary` is a `DescriptionList` (read-only current total/period/topup points) and `adjust-form` is a `FormPage` with `Select` (`source`, `filterable: true`) for member selection (if not row-bound), `Segmented`/`Select` for operation type, and `NumberInput` for delta amount.

## 4. Dynamic Flat / Parallel Fields (`Repeater` + `RepeaterRow` & `SchemaFields`)

- **Key-value pairs / headers / params** → `Repeater` (`layout: "table" | "card"`, `rowKey: "id"`, `repeat: { statePath: "/values/headers", key: "id" }`, `newRow: { key: "", value: "" }`) + `RepeaterRow` with `$bindItem` inputs.
- **Backend-schema driver config** → `SchemaFields` (`source: { resource, keyField, fieldsField, descriptionField, dependsOn }`, `match: { "$state": "/values/driver" }`, `value: { "$bindState": "/values/config" }`, `valueFormat: "object"`).
- **NEVER** use raw JSON `CodeEditor` or `Textarea` for flat/parallel field settings.

## 5. Standardized Detail Drawer (`Alert` + `StatStrip` + Grouped `DescriptionList`)

Open read-only record details via `openDrawer` (`mode: "drawer"`, `size: "md"`). `DetailPage` automatically lifts `title` into `LumiDrawer`'s sticky header (same row as `×`) with an internally scrollable body — structure content top-to-bottom as **summary card strip + grouped row lists**:

```json
{
  "root": "detailQuery",
  "elements": {
    "detailQuery": {
      "type": "Query",
      "props": { "resource": "orders", "operation": "one", "id": { "$state": "/drawer/id" }, "resultPath": "/detail" },
      "children": ["detail"]
    },
    "detail": {
      "type": "DetailPage",
      "props": { "title": { "$t": "orders.detailTitle" }, "fields": [] },
      "children": ["body"]
    },
    "body": {
      "type": "Stack",
      "props": { "direction": "vertical", "gap": "md" },
      "children": ["errorAlert", "metrics", "basicHeading", "basicList"]
    },
    "errorAlert": {
      "type": "Alert",
      "visible": { "$state": "/detail/data/has_error", "eq": true },
      "props": { "tone": "danger", "title": { "$t": "orders.error" }, "message": { "$state": "/detail/data/error_detail_text" } },
      "children": []
    },
    "metrics": {
      "type": "StatStrip",
      "props": { "items": [{ "key": "status", "label": { "$t": "orders.status" }, "value": { "$state": "/detail/data/status_label" } }] },
      "children": []
    },
    "basicHeading": { "type": "Heading", "props": { "text": { "$t": "orders.sectionBasic" }, "level": "h4" }, "children": [] },
    "basicList": {
      "type": "DescriptionList",
      "props": {
        "layout": "rows",
        "bordered": true,
        "items": [
          { "label": { "$t": "orders.no" }, "value": { "$state": "/detail/data/order_no" } },
          { "label": { "$t": "orders.note" }, "value": { "$state": "/detail/data/note" }, "span": "full" }
        ]
      },
      "children": []
    }
  }
}
```

## 6. Unified Semantic Icon Mapping & Bundled Icons

| Action | Chinese / English | Icon Name |
| :--- | :--- | :--- |
| Add / Create | 添加 / Add | `plus` |
| Edit | 编辑 / Edit | `edit` |
| Configure / Settings / Rules | 配置 / 设置 / Configure | `settings-01` |
| Delete | 删除 / Delete | `delete-02` |
| View / Detail | 查看 / View | `eye` |
| Test / Run | 测试 / Test | `play` |
| Export / Import | 导出 / 导入 | `download` / `upload` |
| Sync / Refresh / Reset | 同步 / 重置 | `refresh-cw` / `refresh` |
| Approve / Reject | 通过 / 驳回 | `check` / `cancel-01` |
| Reply / Payout / Revoke | 回复 / 打款 / 注销 | `message-01` / `credit-card` / `logout-03` |

- **Verified bundled icon names** (never guess `-01` suffixes): `credit-card`, `shield`, `bell`, `users`, `cpu`, `git-branch`, `server-stack-01`, `message-01` (NOT `credit-card-01`, `shield-01`, `bell-01`, `users-01`, `cpu-charge`, `server-01`, `route`).

## 7. Public Tailwind Safelist & JS Runtime Split

- **Safelist (`public-utilities.css`)**: `{0,1,2,3,4,5,6,8,10,12}` spacing (`gap-*`, `p-*`), `flex`, `grid`, `grid-cols-{1..6}`, `border`, `border-{t,b,l,r}`, `rounded-panel`, `bg-background`, `bg-subtle`, `bg-card`, `text-sm`, `text-caption`, `text-foreground`, `text-muted-foreground`, and soft tints `{bg,border}-{brand,primary,muted,success,warning,danger,error,info}/{10,15,20,50}`.
- **Forbidden utilities**: fractional spacing (`px-3.5`, `gap-1.5`), `divide-*`, `border-border/60`, arbitrary brackets (`max-h-[60vh]`), `.text-body` — use scoped CSS with `--lumi-*` variables instead.
- **JS runtime namespace split & prop gotchas**: `LumiSegmented`, `LumiListPage`, `LumiFormPage`, `LumiSchemaFields`, `LumiSettingsForm`, `LumiEmptyState` live on **`runtime.admin`** (NOT `runtime.ui` — accessing `ui.LumiSegmented` crashes with React error #130). In JS drawers/modals, `admin.LumiSegmented` sets `fullWidth`. **`ui.LumiTag` renders `props.label` (NOT React `children`)** — passing text as children (`h(ui.LumiTag, { tone }, text)`) produces an empty colored pill; always write `h(ui.LumiTag, { tone, label: text })`.

## 8. Custom Components & Frontend Customization

**Never replace an existing component without an explicit user request.** Check the project components and Lumi Catalog before writing UI. If an existing component supports the task, use it directly with its documented props, slots, variants and theme tokens. Do not recreate it in HTML, JSX or page CSS, or override its internals to imitate another version. A design reference or a general request to improve styling does not authorize a custom replacement. If a capability is missing, reuse the supported parts and implement only the missing behavior.

Choose the lightest option — never clone or rebuild the Lumi base (`dux-js`) just to add custom widgets, editors, or page tweaks:

| Mode | File Location / Config | Base Rebuild / Go Edits | Best For |
| :--- | :--- | :--- | :--- |
| **1. Host drop-in (`aula-starter`)** | `<project-root>/public/admin/ext/index.js` (+ optional `index.css`, alongside `main.go` & `config/`; or `FrontendConfig.Modules` / `Styles`, or `//go:embed all:public` in `FrontendConfig.Public`) | **Zero** base rebuild, **zero** edits to `main.go` / `modules.gen.go`; live on reload | App-specific widgets, custom editors, charts, npm UI libs |
| **2. Host single-page override** | `<project-root>/public/admin/assets/<module>/pages/<file>.json` | **Zero** base rebuild, **zero** module source edits | Tweaking one page of an installed module |
| **3. Reusable Go module ext** | `<module>/ext/index.js` via `//go:embed all:pages all:locales all:ext` + `kit.Assets(assetsFS)` | **Zero** base rebuild; auto-loaded at `/admin/assets/<module>/ext/index.js` | Distributable modules shipping custom components/drawers |
| **4. Full self-compiled base** | `FrontendConfig.Base` / `AULA_FRONTEND_DIR` / `AULA_FRONTEND_URL` CDN (Vite `base: './'`, rooted at `lumi-admin.js` + `lumi-admin.css`) | Full base replacement (no fallback) | Deep shell, login layout, or Tailwind overhaul only |

### Registering Components, Actions & Drawers (`ext/index.js`)

Default-export `(runtime, { config, http }) => AdminExtension` using `runtime = { React, jsx, lumi, ui, admin, jsonRender, z }` (`window.LumiAdmin.runtime`). For two-way bound form controls / editors, use `useBoundProp` + `useFieldValidation` from `runtime.jsonRender` (identical to Lumi's built-in `RichText` / `CodeEditor`):

```js
export default (runtime, { http }) => {
  const { React, z, ui, jsonRender } = runtime;
  const { useBoundProp, useFieldValidation } = jsonRender;

  return {
    components: {
      MarkdownEditor: {
        description: "Custom Markdown editor",
        props: z.object({ value: z.string().optional(), placeholder: z.string().optional(), disabled: z.boolean().optional() }),
        events: ["change"],
        render: ({ props, bindings, emit }) => {
          const [value, setValue] = useBoundProp(props.value, bindings?.value);
          const validation = useFieldValidation(bindings?.value ?? "");
          const uploadImage = (file) => { const fd = new FormData(); fd.append("file", file); return http.post("/system/files/upload", fd); };
          return React.createElement(MyEditorWidget, {
            value: value ?? "", placeholder: props.placeholder, disabled: props.disabled, invalid: !validation.isValid, onUpload: uploadImage,
            onChange: (next) => { setValue(next); emit("change"); },
          });
        },
      },
    },
    actions: { pingHost: { params: z.object({ id: z.number() }) } },
    handlers: { pingHost: ({ id }) => http.post(`/items/${id}/ping`) },
    drawers: { "custom.preview": ({ params }) => React.createElement(ui.LumiCard, null, `Preview #${params?.id}`) },
  };
};
```

Use inside any `pages/*-form.json` (wrapped in `FormField` for `$bindState` + `submitForm`):

```json
"contentField": { "type": "FormField", "props": { "name": "content", "label": { "$t": "posts.content" }, "required": true }, "children": ["contentEditor"] },
"contentEditor": { "type": "MarkdownEditor", "props": { "value": { "$bindState": "/form/values/content" } }, "children": [] }
```

### Pre-Compiling JSX/TSX or npm Component Bundles (Single-React Rule)

When compiling a standalone extension bundle (e.g. Monaco/CodeMirror/Milkdown) into `public/admin/ext/index.js` (+ optional `index.css`), **never bundle a second `react`** — alias `react` and `react/jsx-runtime` to `window.LumiAdmin.runtime`:

```js
// web-ext/vite.config.mjs (outputs public/admin/ext/index.js + index.css)
import { defineConfig } from "vite";

const lumiRuntimeExternals = {
  name: "lumi-runtime-externals",
  resolveId: (id) => (id === "react" || id === "react/jsx-runtime" ? `\0lumi:${id}` : undefined),
  load: (id) =>
    id === "\0lumi:react"
      ? "const R = window.LumiAdmin.runtime.React; export default R; export const { Children, Component, Fragment, PureComponent, StrictMode, Suspense, cloneElement, createContext, createElement, createRef, forwardRef, isValidElement, lazy, memo, startTransition, useActionState, useCallback, useContext, useDebugValue, useDeferredValue, useEffect, useId, useImperativeHandle, useInsertionEffect, useLayoutEffect, useMemo, useOptimistic, useReducer, useRef, useState, useSyncExternalStore, useTransition } = R;"
      : id === "\0lumi:react/jsx-runtime"
        ? "export const { jsx, jsxs, Fragment } = window.LumiAdmin.runtime.jsx;"
        : undefined,
};

export default defineConfig({
  plugins: [lumiRuntimeExternals],
  define: { "process.env.NODE_ENV": '"production"' },
  build: {
    outDir: "../public/admin/ext",
    emptyOutDir: true,
    lib: { entry: "src/index.tsx", formats: ["es"], fileName: () => "index.js", cssFileName: "index" },
    rollupOptions: {
      output: { assetFileNames: (a) => (a.name?.endsWith(".css") ? "index.css" : "assets/[name]-[hash][extname]") },
    },
  },
});
```

### Validation (`aulatest` & `lumi-check`)

Declare module named drawers in `aulatest.Options{NamedDrawers: map[string]string{"custom.preview": "ext/index.js"}}`. When a Go module's `pages/*.json` uses custom extension components, pass `aulatest.Options{Catalog: "../ext/catalog.mjs"}` (forwarded as `--catalog` to `lumi-check`):

```js
import { adminCatalogDefinitions } from "@duxweb/lumi-admin/catalog";
import { defineCatalog } from "@json-render/core";
import { schema } from "@json-render/react/schema";
import { z } from "zod";
export const catalog = defineCatalog(schema, {
  components: { ...adminCatalogDefinitions.components, MarkdownEditor: { props: z.object({ value: z.string().optional(), placeholder: z.string().optional() }), slots: [], events: ["change"] } },
  actions: adminCatalogDefinitions.actions,
});
```

## 9. Analytics & Monitoring Dashboard Blueprint

Use this 3-band structure for all business analytics and real-time operational monitoring pages (such as compute/revenue overviews and relay/traffic dashboards):

1. **Header Toolbar**:
   - **No manual refresh buttons by default**. NEVER add a manual refresh button to any page or component unless the user explicitly requests one. This includes text and icon-only buttons in JSON and JS/TS. Reload data on filter changes and after mutations, and use visibility-aware polling where needed.
   - Place `admin.LumiSegmented` for time presets (e.g. `Today / 7d / 30d / Month / Custom` for business analytics; `1h / Today / 7d / 30d / Custom` defaulting to `1h` for real-time monitoring), conditionally followed by `ui.LumiDateRangePicker` when `range === 'custom'`, optional `clearable: true` dimension `ui.LumiSelect` filter(s), and an `outline` `download`-icon CSV `Export` button (`runtime.lumi.useExport`).
   - **Dashboard refresh**. Bind all filters to `query` in `runtime.lumi.useCustom({ url, method: 'GET', query, enabled, refetchInterval: 30000 })`. Use 60000 ms for business analytics. Disable incomplete custom ranges. The hook handles hidden tabs, visibility changes and stale requests. Render `result.data?.data` and show an initial loading state only while no data exists. Omit duplicate timers and visibility listeners.
2. **Band 1 — 5-Card KPI Strip**:
   - Responsive grid: `repeat(5, minmax(0, 1fr))` (`<1320px` → 3 cols, `<840px` → 2 cols, `<560px` → 1 col) of `admin.LumiMetricCard` (`scale: 'md'`) with inline sparklines (`area`/`bar`/`line`/`dots`).
   - Include a dedicated **success rate** KPI or subtitle metric, and strictly separate **paid/revenue** metrics from **free/bonus/promotional** grants and consumption (never inflate paid revenue with gifted credits).
3. **Band 2 — Primary Trend + Composition / Ledger (`2fr : 1fr`)**:
   - Left (`2fr`): `admin.LumiDashboardCard` with `admin.LumiSegmented` mode switcher (e.g. `Revenue & Margin` vs `Credit Sources`, or `Requests / Success Rate / Latency / Tokens`) and `ui.LumiChart`.
   - Use `type: 'column'` for vertical bars, `'bar'` for a horizontal comparison and `'line'` for a continuous trend. For grouped columns give each bucket one point per series, such as `[{label:'09:00',series:ok,value:10},{label:'09:00',series:failed,value:1}]`. Use translated series names. Keep points numeric and set `precision: 2` for credits or money.
   - Use `admin.LumiBarChart` for a single keyed series with per-column highlighting.
   - Stretch both cards and set the trend height to `'auto'`. Place a tall ledger in a full-width responsive row below both cards. Check that the chart fills the space at wide widths and that the cards stack cleanly when narrow.
   - Right (`1fr`): keep the donut's built-in legend for a compact breakdown. When a ranked breakdown is needed, use `ui.LumiChart` with `type: 'donut'` and `showLegend: false` alongside one `admin.LumiProportionList` with `showShare: true`. Sort once for consistent colours. Keep exact values in the list via `display` and preserve zero rows.
4. **Band 3 — Breakdown Table + Top Ranking (`1.45fr : 1fr`)**:
   - When pairing a 6–7 column analytical breakdown table (category margins, provider health matrix) with an `admin.LumiProportionList` ranking card (Top Models / Top Members / Top Errors), use a weighted grid `minmax(0, 1.45fr) minmax(0, 1fr)` (collapsing to `1fr` at `<980px`) and `var(--lumi-space-2)` horizontal table cell padding with `font-variant-numeric: tabular-nums` so numeric columns and trailing `ui.LumiTag({ tone, label })` pills never clip.
