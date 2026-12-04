# 万用报表模块（`aula-modules/report`）：架构与实施规格

本文是 **Aula 万用报表系统** 的完整设计与实施规格，供开发与 AI 代理按步骤直接落地。

---

## 1. 目标与核心原则

构建独立模块 **`aula-modules/report`**（并在 `aula` 核心层提供零耦合事件契约 `aula/report.go`），实现：

1. **统一语义数据集（Dataset）注册**：各业务模块（内置源码模块与独立进程插件）通过 Event 声明数据集、字段语义（维度/指标/格式化/字典/下钻链接）及权限，**严禁向终端用户开放裸 SQL**。
2. **报表即页面**：管理员（或 AI）基于已注册数据集自由配置列、公式计算列、筛选条件、快捷视图、分组聚合与图表；任意报表可一键**发布为独立列表/分析页面**并挂载到任意后台菜单分组下。
3. **安全公式计算**：内置纯 Go 白名单 AST 表达式引擎，支持行级派生列与跨列汇总公式（如成功率、利润率、单价），带除零保护与循环依赖校验。
4. **三档统计刷新策略**：支持 **实时统计（`realtime`）**、**短时缓存（`cached`）** 与 **定时预计算快照（`scheduled`）**，无缝联动 `runa/queue`、`aula.schedule.tasks` 与 `kit.Cache()`。
5. **同步 / 异步导出与定时订阅**：小数据量实时流式导出 `.xlsx` / `.csv` / `.json`；大数据量走 `reports` 专用队列 Worker 异步生成 → 存文件库 → `aula.NoticeSend` 推送站内通知下载。
6. **AI 原生集成**：暴露 5 个带读写风险分级与 `DataScope` 隔离的 AI 工具，支持 AI 发现数据集、即席问数、一键创建/发布报表及触发导出。

---

## 2. 跨仓库文件清单

| 仓库 | 文件 | 职责 |
| --- | --- | --- |
| `aula` | `report.go` | 统一事件契约（`aula.report.datasets`、`aula.report.query.<key>`、`aula.report.pages`）、结构体、`AddReportDataset`、`AddModelReportDataset[T]`、`CollectReportDatasets`、`QueryReportDataset` |
| `aula` | `report_test.go` | 数据集注册、模型声明式查询、聚合、相对时间宏与事件执行器单测 |
| `aula` | `frontend.go` | 在 `Manifest(...)` 构建时收集 `aula.report.pages` 事件，动态注入已发布报表路由 `/report/v/{slug}` 与菜单节点 |
| `aula-modules/report` | `go.mod`, `module.go`, `assets.go` | 独立模块装配：注册模型、菜单目录 `report`、队列 `reports`/Worker `reports`、内置定时任务、AI 工具、静态资源 |
| `aula-modules/report` | `internal/model/report.go` | `Report`（`report_definitions`）、`ReportSnapshot`（`report_snapshots`）、`ReportExport`（`report_exports`） |
| `aula-modules/report` | `internal/formula/formula.go` + `formula_test.go` | 纯 Go 白名单 AST 公式解析、校验（DAG 防循环）与求值引擎 |
| `aula-modules/report` | `internal/service/report.go` | 报表 CRUD、查询执行（realtime/cached/scheduled）、公式列计算、快照生成与回溯、同步/异步导出、定时任务处理、5 个 AI 工具 |
| `aula-modules/report` | `admin/register.go`, `admin/reports.go`, `admin/exports.go` | OpenAPI 类型化管理端 HTTP 路由与权限声明 |
| `aula-modules/report` | `admin/pages_test.go`, `admin/report_test.go` | `aulatest.CheckModule` 门禁 + 端到端功能/公式/快照/导出/AI 工具测试 |
| `aula-modules/report` | `pages/list.js`, `pages/builder.js`, `pages/view.js`, `pages/exports.js` | Lumi Admin 前端页面 |
| `aula-modules/report` | `locales/zh-CN.json`, `locales/en-US.json` | 完整中英文多语言词条 |
| `aula-modules/system` | `internal/service/report_datasets.go`（或在 `module.go` 注册） | 首批内置数据集：`system.logs`、`system.queue_jobs` |
| `aula-modules/ai` | `module.go` / `internal/service/report_datasets.go` | 首批内置数据集：`ai.usage` |
| `aula-starter` | `go.work`, `go.mod`, `modules.gen.go`, `app/example/module.go` | 引入 `aula-modules/report`，注册 `example.work_orders`（演示 `DataScope` 隔离） |

---

## 3. `aula/report.go` 统一事件契约与注册 API

### 3.1 事件常量

