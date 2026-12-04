# 自定义模型与表单管理模块（`aula-modules/cms`）：架构与实施规格

本文是 **Aula 自定义内容模型与表单管理模块** 的完整设计与实施规格，供开发与 AI 代理按步骤直接落地。

---

## 1. 目标与国际 CMS 设计精髓

参考 **Directus、Strapi、Payload CMS、PocketBase、Sanity** 的克制设计，彻底摒弃旧版自定义模型「动态 `ALTER TABLE` + 重型画布设计器 + 40 种冷门控件」的复杂度，构建独立模块 **`aula-modules/cms`**（底层事件契约 `aula/cms.go`）：

1. **零动态 DDL（3 张固定 `oro` 表）**：用「JSON 文档 + 按需索引投影表」取代运行时改表，SQLite / MySQL / PostgreSQL 行为 100% 一致，字段增删改名零迁移风险，同时对高频字段保留真正的数据库索引级筛选、排序与唯一约束。
2. **三态合一（`Collection`）**：一套模型引擎覆盖 `collection`（业务模型列表）、`singleton`（单页配置/专题）、`form`（对外收集表单）。
3. **原生 Lumi `json-render` 渲染器统一驱动（核心亮点）**：
   - 表单编排器右侧实时预览、已发布的后台列表页/抽屉表单、单页配置页、公开填报页**全部共用同一套 `Spec` 编译器与 Lumi 原生渲染器**（`runtime.lumi.LumiSpecPage` + `runtime.admin.adminRegistry`）。
   - 零双份渲染代码、100% 原生 Lumi 视觉与交互（含原生条件显隐、字典联动、文件库上传、`LumiRepeater`），且**已发布的列表页自动支持侧边栏 AI Agent 的 `ui_set_state` 筛选与页面操作**！
4. **全平台生态自动打通**：自动挂载动态菜单、自动注册为「万用报表」数据集（`aula.report.datasets`）、自动接入 AI 助手 `@` 引用（`aula.assistant.mentions`）、发出标准生命周期事件、提供 Headless Content/Form API 与 4 个 AI 建模/录数工具。

---

## 2. 跨仓库文件清单

| 仓库 | 文件 | 职责 |
| --- | --- | --- |
| `aula` | `cms.go` | 生命周期事件常量（`cms.entry.*` / `cms.form.submitted`）、动态页面收集事件（`aula.cms.pages`）、自定义校验钩子事件 |
| `aula` | `frontend.go` | 在 `Manifest(...)` 构建时收集 `aula.cms.pages`，支持已发布模型以原生 JSON `src` Spec 路由或 `module` 路由动态挂载到任意菜单分组 |
| `aula-modules/cms` | `go.mod`, `module.go`, `assets.go` | 独立模块装配：注册模型、菜单目录 `cms`、权限、事件监听（万用报表数据集、`@` 引用、动态菜单页）、AI 工具、静态资源 |
| `aula-modules/cms` | `internal/model/cms.go` | `Collection`（`cms_collections`）、`Entry`（`cms_entries`）、`EntryIndex`（`cms_entry_indexes`） |
| `aula-modules/cms` | `internal/spec/compiler.go` + `compiler_test.go` | 核心 `Spec` 编译器：将 `Collection` Schema 编译为标准 Lumi `json-render` 的 `ListPage` / `FormPage` / `Form` Spec |
| `aula-modules/cms` | `internal/service/validator.go` | 服务端统一 Schema 校验引擎（必填、类型、范围、正则、字典/枚举、关联、唯一性） |
| `aula-modules/cms` | `internal/service/cms.go` | 模型 CRUD、记录 CRUD、索引投影事务同步、`DataScope` 隔离、公开表单提交与限流、事件分发、报表查询适配、4 个 AI 工具 |
| `aula-modules/cms` | `admin/register.go`, `admin/collections.go`, `admin/entries.go`, `admin/specs.go` | 管理端 OpenAPI 类型化 API + 动态 Spec 输出端点 |
| `aula-modules/cms` | `api/public.go` | 可选公开 Headless Content API & 公开表单提交 API（默认关闭，按模型开关） |
| `aula-modules/cms` | `admin/pages_test.go`, `admin/cms_test.go` | `aulatest.CheckModule` 门禁 + Spec 编译/校验/索引查询/公开提交/AI 工具端到端测试 |
| `aula-modules/cms` | `pages/collections.js`, `pages/builder.js`, `pages/public-form.js` | 模型列表页、轻量两栏编排器（右侧直连 `LumiSpecPage` 实时渲染）、公开表单页 |
| `aula-modules/cms` | `locales/zh-CN.json`, `locales/en-US.json` | 完整中英文多语言词条 |
| `aula-starter` | `go.work`, `go.mod`, `modules.gen.go` | 引入并装配 `aula-modules/cms` |

