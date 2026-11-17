# 最终方案：菜单入库、路由与菜单分离、角色权限、多语言

本文档是给开发执行的完整方案，按第 12 节的顺序分步实施。

---

## 0. 环境与约束（必须先读）

**仓库**
- `/Volumes/Web/aula`：框架。相关代码在 `menu/`、`frontend.go`（`Manifest`、`dualNavigation`）、`resource.go`、`locale.go`、`assets/registry.go`
- `/Volumes/Web/aula-modules`：system / ai / knowledge / install，每个都是独立的 Go module
- `/Volumes/Web/runa`：HTTP、`crud`、`resource`
- `/Volumes/Web/dux-orm`：ORM（oro）
- `/Volumes/Web/dux-js`：Lumi 前端
- `/Volumes/Web/aula-starter`：示例项目

**Go**
- 进入各模块目录执行：`bash /Volumes/Web/aula/scripts/dev-go.sh /Volumes/Web/aula /Volumes/Web/aula-modules /Volumes/Web/runa /Volumes/Web/dux-orm -- test ./...`
- **不要修改任何 go.mod / go.sum。**

**Lumi**
- 构建：`pnpm -F @duxweb/lumi-ui build:css && pnpm -F @duxweb/lumi-admin build:css && pnpm -F @duxweb/lumi-admin build:base`
- 同步到 aula：`bash /Volumes/Web/aula/scripts/update-base.sh /Volumes/Web/dux-js/packages/admin/dist/base "@duxweb/lumi-admin 0.1.0"`
- 测试：在 `packages/admin` 和 `packages/ui` 下分别执行 `pnpm test` 和 `pnpm exec tsc --noEmit -p .`

**git**：dux-js 里有别人的未提交改动，不要 commit、revert 或 stash。

**运行**
- 8080 是用户自己的 starter，不要碰。
- 自测另起实例：`AULA_ROOT=<临时目录> AULA_ADDR=127.0.0.1:8091 AULA_FRONTEND_DIR=/Volumes/Web/dux-js/packages/admin/dist/base <starter 二进制>`
- 页面 JSON 通过 go:embed 进二进制，改完要重新编译 starter。

**规范**：先读 `dux-js/.claude/skills/lumi/admin-ui-rules.md` 和 `aula/docs/admin-pages.md`。模块分层保持现状：`module.go` 只做装配，控制器在 `admin/`。

---

## 1. 现状与问题

- `menu.Page(...)` 同时定义了**路由**（路径、页面、权限）和**导航项**（标题、图标、位置）；`kit.Manifest` 从菜单项生成前端路由。
- 数据库只有 `system_menu_overrides`，按别名存标题、图标、排序、隐藏 4 个覆盖值。不能移动、删除、新建菜单，也没有树形编辑。
- 不在导航里的页面（大表单页）只能靠 `Hidden()` 菜单注册路由。
- 当前菜单管理页（`system/admin/menus.go` 的 `listMenus`）是只读列表，属于过渡实现，本次替换。
- 角色权限已经是路由名，但权限树文字由 `roles.go` 手工推算，资源/动作文字不完整。
- 后台没有多语言管理，菜单改名只能存一种语言。

---

## 2. 总体设计

| 概念 | 归谁管 | 说明 |
|---|---|---|
| **路由（页面）** | 代码 | 名称、路径、页面文件、默认标题/图标。模块注册，后台不能改 |
| **动作（权限）** | 代码 | 就是路由。crud 自动产生 list/show/create/edit/delete，自定义 action 也是路由 |
| **菜单** | 数据库 | 一棵树，节点类型：分组 / 路由 / 外链 / iframe。路由类型只存路由名，后台下拉选择 |
| **角色** | 数据库 | 只存路由权限名数组 |
| **翻译** | 代码 | 各模块 `locales/*.json`，全局合并为一张表 |

**关于“路由动作”：做，但不手工配置。**
- 动作不是菜单的子节点，也没有 dux-ai/若依那种“按钮”类型菜单。动作由代码自动产生，名字就是路由名，例如 `system.role.edit`。
- 动作出现在三个地方：
  1. **角色权限树**的叶子节点，用来勾选授权；
  2. **菜单管理**里路由类型节点的详情区，只读列出该路由所属资源的全部动作及其权限名，方便管理员了解；
  3. **页面按钮**按动作权限显示或隐藏（`$can`）。