```go
const (
    // ReportDatasetsEvent 收集各模块/插件声明的语义数据集定义
    ReportDatasetsEvent = "aula.report.datasets"
    // ReportQueryEventPrefix 按数据集 Key 分发自定义/插件查询事件
    ReportQueryEventPrefix = "aula.report.query."
    // ReportPagesEvent 在构建 /admin/manifest.json 时收集已发布为独立菜单页的报表
    ReportPagesEvent = "aula.report.pages"
)
```

### 3.2 核心类型定义

```go
// ReportField 描述数据集中的一个可暴露字段（白名单机制）
type ReportField struct {
    Name           string         `json:"name"`                        // 逻辑字段名（查询/公式引用名），如 "total_tokens"
    Column         string         `json:"column,omitempty"`            // 对应 oro 模型字段名（ModelDataset 使用），默认同 Name
    Label          string         `json:"label"`                       // 英文/默认显示名
    LabelKey       string         `json:"label_key,omitempty"`         // i18n Key
    Description    string         `json:"description,omitempty"`       // 给管理员与 AI 的业务说明
    Type           string         `json:"type"`                        // string|number|money|percent|duration_ms|date|datetime|bool|enum
    Role           string         `json:"role"`                        // dimension|metric|both
    Aggregations   []string       `json:"aggregations,omitempty"`      // 允许的聚合: count|sum|avg|min|max|count_distinct
    Operators      []string       `json:"operators,omitempty"`         // 允许的筛选运算符: eq|ne|in|like|gt|gte|lt|lte|between|is_null|relative_date
    Dictionary     string         `json:"dictionary,omitempty"`        // 关联系统字典编码（如 crm.source）
    Options        []ReportOption `json:"options,omitempty"`           // 静态枚举选项（含 tone 配色）
    Format         string         `json:"format,omitempty"`            // 展示格式提示：compact|currency|percent|duration|datetime|code
    DrillLink      string         `json:"drill_link,omitempty"`        // 下钻路由模板，如 "/example/work-orders?id={id}"
    Sortable       bool           `json:"sortable,omitempty"`
    Filterable     bool           `json:"filterable,omitempty"`
    DefaultVisible bool           `json:"default_visible,omitempty"`
}

type ReportOption struct {
    Value    any    `json:"value"`
    Label    string `json:"label"`
    LabelKey string `json:"label_key,omitempty"`
    Tone     string `json:"tone,omitempty"` // neutral|brand|info|success|warning|danger
}

// ReportDataset 描述一个模块注册的语义数据集
type ReportDataset struct {
    Key               string        `json:"key"`                           // 全局唯一，建议 "<module>.<name>"
    Label             string        `json:"label"`
    LabelKey          string        `json:"label_key,omitempty"`
    Description       string        `json:"description,omitempty"`
    Group             string        `json:"group,omitempty"`               // 业务分组，如 system|ai|example
    Permission        string        `json:"permission,omitempty"`          // 访问该数据集所需权限
    DataScopeResource string        `json:"data_scope_resource,omitempty"` // 自动继承的数据范围资源名
    DefaultSort       string        `json:"default_sort,omitempty"`        // 如 "-created_at"
    Fields            []ReportField `json:"fields"`
    Module            string        `json:"module,omitempty"`
}

type ReportDatasets struct {
    Items []ReportDataset `json:"items"`
}

// ReportFilter 描述一条结构化筛选条件
type ReportFilter struct {
    Field    string `json:"field"`
    Operator string `json:"operator"` // eq|ne|in|like|gt|gte|lt|lte|between|is_null|relative_date
    Value    any    `json:"value"`    // relative_date 支持: today|yesterday|last_7d|last_30d|this_month|last_month|this_quarter
}

type ReportMetricSpec struct {
    Alias string `json:"alias"` // 输出字段名
    Field string `json:"field"` // 目标字段（count 可为 "*"）
    Op    string `json:"op"`    // count|sum|avg|min|max|count_distinct
    Label string `json:"label,omitempty"`
}

// ReportQuery 是统一查询载荷（在线查看、快照生成、导出、AI 问数共用）
type ReportQuery struct {
    DatasetKey string             `json:"dataset_key"`
    Mode       string             `json:"mode"`                  // detail|summary
    Fields     []string           `json:"fields,omitempty"`      // detail 模式选中字段
    Filters    []ReportFilter     `json:"filters,omitempty"`     // 固定条件与运行时条件合并后的条件列表
    FilterMode string             `json:"filter_mode,omitempty"` // and(默认)|or
    GroupBy    []string           `json:"group_by,omitempty"`    // summary 模式分组维度（最多 2 个）
    TimeBucket string             `json:"time_bucket,omitempty"` // hour|day|week|month（作用于时间维度）
    Metrics    []ReportMetricSpec `json:"metrics,omitempty"`     // summary 模式指标列表
    Sort       []string           `json:"sort,omitempty"`        // 如 ["-created_at", "id"]
    Page       int                `json:"page,omitempty"`        // 默认 1
    PageSize   int                `json:"page_size,omitempty"`   // 默认 20，最大 200（导出内部可分批拉取）
    WithTotals bool               `json:"with_totals,omitempty"` // 是否返回汇总行
    MaxRows    int                `json:"max_rows,omitempty"`    // 导出/快照上限保护
}

type ReportResult struct {
    Columns []ReportField    `json:"columns"`
    Rows    []map[string]any `json:"rows"`
    Totals  map[string]any   `json:"totals,omitempty"`
    Total   int64            `json:"total"`
}

type ReportQueryHandler func(ctx context.Context, query ReportQuery) (*ReportResult, error)
```