---

## 3. `aula/cms.go` 核心事件契约与动态菜单注入

```go
const (
    CMSEntryCreatedEvent  = "cms.entry.created"
    CMSEntryUpdatedEvent  = "cms.entry.updated"
    CMSEntryDeletedEvent  = "cms.entry.deleted"
    CMSFormSubmittedEvent = "cms.form.submitted"
    // CMSPagesEvent 在构建 /admin/manifest.json 时收集已发布为菜单页的自定义模型
    CMSPagesEvent = "aula.cms.pages"
    // CMSValidateEventPrefix 允许业务模块/插件对特定模型补充自定义服务端校验
    CMSValidateEventPrefix = "aula.cms.validate."
)

type CMSEntryEventPayload struct {
    CollectionID   uint64         `json:"collection_id"`
    CollectionSlug string         `json:"collection_slug"`
    Kind           string         `json:"kind"` // collection|singleton|form
    EntryID        uint64         `json:"entry_id"`
    Status         string         `json:"status"`
    Title          string         `json:"title"`
    Data           map[string]any `json:"data"`
    OwnerID        uint64         `json:"owner_id,omitempty"`
    SubmittedIP    string         `json:"submitted_ip,omitempty"`
}

type CMSPublishedPage struct {
    Slug       string `json:"slug"`
    Title      string `json:"title"`
    Icon       string `json:"icon,omitempty"`
    Kind       string `json:"kind"`                  // collection|singleton|form
    Path       string `json:"path"`                  // 如 "/cms/v/{slug}"
    SpecURL    string `json:"spec_url,omitempty"`    // 原生 JSON Spec 地址，如 "/api/admin/cms/specs/{slug}/list.json"
    ModuleURL  string `json:"module_url,omitempty"`  // 可选 JS 页面
    MenuParent string `json:"menu_parent,omitempty"` // 挂载分组，如 "cms"、"example"
    MenuSort   int    `json:"menu_sort,omitempty"`
    Permission string `json:"permission,omitempty"`
}

type CMSPublishedPages struct {
    Items []CMSPublishedPage `json:"items"`
}
```

- 在 `aula/frontend.go` 的 `Manifest(...)` 构建时发出 `CMSPagesEvent`：
  - 对每个当前管理员有权限访问的已发布模型，动态添加前端路由（`source: { src: item.SpecURL }`，即**100% 原生 Lumi `json-render` Spec 页面**）和对应菜单节点。
  - 同时为 `collection` / `form` 模型注册编辑/新建抽屉使用的动态 Spec 路由（`openDrawer` 直接加载 `/api/admin/cms/specs/{slug}/form.json?id=...`）。

---

## 4. 零 DDL 三表数据模型（`internal/model/cms.go`）

> **重要 `oro` 规范**：时间列用 `.Timestamp()`（无 `.DateTime()`）；升序用 `.OrderBy("ID")`（不传 `"ASC"`），降序用 `.OrderByDesc("ID")`；`Create` 返回 `(*T, error)`，`Get` 返回 `([]*T, error)`，`First` 返回 `(*T, error)`；更新用 `.Where(...).Update(ctx, map[string]any{...})`。