- 后端接口始终按路由名独立校验，前端隐藏按钮只是体验优化。

---

## 3. 规则

**菜单**
1. 新建菜单时选类型。路由类型从已注册路由中下拉选择，不填前端页面路径。
2. 一个路由最多绑定一个菜单（`route` 唯一）。tab 标题、面包屑、当前菜单高亮都要从路径反查菜单。
3. 带路径参数的路由（如 `/articles/{id}/edit`）不出现在下拉里。
4. 没挂菜单的路由照常可访问（`openDrawer`、`navigate` 打开的页面）。
5. 所有菜单都能删除，包括预置菜单。删除只移除导航入口，要禁止访问应在角色权限里取消，界面上写清楚。
6. 预置菜单只在**模块安装**和**手动同步**时补回，普通启动不同步。
7. 外链、iframe、自定义分组不需要权限；“按角色可见”第一版不做。

**权限**
8. 权限 = 路由名，格式 `<模块>.<资源>.<动作>`，模块名取路由的 `Meta("module")`。插件以插件 ID 作为模块名。
9. 角色只存叶子权限名，不存菜单 ID，不存通配符。模块新增动作时不自动授予任何角色。
10. 勾选某资源任一动作，自动带上该资源的 `list`（前端勾选联动，后端保存再校验）。
11. 菜单显示由权限决定：route 类型有权限才显示；过滤后为空的分组不显示。删除或移动菜单不影响权限。
12. `SkipPermission` 的路由（仪表盘、个人信息、登录等）不进权限树。超级管理员跳过检查。
13. 数据权限（本部门/全部）本期不做。

**多语言**
14. 只有一套翻译文件：各模块 `locales/<locale>.json`，由 `assets.Messages` 合并成一张表，重复 key 会报错，所以 key 必须带模块前缀；通用动作 key 只放 aula 自己的 `ui/locales`。
15. 页面 JSON 和导航由**前端**翻译（只传 key）；接口返回的数据（权限树、菜单管理树、仪表盘）由**后端**按 `Accept-Language` 翻译后返回。
16. 预置菜单标题继承代码默认值（`labelKey`）。管理员改过的标题、自定义菜单的标题**按语言分别存储**。
17. 通用翻译管理（后台覆盖任意 key）本期不做。

---

## 4. aula 改动

### 4.1 拆分路由注册和菜单声明
- 新增 `kit.Pages().Add(aula.PageRoute{Name, Path, Page | Module, Title, TitleKey, Icon})`。manifest 的 `routes` **只**从这里生成，权限仍按路由名关联。
- `aula.Resource(...).Page()` / `.Route()` 改为注册 PageRoute；`.Parent(dir)` 改为声明预置菜单位置。
- 预置分组：`menu.Dir(alias, title).LabelKey(...).Icon(...).Sort(n)`，可嵌套（第一层模块，第二层分组）。
- 预置菜单：`menu.Preset(routeName).Parent(dir).Sort(n)`。
- 删除 `menu.Page` 和 `Hidden()`，迁移所有调用：system/ai/knowledge 的 `admin/*.go`、`aula/plugin_ui.go`、system 仪表盘（顶层预置菜单，路径 `/`）。
- **install 模块例外**：安装向导路由只在未安装状态出现在公开 manifest，不写菜单表，不进路由下拉。

### 4.2 语言与翻译
- 新增 `kit.Translator(ctx *route.Context) func(key, fallback string) string`（`kit.Locale(Accept-Language)` + `Messages`），把 `system/admin/i18n.go` 的临时实现移到 aula，所有模块统一使用。
- `Messages` 按 locale 缓存；模块/插件加载、卸载时清空。
- 通用动作 key 写入 `aula/ui/locales/en-US.json`、`zh-CN.json`：`aula.action.list/show/create/edit/store/delete/batch/restore/destroy/export/import`，以及 `aula.permission.other`。