### 3.3 两种注册方式

1. **`kit.AddReportDataset(spec ReportDataset, handler ReportQueryHandler) error`**
   - 适合复杂跨表查询、内存聚合或独立进程插件。
   - 自动监听 `ReportDatasetsEvent` 上报元数据，并监听 `ReportQueryEventPrefix + spec.Key`（通过 `aula.RequestOf` 或 `Events().On`）执行查询。
2. **`kit.AddModelReportDataset[T any](spec ReportDataset) error`**（泛型声明式辅助，覆盖 90% 场景）
   - 基于 `oro` 自动执行：
     - 严格校验 `query.Fields`、`query.Filters`、`query.GroupBy`、`query.Metrics`、`query.Sort` 均在 `spec.Fields` 白名单中；
     - 若 `spec.DataScopeResource != ""`，自动调用 `aula.ScopedQuery[T](kit, ctx, spec.DataScopeResource, q, false)` 强制隔离行级数据权限；
     - 自动将 `relative_date` 宏（`today` / `last_7d` / `last_30d` / `this_month` 等）按服务器时区展开为 `[start, end)` 时间区间；
     - `detail` 模式支持分页、排序与全集聚合汇总行；`summary` 模式支持维度分组 + 时间分桶（`hour/day/week/month`）+ `count/sum/avg/min/max/count_distinct`。

---

## 4. 报表发布为独立列表/分析页（动态路由 + 动态菜单）

```go
type ReportPublishedPage struct {
    Slug       string `json:"slug"`
    Title      string `json:"title"`
    Icon       string `json:"icon,omitempty"`
    MenuParent string `json:"menu_parent,omitempty"` // 如 "report"、"ai.ops"、"example"
    MenuSort   int    `json:"menu_sort,omitempty"`
    Permission string `json:"permission,omitempty"`  // 底层数据集权限
}

type ReportPublishedPages struct {
    Items []ReportPublishedPage `json:"items"`
}
```

- 在 `aula/frontend.go` 的 `Manifest(...)` 构建时，若应用已就绪（非安装态），发出 `ReportPagesEvent`（携带当前 `ctx` 中的已登录管理员身份）：
  1. `aula-modules/report` 监听该事件，从数据库读取 `Enabled = true && Publish.Enabled = true` 且当前管理员**同时满足报表可见性（`private/roles/all`）与数据集权限**的报表列表，追加到 `ReportPublishedPages.Items`。
  2. `Manifest(...)` 为每个已发布报表动态添加：
     - 前端路由：`path: "/report/v/" + item.Slug`，`source: { module: "/admin/assets/report/pages/view.js" }`，`meta: { reportSlug: item.Slug }`。
     - 导航菜单节点：插入到 `item.MenuParent` 对应的分组下（若未找到目标分组则挂到 `report` 模块下）。
- **效果**：保存报表并开启「发布为独立菜单页」后，刷新页面即可在左侧菜单看到专属列表页；删除或取消发布后菜单自动消失，不污染静态菜单表。

---

## 5. 数据模型设计（`aula-modules/report/internal/model/report.go`）

> **重要 `oro` 约束**：时间字段统一用 `.Timestamp()`（`oro` 无 `.DateTime()`）；升序排序用 `.OrderBy("ID")`（禁止传 `"ASC"`），降序用 `.OrderByDesc("ID")`；`Create` 返回 `(*T, error)`，`Get` 返回 `([]*T, error)`，`First` 返回 `(*T, error)`；更新用 `.Where(oro.Field("ID").Eq(id)).Update(ctx, map[string]any{...})`。

