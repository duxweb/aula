---
name: lumi
description: Author, validate, or review Lumi JSON Spec pages, Admin manifests, themes, and custom React Catalog/Registry components (@duxweb/lumi, @duxweb/lumi-ui, @duxweb/lumi-admin, @duxweb/lumi-check). Use whenever writing JSON-driven UI pages, looking up Catalog components/actions, or running lumi-check.
---

# Lumi — Native json-render UI & Admin

Lumi renders plain JSON `json-render` Specs against a typed Catalog (zod props, slots, events, and actions). The Catalog is the single source of truth for runtime rendering, documentation, and CLI validation.

## 1. Always Look Up the Catalog First (Never Guess Props)

Before writing or editing any JSON Spec, inspect the real Catalog with `@duxweb/lumi-check`:

```sh
# List every component and action (--kind components | actions)
npx -y @duxweb/lumi-check catalog [--catalog ./catalog.mjs]
# Inspect one component's JSON Schema props, slots, and events
npx -y @duxweb/lumi-check describe Table [--catalog ./catalog.mjs]
# Inspect one action (custom or built-in like setState / submitForm) with params schema
npx -y @duxweb/lumi-check catalog --kind actions --name submitForm [--catalog ./catalog.mjs]
```

Omit `--catalog` to query the default Lumi Admin preset Catalog.

## 2. Authoring Rules for Native Specs

- Every element has `type`, `props`, and `children` (unique element IDs).
- Read state with `{ "$state": "/path" }`; two-way bind inputs with `{ "$bindState": "/path" }`. Initialize defaults in top-level `state`.
- Reads: use `Query` (`resource`, `operation`, `resultPath`) for initial and parameter-driven fetches; bind UI props to `{ "$state": "/result/data" }` and `{ "$state": "/result/loading" }`.
- Forms & writes: save via `submitForm` (`resource`, `valuesPath`, optional `id`) so business validation runs, field errors are preserved, and duplicate submits are blocked. Close modals/drawers via `closeDrawer` inside `on.saved`.
- Pure JSON only: no inline JS functions or string expressions. Custom logic belongs in a registered Catalog action.

## 3. Admin UI Guardrails

- **Two list layouts only**:
  - **JSON Specs**: `ListPage` uses `filterFields` + `filterLayout` (`"inline"` / `"panel"`, or `toolbar` slot) + `columns` (and `aside` slot for persistent tree/workbench filters). JSON Catalog component types omit the `Lumi` prefix (`ListPage`, `Cascader`, `Repeater`, `Popconfirm`, `EmptyState`, `Empty`, `Select`, `Segmented`); always verify exact props with `lumi-check describe <Component>`.
  - **JS pages (`@duxweb/lumi-admin`)**: `LumiListPage` with top two-tier `LumiFilterBar` (`primary: true` on toolbar filters; `chips` for ≤6-option enums in advanced panel) + `grid`/`results`, OR `LumiListPage` with `aside` (`TreeFilter` / persistent workbench) + `grid`/`results`. Never hand-roll custom split grids.
- **Overlays**: ≤5 short fields → modal (`mode: "modal"`); larger forms or any textarea → drawer (`mode: "drawer"`); long-form content → dedicated page route. Controls inside modals/drawers always use default `md` size and `100%` width; in JS pages `LumiSegmented` sets `fullWidth` (note: JSON Catalog `Segmented` is strict `{ options, value, ariaLabel }` with no `fullWidth` prop).
- **Components**: Use `Cascader` / `LumiCascader` for hierarchical trees (falls back to placeholder for unmatched values and renders an empty state when options are empty), `Repeater` / `LumiRepeater` over raw JSON textareas, `Popconfirm` / `LumiPopconfirm` for destructive deletes, `EmptyState` / `LumiEmptyState` & `Empty` / `LumiEmpty` for empty states (`Select` / `LumiSelect` renders localized empty/loading states natively).
- **Monochrome shell & typography**:
  - Color marks status only; one solid primary button per view; no nested bordered cards.
  - Keep non-body UI chrome (`nav`, tabs, buttons, badges, labels, headers, chips, options, toasts) at `font-normal` (400).
  - **Never use `.text-body`**: it compiles to `color: var(--background)` (invisible on page surfaces in both light and dark themes). Use `text-sm` + `text-foreground` / `text-muted-foreground` for body text, and `text-caption text-muted-foreground` for muted metadata.
  - Never use middle-dot (`·` / `•`) separators, never put counts in tabs, and use only utilities from Lumi's `public-utilities.css` safelist (`gap-{0..6,8,10,12}`, `p-{0..6,8,10,12}`, `rounded-panel`, `bg-subtle`, `bg-card`, `{bg,border}-{brand,primary,muted,success,warning,danger,error,info}/{10,15,20,50}`).
- **Package boundaries**: Keep zod Catalog definitions in framework-free `/catalog` subpaths (`@duxweb/lumi/catalog`, `@duxweb/lumi-ui/catalog`, `@duxweb/lumi-admin/catalog`) free of React so `lumi-check` and Node tooling can import them cleanly.
- **i18n**: Wrap all user-facing copy in `{ "$t": "key" }`.

## 4. Validate Before Finishing (Mandatory)

```sh
npx -y @duxweb/lumi-check <page.json> --kind spec --json
npx -y @duxweb/lumi-check <manifest.json> --kind manifest --json
npx -y @duxweb/lumi-check <theme.json> --kind theme --json
npx -y @duxweb/lumi-check <config.json> --kind config --json
```

Exit code `0` = valid, `1` = schema/contract violation, `2` = file/catalog error. Fix every reported JSON path and re-validate until exit `0`.