### 4.3 权限注册表
- 新增 `kit.Permissions()`：
  - `Resource(name, label, labelKey)`：声明资源文字。`aula.Resource(...).Label(...)` 自动调用；手写路由（`system.preference.*`、`ai.session.*`、`knowledge.document.*`、`knowledge.search`、`aula.plugin.*` 等）在各自控制器显式调用。
  - `Tree(ctx)`：返回已翻译的权限树，结构为 模块 → 分组 → 资源 → 动作。分组结构取**代码里的预置菜单**（`menu.Dir` / `menu.Preset`），不取数据库菜单；不在任何预置菜单里的资源归入该模块“其他”分组。
  - `Actions(resource)`：返回某资源的动作列表（给菜单管理详情区用）。
- `aula.Resource.Register()`：有需要权限的路由但没有 Label 时报错。
- 自定义动作在路由上声明 `.Meta("labelKey", "<模块>.action.xxx")`。

**文字来源与回退**

| 层级 | 例子 | 翻译 key | 回退 |
|---|---|---|---|
| 模块 | 系统管理 | 顶层预置分组 LabelKey；插件用 `<模块>.title` | 模块名 |
| 分组 | 权限管理 | 预置分组 LabelKey | 分组英文标题 |
| 资源 | 角色管理 | 资源声明的 LabelKey | 资源英文名 → 路由名前缀 |
| 标准动作 | 新建 | `aula.action.<动作>` | 动作名 |
| 自定义动作 | 审批通过 | 路由 `Meta("labelKey")` | 路由 Summary → 动作名 |

### 4.4 运行时导航（manifest）
- 导航从数据库菜单树生成，内存缓存；菜单写操作、同步、模块启停后清缓存。
- 过滤：route 类型路由不存在（模块停用）或无权限 → 不显示；`hidden` 不显示；空分组不显示。
- 标题输出：
  - 未自定义 → 只输出 `labelKey`，前端翻译；
  - 已自定义 → 输出 `labels: {locale: text}`，前端按当前语言取，缺失时按 6.3 回退。
- 保留现有 `dualNavigation` 映射和按树顺序重写 `order` 的逻辑。
- 删除 `frontend.go` 里基于菜单项生成路由的代码。

---

## 5. 数据表

**`system_menus`**（取代 `system_menu_overrides`）

| 字段 | 说明 |
|---|---|
| `id` | |
| `parent_id` | 0 表示顶层 |
| `kind` | `group` / `route` / `link` / `iframe` |
| `route` | 路由名，唯一，可空 |
| `preset_key` | 预置分组别名，唯一，可空 |
| `source` | 模块名，或 `custom` |
| `title` | JSON，`{"zh-CN": "...", "en-US": "..."}`；为空表示继承 |
| `icon` | 为空表示继承 |
| `url` | 外链 / iframe 地址 |
| `sort` | |
| `hidden` | |

树用 `parent_id + sort`，不用嵌套集。

**`system_installed_modules`**（模块名唯一，安装时间）：判断模块是否首次安装。aula 若已有安装记录机制则复用，不新建。

**`system_roles.permissions`**：保持路由权限名数组。

---

## 6. 同步、标题继承与回退

### 6.1 同步时机（普通启动不同步）
1. **模块安装**：只同步该模块。启动时发现已加载模块不在安装记录里即视为安装；进程插件安装同理；aula 首次安装完成时对所有模块执行一次。
2. **手动同步**：后台“同步菜单”按钮，同步全部已安装模块。

### 6.2 同步规则
- 按 `route` / `preset_key` 匹配：库里没有就插入，已有的不动。
- 先插分组再插菜单；父级不存在时挂到“未归类”分组（`preset_key = "uncategorized"`）。
- 整个同步在一个事务里，完成后清导航缓存。
- 模块停用：路由消失，菜单在导航中自动不显示，行保留，启用后恢复原位。
- 模块卸载：删除 `source = 该模块` 的菜单行和安装记录。

### 6.3 标题回退顺序（导航、菜单管理树统一）
1. 当前语言的自定义标题；
2. 预置菜单：代码 `labelKey` 的翻译；
3. 自定义菜单：其他已填语言的标题，优先 en-US；
4. 路由的默认标题。

图标：自定义 → 路由默认图标 → 预置分组声明的图标。

---

## 7. 后台接口

### 7.1 菜单（`system/admin/menus.go`，权限名 `system.menu.*`，写操作走 `auditResource`）

