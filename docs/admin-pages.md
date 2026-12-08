# Admin pages in modules

A module embeds its pages and locales. A page route gives the frontend an address, a permissioned API route controls access, and a stored menu gives administrators a way to arrange navigation.

## Lists

Register resources with `aula.Resource`. A JSON `ListPage` uses the API path relative to `/api/admin`. Use a separate page route for work that needs its own address. A small edit can stay on the list.

Every list or search page (both JSON `ListPage` and JS `admin.LumiListPage`) must use **one of two layouts only**:

1. **Top `FilterBar` + results (default):** In JSON `ListPage`, use `filterFields` + `filterLayout` (`"inline"` / `"panel"`) + `columns`. In JS `admin.LumiListPage`, use `filters` (two-tier `LumiFilterBar`: `primary: true` controls in the toolbar, secondary fields in the expandable panel where ≤6-option enums use `chips` rather than `select`) or `panel`, paired with `grid` (table) or `results` (card grid or two-band standalone search cards). Never hand-roll custom top search/filter boxes.
2. **Left sidebar filter + right list:** `ListPage` / `LumiListPage` with `aside` (fixed-width `TreeFilter` or persistent multi-condition filter form that stacks on narrow screens) paired with `columns` (JSON) or `grid` / `results` (JS). Never invent custom CSS Grid split layouts.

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

Set `FormPage.valuesPath` to the object submitted on save. A field that edits `name` under `/values` binds its `value` with `{"$bindState": "/values/name"}`. Apply the same binding to the editable control when a field supplies its own child control.

## Dictionaries

A dictionary is a list of options that records store by value, such as a
customer's source or a ticket's type. Use one when administrators should be
able to rename, recolour, reorder or add options. A value that program logic
branches on is still declared in code, as a declared dictionary, so it cannot
be deleted. Booleans are a `Switch`, and records of another table are a
`source` with a `resource`, never a dictionary.

## Settings

Use `kit.AddSettingsSection` for a section contributed by a module. The system settings page assembles sections per reader. A section that owns its endpoint can continue using it.

Module tests can call `aulatest.CheckModule`. Page-only fixtures can call `aulatest.CheckPages`. For AI-assisted authoring and CLI validation, install the full Aula skills chain with `npx skills add duxweb/aula` and validate specs with `npx -y @duxweb/lumi-check <page.json> --kind spec --json`.