### 5.1 `Report`（表名：`report_definitions`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `oro.Model` | 主键/时间戳 | `ID`, `CreatedAt`, `UpdatedAt` |
| `Name` | `String(128)` | 报表名称 |
| `Slug` | `String(96), Unique` | 唯一标识，用于 `/report/v/{slug}` |
| `Category` | `String(64), Index` | 分类标签（如 运营/财务/运维/AI） |
| `DatasetKey` | `String(128), Index` | 绑定的数据集 Key |
| `Mode` | `String(16), Default("detail")` | `detail`（明细列表）或 `summary`（分组汇总） |
| `Description` | `String(255)` | 报表说明 |
| `Icon` | `String(64), Default("chart-column")` | 图标名 |
| `Columns` | `Text` (JSON) | `[]ColumnConfig`（含普通列与公式计算列） |
| `Filters` | `Text` (JSON) | `[]ReportFilter` 固定筛选条件 + `FilterMode`（`and`/`or`） |
| `RuntimeFilters` | `Text` (JSON) | `[]string` 暴露在报表顶部供运行时筛选的字段名 |
| `Views` | `Text` (JSON) | `[]ViewTabConfig` 快捷视图标签（如「全部」「近 7 天」「异常」） |
| `Summary` | `Text` (JSON) | `SummaryConfig`（`group_by`, `time_bucket`, `metrics`, `summary_formulas`） |
| `Chart` | `Text` (JSON) | `ChartConfig`（`enabled`, `type: bar|line|area|pie|funnel`, `x_field`, `y_fields`, `show_table`） |
| `Refresh` | `Text` (JSON) | `RefreshConfig`（`mode: realtime|cached|scheduled`, `cache_ttl_sec`, `cron_expr`, `timezone`, `retain_snapshots`） |
| `Visibility` | `String(16), Default("all")` | `private` / `roles` / `all` |
| `RoleIDs` | `Text` (JSON) | `[]uint64`（`Visibility == "roles"` 时生效） |
| `Publish` | `Text` (JSON) | `PublishConfig`（`enabled`, `menu_parent`, `menu_sort`） |
| `OwnerID` | `UnsignedBigInt, Index` | 创建人管理员 ID |
| `Enabled` | `Bool, Default(true), Index` | 是否启用 |

### 5.2 `ReportSnapshot`（表名：`report_snapshots`）

用于 `refresh.mode == "scheduled"` 的定时预计算快照存储与历史回溯：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `ReportID` | `UnsignedBigInt, Index` | 关联报表 ID |
| `ScopeKey` | `String(64), Index` | 数据范围键（`all` 或 `dept:<id>` / `user:<id>`），防止跨权限串看快照 |
| `Trigger` | `String(16)` | `cron` / `manual` / `ai` |
| `Status` | `String(16), Index` | `running` / `succeeded` / `failed` |
| `RowCount` | `BigInt` | 快照行数 |
| `Payload` | `Text` (JSON) | 序列化的 `ReportResult`（含列、行数据、汇总行、已计算好的公式列） |
| `Error` | `Text` | 失败原因 |
| `DurationMs` | `BigInt` | 计算耗时 |
| `GeneratedAt` | `Timestamp, Index` | 快照生成时间 |

### 5.3 `ReportExport`（表名：`report_exports`）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `ReportID` | `UnsignedBigInt, Index` | 关联报表 ID（临时即席导出为 0） |
| `ReportName` | `String(128)` | 报表/导出名称 |
| `DatasetKey` | `String(128), Index` | 数据集 Key |
| `Format` | `String(16)` | `xlsx` / `csv` / `json` |
| `QuerySnapshot` | `Text` (JSON) | 导出时的完整 `ReportQuery` 参数 |
| `Status` | `String(16), Index` | `pending` / `running` / `succeeded` / `failed` |
| `RowCount` | `BigInt` | 导出行数 |
| `FilePath` | `String(512)` | 存储路径（通过 `kit.Storage()` 保存） |
| `FileSize` | `BigInt` | 文件字节数 |
| `Error` | `Text` | 错误信息 |
| `DurationMs` | `BigInt` | 生成耗时 |
| `QueueJobID` | `String(128)` | 关联的 `runa/queue` 任务 ID |
| `OwnerID` | `UnsignedBigInt, Index` | 发起人管理员 ID |
| `ExpiresAt` | `Timestamp, Index` | 过期时间（默认 7 天，由内置定时任务清理） |

---

## 6. 列定义与安全公式计算引擎（`internal/formula`）

### 6.1 列配置结构（`ColumnConfig`）

```json
{
  "key": "profit_margin",
  "field": "",
  "label": "毛利率",
  "kind": "formula",
  "formula": "round(safe_div(revenue - cost, revenue) * 100, 1)",
  "format": "percent",
  "align": "right",
  "visible": true,
  "sortable": false,
  "summary_op": "formula",
  "summary_formula": "round(safe_div(revenue - cost, revenue) * 100, 1)",
  "drill_link": ""
}
```