| 接口 | 说明 |
|---|---|
| `GET /system/menus/tree` | 整棵树，按当前语言翻译；节点带 `kind`、`source`、是否继承标题/图标、各语言原始标题 |
| `GET /system/menus/routes` | 可选路由：翻译后标题、路径、所属模块、是否已占用及占用位置。排除带参数路由和 install 模块路由 |
| `GET /system/menus/routes/{name}/actions` | 该路由所属资源的全部动作（翻译后的文字 + 权限名），只读 |
| `POST /system/menus` | 新建，`source` 固定 `custom`，至少填一种语言的标题（分组/外链/iframe） |
| `PUT /system/menus/{id}` | 编辑；route 类型可换绑，校验唯一 |
| `POST /system/menus/move` | `{id, parent_id, before_id}`，拖拽排序和换父级；禁止移入自己的子孙 |
| `POST /system/menus/{id}/reset` | 清空 `title`、`icon`，恢复默认 |
| `DELETE /system/menus/{id}` | 任何菜单都能删；有子节点时连同删除 |
| `POST /system/menus/sync` | 全量同步，返回补回条数 |

### 7.2 角色（`system/admin/roles.go`）
- `GET /system/roles/permissions` 直接返回 `kit.Permissions().Tree(ctx)`，删除手写的标题推算逻辑。节点含 `label`（已翻译）和 `value`；叶子 value 是权限名，非叶子加前缀 `@module:` / `@group:` / `@resource:`。
- 保存角色：只保留叶子权限名；过滤已不存在的权限名（插件卸载残留）；自动补齐 `list`。

---

## 8. 前端

### 8.1 菜单管理页
- 左侧可拖拽树，右侧（或 drawer）表单。先用 `lumi-check describe Tree` 确认是否支持拖拽；不支持就在 Lumi 补 `draggable` + `move` 事件及对应 action，带测试，执行 `update-base.sh`。
- 树节点显示类型图标；自定义菜单显示“自定义”标记。
- 表单按类型显示字段：
  - 分组：标题、图标
  - 路由：路由下拉（标题 + 路径，已占用的不可选并注明位置）；标题、图标留空表示继承，占位显示默认值，旁边“恢复默认”；下方只读列出该路由的**动作及权限名**，并提示“授权请到角色管理”
  - 外链 / iframe：标题、图标、URL
  - 所有类型：父级、隐藏
- 标题按已启用语言（`kit.assets.Locales()`）各显示一个输入框，如“标题（简体中文）”“标题（English）”。
- 删除确认文案：“只移除导航入口；如需禁止访问，请在角色权限中取消。”有子节点时说明会一起删除。
- 工具栏“同步菜单”按钮，确认文案：“会补回所有被删除的预置菜单，已有菜单不受影响。”

### 8.2 角色表单
- 权限树（TreeSelect 或树形勾选面板），文字用后端返回的 `label`；勾选动作时联动勾上同资源 `list`。

### 8.3 页面按钮按权限显示
- 确认 Lumi 现有 access 写法（manifest 已输出 `access` 和分隔符 `.`）；没有就在 Lumi 补 `{ "$can": "system.role.delete" }` 指令，带测试。
- system、ai、knowledge 所有列表页的新建、编辑、删除按钮都按对应动作权限显示。

### 8.4 Lumi 补充
- 菜单项支持 `labels: {locale: text}`，按当前语言取值，缺失时回退到 `labelKey` / 其他语言。
- 切换语言时让数据缓存失效（或把 locale 加入缓存键），保证权限树、菜单树、仪表盘不刷新浏览器也能变成新语言。

所有界面文字用 `$t`，en-US 和 zh-CN 补全。

---

## 9. 自动检查（加进 `aulatest.CheckModule`）

- 需要权限的路由名以 `<模块名>.` 开头。
- 每个需要权限的路由，所属资源已通过 `kit.Permissions().Resource` 声明。
- 资源 LabelKey、预置分组 LabelKey、自定义动作 `labelKey` 在模块**每个** locale 文件里都存在。
- 非标准动作名的路由必须声明 `labelKey`。
- 模块 locale 文件里不能有 `aula.` 前缀的 key。
- `menu.Preset` 引用的路由必须已注册；`Parent` 引用的分组必须已声明。

违反任何一条测试失败。

---

## 10. 迁移

