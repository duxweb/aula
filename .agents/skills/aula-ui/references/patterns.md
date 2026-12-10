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
      { "field": "id", "label": "ID", "width": 80, "sortable": true },
      { "field": "name", "label": { "$t": "items.name" }, "kind": "entity", "imageField": "cover", "imageFit": "cover", "imageRatio": "square", "descriptionField": "summary", "truncate": true },
      { "field": "owner_name", "label": { "$t": "items.owner" }, "kind": "entity", "avatar": true, "imageField": "owner_avatar", "descriptionField": "owner_sub" },
      { "field": "code", "label": { "$t": "items.code" }, "kind": "code", "copyable": true },
      { "field": "status", "label": { "$t": "items.status" }, "kind": "badge", "valueMap": { "active": "Active" }, "toneMap": { "active": "success" } }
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

## 5. Unified Semantic Icon Mapping & Bundled Icons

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

## 6. Public Tailwind Safelist & JS Runtime Split

- **Safelist (`public-utilities.css`)**: `{0,1,2,3,4,5,6,8,10,12}` spacing (`gap-*`, `p-*`), `flex`, `grid`, `grid-cols-{1..6}`, `border`, `border-{t,b,l,r}`, `rounded-panel`, `bg-background`, `bg-subtle`, `bg-card`, `text-sm`, `text-caption`, `text-foreground`, `text-muted-foreground`, and soft tints `{bg,border}-{brand,primary,muted,success,warning,danger,error,info}/{10,15,20,50}`.
- **Forbidden utilities**: fractional spacing (`px-3.5`, `gap-1.5`), `divide-*`, `border-border/60`, arbitrary brackets (`max-h-[60vh]`), `.text-body` — use scoped CSS with `--lumi-*` variables instead.
- **JS runtime namespace split**: `LumiSegmented`, `LumiListPage`, `LumiFormPage`, `LumiSchemaFields`, `LumiSettingsForm`, `LumiEmptyState` live on **`runtime.admin`** (NOT `runtime.ui` — accessing `ui.LumiSegmented` crashes with React error #130). In JS drawers/modals, `admin.LumiSegmented` sets `fullWidth`.