### 4.1 `Collection`（表名：`cms_collections`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `oro.Model` | 主键/时间戳 | `ID`, `CreatedAt`, `UpdatedAt` |
| `Slug` | `String(96), Unique` | 唯一模型标识（仅小写字母/数字/连字符/下划线） |
| `Name` | `String(128)` | 模型/表单显示名称 |
| `Kind` | `String(16), Default("collection")` | `collection` / `singleton` / `form` |
| `Icon` | `String(64), Default("database")` | 菜单图标 |
| `Description` | `String(255)` | 模型说明（同时作为 AI 理解该模型的语义描述） |
| `TitleField` | `String(64)` | 主标题字段 key（用于自动提取 `Entry.Title`） |
| `Fields` | `Text` (JSON) | `[]FieldSchema` 字段定义数组（顺序即表单渲染顺序） |
| `ListConfig` | `Text` (JSON) | `ListConfig`（展示列顺序、默认排序、视图 Tabs、可筛字段、搜索字段） |
| `Access` | `Text` (JSON) | `AccessConfig`（`data_scope_enabled`, `public_read`, `public_submit`, `rate_limit_per_min`, `submit_success_message`） |
| `Publish` | `Text` (JSON) | `PublishConfig`（`enabled`, `menu_parent`, `menu_sort`） |
| `Hooks` | `Text` (JSON) | `HooksConfig`（`notify_role_ids`, `notify_admin_ids`, `webhook_url`） |
| `ReportEnabled` | `Bool, Default(true)` | 是否自动注册到万用报表 `aula.report.datasets` |
| `MentionEnabled` | `Bool, Default(false)` | 是否自动注册到 AI 助手 `aula.assistant.mentions` |
| `Enabled` | `Bool, Default(true), Index` | 是否启用 |

### 4.2 `Entry`（表名：`cms_entries`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `oro.Model` | 主键/时间戳 | `ID`, `CreatedAt`, `UpdatedAt` |
| `CollectionID` | `UnsignedBigInt, Index` | 所属模型 ID |
| `CollectionSlug` | `String(96), Index` | 冗余 slug，便于按模型快查 |
| `Status` | `String(24), Default("published"), Index` | `collection`: `draft/published/archived`；`form`: `pending/processed/ignored` |
| `Title` | `String(255), Index` | 从 `TitleField` 自动提取，用于关键词搜索、`@` 引用与关联展示 |
| `Data` | `Text` (JSON) | 经过服务端严格校验的结构化业务数据 |
| `OwnerID` | `UnsignedBigInt, Index` | 创建人管理员 ID（`DataScope` 字段） |
| `DepartmentID` | `UnsignedBigInt, Index` | 创建人部门 ID（`DataScope` 字段） |
| `Sort` | `Int, Default(0)` | 排序值 |
| `PublishedAt` | `Timestamp, Nullable` | 发布时间 |
| `SubmittedIP` | `String(64)` | 公开表单提交来源 IP |

### 4.3 `EntryIndex`（表名：`cms_entry_indexes`）

仅为模型里标记 `indexed: true` 或 `unique: true` 的字段同步投影，确保 JSON 文档模型也能获得真正的数据库索引筛选、排序与防重：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `oro.Model` | 主键 | `ID` |
| `CollectionID` | `UnsignedBigInt, Index` | 所属模型 ID |
| `EntryID` | `UnsignedBigInt, Index` | 关联记录 ID |
| `FieldKey` | `String(64), Index` | 字段 Key |
| `ValStr` | `String(255), Index` | 字符串/枚举/关联值投影 |
| `ValNum` | `Float, Nullable, Index` | 数值/金额投影 |
| `ValTime` | `Timestamp, Nullable, Index` | 日期/时间投影 |
| `ValBool` | `Bool, Nullable, Index` | 布尔投影 |

---

## 5. 精简 12 种核心字段与 Lumi 原生 Spec 映射

### 5.1 统一字段定义结构（`FieldSchema`）

```json
{
  "key": "phone",
  "label": "手机号",
  "type": "text",
  "group": "联系信息",
  "width": "half",
  "required": true,
  "unique": true,
  "indexed": true,
  "default": "",
  "placeholder": "请输入 11 位手机号",
  "help": "",
  "validation": { "format": "phone", "min": 11, "max": 11, "pattern": "" },
  "dictionary": "",
  "options": [],
  "relation": null,
  "subfields": [],
  "visible_when": { "field": "contact_type", "op": "eq", "value": "mobile" },
  "list_visible": true,
  "filterable": true,
  "public": true
}
```

### 5.2 12 种核心字段 → Lumi 原生 `json-render` 组件 1:1 映射