1. 对所有已安装模块执行一次同步，生成菜单行；当前所有已加载模块写入安装记录。
2. `system_menu_overrides` 中管理员改过的值写入对应菜单行：标题与注册默认值不同才写入，en-US 和 zh-CN 都填同一段文字；图标同理；排序、隐藏直接带过去。
3. 角色权限：清理已不存在的权限名，补齐 `list`。
4. 补齐所有缺失的资源声明、自定义动作 `labelKey` 和翻译；删除各模块里与通用动作重复的 key（如 `system.permission.*`）。
5. 删除 `system_menu_overrides` 表、`MenuOverride` 模型、`internal/seed` 的 `EnsureMenus`、过渡用的 `listMenus` 接口、`menus-create.json` / `menus-edit.json`。

---

## 11. 验收

在 8091 实例中，中英文、亮暗主题都检查。

**菜单**
- [ ] 新建路由菜单只从下拉选路由，不填页面路径；保存后出现在导航，点击能打开。
- [ ] 已占用路由在下拉中不可选；带参数路由不出现。
- [ ] 新建分组、外链、iframe 正常显示和打开。
- [ ] 拖拽排序、换父级后刷新顺序一致；重启后修改仍在；不能移入自己的子孙。
- [ ] 修改代码里某路由默认图标后重启：未改过的菜单跟着变，改过的不变；“恢复默认”后回到代码值。
- [ ] 删除预置菜单后重启不会回来；“同步菜单”后回到默认位置，其他修改不受影响。
- [ ] 安装新模块后菜单出现；停用后消失，启用回原位；卸载后菜单行被删除。
- [ ] manifest 的 `routes` 不受菜单增删影响。
- [ ] 路由菜单详情区正确列出该资源的动作及权限名。

**权限**
- [ ] 角色只勾“角色管理 → 编辑”：保存后自动带上 `list`；该账号能看到“角色管理”，列表只有“编辑”按钮；直接调删除接口返回 403。
- [ ] 删除或移动“角色管理”菜单后权限树不变，有权限的人通过地址仍能访问。
- [ ] 取消 `list` 后菜单消失；分组最后一项消失时分组一起消失。
- [ ] 新增自定义 action 并声明 labelKey 后权限树自动出现，已有角色不被自动授予。
- [ ] 卸载插件后再保存角色，残留权限名被清理。

**多语言**
- [ ] 中文界面权限树全部中文，切英文后全部英文，不出现路由名或 key；不刷新浏览器即生效。
- [ ] 外链菜单填中英文标题，切换语言导航立即显示对应标题；只填中文时英文界面回退显示中文。
- [ ] 预置菜单只改中文标题时，英文界面仍显示代码里的英文翻译；“恢复默认”后中文也回到代码翻译。
- [ ] 新增一种语言的 locale 文件后，菜单表单自动多出该语言输入框。
- [ ] 删掉某资源的 zh-CN 翻译后自动检查失败，界面回退显示英文默认值。

**质量**
- [ ] 所有 Go 测试、Lumi 测试和类型检查通过；同步、move、权限过滤、标题继承与回退、权限树翻译都有 Go 测试。

---

## 12. 交付步骤（每步单独完成、单独验证）

1. **路由拆分**（4.1）：完成后 manifest 的 `routes` 必须与改动前一致，做 diff。
2. **翻译与权限注册表**（4.2、4.3、7.2、8.2、9）：权限树改由 `kit.Permissions()` 生成。
3. **菜单入库**（5、6、4.4）：数据表、同步、运行时导航。
4. **菜单管理接口与页面**（7.1、8.1、8.4）。
5. **页面按钮权限**（8.3）。
6. **迁移与清理**（10）。

每步完成后：跑全部 Go 测试；改了 Lumi 就跑 `pnpm test`、`tsc` 并执行 `update-base.sh`；在 8091 实例截图核对。

文档：同步更新 `aula/docs/admin-pages.md`，写清 `kit.Pages()`、`menu.Dir` / `menu.Preset`、`kit.Permissions().Resource`、自定义动作 `labelKey`、路由命名规则、语言链路（`Accept-Language` → `kit.Locale` → `Messages` → `kit.Translator`）。

汇报时逐条对照第 11 节验收项列出结果，未完成的写明原因。