- `kind: "field"`：绑定数据集原生字段，可覆写 `label`、`format`、`align`、`visible`、`sortable`、`drill_link` 以及底部汇总方式 `summary_op`（`none | count | sum | avg | min | max`）。
- `kind: "formula"`：计算列，由 `internal/formula` 在服务端求值；底部汇总行支持 `summary_op: "formula"`（基于各列汇总值再算一遍公式，避免「平均值的平均」失真）。

### 6.2 白名单 AST 沙箱引擎设计

- **严禁 `eval`、反射调用任意方法或执行外部脚本**，使用约 200 行纯 Go 递归下降解析器（Lexer + AST + Evaluator）：
  - **支持运算符**：`+`, `-`, `*`, `/`, `%`, `==`, `!=`, `>`, `>=`, `<`, `<=`, `&&`, `||`, `!`, `()`。
  - **支持字面量**：数字、双引号/单引号字符串、`true`/`false`/`null`。
  - **内置白名单函数**：
    - 数学：`safe_div(a, b[, fallback=0])`、`round(x, digits)`、`floor(x)`、`ceil(x)`、`abs(x)`、`min(a, b, ...)`、`max(a, b, ...)`
    - 逻辑/空值：`if(cond, thenVal, elseVal)`、`coalesce(a, b, ...)`
    - 文本：`concat(a, b, ...)`、`lower(s)`、`upper(s)`、`len(s)`
  - **保存期静态校验**：
    1. 语法解析校验；
    2. 标识符校验：引用的变量必须存在于数据集字段、汇总指标或已定义计算列中；
    3. 拓扑排序（DAG）校验：检测并拒绝循环引用（如 `a` 依赖 `b`、`b` 依赖 `a`），并按依赖拓扑序依次求值。
  - **运行期保护**：单次表达式最大节点数限制（如 128）、最大求值深度限制（16）、除法自动防除零（普通 `/` 除零返回 `0` 并标记安全，推荐使用 `safe_div`）。

---

## 7. 统计刷新策略（实时 / 缓存 / 定时预计算快照）

每张报表通过 `Refresh` 配置三档策略：

| 模式 | 行为 | 适用场景 |
| --- | --- | --- |
| `realtime`（默认） | 每次打开或变更筛选条件时实时查询数据集 + 计算公式列 | 中小数据量、强实时监控列表 |
| `cached` | 复用 `kit.Cache()`，按 `(reportID, scopeKey, queryHash)` 缓存结果（TTL 可配 `30s ~ 3600s`）；支持页面点击「强制刷新」绕过缓存 | 多人高频访问的常规统计表 |
| `scheduled` | 绑定 Cron 规则，后台通过 **`reports` 队列 Worker** 定时预计算并持久化写入 `report_snapshots`；打开报表直接毫秒级读取最新快照，顶部显示快照生成时间，支持「一键重算」与「切换历史快照」 | 大数据量汇总分析、财务日结/月结、不可篡改审计周报 |

- **定时快照与筛选降级规则**：
  - 当报表处于 `scheduled` 模式且用户未修改运行时筛选条件时，直接命中对应 `ScopeKey` 的最新快照；
  - 若用户在页面临时修改了运行时筛选条件（例如临时筛选某个特定关键词），自动实时查询并在顶部提示「当前为临时筛选实时结果」；
  - 快照自动与系统「定时任务」联动：模块注册 `report.snapshot`（按 `report_id` 生成快照）与 `report.snapshots.cleanup`（按 `retain_snapshots` 清理旧快照）两个任务到 `aula.schedule.tasks`，并在报表保存 `scheduled` 模式时自动同步/更新对应的定时调度（或通过内置 cron/事件触发）。

---

## 8. 同步 / 异步导出与定时订阅

1. **队列与 Worker 注册（`module.go`）**：
   - `kit.AddQueueWorker(aula.WorkerDefinition{Name: "reports", Label: "Reports worker", LabelKey: "report.queue.worker", Concurrency: 2})`
   - `kit.AddQueue(aula.QueueDefinition{Name: "reports", Label: "Reports queue", LabelKey: "report.queue.name", Workers: []string{"reports"}, Retry: 2, TimeoutSec: 300})`