| 字段 `type` | Lumi `FormField` / 原生组件 | 列表列 `kind` | 说明 |
| --- | --- | --- | --- |
| `text` | `Input` | 默认文本 / `code` | 支持 `email / phone / url / pattern / min / max / unique` |
| `textarea` | `Textarea` | 截断文本 | `rows` 可配 |
| `richtext` | `Textarea` / 富文本组件 | 默认隐藏 | 表单占整行（`width: full`） |
| `number` / `money` | `NumberInput` | 数字 / `currency` | 支持 `min / max / precision / prefix / suffix` |
| `boolean` | `Switch` | `switch`（支持内联编辑） | 默认值 `true/false` |
| `select` | `Select` | `badge`（带字典或枚举 `toneMap`） | 支持静态 `options` 或直接绑定系统字典 `dictionary` |
| `multiselect` | `MultiSelect` | `tags` | 支持静态 `options` 或系统字典 `dictionary` |
| `date` | `DatePicker` | `date` | `valueFormat: "iso"` |
| `datetime` | `DateTimePicker` | `datetime` | `valueFormat: "iso"` |
| `file` | `Upload`（接入文件库） | 文本/链接 | 单/多附件，`accept`、`max` |
| `image` | `Upload` / `ImageGrid`（接入文件库） | 缩略图 | 单图或组图（`multiple: true`） |
| `relation` | `Select` / `RecordPicker` | 关联标题 | 关联另一自定义模型（`source.resource = "cms/{targetSlug}/entries"`）或系统资源 |
| `repeater` | `Repeater` + `RepeaterRow` | 行数计数 | 嵌套子字段数组 `subfields`（支持 `text/number/select/boolean/date`） |

---

## 6. 统一 `Spec` 编译器（`internal/spec/compiler.go`）—— 编排器与运行态零分叉

这是整个方案最干净的地方：**只有一套 Spec 编译器**，所有场景都交给 Lumi 原生 `json-render` 渲染器执行：

1. **`CompileFormSpec(col Collection, opts FormSpecOptions) Spec`**
   - 按 `Fields` 数组的 `group` 自动划分为多个 `FormSection`（无分组的归入默认区）。
   - 同一分组内连续的 `width: "half"` 字段自动排为两列网格，`width: "full"` 独占一行。
   - 每个字段编译为标准 `FormField` + 对应 Lumi 控件，绑定 `{ "$bindState": "/values/" + field.Key }`。
   - 若字段存在 `visible_when`，直接编译为 Lumi 原生 `visible` 条件表达式（无需手写任何前端显示隐藏逻辑！）。
   - 若字段配置了 `dictionary`，直接输出 `"source": { "dictionary": field.Dictionary }`。
   - 根据 `opts.Mode`：
     - `preview`（设计器右侧预览）：纯内存 `StateStore`，可现场试填、测校验与条件显隐；
     - `admin_create` / `admin_edit`（后台抽屉）：包裹在 `FormPage` 中，绑定 `resource: "cms/" + col.Slug + "/entries"`，保存通过原生 `submitForm`；
     - `singleton`（单页配置）：`FormPage` 固定读取/保存单条记录；
     - `public_form`（公开收集表单）：提交到 `POST /api/cms/{slug}/submit`。
2. **`CompileListSpec(col Collection) Spec`**
   - 直接生成标准 Lumi `ListPage` Spec：
     - `resource: "cms/" + col.Slug + "/entries"`，`statePath: "/list"`；
     - `columns`：由 `ListConfig` + `Fields`（`list_visible: true`）自动生成，含状态徽章列、创建时间列、操作列；
     - `views`：自动生成状态视图 Tab（`collection`: 草稿/已发布/已归档；`form`: 待处理/已处理/已忽略）+ 自定义快捷视图；
     - `filterFields`：由 `filterable: true` 字段自动生成，字典与关联字段自动带远程下拉；
     - `actions`：新建按钮 `openDrawer` 打开 `/api/admin/cms/specs/{slug}/form.json`，行操作支持编辑、删除确认（`Popconfirm`）。
   - **天然红利**：因为生成的是原生 `ListPage` Spec，**侧边栏 AI Agent 无需任何适配，直接可以用 `ui_set_state` 帮用户筛选任意自定义模型的列表页！**

---

## 7. 轻量两栏表单编排器（`pages/builder.js`）

放弃重型拖拽画布，采用 **Directus / Strapi 风格的两栏编排器**，右侧直接调用 Lumi 渲染器：

