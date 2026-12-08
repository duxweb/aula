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

- **Two list layouts only**: `LumiListPage` with top two-tier `LumiFilterBar` (`primary: true` on toolbar filters; `chips` for ≤6-option enums in advanced panel) OR `LumiListPage` with `aside` (`TreeFilter` / persistent workbench). Never hand-roll custom split grids.
- **Overlays**: ≤5 short fields → modal (`mode: "modal"`); larger forms or any textarea → drawer (`mode: "drawer"`); long-form content → dedicated page route. Controls inside modals/drawers always use default `md` size and `100%` width; `LumiSegmented` sets `fullWidth`.
- **Components**: Use `LumiCascader` for hierarchical trees, `LumiRepeater` over raw JSON textareas, `LumiPopconfirm` for destructive deletes, `LumiEmptyState` / `LumiEmpty` for empty states (`LumiSelect` and `LumiCascader` render localized empty/loading states natively).
- **Monochrome shell & typography**:
  - Color marks status only; one solid primary button per view; no nested bordered cards.
  - Keep non-body UI chrome (`nav`, tabs, buttons, badges, labels, headers, chips, options, toasts) at `font-normal` (400).
  - **Never use `.text-body`**: it compiles to `color: var(--background)` (invisible in dark mode). Use `text-sm` + `text-foreground` / `text-muted-foreground` and `text-caption` for metadata.
  - Never use middle-dot (`·` / `•`) separators, never put counts in tabs, and use only integer utilities from Lumi's `public-utilities.css` safelist (`gap-{0..6,8,10,12}`, `p-{0..6,8,10,12}`, `rounded-panel`, `bg-subtle`, `bg-card`).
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