2. **导出策略**：
   - **即时导出**：当预估/实际行数 `<= 5000` 且未显式指定异步时，直接生成 `.xlsx`（复用 `github.com/duxweb/runa/crud/excelize`）/ `.csv` / `.json` 流式下载。
   - **异步队列导出**：行数 `> 5000`（或显式异步导出）时，创建 `ReportExport(status="pending")`，通过 `kit.DispatchScheduledTask(..., "reports", "queue")` 投递到 `reports` 队列；Worker 完成后写入 `kit.Storage()`、更新 `ReportExport(status="succeeded", file_path, file_size, row_count, duration_ms)`，并调用 `aula.NoticeSend` 给发起人发送站内通知（附直达下载链接）。
   - **安全限制**：单次导出最大行数默认 `100,000`，超时 `180s`；导出文件 7 天后由内置定时任务 `report.exports.cleanup` 自动清理。
3. **定时订阅任务**：
   - 向 `aula.schedule.tasks` 注册 `report.export`（参数：`report_id`、`format`，`DefaultQueue: "reports"`，`AIAllowed: true`），管理员或 AI 可在「定时任务」页为任意报表配周期自动生成与通知。

---

## 9. AI 工具契约（5 个 `runa/ai/tool`）

全部通过 `kit.RegisterTool(..., aula.ToolMeta{Audience: aula.ToolAudienceAdmin, Group: "report", ...})` 注册，**严格继承当前管理员的权限与 `DataScope`**：

| 工具名 | Risk | 权限 | 功能与参数说明 |
| --- | --- | --- | --- |
| `report.datasets` | `tool.Read` | `report.definition.list` | 列出当前管理员有权限访问的数据集及其字段（名称、类型、维度/指标角色、允许聚合、字典/枚举、格式化与公式函数列表） |
| `report.list` | `tool.Read` | `report.definition.list` | 列出已配置的报表清单（含 slug、模式、数据集、是否已发布、刷新策略） |
| `report.query` | `tool.Read` | `report.definition.list` | **AI 即席问数**：可传入 `report_id`/`slug` 运行已有报表，或传入 `dataset_key` + `mode` + `fields`/`group_by`/`metrics`/`filters`/`formulas` 即时查询真实数据（默认限制返回前 50 行 + 汇总行，防止撑爆上下文） |
| `report.save` | `tool.Write`（需审批） | `report.definition.create` | **AI 一键创建/修改报表**：接受完整报表配置（含列、公式、筛选、视图、图表、刷新策略、是否发布为菜单页），校验公式与字段白名单后保存，返回 `id`、`slug` 与页面路径 `/report/v/{slug}` |
| `report.export` | `tool.Write`（需审批） | `report.export.create` | 触发指定报表（或临时查询）的 `.xlsx`/`.csv`/`.json` 导出任务，返回导出记录 ID 与状态 |

---

## 10. 后台 HTTP API 与权限清单

全部路由注册在 `aula-modules/report/admin/`，**全部使用 `route.TypedSchema[In, Out]()`**，写操作挂载审计中间件；**`internal/service/` 严禁 import `github.com/duxweb/runa/route`**。

### 资源 1：`report.definition`（`/api/admin/report/definitions`）
- `GET /report/datasets`（`datasets`, `SkipPermission()`）：列出当前管理员可见的数据集元数据与内置公式函数列表
- `GET /report/definitions`（`list`）：报表列表（支持 `keyword`、`category`、`dataset_key`、`mode`）
- `GET /report/definitions/{id}`（`show`, `SkipPermission()`）：报表详情（也支持按 `slug` 查询 `GET /report/by-slug/{slug}`）
- `POST /report/definitions`（`create`）：新建报表（保存前校验数据集、列白名单、公式 AST/DAG、Cron 表达式）
- `PUT /report/definitions/{id}`（`edit`）：更新报表
- `DELETE /report/definitions/{id}`（`delete`）：删除报表及其快照
- `POST /report/definitions/{id}/duplicate`（`duplicate`, `.Meta("labelKey", "report.action.duplicate")`）：复制报表
- `POST /report/query`（`query`, `SkipPermission()`）：预览/执行报表查询（支持按 `report_id`/`slug` 或设计器草稿 JSON 实时预览，返回 `data` + `meta: { source: "realtime"|"cache"|"snapshot", generated_at, duration_ms }`）
- `POST /report/definitions/{id}/snapshot`（`snapshot`, `.Meta("labelKey", "report.action.snapshot")`）：手动立即重算快照
- `GET /report/definitions/{id}/snapshots`（`snapshots`, `SkipPermission()`）：列出历史快照版本列表（供前端切换对比）
- `POST /report/formula/validate`（`validateFormula`, `SkipPermission()`）：设计器实时校验公式语法与引用

