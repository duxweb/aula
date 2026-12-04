# 报表声明式关联（Report Relations）

本文是独立规格，不修改 `plan/universal-report.md`。它为万用报表增加「数据集声明关联」能力：
报表可以按外键把另一个数据集的维度并入当前数据集，例如按「调用人部门」统计 AI 用量、按「作者部门」统计文章。

---

## 1. 范围

| 支持 | 不支持 |
| --- | --- |
| 数据集**自己声明**的多对一关联（外键 → 目标主键） | 用户在设计器里任意指定两个数据集和关联键 |
| 同一数据库连接内的 SQL `LEFT JOIN` | 跨数据库连接、跨进程插件数据集的关联 |
| 引入目标数据集的**维度**字段，用于展示、分组、筛选、排序 | 引入目标数据集的指标做聚合（多对一会重复计数） |
| 一层关联 | 关联的关联（嵌套） |

不支持项都会在校验阶段返回 `422`，不会静默降级。

---

## 2. 契约（`aula/report.go`）

```go
type ReportRelation struct {
    Key         string        `json:"key"`                    // 关联名，也是引入字段的前缀，如 "author"
    Label       string        `json:"label"`
    LabelKey    string        `json:"label_key,omitempty"`
    Field       string        `json:"field"`                  // 本数据集中的外键字段名
    Target      string        `json:"target"`                 // 目标数据集 Key，如 "cms.authors"
    TargetField string        `json:"target_field,omitempty"` // 目标数据集中被引用的字段，默认 "id"
    Fields      []string      `json:"fields,omitempty"`       // 允许引入的目标字段；为空表示目标的全部维度
    Columns     []ReportField `json:"columns,omitempty"`      // 只读：CollectReportDatasets 计算出的可用字段
}

type ReportDataset struct {
    // ……原有字段
    Relations []ReportRelation `json:"relations,omitempty"`
}

type ReportField struct {
    // ……原有字段
    Relation string `json:"relation,omitempty"` // 引入字段所属的关联 Key
}

type ReportQuery struct {
    // ……原有字段
    Joins []string `json:"joins,omitempty"` // 本次查询启用的关联 Key
}
```

### 2.1 引入字段的命名与语义

- 名称：`<relation.key>__<target.field>`，例如 `author__department`。双下划线保证不与普通字段混淆；如与已有字段重名则注册失败。
- 角色：一律为 `dimension`，聚合只保留 `count`、`count_distinct`。
- 其余元数据（类型、选项、字典、运算符、格式、可排序、可筛选）照搬目标字段，`Relation` 填关联 Key。
- 目标里 `role = metric` 的字段不引入；`role = both` 的字段按维度引入。

### 2.2 数据源契约

关联需要拿到目标数据集「已鉴权、已套数据范围」的投影子查询，而不是查询结果。新增进程内请求：

```go
type ReportSourceInput struct {
    DatasetKey string   `json:"dataset_key"`
    Fields     []string `json:"fields"` // 需要的目标字段（含 TargetField）
}

type ReportSource struct {
    Connection string          // oro 连接名，"" 为默认连接
    Query      *oro.TableQuery // 每个字段以 Name 作为列名的投影
}

func ReportSourceOf(key string) RequestContract[ReportSourceInput, *ReportSource]   // "aula.report.source.<key>"
func ReportSourceNamespace(module string) RequestContract[ReportSourceInput, *ReportSource] // 运行时声明的数据集（如 cms.*）
```

- `AddModelReportDataset[T]` 自动注册数据源，与查询共用同一段投影与 `ScopedQuery` 逻辑。
- 只用 `AddReportDataset` 注册、背后不是 SQL 的数据集不提供数据源，**不能作为关联目标**，但自己仍可声明指向 SQL 数据集的关联（前提是它自己也提供数据源）。
- 数据源请求的处理函数必须检查目标数据集权限并套用目标的 `DataScopeResource`。