- **左栏（约 45% · 结构编排）**：
  - 顶部 Tab 切换：「字段编排」「列表与视图」「权限与公开」「发布与联动」。
  - 「字段编排」页：
    - 「+ 添加字段」按钮弹出 **12 种字段类型卡片网格选择器**（图标 + 名称 + 一句话说明）。
    - 字段卡片列表支持：**拖拽上下排序**、快捷切换 **半宽 `1/2` / 整行 `1/1`** 按钮、必填开关、点击卡片打开 **字段属性抽屉（`ui.LumiDrawer`）**、复制、删除。
    - 字段属性抽屉内：基础信息、校验规则、静态选项/子字段（用 `ui.LumiRepeater`）、字典选择、条件显隐 `visible_when`（选目标字段 + 运算符 + 值）、索引/唯一开关、列表展示/公开开关。
- **右栏（约 55% · Lumi 原生渲染器实时预览）**：
  - 顶部切换器：`[ 表单预览 | 列表预览 ]` + `[ 桌面 | 手机 ]`（`form` 模式尤其好用）。
  - 防抖调用 `POST /api/admin/cms/preview-spec` 获取编译后的标准 `Spec`，直接传给 **`h(runtime.lumi.LumiSpecPage, { spec, registry: runtime.admin.adminRegistry })`** 实时渲染真实可交互组件！
  - 在预览区支持试填数据、现场验证 `visible_when` 条件显隐与表单校验，真正所见即所得。

### 7.1 表格/列表设计：智能默认推导 + 轻量微调 + 真 `ListPage` 模拟预览

**不做独立重型“表格画布设计器”**，采用三步轻量机制：

1. **零配置智能推导**：配完字段后，系统自动生成一套开箱即用的默认 `ListConfig`：
   - 第 1 列：自动将 `title_field`（默认第一个 `text` 字段）设为 `entity` 主列；
   - 常规列：自动勾选前 4–5 个简短字段（自动跳过 `textarea` / `richtext` / `repeater`），并按字段类型自动映射 Lumi 列形态（`select` → 彩色 `badge`、`boolean` → 可切换 `switch`、`money` → `currency`、`date/datetime` → 格式化时间）；
   - 固定尾列：状态徽章列（`draft/published/archived` 或 `pending/processed/ignored`）+ `created_at` + `actions` 操作列；
   - 顶部默认带：关键词搜索框 + 状态视图 Tabs。
2. **左栏「列表与视图」Tab 的 4 项轻量微调**（全部使用 `LumiRepeater` 与标准控件）：
   - **显示列与顺序**：`LumiRepeater` 列表支持勾选显隐、拖拽调列顺序、自定义短列头、对齐方式、左固定列及是否可排序；
   - **顶部筛选字段**：多选框勾选放进顶部筛选栏的字段（优先推荐已建索引 `indexed: true` 的 `select / date / boolean / relation` 字段；超过 4 个时 Lumi 原生 `ListPage` 自动折叠为筛选面板）；
   - **快捷视图 Tabs（`views`）**：`LumiRepeater` 配置常用业务筛选标签（如「本周新增」「高优先级」）；
   - **基础行为**：默认排序字段（如 `created_at` 倒序）、每页条数、是否展示导出按钮。
3. **右栏 `[ 列表预览 ]` 真组件模拟渲染**：
   - 当 `POST /api/admin/cms/preview-spec` 请求 `mode: "list"` 时，服务端返回 `{ spec, mockRows }`：`spec` 为 `CompileListSpec(draft)` 生成的标准 `ListPage` Spec，`mockRows` 为按各字段类型/枚举/字典自动生成的 3–5 条逼真示例行数据；
   - 前端将预览用内存 DataProvider（直接返回 `mockRows`）注入 `LumiSpecPage`，**100% 真实呈现列宽比例、徽章配色、视图 Tabs 与顶部筛选栏效果**，左栏调整后右侧即时刷新。

---

## 8. 服务端校验、索引同步、权限与生态联动

1. **统一服务端校验（`internal/service/validator.go`）**：
   - 后台 CRUD、公开表单提交、AI 工具写入全部强制经过同一校验器：必填、类型强转与校验、长度/数值范围、`email/phone/url/regex`、字典与枚举值合法性、`unique` 字段在 `cms_entry_indexes` 查重，以及可选的 `aula.cms.validate.<slug>` 扩展事件。
   - 字段级错误按 Lumi 标准格式返回 `errors: [{ "path": "phone", "message": "该手机号已存在" }]`，自动高亮到对应表单字段下。