### 资源 2：`report.export`（`/api/admin/report/exports`）
- `GET /report/exports`（`list`）：导出记录分页列表
- `POST /report/exports`（`create`）：发起导出（小数据量直接返回文件流，大数据量或 `async: true` 投递队列返回记录）
- `GET /report/exports/{id}/download`（`download`, `SkipPermission()`）：鉴权后下载已生成的导出文件
- `DELETE /report/exports/{id}`（`delete`）：删除导出记录及文件

---

## 11. 前端页面架构与 Lumi UI 红线约束

### 11.1 页面规划
1. **`pages/list.js`**（`/report/list`，菜单「报表中心 → 报表管理」）：
   - 分类/数据集/关键词筛选 + 报表表格（展示名称/slug、数据集、模式徽章、刷新策略徽章、已发布状态、启用开关、操作：打开查看 / 编辑设计 / 复制 / 导出 / 删除）。
2. **`pages/builder.js`**（`/report/builder` 或 `/report/builder/:id`，报表设计器）：
   - **左侧配置区（Tabs 分组）**：
     - 基本信息（名称、slug、数据集选择、模式 `明细/汇总`、可见范围）
     - 列与公式（用 `ui.LumiRepeater` 勾选/拖拽排序字段、改别名、设格式化/汇总方式，支持添加「公式计算列」并实时调用 `/report/formula/validate` 校验）
     - 筛选与视图（`ui.LumiRepeater` 配置固定条件含相对时间宏、勾选运行时筛选项、配置快捷视图 Tabs）
     - 分组与图表（汇总模式选分组维度、时间分桶、聚合指标、汇总公式、图表类型）
     - 刷新与发布（选择 `realtime / cached / scheduled` + Cron 预设；开启「发布为独立列表页」并选所属菜单分组与图标）
   - **右侧实时预览区**：防抖调用 `POST /report/query` 实时预览前 50 行表格/图表与底部汇总行。
3. **`pages/view.js`**（`/report/v/:slug` 与所有发布到菜单的独立页面共用）：
   - 顶部页面头：报表标题 + 说明 + 数据来源徽章（实时 / 缓存于 XX / 快照于 XX）+ 历史快照下拉（`scheduled` 模式）+ 图标按钮（刷新 / 立即重算 / 导出 `.xlsx/.csv` / 进入设计器）。
   - 顶部视图 Tabs（`admin.LumiSegmented`）+ 运行时筛选栏。
   - 汇总模式开启图表时，上方用 `admin.LumiDashboardCard` 渲染联动图表（复用 `ui.LumiChart` / `admin.LumiBarChart` / `admin.LumiFunnelChart`）。
   - 下方用 `admin.LumiDataGrid` 渲染数据列表 + 底部列汇总条，支持列排序、分页与下钻跳转。
4. **`pages/exports.js`**（`/report/exports`，菜单「报表中心 → 导出记录」）：
   - 展示异步导出状态、行数、文件大小、耗时、过期时间与下载/删除按钮。

### 11.2 必须严格遵守的 Lumi 前端红线（防踩坑清单）
- **卡片组件**：所有仪表盘/区块卡片必须用 `admin.LumiDashboardCard`，严禁手写带 `--lumi-radius-card`（该变量不存在；正确圆角变量是 `--lumi-radius-panel`）。
- **独立页空状态**：必须用 `admin.LumiEmptyState`（`kind: 'empty'`、`surface: 'dashed'`、单行精简 `reason`、操作按钮放 `actions`），严禁裸用 `ui.LumiEmpty`。
- **确认弹窗**：必须用 `ui.LumiDialog`（`open`, `onOpenChange`, `tone: 'danger'|'warning'`, `title`, `description`, `confirmText`, `cancelText`, `onConfirm`），**不存在 `ui.LumiConfirmDialog`**。
- **数据表格 `admin.LumiDataGrid`**：
  - 使用原生列定义（`entity` / `code` / `badge`+`valueMap`+`toneMap` / `switch`+`editable`+`onCellEdit` / `datetime` / `actions`），**不支持 `renderCell` 属性**；需要派生展示文本时用 `useMemo` 映射到 `displayRows`。
  - **`renderRowActions` 签名是 `row => [h(ui.LumiButton, ...)]`**（不是 `({ row }) => [...]`，也不是返回对象数组！）。
- **动态列表配置**：列定义、筛选条件、视图 Tabs、指标配置一律用 `ui.LumiRepeater` + `ui.LumiRepeaterRow`，禁止手写 JSON 文本域。
- **异步加载防卡死**：所有页面的 `load()` 必须包在 `try / catch / finally` 中，异常弹 `toast.open({ tone: 'danger', ... })` 并在 `finally` 关闭 `loading`。
- **中英文全量同步**：页面与 Go 代码中引用的每一个 `report.*` 翻译键必须同时写入 `locales/zh-CN.json` 和 `locales/en-US.json`（`aulatest.CheckModule` 强制校验）。
- **单位格式化**：耗时自动格式化 `ms / s / m`，大数字格式化 `k / M / B`，文件大小格式化 `B / KB / MB`。

