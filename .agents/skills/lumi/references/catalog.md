# Lumi Built-In JSON Catalog Inventory (144 Components + 24 Actions)

All JSON Catalog component types omit the `Lumi` prefix (e.g. `DatePicker`, `TreeSelect`, `ListPage`). Inspect exact zod props with `npx -y @duxweb/lumi-check@0.3.0 describe <Component>`.

## Components (144)

- **Page Shells & Layout (20)**: `Page`, `PageHeader`, `PageFrame`, `ListPage`, `FormPage`, `DetailPage`, `DashboardPage`, `SettingsPage`, `SettingsForm`, `AgentWorkspace`, `Card`, `Stack`, `Grid`, `Tabs`, `Accordion`, `ScrollArea`, `Separator`, `Fragment`, `Include`, `Example`
- **Form Inputs & Pickers (53)**:
  - Text / Code / Rich: `Input`, `Textarea`, `RichText` (Tiptap v3 WYSIWYG: `format: "html" | "markdown"`, `preset: "minimal" | "standard" | "full"`, tables, resizable images, video, attachments, LaTeX math, `.docx` import, CodeMirror source, canvas width `full`/`page`/`mobile`, smart paste, `/` slash commands, OpenAI-compatible AI writing & 1K/2K/4K image gen), `Markdown`, `CodeEditor`, `InputOTP`, `InlineEdit`, `AutoComplete`, `Mention`
  - Numeric & Scale: `NumberInput`, `Slider`, `Rating`
  - Date & Time: `DatePicker` (`yyyy-MM-dd`), `TimePicker`, `DateTimePicker`, `DateRangePicker`, `Calendar`, `ScheduleCalendar`
  - Choice & Tags: `Select`, `MultiSelect`, `Switch` (binds `value`, not `checked`), `Checkbox`, `CheckboxGroup`, `CheckboxCards`, `RadioGroup`, `RadioCards`, `Segmented`, `Listbox`, `TagSelect`, `TagsInput` (`string[]`), `Transfer`, `RecordPicker`, `ChoiceMatrix`
  - Tree & Hierarchy: `Tree`, `TreeSelect` (`multiple`, `checkable`, `checkStrategy: "leaf"`, `source`), `TreeFilter`, `Cascader`, `CascaderPanel`
  - Media / Visual: `Upload`, `AvatarPicker`, `IconPicker`, `ColorPicker`, `ColorSwatches`, `SignaturePad`
  - Form Containers & Filters: `AuthForm`, `Form`, `FormField` (uses `help`, not `description`), `Repeater`, `RepeaterRow`, `SkuEditor`, `SchemaFields`, `Filters`, `FilterBar`
- **Data Display, Media & Charts (39)**: `Table`, `DataGrid`, `DescriptionList`, `Pagination`, `RecordList`, `Article`, `Kanban`, `Timeline`, `ActivityFeed`, `AuditLog`, `Pipeline`, `MetricCard`, `StatStrip`, `DashboardCard`, `Chart`, `BarChart`, `MatrixChart`, `Heatmap`, `ProportionList`, `FunnelChart`, `Badge`, `Tag`, `TagGroup`, `Avatar`, `AvatarGroup`, `Progress`, `Heading`, `Text`, `Prose`, `Html`, `CodeBlock`, `Kbd`, `Icon`, `Image`, `ImageGrid`, `Lightbox`, `Carousel`, `Iframe`, `Frame`
- **Overlays, Navigation & Feedback (15)**: `Button`, `Dialog`, `Drawer`, `Popover`, `Popconfirm`, `Tooltip`, `Menu`, `Alert`, `Empty`, `EmptyState`, `Skeleton`, `Spinner`, `Loading`, `Breadcrumb`, `Stepper`
- **Data, Permissions & AI Agent (17)**: `Query`, `CanAccess`, `AgentSession`, `ChatThread`, `PromptInput`, `ChatMessage`, `MessageActions`, `Thinking`, `ToolCall`, `Approval`, `AgentQuestion`, `AgentPlan`, `ChangeDiff`, `ContextChips`, `AgentMentionPicker`, `AgentSessionList`, `AssistantContext`

## Pagination and runtime boundaries