2. **事务同步索引投影**：
   - 创建/更新 `Entry` 时在同一数据库事务内重写该记录在 `cms_entry_indexes` 中的投影行；修改模型新增 `indexed: true` 时提供「重建索引」异步任务（投递到队列后台补齐历史投影）。
3. **数据权限与公开表单防护**：
   - 后台查询默认按模型 `Access.DataScopeEnabled` 套用 `aula.ScopedQuery`（按 `OwnerID` / `DepartmentID` 隔离）。
   - 公开提交 `POST /api/cms/{slug}/submit` 默认关闭；开启后强制校验 `kit.Cache()` IP 滑窗限流、过滤非 `public: true` 字段，并在成功后按 `Hooks` 发送站内通知（`aula.NoticeSend`）与异步触发 `cms.form.submitted` 事件。
4. **生态自动联动**：
   - **万用报表**：监听 `aula.report.datasets`，把 `ReportEnabled == true` 的模型自动注册为 `cms.<slug>` 数据集（维度/指标/字典/筛选全自动映射），实现 `aula.report.query.cms.<slug>`。
   - **AI 助手 `@` 引用**：监听 `aula.assistant.mentions`，把 `MentionEnabled == true` 的模型注册为 `@` 远程搜索标签。

---

## 9. AI 工具契约（4 个 `runa/ai/tool`）

全部注册在 `kit.RegisterTool(..., aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "cms", ...})`：

| 工具名 | Risk | 权限 | 功能说明 |
| --- | --- | --- | --- |
| `cms.collections` | `tool.Read` | `cms.collection.list` | 列出所有自定义模型/表单及其完整字段 Schema 与状态 |
| `cms.collection.save` | `tool.Write`（需审批） | `cms.collection.create` | **AI 一句话建模型/表单**：创建或更新模型 Schema、列表配置、公开设置与菜单发布，返回模型 ID 与页面路径 `/cms/v/{slug}` |
| `cms.entries.query` | `tool.Read` | `cms.entry.list` | 按模型 slug、状态、关键词与索引字段条件查询记录（严格遵守 `DataScope`） |
| `cms.entries.save` | `tool.Write`（需审批） | `cms.entry.create` | 创建或更新一条记录（强制经过服务端 Schema 校验与索引投影同步） |

---

## 10. HTTP API 清单

### 管理端（全部 `route.TypedSchema[In, Out]()` + 审计，服务层禁止 import `runa/route`）
- **模型管理（`cms.collection`）**：
  - `GET /api/admin/cms/collections`（`list`）
  - `GET /api/admin/cms/collections/{id}`（`show`, `SkipPermission()`）
  - `POST /api/admin/cms/collections`（`create`）
  - `PUT /api/admin/cms/collections/{id}`（`edit`）
  - `DELETE /api/admin/cms/collections/{id}`（`delete`）
  - `POST /api/admin/cms/collections/{id}/reindex`（`reindex`, `.Meta("labelKey", "cms.action.reindex")`）
  - `POST /api/admin/cms/preview-spec`（`previewSpec`, `SkipPermission()`）
- **动态 Spec 输出（供 Lumi 原生页面和抽屉加载）**：
  - `GET /api/admin/cms/specs/{slug}/list.json`（`SkipPermission()`，内部校验模型与权限）
  - `GET /api/admin/cms/specs/{slug}/form.json`（`SkipPermission()`，支持 `?id=...` 或 `?mode=singleton`）
- **数据记录（`cms.entry`）**：
  - `GET /api/admin/cms/{slug}/entries`（`list`，兼容 Lumi `ListPage` 标准分页、排序、关键词与筛选参数）
  - `GET /api/admin/cms/{slug}/entries/{id}`（`show`）
  - `POST /api/admin/cms/{slug}/entries`（`create`）
  - `PUT /api/admin/cms/{slug}/entries/{id}`（`edit`）
  - `DELETE /api/admin/cms/{slug}/entries/{id}`（`delete`）
  - `GET /api/admin/cms/{slug}/singleton` / `PUT /api/admin/cms/{slug}/singleton`（单页配置读写）