---

## 3. 执行流程

1. `CollectReportDatasets(ctx)` 收集可见数据集后，为每个关联填充 `Columns`；目标数据集对当前管理员不可见、或目标不存在时，该关联从结果中移除。设计器只展示 `Columns` 非空的关联。
2. `ExpandReportDataset(spec, joins, visible)` 生成「扩展数据集」：原字段 + 启用关联的引入字段，`Revision` 拼接目标 `Revision`。`ValidateReportQuery` 对扩展数据集校验，`Joins` 中每个 Key 都必须是已声明且可见的关联。
3. 数据集处理函数构造本数据集投影 `report_source` 后调用 `kit.JoinReportRelations(ctx, db, connection, base, spec, joins)`：
   ```sql
   SELECT r0.*, j_author.department AS author__department
   FROM (<本数据集投影>) r0
   LEFT JOIN (<目标数据集投影，已套权限与数据范围>) j_author
     ON j_author.id = r0.author_id
   ```
   结果再包一层派生表，后续筛选、分组、分桶、排序、分页沿用现有 `queryReportSource`，不需要改动。
4. 目标连接与本数据集连接不同 → `422 relation_cross_connection`。

### 3.1 权限与数据范围

- 两侧权限都必须满足：目标权限在第 1 步过滤，在数据源请求里再次校验。
- 目标的数据范围在子查询内生效。超出范围的目标行不会出现，`LEFT JOIN` 后对应引入字段为 `NULL`；主数据行数不受影响。
- 报表模块的快照与缓存范围键（`ScopeKey`）改为「主数据集范围键 + 每个已启用关联目标的范围键」，避免不同目标范围的管理员共用同一份快照。

### 3.2 正确性约束

- 关联必须是多对一：`TargetField` 在目标里唯一（默认主键 `id`）。注册方负责保证；文档化，不在运行时检测。
- 外键类型与目标键类型由数据库比较；CMS JSON 投影出的数字与整型主键可直接比较。

---

## 4. 各模块接入

| 模块 | 关联来源 |
| --- | --- |
| `aula-modules/cms` | 自动：`type = relation` 且目标为另一模型（`relation.collection`）的字段，生成 `Relation{Key: 字段名, Field: 字段名, Target: "cms."+目标, TargetField: "id"}`；数据源走命名空间 `ReportSourceNamespace("cms")`。目标为系统资源（`relation.resource`）的暂不生成。 |
| 使用 `AddModelReportDataset[T]` 的模块 | 在 `ReportDataset.Relations` 中手写声明。 |
| 后续 | 新增 `system.administrators`、`system.departments` 数据集后，`ai.usage`、`system.logs` 可声明「操作人」关联。 |

---

## 5. 报表模块改动（`aula-modules/report`）

- `Definition` 新增 `Joins Names json:"joins,omitempty"`；`compileDefinition` 把它写入 `ReportQuery.Joins`。
- `Service.dataset` 改为返回扩展数据集；运行时筛选、视图、列、公式都按扩展字段校验。
- AI 工具 `report.query` / `report.save` 的输入接受 `joins`，工具描述中说明引入字段的命名规则。
- 设计器：左侧字段面板底部列出可用关联（「＋ 关联作者」），启用后显示其 `Columns`；移除关联时同时清理引用了这些字段的分组、列、筛选、排序与视图条件。

---

## 6. 测试

- `aula/report_relations_test.go`：扩展数据集的命名、角色、Revision；未知关联、重名、嵌套、目标不可见的校验；SQLite 上主数据集关联模型数据集的明细、分组、筛选、排序；目标数据范围只隐藏引入字段、不减少主数据行数；跨连接返回 `422`。
- `cms`：关联字段自动生成 `Relations`；两个 CMS 模型之间按关联字段分组。
- `report`：`Joins` 往返保存；带关联的范围键与不带关联时不同。