- Aula embeds Lumi Admin v0.3.0. Verify the deployed runtime and matching Catalog before using newer props or defaults.
- JSON `ListPage` starts at `pageSize: 20`. Its `pageSizeOptions` default to `[10, 20, 30, 50, 100]` plus a custom positive integer. Supply a nonempty array to replace the presets or `false` to hide the chooser. Changing size resets to page one without clearing filters. `syncWithLocation` preserves page, size and sort in the URL.
- Controlled JSON `DataGrid` and `Pagination` use `page`, `pageSize`, `total`, optional `pageSizeOptions` (array) and `pageChange` / `pageSizeChange` events. `Pagination` supports `variant: "pages"` or `"simple"`. Cursor mode (`LumiPagination.hasNextPage`), `LumiSearchBar`, `LumiSearchResults`, `LumiBookshelf` and `LumiContentList` are React-only, not JSON Catalog options or types.

## Table columns and totals

- Set `imagePreview: true` on an `entity` column with `imageField` to preview a loaded thumbnail or avatar. Placeholders and drawn avatars are not interactive. The default is `false`.
- For `Table`, `DataGrid` and `ListPage`, put `defaultAlign` (`left`, `right`, `center`) beside `columns`; an individual `align` wins. `striped`, `columnDividers` and `headerBold` are independent and off by default. `columns[].bold` gives text or an entity title weight 600, not controls. Pass table props directly to `LumiTable`, `LumiDataGrid` or `LumiListPage` in React. A page prop overrides its `grid` counterpart even if `false`.
- `hoverHighlight` is an independent boolean beside `headerBold`. Default `false` retains normal hover. With `true`, only the hovered record gets high contrast: white data text on the brand color in light mode, black data text on white in dark mode. Headers and footers are unaffected.
- Keep raw decimal strings for exact values. `precision` is an integer from 0 to 20. `thousands` defaults to `false` for `number` and `percent`. With `precision: 2`, use `kind: "percent"` on `0.125` or `kind: "number"` with `suffix: "%"` on `12.5` for `12.50%`. Use `prefix` for a literal symbol or `kind: "currency"` with `currency: "CNY"` for localized money.
- `showSummary` enables the page calculation. Choose `columns[].summary` from `sum`, `avg`, `count`, `min` or `max` to calculate a value. Omit `summary` to skip that calculation but still display a matching `grandSummary` value. Explicit `summary: "none"` hides both values for the column, even if the server supplies a total. Use top-level records only. Invalid numeric inputs are skipped; empty sums and counts are zero, other empty calculations show a dash. Counts are unitless and averages are arithmetic means.
- `showGrandSummary` displays totals for the entire filtered dataset. Pass a `grandSummary` map keyed by field (number, string or null), or bind it with `{ "$state": "/stats/totals" }`. Alternatively, use `aggregate: { url, method?, totalKey? }` on the JSON `ListPage` or React `useTable` and return raw values in `data`. `totalKey` writes the matching record count to that field. Use the hook's `aggregate` snapshot, not a separate fetch. Do not average page averages.
- Both rows default off. `summaryLabel` and `grandSummaryLabel` default to localized “Page total” and “Grand total”. `summaryBold` defaults to `true`, `summaryFixed` to `false`. In Aula leave `headerBold` and `columns[].bold` off by default and explicitly set `summaryBold: false` for either total row on supported versions. Use component props and semantic tokens, not hard-coded visual overrides. Keep `Table.summary`, `Table.totals` and `ListPage`'s `slots.summary` separate from these rows.

## Actions (24)

- **Catalog Actions (20)**: `login`, `logout`, `request`, `create`, `update`, `delete`, `invalidate`, `toast`, `notify`, `closeNotice`, `exportList`, `importList`, `submitForm`, `agentSend`, `agentStop`, `agentRetry`, `agentEvent`, `navigate`, `openDrawer`, `closeDrawer`
- **Built-in Actions (4)**: `setState`, `pushState`, `removeState`, `validateForm`

## Remote `optionsSourceSchema` (`source` on `Select`, `MultiSelect`, `AutoComplete`, `Transfer`)

```json
{
  "resource": "members/options",
  "valueField": "id",
  "labelField": "label",
  "descriptionField": "description",
  "avatarField": "avatar",
  "imageField": "image",
  "searchField": "keyword",
  "pageSize": 20,
  "filters": [{ "field": "status", "operator": "eq", "value": "active" }],
  "dependsOn": { "parent_id": "/values/category_id" },
  "clearOnDependencyChange": true
}
```

Dictionaries can also be bound via `{ "dictionary": "module.code", "valueType": "string" | "number" }`.