### 公开端（按模型 `Access` 开关放行，默认 404/403）
- `GET /api/cms/{slug}` / `GET /api/cms/{slug}/{id}`（仅 `public_read == true` 且 `status == "published"`，只返回 `public: true` 字段）
- `GET /api/cms/{slug}/form.json`（仅 `kind == "form" && public_submit == true`，返回公开表单 Lumi Spec）
- `POST /api/cms/{slug}/submit`（仅 `kind == "form" && public_submit == true`，含限流 + 校验 + 事件/通知）

---

## 11. Lumi 前端与工程红线清单

- **卡片**：用 `admin.LumiDashboardCard`，严禁手写 `--lumi-radius-card`（正确 token 为 `--lumi-radius-panel`）。
- **独立页空状态**：用 `admin.LumiEmptyState`（`kind: 'empty'`, `surface: 'dashed'`, 单行 `reason`, `actions`）。
- **确认弹窗**：用 `ui.LumiDialog`（不存在 `ui.LumiConfirmDialog`）。
- **表格 `admin.LumiDataGrid`**：使用原生列定义（无 `renderCell`），`renderRowActions` 签名为 `row => [h(ui.LumiButton, ...)]`。
- **动态键值/选项/子列**：用 `ui.LumiRepeater` + `ui.LumiRepeaterRow`，禁止手写 JSON 文本域。
- **双语词条**：所有 `cms.*` 键同时写入 `locales/zh-CN.json` 和 `locales/en-US.json`（`aulatest.CheckModule` 强制校验）。
- **页面 `load()`**：必须使用 `try / catch / finally` 防止接口报错卡死骨架屏。

---

## 12. 分阶段实施与验收门禁

### Phase 1（核心闭环 · MVP）
1. 实现 `aula/cms.go` 与 `aula/frontend.go` 动态 `CMSPagesEvent` 路由/菜单收集（支持 `src` 原生 Spec URL）。
2. 实现 `aula-modules/cms` 3 张表、服务端校验器、索引投影同步、`Spec` 编译器（`CompileListSpec` / `CompileFormSpec`）、管理端 CRUD 与动态 Spec 路由。
3. 实现 `pages/collections.js` 与 `pages/builder.js`（左栏字段编排 + 右栏 `runtime.lumi.LumiSpecPage` 实时真渲染预览）+ 中英文 `locales`。
4. 注册 4 个 AI 工具（`cms.collections`, `cms.collection.save`, `cms.entries.query`, `cms.entries.save`），在 `aula-starter` 中挂载 `aula-modules/cms`。

### Phase 2（公开表单 + 全生态联动）
1. 实现公开 Headless Content API & 公开表单提交（限流 + 站内通知 + `pages/public-form.js`）。
2. 对接 `aula.report.datasets`（万用报表自动发现自定义模型）与 `aula.assistant.mentions`（AI 助手 `@` 引用）。
3. 实现 `reindex` 异步队列任务与 Webhook 推送。

### 强制验收门禁
```bash
cd /Volumes/Web/aula && go test -race -count=1 ./...
cd /Volumes/Web/aula-modules/cms && go test -race -count=1 ./...   # 必须包含 aulatest.CheckModule
cd /Volumes/Web/aula-starter && go test -race -count=1 ./... && go build ./...
```
**端到端验收场景**：
1. 在 `/cms/builder` 创建一个「客户线索（`leads`）」模型（含姓名、手机号[唯一+索引]、来源[绑定字典]、意向金额、联系备注、条件显隐字段），右侧 `LumiSpecPage` 预览可实时试填并触发校验与条件显隐。
2. 开启「发布到菜单」挂入「示例业务」，刷新后左侧菜单直接出现「客户线索」原生 `ListPage`，新建/编辑/筛选/唯一性查重/删除全部正常，且侧边栏 AI 助手可用 `ui_set_state` 直接筛选该页面。
3. 创建一个 `kind = "form"` 的「活动报名」表单并开启公开提交，通过公开接口提交后后台立即出现待处理记录且触发站内通知。
4. 在侧边栏 AI 助手对话「帮我建一个 FAQ 知识条目模型，含问题、分类、回答、是否置顶，发布到内容管理菜单下」，AI 调用 `cms.collection.save` 审批通过后页面立即可用。
