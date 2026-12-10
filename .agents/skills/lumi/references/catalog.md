# Lumi Built-In JSON Catalog Inventory (143 Components + 24 Actions)

All JSON Catalog component types omit the `Lumi` prefix (e.g. `DatePicker`, `TreeSelect`, `ListPage`). Inspect exact zod props with `npx -y @duxweb/lumi-check describe <Component>`.

## Components (143)

- **Page Shells & Layout (20)**: `Page`, `PageHeader`, `PageFrame`, `ListPage`, `FormPage`, `DetailPage`, `DashboardPage`, `SettingsPage`, `SettingsForm`, `AgentWorkspace`, `Card`, `Stack`, `Grid`, `Tabs`, `Accordion`, `ScrollArea`, `Separator`, `Fragment`, `Include`, `Example`
- **Form Inputs & Pickers (46)**:
  - Text / Code / Rich: `Input`, `Textarea`, `RichText` (Tiptap v3 WYSIWYG: `format: "html" | "markdown"`, `preset: "minimal" | "standard" | "full"`, tables, resizable images, video, attachments, LaTeX math, `.docx` import, CodeMirror source, canvas width `full`/`page`/`mobile`, smart paste, `/` slash commands, OpenAI-compatible AI writing & 1K/2K/4K image gen), `Markdown`, `CodeEditor`, `InputOTP`, `InlineEdit`, `AutoComplete`, `Mention`
  - Numeric & Scale: `NumberInput`, `Slider`, `Rating`
  - Date & Time: `DatePicker` (`yyyy-MM-dd`), `TimePicker`, `DateTimePicker`, `DateRangePicker`, `Calendar`, `ScheduleCalendar`
  - Choice & Tags: `Select`, `MultiSelect`, `Switch` (binds `value`, not `checked`), `Checkbox`, `CheckboxGroup`, `CheckboxCards`, `RadioGroup`, `RadioCards`, `Segmented`, `Listbox`, `TagSelect`, `TagsInput` (`string[]`), `Transfer`, `RecordPicker`, `ChoiceMatrix`
  - Tree & Hierarchy: `Tree`, `TreeSelect` (`multiple`, `checkable`, `checkStrategy: "leaf"`, `source`), `TreeFilter`, `Cascader`, `CascaderPanel`
  - Media / Visual: `Upload`, `AvatarPicker`, `IconPicker`, `ColorPicker`, `ColorSwatches`, `SignaturePad`
  - Form Containers & Filters: `Form`, `FormField` (uses `help`, not `description`), `Repeater`, `RepeaterRow`, `SkuEditor`, `SchemaFields`, `Filters`, `FilterBar`
- **Data Display, Media & Charts (38)**: `Table`, `DataGrid`, `DescriptionList`, `Pagination`, `RecordList`, `Article`, `Kanban`, `Timeline`, `ActivityFeed`, `AuditLog`, `Pipeline`, `MetricCard`, `StatStrip`, `DashboardCard`, `Chart`, `BarChart`, `MatrixChart`, `Heatmap`, `ProportionList`, `FunnelChart`, `Badge`, `Tag`, `TagGroup`, `Avatar`, `AvatarGroup`, `Progress`, `Heading`, `Text`, `Prose`, `Html`, `CodeBlock`, `Kbd`, `Icon`, `Image`, `ImageGrid`, `Lightbox`, `Carousel`, `Iframe`, `Frame`
- **Overlays, Navigation & Feedback (15)**: `Button`, `Dialog`, `Drawer`, `Popover`, `Popconfirm`, `Tooltip`, `Menu`, `Alert`, `Empty`, `EmptyState`, `Skeleton`, `Spinner`, `Loading`, `Breadcrumb`, `Stepper`
- **Data, Permissions & AI Agent (16)**: `Query`, `CanAccess`, `AgentSession`, `ChatThread`, `PromptInput`, `ChatMessage`, `MessageActions`, `Thinking`, `ToolCall`, `Approval`, `AgentQuestion`, `AgentPlan`, `ChangeDiff`, `ContextChips`, `AgentMentionPicker`, `AgentSessionList`, `AssistantContext`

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