---

## 12. 首批开箱接入的 4 个内置数据集

| Dataset Key | 所属模块 | 接入方式 | 关键维度 | 关键指标 | 数据权限 |
| --- | --- | --- | --- | --- | --- |
| `system.logs` | `system` | `AddModelReportDataset[model.Log]` | `kind`, `action`, `success`, `ip`, `created_at` | `count(*)` | `system.log.list` |
| `system.queue_jobs` | `system` | `AddModelReportDataset[model.QueueJobRecord]` | `queue`, `worker`, `task_name`, `status`, `queued_at` | `count(*)`, `duration_ms` (`avg/max`), `attempt` | `system.queue.list` |
| `ai.usage` | `ai` | `AddModelReportDataset[model.Usage]` | `provider`, `model`, `source`, `status`, `created_at` | `prompt_tokens`, `completion_tokens`, `cached_tokens`, `total_tokens`, `duration_ms`, `ttft_ms` | `ai.usage.list` |
| `example.work_orders` | `example` | `AddModelReportDataset[model.WorkOrder]` | `department_id`, `priority`, `status`, `created_at` | `count(*)` | `example.work_order.list` + **`DataScopeResource: "example.work_order"`** |

---

## 13. 分阶段实施路线与验收门禁

### Phase 1（核心闭环 · MVP）
1. 实现 `aula/report.go`（事件契约 + `AddReportDataset` + `AddModelReportDataset[T]` + 相对时间宏 + `DataScope` 集成）与 `aula/report_test.go`。
2. 扩展 `aula/frontend.go` 的 `Manifest(...)` 收集 `aula.report.pages`，支持已发布报表动态注入路由与菜单。
3. 实现 `aula-modules/report/internal/formula`（白名单 AST 解析、DAG 校验、安全求值）与完整单测。
4. 实现 `aula-modules/report` 模型、服务（含 `realtime`/`cached` 查询、明细+汇总、公式列计算、即时 `.xlsx/.csv/.json` 导出、5 个 AI 工具）、管理端路由与 `pages/{list,builder,view}.js` + 中英文 `locales`。
5. 在 `system`、`ai`、`example` 中注册首批 4 个内置数据集，并在 `aula-starter` 挂载 `aula-modules/report`。

### Phase 2（异步队列导出、定时预计算快照与图表联动）
1. 接入 `reports` 专用队列 Worker：大数据量异步导出 + 写入 `kit.Storage()` + `aula.NoticeSend` 站内通知 + `pages/exports.js`。
2. 实现 `scheduled` 定时预计算快照（`report_snapshots`、`report.snapshot` 与 `report.snapshots.cleanup` 内置定时任务、历史快照切换与一键重算）。
3. 完善 `pages/view.js` 汇总模式图表联动（柱状图/折线图/面积图/饼图/漏斗图）与 `report.export` 定时订阅任务。

### 强制验收门禁（全部 PASS 方可交付）
```bash
cd /Volumes/Web/aula && go test -race -count=1 ./...
cd /Volumes/Web/aula-modules/report && go test -race -count=1 ./...   # 必须包含 aulatest.CheckModule
cd /Volumes/Web/aula-modules/system && go test -race -count=1 ./...
cd /Volumes/Web/aula-modules/ai && go test -race -count=1 ./...
cd /Volumes/Web/aula-starter && go test -race -count=1 ./... && go build ./...
```
**端到端验收场景**：
1. 在 `/report/builder` 基于 `ai.usage` 创建汇总报表（按天 + 模型分组，配置公式列 `cache_hit_rate = round(safe_div(cached_tokens, prompt_tokens) * 100, 1)`，开启柱状/折线图），实时预览正确且无报错。
2. 将该报表勾选「发布为独立页面」挂入「AI 中心」菜单，刷新后左侧菜单直接出现该页面，点击可直接查看、筛选与导出 `.xlsx`。
3. 切换刷新策略为 `scheduled`，触发一次快照生成，再次打开页面毫秒级命中快照并可查看快照时间与历史版本。
4. 用非超管账号打开基于 `example.work_orders` 的报表，验证只返回其 `DataScope` 允许的部门数据。
5. 在侧边栏 AI 助手提问「用报表工具查一下最近 7 天队列任务各状态数量，并帮我保存成一张定时日报报表」，验证 AI 正确调用 `report.datasets` → `report.query` → `report.save`（审批通过后落库）。
