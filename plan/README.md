# Aula 架构方案

日期：2026-11-17。状态：第 1–8 步的 core、四个官方模块、独立 CLI、模块市场索引及签名进程插件已实现；本地 Go/race 测试、真实 PostgreSQL 插件测试及浏览器安装登录流程已验收。公开依赖版本尚未发布，不能据本地联调结果宣称公网干净克隆可运行。具体验证与发布边界见 [verification.md](../docs/verification.md)。

## 0. 总览

| 项 | 决定 |
| --- | --- |
| 仓库 | `aula`（core：模块系统、Kit、事件、注册表、前端出口、插件加载、安装流程、命令行）+ `aula-modules`（官方开源模块）+ `aula-starter`（可 clone 的项目模板） |
| 分层 | 通用能力在 runa 与 runa/ai；把模块装配成后台的机制在 aula core；用户、角色、AI 管理、知识库等业务功能都是模块 |
| 预装模块 | system、install、ai、knowledge 是官方模块，在 aula-starter 中预装；可替换、可自定义，见 §3.3 |
| AI 底层 | runa 的可选嵌套模块 `runa/ai/...`，基于 CloudWeGo Eino；AI 管理界面放 `aula-modules/ai` |
| 数据库 | Oro 支持的全部：MySQL、PostgreSQL、SQLite，安装向导里选；使用插件时不能用 SQLite（§6.1） |
| 向量库 | 多驱动、每个知识库单独配置；第一批只做跟随数据库的 `database` 驱动 |
| 模块 | 默认是 `app/` 下或 `go.mod` 引入的源码模块；声明可插件化的模块可用 `aula plugin build` 打包成插件 |
| 模块间交互 | 全部走事件：通知、收集、请求，见 §4.6 |
| 模块间引用 | 只 import 对方的 `contract`（事件名与载荷类型）；model 私有；runa DI 只用于模块内部 |
| 插件加载 | hashicorp/go-plugin 进程插件；启动时扫描注册，运行中可安装卸载，使用者不编译任何代码；可用能力是源码模块的子集（§6.1） |
| 菜单 | 模块在代码里注册；数据库只存后台的修改 |
| Tool 注册 | `runa/ai/tool` 注册表；按用户权限过滤，写操作需审批；同时暴露为 MCP Server（§5） |

## 1. 产品家族与依赖方向

```text
oro (ORM) ─┐
           ├─> runa (框架) ──> runa/ai/* (AI 底层，可选模块)
lumi (前端)│                        │
           └──────────────> aula (core：模块系统、事件、前端出口、插件加载)
                                     │
                                     ├─> aula-modules (官方模块：system、install、ai、knowledge…)
                                     │
                                     └─> aula-starter (用户项目，预装官方模块)
                                              ├─> app/*      自己的源码模块
                                              └─> plugins/*  插件
```

只允许箭头方向的依赖。runa 不知道 aula，aula core 不知道任何具体模块，包括官方模块。

aula core 在 runa/ai 中只依赖 `runa/ai/tool`，该模块不依赖 Eino；不安装 ai 模块的项目不会编译 Eino。

### 1.1 需要先在 runa 与 oro 中补的能力

以下能力属于框架，在各自仓库中实现，aula 只使用：

| 仓库 | 改动 | 用途 |
| --- | --- | --- |
| `runa/event` | `Off`：按事件名与监听器名移除监听器，冻结后仍可增删 | 插件卸载（§6） |
| `runa/event` | `OnRaw`：载荷为 JSON 的监听器，不要求 Go 类型一致；发出时类型化监听器与 JSON 监听器按优先级统一排序执行，JSON 监听器对载荷的修改写回发出方 | 插件监听器、收集与请求事件跨进程（§4.6） |
| `runa/event` | 错误策略：监听器可标记为隔离，出错只记日志，不中断后续监听器，也不返回给发出方 | 通知事件（§4.6） |
| `runa/resource` | `Permission(action)`：返回该动作的权限标识 | 菜单与工具引用路由权限（§4.1、§5） |
| `oro` | `db.SyncPlan`：只计算变更并返回，不执行；包含会被拒绝的变更 | 升级前检查（§4.4） |
| `oro` | 事务对象上的 `OnCommit(fn)`：只在这一个事务提交后执行，回滚则不执行（现有的 `AfterCommit` 是全局事件，分不出是哪个事务） | 事务内发通知（§4.3 规则 7） |

## 2. runa/ai

AI 是通用基础设施，放 runa，沿用 runa 的规则：每个能力是独立 Go module，不 import 就不进编译。

原则：Eino 直接对外暴露，消息格式、思考内容、上下文压缩、Agent 运行全部按 Eino 的规则；有现成的 Eino 或 eino-ext 组件就直接用，没有的才自己实现 Eino 接口。runa/ai 只做 Eino 不管的部分：从后台配置装配模型、工具注册与权限过滤、审批、审计、会话落库、用量统计。

命名沿用 runa 的规则：可替换的实现叫 Driver，用 `RegisterDriver` 登记。"服务商"是后台里的一条配置（协议 + 接口地址 + 密钥），不是 Go 里的概念，避免与 runa 的生命周期 `provider` 包混淆。

| 模块 | 内容 |
| --- | --- |
| `runa/ai` | 模型注册表（按后台配置的服务商与模型，用对应协议驱动实例化）、用量统计、DI 接入 |
| `runa/ai/model/*` | 协议驱动，每个一个 module，见 §2.1 |
| `runa/ai/tool` | 工具注册表：名称、描述、由 Go 结构体生成的 JSON Schema、处理函数、所需权限、风险等级（read / write / destructive）。只用普通 JSON Schema，不依赖 Eino |
| `runa/ai/agent` | Eino ADK 的 `ChatModelAgent` / `Runner`；把工具注册表转换为 Eino 工具；审批用 ADK 的 interrupt/resume 与 CheckPointStore，上下文压缩用 ADK 的 `summarization` 中间件，模型出错时用 `ModelFailoverConfig` |
| `runa/ai/uistream` | 把 Agent 的运行事件输出为 AI SDK UI message stream（SSE），并把 Eino `schema.Message` 历史转换为 UI 消息（文本、思考、工具调用、审批、提问、来源、文件等 part）；见 §2.4 |
| `runa/ai/session` | 会话接口；`orostore` 用 Oro 落库（表定义在 `orostore` 中，做法同 `crud/orostore`），历史存 Eino `schema.Message` |
| `runa/ai/vector` | 向量库接口与驱动，见 §2.3 |
| `runa/ai/rag` | 文档解析、分片、入库、检索 |
| `runa/ai/mcp` | 基于 `modelcontextprotocol/go-sdk`：把工具注册表暴露为 MCP Server |

### 2.1 模型协议

后台配置的是"服务商"：每个服务商选一种协议，再填接口地址和密钥。

| 协议驱动 | 覆盖 | 对话 | Embedding |
| --- | --- | --- | --- |
| `model/openai` | OpenAI、DeepSeek、通义千问、Kimi、智谱 GLM、豆包、文心（千帆 v2）、MiniMax、硅基流动、OpenRouter，以及 Ollama、vLLM、LM Studio | eino-ext `model/openai` | eino-ext `embedding/openai` |
| `model/anthropic` | Claude，以及提供 Claude 兼容接口的厂商 | eino-ext `model/claude` | — |
| `model/gemini` | Gemini | eino-ext `model/gemini` | eino-ext `embedding/gemini` |

三个都支持流式与工具调用。

### 2.2 会话内切换模型

会话历史只存一份 Eino `schema.Message`，"当前模型"是会话上的一个字段。每一轮按当前模型新建 Agent，传入同一份历史。

- 切换到另一种协议时，传给新模型的历史去掉思考内容（各家的思考内容与签名互不通用）；库里的原始历史不改。
- 会话有待审批的工具调用时不能切换模型，先完成或取消审批。

### 2.3 向量库

每个驱动一个独立 module，知识库各自选择。第一批只做 `database`：

| 数据库 | 实现 | 适用规模 |
| --- | --- | --- |
| PostgreSQL | `pgvector-go` + HNSW 索引 | 不限 |
| MySQL、SQLite | 向量存为 BLOB，在 Go 里算相似度，每次检索扫描该知识库的全部分片 | 单个知识库数万分片以内；超过时后台提示改用 PostgreSQL 或外部向量库 |

`database` 驱动的表不走 `db.Sync`，由驱动自己建：

- 每个知识库一张表，在创建知识库时建表，维度取自该知识库选定的 Embedding 模型，建后不可改；换 Embedding 模型需要重建知识库。
- PostgreSQL 下驱动执行 `CREATE EXTENSION IF NOT EXISTS vector`；没有权限时在后台给出明确错误与手工执行的语句。
- 删除知识库时删表。

Qdrant 等其他向量库后续按需加，有 eino-ext 组件的直接用。

### 2.4 与 Lumi 助手的对接

Lumi 的助手面板已实现，后端按它的约定输出（以 Lumi 文档站的「Agent 消息契约」为准）：

| Lumi 的约定 | 后端的实现 |
| --- | --- |
| manifest 的 `app.assistant.endpoint` 指向对话接口，回答为 AI SDK UI message stream（SSE） | ai 模块的对话接口用 `runa/ai/uistream` 输出 |
| 会话列表与历史通过 DataProvider 读取，资源名默认 `agent-sessions` | ai 模块提供该资源；历史由 Eino 消息转换为 UI 消息后返回，库里只存 Eino 消息一份 |
| 审批是消息里的 `approval` part，用户批准或拒绝后回传 | 对应 ADK 的 interrupt/resume |
| 请求里带 `approvalMode`：`ask` 逐个询问，`auto` 自动批准 | `auto` 只对 `write` 工具生效；`destructive` 工具始终询问（§5） |
| 请求里带 `clientTools`（操作当前页面的前端工具）与 `ui`（当前页面快照） | 本轮把 `clientTools` 与工具注册表中的工具一起交给模型；模型调用前端工具时，调用通过流返回前端执行，结果随下一次请求带回 |
| 工具结果、回答中可带 Lumi Spec，由应用 Catalog 渲染 | 工具结果的 Spec 原样放进对应 part |

两条实现约束：

- **历史以服务端为准**：Lumi 每次请求会带上完整的消息列表，后端不采信其中的历史，只按会话 ID 读库里的历史，从请求中只取三样：新的用户消息、对待审批项的决定、前端工具的执行结果（且必须对应库里一条待执行的前端工具调用）。否则前端可以伪造工具结果或审批记录。
- **界面专用信息存在 Eino 消息的 `Extra` 里**：审批状态、提问与回答、耗时、来源、工具结果附带的 Spec 等，Eino 消息本身没有对应字段，写入 `Extra`，转换为 UI 消息时取出；发给模型前不带 `Extra`。

## 3. aula（`github.com/duxweb/aula`）

### 3.1 core

core 是 aula 库本身，所有项目都有、不能关闭，不含任何业务功能：

| 部分 | 内容 |
| --- | --- |
| 模块系统 | 模块约定、Kit、启动顺序（§4.1） |
| 事件 | 通知、收集、请求（§4.6） |
| 注册表 | 菜单、设置项定义、字典定义、页面资源 |
| 前端出口 | 把后台输出给 Lumi（§3.4） |
| API 文档 | 基于 Runa OpenAPI provider 输出 OpenAPI 3.1 JSON 与 Scalar UI；只对标记到对应文档域的路由输出 |
| 插件加载 | 扫描、校验、启动、注册、代理插件（§6） |
| 安装流程 | 环境检测、数据库连接测试、对所有已注册模型执行 `db.Sync`、执行各模块的 `seed`、写安装锁（§3.5） |
| 命令行 | 见下表 |

通用能力放框架，不放 core：登录会话、权限校验、存储与上传、缓存、队列、配置、多语言、CRUD、操作审计在 runa；模型、工具、Agent、向量库、RAG 在 runa/ai。设置值、字典值、菜单修改的存储与管理界面属于 system 模块。

core 与 system 的分界：

- **接口地址**：后台接口统一在 `/api/admin` 下（`kit.Admin()` 就是这个路由组），与前端页面的 `/admin/*` 分开，两者不会撞路径。
- **登录与权限**：core 给 `/api/admin` 路由组挂 runa 的 auth 与 permission 中间件；"怎么认证、某人有没有某个权限"由 system 模块向 runa 的 auth 注册表登记 Authenticator 与 PermissionChecker。core 生成 manifest 时用同一个 PermissionChecker 过滤菜单。
- **菜单修改、设置值、字典值**：core 不存这些数据，需要时发 core 自己定义的请求事件（`aula.menu.overrides`、`aula.settings.get`、`aula.dicts.get`），system 模块是默认处理者；没有处理者时 core 按"没有修改、用默认值"处理。
- **core 自己的表**只有两张：模块版本记录（seed 与升级函数的执行记录）、插件列表。

命令分两类。需要读取项目里已注册模块的命令，必须编译在项目自己的二进制里，按 runa 的应用内命令方式提供；只改代码和文件的命令放在独立的 `aula` 工具里：

| 命令 | 位置 | 作用 |
| --- | --- | --- |
| `aula gen module <name>` | `aula` 工具 | 在 `app/` 下生成模块骨架（命名与 `runa gen` 一致） |
| `aula module add / remove / eject <name>` | `aula` 工具 | 安装、移除、接管市场模块（§3.3） |
| `aula plugin build <dir>` | `aula` 工具 | 把模块打包成插件（§4.5） |
| `db:sync [--plan]` | 项目二进制 | 执行或只预览表结构同步、seed 与升级函数（§4.4） |
| `event:list` | 项目二进制 | runa 自带；aula 在其中补充插件监听器、请求事件当前生效的处理者 |

### 3.2 官方模块（`aula-modules`）

官方开源模块放在 `github.com/duxweb/aula-modules` 一个仓库中，每个模块是独立 Go module，按目录前缀打 tag（如 `system/v0.1.0`），各自发版：

| 模块 | 功能 |
| --- | --- |
| `system` | 登录、管理员、角色、权限、部门、字典与设置的管理、菜单修改、多条 local/S3 存储配置、默认存储与后台/直传设置、上传、操作日志、登录日志 |
| `install` | 安装向导界面：调用 core 的安装流程，创建第一个管理员 |
| `ai` | 服务商与模型配置、智能体、会话记录、用量、审批记录、MCP 令牌；后台 Agent 对话接口（对接 Lumi 助手） |
| `knowledge` | 知识库：上传、解析、分片、向量化、检索测试 |

aula-modules 是独立的 GitHub 仓库，不是 aula 或 aula-starter 的 git 子模块；项目通过 `go.mod` 中的发布版本依赖其中的模块。各仓库不提交含本机目录的 `go.work`，也不在发布用 `go.mod` 中保留本地 `replace`。跨仓库开发时，把当前 `go.mod` 复制到仓库外的临时 modfile，再用 `go mod edit -modfile=/tmp/aula.dev.mod -replace=...` 将发布版本映射到本机 checkout；测试命令指定 `GOWORK=off` 和 `-modfile=/tmp/aula.dev.mod`。临时 modfile 与对应的 `.sum` 留在本机 `/tmp`。干净克隆按仓库提交的 `go.mod` 从 Go module proxy/GitHub 获取依赖，不需要兄弟仓库或本机路径。

这四个在 aula-starter 中预装。之后的官方模块（CMS、会员、商城等）也放在这个仓库。官方模块和第三方模块写法完全一样，没有特殊权限。

### 3.3 安装、升级与自定义

模块在市场中登记，市场是一个索引：每个模块有名称、说明、版本、Go module 路径，以及可选的插件二进制下载地址。

| 操作 | 命令 | 结果 |
| --- | --- | --- |
| 安装源码模块 | `aula module add cms` | `go get` 加入 `go.mod`，写入 `modules.gen.go`，重新编译后生效 |
| 升级源码模块 | `go get -u <module path>` | 标准 Go 流程，不另设命令；重新编译后启动时执行表结构同步与升级函数（§4.4） |
| 安装、升级插件 | 后台插件市场，或放入 `plugins/` | 不编译，运行中生效（§6） |
| 移除 | `aula module remove cms` | 从 `go.mod` 与 `modules.gen.go` 移除；数据表保留 |
| 接管源码 | `aula module eject system` | 把当前版本源码复制到 `app/system`，在 `go.mod` 中加 `replace github.com/duxweb/aula-modules/system => ./app/system`；此后由项目自己维护，不再随市场升级 |

`eject` 不改任何 import 路径：模块路径不变，其他模块和已编译的插件引用的 `contract` 类型仍是同一个，事件载荷类型保持一致。

自定义按以下顺序选择，越靠前越不影响升级：

1. 配置与后台设置。
2. 事件：监听通知、往收集事件里登记、用更高优先级接管请求事件（如替换登录校验、替换会员查询）。
3. 覆盖页面与菜单：`public/` 中同路径的页面 JSON 覆盖模块自带页面；菜单在后台修改。
4. 在 `app/` 写新模块扩展。
5. `eject` 接管源码，自行修改。

### 3.4 前端出口

Lumi Admin 是单页应用，使用浏览器地址的前端路由。core 的前端出口负责：

| 地址 | 内容 |
| --- | --- |
| `/admin/*` | 返回 `index.html`（前端路由回退），`basename` 为 `/admin` |
| `/admin/config.json` | Lumi 基座配置（`adminBaseConfigSchema`），`index.html` 用 `data-config` 指向它；内容见下 |
| `/admin/manifest.json` | 由菜单注册表合并后台修改后生成，按当前用户权限过滤；配置中 `manifestAuth` 为 `protected` |
| `/admin/assets/{module}/...` | 各模块的页面 JSON、扩展组件、语言包 |
| `/admin/lumi/...` | Lumi 预构建基座（`lumi-admin.js`、`lumi-admin.css`、`chunks/`）；默认内嵌，可换成项目自编译基座，并通过 `BaseURL` 改访问前缀或使用 CDN |

`config.json` 由 core 生成，各项与 Lumi 的对应关系：

| 配置项 | 值 |
| --- | --- |
| `basename` | `/admin` |
| `data` | 接口根地址 `/api/admin` |
| `auth` | 登录方式（`bearer` 或 `cookie`）与 `login` / `logout` / `me` 等端点；端点由 system 模块实现 |
| `access` | `{ "separator": "." }`。manifest 路由的 `access.resource` + `action` 拼成 `shop.order.list`，与 runa 的路由权限标识一致 |
| `panels` | 一个面板：manifest 地址、登录页文案 |
| `modules` | 所有已启用模块与插件的前端扩展入口地址（`/admin/assets/{module}/ext/index.js`） |
| `i18n` | 当前语言与各模块语言包地址 |
| `theme` | 主题 |

未配置与安装中两个状态下，`config.json` 只有安装向导一个面板，`manifestAuth` 为 `public`（§3.5）。

模块资源的嵌入：

- 每个模块在 `assets.go` 中用一行 `//go:embed all:pages all:locales` 嵌入资源（Go 的 embed 必须写在资源所在的包里，`aula gen module` 生成模块时自带这一行），在 `Register` 中交给 `kit.Assets(assets)`。这一行只能列出实际存在且非空的目录，否则编译报错；模块新增 `ext/` 时把 `all:ext` 加进去。
- core 把它挂在 `/admin/assets/{module}/` 下；菜单里 `Page("pages/order-list.json")` 这类相对路径自动解析为该模块的资源地址。
- 开发模式下直接读磁盘上的模块目录，改 JSON 刷新即生效，不用重新编译。
- 插件的资源在插件二进制内，由插件的 HTTP 服务提供，经同一地址反向代理。
- Lumi 预构建基座通过 `go generate` 从 `AULA_BASE_SOURCE` 指定的 `@duxweb/lumi-admin` 构建目录复制进 core 后嵌入，`AULA_BASE_VERSION` 记录版本；构建使用相对资源路径（Vite `--base=./`），不依赖开发机目录布局。

项目自定义基座已接入 `FrontendConfig.Base`（`fs.FS`，支持磁盘目录或项目自己的 `embed.FS`）。`BaseURL` 为本地绝对 URL 路径时，core 在该路径挂载完整构建目录；为绝对 HTTP(S) 地址时使用外部基座。两者不能同时指定为本地文件系统与 CDN。页面路由继续使用 `/admin/*`。starter 的 `AULA_FRONTEND_DIR` 按项目 `AULA_ROOT` 解析，`AULA_FRONTEND_URL` 控制访问前缀，无需修改框架目录或依赖本机兄弟仓库。自定义构建须使用相对资源路径并保留 `lumi-admin.js`、`lumi-admin.css` 入口；启动检查缺失入口，资源缺失返回 404，整套替换。详见 [frontend.md](../docs/frontend.md)。

默认站点根路径 `/` 提供欢迎页及后台/文档入口，仅匹配精确根路径；源码模块通过 `kit.Web()` 注册普通首页或整站路由后优先于欢迎页。API 错误按 `Accept` 协商 HTML/JSON/XML/文本，默认 JSON；成功响应保留处理器明确指定的类型。实现与示例见 [HTTP 说明](../docs/http.md)。

### 3.5 安装的三个状态

core 启动时按两个文件判断状态：数据库配置 `config/database.toml`、安装锁 `storage/install.lock`。安装锁是文件，不放数据库，因为判断时数据库还没打开。

| 状态 | 条件 | 启动内容 | 向导步骤 |
| --- | --- | --- | --- |
| 未配置 | 没有数据库配置 | 不打开数据库，不加载插件；只注册 install 模块与前端出口，其他模块的 `Register` 不执行 | 环境检测 → 填数据库信息并测试连接 → 写入 `config/database.toml` → 重启 |
| 安装中 | 有数据库配置，没有安装锁 | 打开数据库，所有模块正常 `Register`；core 执行 `db.Sync` 与各模块 seed；不加载插件；`/admin/*` 仍只进安装向导 | 创建第一个管理员（install 发 system 的请求事件 `system.admin.create`）→ 写安装锁 → 重启 |
| 正常 | 有安装锁 | 全部 | — |

- 分成两段是因为建表和创建管理员都需要其他模块已经注册（模型要注册后才能同步，创建管理员的处理者在 system 模块里），而模块注册又需要数据库已配置。
- "安装中"状态下创建管理员的接口不需要登录，写入安装锁后即关闭。
- 重启由 core 完成：容器内退出后由编排重新拉起；直接运行时 core 启动新进程后退出。
- `config/` 与 `storage/` 必须可写并持久化；容器部署时都挂载为卷，否则重启后回到未配置状态。

## 4. 模块

### 4.1 模块的写法

模块通过 Kit 注册路由、菜单、工具和服务，不直接使用 runa 的全局对象；这样可插件化的模块同一份代码既能作为源码模块编译，也能打包成插件。

- `aula.Kit` 是具体类型，不是接口（路由与事件的注册用到泛型方法，不能放进接口）。它内部持有一个后端：源码模式下是进程内实现，插件模式下是 gRPC 客户端。
- aula 模块在 core 中适配为 runa 的 Module，硬依赖用 runa 已有的 `Depends()` 声明，排序、缺失与成环检查都用 runa 的，aula 不另做一套。

模块信息写在代码里，不需要 `app.json`：

| 信息 | 位置 |
| --- | --- |
| 名称 | `module.go` 的 `Name()` |
| 硬依赖 | `module.go` 的 `Depends()` |
| 是否可打包为插件 | `module.go` 的 `Pluggable()`，默认否 |
| 第三方依赖与版本 | `go.mod` |
| 启用哪些模块 | `modules.gen.go`（市场模块，命令维护）与 `main.go`（`app/` 下的模块） |
| 路由、资源、权限、菜单、工具、服务 | `module.go` 的 `Register` |

```go
func (Module) Register(ctx context.Context, kit *aula.Kit) error {
    // Route names are permission ids (runa auth); the role page lists them via PermissionInfo.
    orders := kit.Admin().Resource("/shop/orders").Name("shop.order")
    aula.TypedList[contract.OrderListInput, contract.OrderListOutput](orders, svc.List)
    aula.TypedPost[contract.RefundInput, contract.RefundOutput](orders, "refund", "/{id}/refund", svc.Refund)

    if err := kit.Menus().Add(menu.Dir("shop", "Shop").Icon("shopping-cart").Sort(500).Children(
        menu.Page(orders.Permission("list"), "Orders").Path("/shop/orders").
            Page("pages/order-list.json"),
    )); err != nil {
        return err
    }

    if err := aula.Handle(kit, contract.OrderCountByMember, svc.CountByMember); err != nil {
        return err
    }
    kit.Tools().Register(refundTool)
    return nil
}
```

### 4.2 菜单

- 菜单树支持任意层级嵌套。菜单项的 `alias` 与一个已注册路由的 `name` 完全相同时，该路由名就是菜单权限；不单独配置菜单权限。路由名本身就是权限标识。目录菜单没有匹配路由时不单独检查权限，子项会逐层过滤，过滤后没有子项的目录隐藏。
- `menu.Page(alias, title)` 仍表示打开一个前端页面。`alias` 是菜单标识；`Path` 是浏览器中的前端路由，`Page` 是模块内页面 JSON 路径。后端路由名只用于权限匹配，不是页面地址，也不会在点击菜单时作为页面打开。
- 模块在 `Register` 中注册菜单。页面菜单的 alias 应直接使用对应后端路由名；例如资源 `shop.order` 的 list 路由名与权限都是 `shop.order.list`，菜单写 `menu.Page(orders.Permission("list"), "Orders").Path("/shop/orders").Page("pages/order-list.json")`。
- 数据库只存管理员的修改（改名、排序、隐藏、换图标），生成 manifest 时叠加到代码菜单上；没有菜单同步命令。
- 前端不写死任何菜单。Lumi 在登录校验通过后请求 `/admin/manifest.json` 这一个接口；core 每次请求时现算：已启用模块与插件注册的菜单 → 叠加后台修改 → 按当前用户权限过滤 → 输出菜单、路由和页面地址（§3.4）。
- 所以不同角色看到的菜单不同；安装或卸载模块、插件，后台改菜单，改角色权限，都在前端下次加载 manifest 时生效，不用重新构建前端。

### 4.2.1 OpenAPI

- `aula.New().OpenAPI(...)` 启用 Runa 的 OpenAPI 3.1 输出，默认 JSON 为 `/api/admin/openapi.json`，Scalar UI 为 `/api/admin/docs`；调用 `HTTPServer` 后可通过 HTTP 访问。
- `/api/admin` 路由组属于 `admin` 文档域。路由名作为 `operationId`，权限标识与文档 operationId 保持一致。
- 使用 `aula.TypedList`、`aula.TypedGet`、`aula.TypedPost` 等类型化资源注册函数时，输入和输出结构生成 OpenAPI schema。普通 Runa handler 也可通过 `.Schema(route.TypedSchema[Input, Output]())` 提供 schema。
- 文档端点默认不再被文档自身收录。需要关闭 Scalar UI 时传入 `openapi.UI("")`；可通过 Runa OpenAPI options 修改标题、版本、JSON 路径和服务器地址。

### 4.3 模块之间的引用

```text
member/
├── contract/      # public: event names and payload types
├── internal/
│   ├── model/     # Oro models, private
│   └── service/   # implementation, private
└── module.go
```

规则：

1. **model 私有**：放在 `internal/`，编译器禁止其他模块 import。其他模块通过请求事件拿到载荷中的数据。
2. **不做跨模块 SQL join**：只存对方的 ID，展示时发对方的批量请求事件（如 `member.get_many`）。
3. **实现只 import 其他模块的 `contract`**；**`contract` 不 import 任何其他模块**，引用其他模块的数据只用 ID。依赖只有"实现 → contract"一层，模块互相调用也不会形成 import 循环。
4. **载荷可序列化**：通知、请求、数据类收集事件的载荷只含可 JSON 序列化的字段，不放函数、channel、Oro 查询对象或 model。驱动类收集事件例外，只在进程内使用，见 §4.6。
5. **runa DI 只用于模块内部**装配自己的 service、repository 等；模块之间不通过 DI 取对方的实现。
6. **`Depends()` 只写硬依赖**，硬依赖不能成环，有环时启动报错；互相调用不需要声明，请求事件没有处理者时返回 `aula.ErrNoHandler`，调用方据此降级。
7. **事务不跨模块**：每个模块在自己的 Service 里开事务；跨模块一致性用事件加幂等处理。要在事务内发通知时用 `kit.Events().EmitOnCommit(tx, ...)` 显式传入事务对象：提交后才分发，回滚则丢弃（基于 §1.1 的 `OnCommit`）。普通的 `Emit` 立即分发，不会自动识别事务。

模块之间的交互全部走事件（§4.6）；Agent 调用模块能力走 AI 工具（§5）。

### 4.4 数据表、升级与前端扩展

- **数据表**：模型在 `Define` 中声明表结构，模块启动时注册模型，由 Oro 的 `db.Sync` 自动建表、加字段、加索引，不写迁移文件。
- **初始数据**：放在 `seed/`（如默认字典、默认设置），每个模块只执行一次。
- **升级函数**：放在 `upgrade/`，用于 `db.Sync` 做不了的事：回填数据、拆分字段、清理旧数据。每个函数有一个模块内唯一、按顺序递增的编号（如 `20261201_split_name`），不依赖 Go module 版本号（`app/` 下的本地模块没有版本号）。
- **执行记录**：core 的模块版本记录表按模块记下 seed 是否已执行、已执行过哪些升级函数。新装的模块只执行 seed，并把现有升级函数全部记为已执行（新装的表结构已经是最新的）。
- **`db.Sync` 会拒绝的变更**：删列、收窄类型、收紧非空、有歧义的改名。模块作者按"加新字段 → 升级函数回填 → 代码改读新字段"处理，旧字段留在表里。
- **执行顺序**：先用 `db.SyncPlan` 试算，有被拒绝的变更就中止并报出具体表和字段，不改任何数据；通过后执行 `db.Sync`，再执行新模块的 seed 和未执行过的升级函数。
- **执行时机**：默认每次正常启动时自动执行一遍（没有变更时很快结束），这样源码模块升级、新增后重启即可。多实例同时启动时用 runa 的 `lock` 保证只有一个实例执行，其余等待。可在配置中关闭自动执行，改为在发布流程里手动运行 `db:sync`；`db:sync --plan` 只输出试算结果。
- **插件**：安装和热升级插件时执行同样的流程，试算在新版本进程里做，不通过则保留旧版本继续运行。
- **前端扩展**（`ext/`，可选）：页面 JSON 用 Lumi 已有组件就能拼出来时不需要。要做 Lumi 没有的组件时（如商城的商品规格编辑器），在 `ext/index.js` 写普通 ES 模块，默认导出 `(runtime, context) => AdminExtension`，注册自定义组件、动作等，页面 JSON 里按组件名使用；不需要前端构建。
  - 扩展入口列在 `config.json` 的 `modules` 中，Lumi 在挂载前一次性加载。运行中安装或卸载带前端扩展的插件后，后台提示刷新页面才生效；只有页面 JSON 和菜单的插件不用刷新。
  - 整个页面要用 JavaScript 写时，用 Lumi 的 `page.module`（菜单里 `Module("ext/pages/report.js")`），按路由懒加载，不占用启动时间。

### 4.5 两种形态

| | 源码模块 | 插件 |
| --- | --- | --- |
| 位置 | `app/` 下，或 `go.mod` 引入 | `plugins/` 下，或在后台上传 |
| 构建 | 和主程序一起编译 | 作者执行 `aula plugin build ./app/shop`：自动生成入口，按 OS/架构编译，生成清单并签名 |
| 安装 | 改代码后重新编译主程序 | 不编译；启动时加载，运行中也可安装、卸载 |
| 可用能力 | 全部 | 子集，见 §6.1 |

模块默认只是源码模块。只用到 §6.1 所列能力的模块可在 `module.go` 中声明 `Pluggable()`，此后同一份代码可在两种形态间切换；未声明的模块执行 `aula plugin build` 时报错。

预装的官方模块（system、install、ai、knowledge）作为源码模块随项目编译，不提供插件形态。

### 4.6 事件

事件是扩展的核心机制，基于 `runa/event`（类型化载荷、优先级、`Queue` 异步，以及 §1.1 补充的移除、JSON 监听器、错误隔离）。`kit.Events()` 在其上统一源码模块与插件：插件监听器以 JSON 监听器的形式注册进同一个 runa 事件注册表，与本地监听器按优先级排在一起执行，发出方不知道监听方在哪个进程。

事件名与载荷类型定义在发出方的 `contract` 中。

三类事件：

| 类型 | 语义 | 监听器出错 | 例子 |
| --- | --- | --- | --- |
| 通知 | 发出方不关心结果；监听器可同步执行，或用 `Queue` 交给队列异步执行 | 只记日志，不影响其他监听器，不返回给发出方 | `order.paid`、`user.created` |
| 收集 | 发出方带一个收集器载荷，监听器往里登记条目，发出方使用汇总结果 | 记日志，继续执行其他监听器 | 见下 |
| 请求 | 发出方需要一个结果；处理者按优先级依次执行，第一个给出结果的生效，后面的不再执行；没有处理者时返回 `aula.ErrNoHandler` | 返回给发出方 | `member.get_many`、`order.count_by_member`、`member.points.add` |

收集事件分两种，在 `contract` 中定义时声明：

| 种类 | 条目内容 | 谁能登记 | 例子 |
| --- | --- | --- | --- |
| 数据类 | 可 JSON 序列化的数据 | 源码模块与插件 | `member.detail.tabs`、`dashboard.widgets`、`member.badges` |
| 驱动类 | 含可执行部分（构造函数、接口实现） | 只有源码模块 | `ai.model.drivers`（模型协议）、`ai.vector.drivers`、`rag.parsers`、`storage.drivers` |

驱动类条目不跨进程：模型、向量库、存储、解析器各自的接口（含流式）都需要单独的 gRPC 桥接，第一版不做。要新增驱动就写源码模块；将来某个扩展点确有插件需求时，为那一个接口单独加桥接。

系统模块的可扩展点都用收集事件定义：ai 模块在启动时发出 `ai.model.drivers`，内置的 OpenAI 兼容、Anthropic、Gemini 与任何源码模块新增的协议都通过监听登记，后台的"服务商类型"列表即汇总结果。

请求事件用 `aula.Request` / `aula.Handle` 发出和处理，请求与结果都是类型化的：

```go
// member/contract
var GetMany = aula.RequestOf[GetManyInput, []Member]("member.get_many")

// member module: default handler
aula.Handle(kit, contract.GetMany, svc.GetMany)

// shop module: caller
members, err := aula.Request(ctx, kit, membercontract.GetMany, membercontract.GetManyInput{IDs: ids})

// an SSO plugin can take over with a higher priority
aula.Handle(kit, membercontract.GetMany, sso.GetMany, event.Priority(100))
```

请求事件只有一种处理方式：第一个给出结果的处理者生效。需要汇总多个模块的结果时用数据类收集事件。同一优先级上有多个处理者时启动报警告；`event:list` 显示每个请求事件当前生效的处理者。`aula.Request` 基于 `runa/event` 实现，载荷中带结果位。

```go
// shop listens to a notification from member
kit.Events().On("member.points.changed", func(ctx context.Context, e *event.EventOf[membercontract.PointsChanged]) error {
    return svc.SyncLevel(ctx, e.Payload.MemberID)
})

// a source module contributes a vector driver
kit.Events().On("ai.vector.drivers", func(ctx context.Context, e *event.EventOf[*vector.Drivers]) error {
    e.Payload.Add(vector.Driver{Name: "milvus", Label: "Milvus", New: milvus.New})
    return nil
})
```

跨插件：

- 插件在握手时上报自己监听的事件；宿主为每个监听器在 runa 事件注册表中登记一个 JSON 监听器，插件卸载时移除。
- 同步事件：宿主经 gRPC broker 调用插件监听器，载荷以 JSON 往返；数据类收集事件中插件登记的条目合并回发出方的收集器；请求事件由插件处理时，结果返回给发出方。
- 插件发出事件时，载荷以 JSON 交给宿主，宿主按本地监听器的类型反序列化后分发。
- 异步事件走 runa 的任务队列，由插件进程消费；需要外部队列驱动（§6.1）。
- 插件监听器超时按出错处理，再按上表中该类事件的规则处理。

### 4.7 请求上下文与数据库扩展

| 机制 | 内容 | 用例 |
| --- | --- | --- |
| 请求上下文 | 基于 runa 的 `scope`（每个请求一份键值）。core 负责把其中可序列化的键（用户、语言、链路 ID，以及模块声明要传递的键）随请求传给插件，写入事件 Meta 与队列消息，并在插件与队列消费端恢复 | 语言、链路追踪 |
| `db.extensions` 收集事件 | core 打开数据库前发出，模块登记 Oro 扩展。条目是"扩展名 + 可序列化的配置"，只能引用 Oro 自带的扩展（audit、softdelete、translation 等）；pluginsdk 在插件进程中按同样的名称与配置套用 | 审计字段、软删除、多语言字段 |

需要自定义代码的 Oro 扩展只能由源码模块在自己的进程内使用，不通过 `db.extensions` 传给插件。

多租户、多面板、按连接安装不在本方案范围内，立项时另行设计。现在只保留一条不增加成本的约定，方便以后加入：

- **全局模型**：不属于任何租户的数据（插件列表、模块版本记录等）在 `Define` 中写 `s.NoTenant()`。

## 5. Tool 注册

```go
kit.Tools().Register(tool.Define[RefundInput, RefundResult]{
    Name:        "shop.order.refund",
    Description: "Refund a paid order",
    Permission:  orders.Permission("refund"),
    Risk:        tool.Write, // needs user approval before running
    Handler:     svc.Refund,
})
```

- handler 调用和 API 同一个 service。
- Agent 只看到当前用户有权限的工具；`write` / `destructive` 先在 Lumi 助手里发审批卡片。用户把助手的审批模式切到"自动"时，`write` 工具不再询问，`destructive` 仍然逐个审批。
- 每次调用写审计日志（runa 的 `audit`）。
- 工具结果可以带一份 Lumi Spec，助手直接渲染成卡片或表格。
- 工具逐个显式登记；`crudtool.Tools(resource, crud.List, crud.Get)` 可按需批量登记 CRUD 工具。它放在单独的 `runa/ai/tool/crudtool` 模块里，`runa/crud` 本身不依赖工具注册表。
- 已有请求事件的能力不用重复写一遍：`aula.ToolFromRequest(contract.OrderCountByMember, tool.Describe("..."), tool.Permission(...))` 直接把请求事件登记为工具，输入输出类型取自请求定义，风险等级默认 `read`。这个函数在 aula 里（请求事件是 aula 的概念，runa 不知道）。

### 5.1 MCP Server

同一注册表通过 `runa/ai/mcp` 暴露成 MCP Server，规则：

- **身份**：MCP 令牌在 ai 模块的后台创建，每个令牌绑定一个管理员；可见的工具按该管理员的权限过滤，审计日志记在该管理员名下。
- **风险等级**：令牌默认只暴露 `read` 工具；创建令牌时可勾选开放 `write`，调用时不经过 Lumi 审批卡片，由 MCP 客户端自己的确认机制把关，工具带 MCP 的 `destructiveHint` / `readOnlyHint` 标注。`destructive` 工具不通过 MCP 暴露。
- 令牌可随时吊销，可设过期时间。

作为 MCP Client 调用外部 MCP 服务后续再加。

## 6. 插件加载

基于 hashicorp/go-plugin。宿主是通用加载器，不预先知道有哪些插件。

启动时：

1. 扫描 `plugins/` 目录与数据库中的已启用列表；
2. 校验每个插件的签名与校验和；
3. 用 go-plugin 启动进程并握手（协议版本、兼容的 aula 版本）；
4. 插件上报路由、菜单、权限、页面 JSON、扩展组件、工具、监听与处理的事件；
5. 宿主写入各注册表：路由代理、菜单、权限、事件订阅、工具。

所有注册表支持运行时增删：后台上传插件后即启动并注册，卸载时注销后停止进程，主程序不重启。

运行时通信：

| 内容 | 方式 |
| --- | --- |
| HTTP 路由 | 插件监听本地 Unix socket（Windows 用本机端口），宿主反向代理；上传、下载、SSE 与源码模块一致 |
| 登录用户与权限 | 宿主鉴权后随请求传给插件 |
| 宿主服务（配置、存储、日志、工具、权限查询）与事件 | go-plugin 的 gRPC broker 双向调用，参数为 JSON |
| 数据库 | 宿主下发连接信息，插件用 Oro 连接 |
| 崩溃 | 插件进程退出不影响主程序，宿主可重新拉起 |

插件清单（`plugin.yaml`）由 `aula plugin build` 根据 `module.go` 生成，随二进制分发，供安装前检查名称、版本、兼容范围、平台与签名；作者不手写。

### 6.1 插件的能力范围与部署要求

插件可以做：

- 注册 HTTP 路由、菜单、权限、页面 JSON、前端扩展组件、语言包；
- 注册 AI 工具；
- 监听通知事件、往数据类收集事件登记条目、处理和发出请求事件；
- 用 Oro 定义并读写自己的数据表，带 seed 与升级函数；
- 通过宿主服务使用配置、存储、日志、缓存、权限查询。

插件不能做：

- 登记驱动类收集事件的条目（模型协议、向量库、存储驱动、解析器）；
- 使用需要自定义代码的 Oro 扩展；
- 与其他模块共用一个数据库事务。

部署要求（后台启用插件功能时检查，不满足则不允许安装插件并说明原因）：

| 要求 | 原因 |
| --- | --- |
| 数据库为 MySQL 或 PostgreSQL | 每个插件是独立进程、各自连接数据库；SQLite 多进程同时写会互相锁住 |
| 队列使用外部驱动（如 Redis）才能用异步事件 | runa 的 `memory` 队列在进程内，插件进程消费不到；未配置时插件的 `Queue` 监听器注册失败并提示 |
| 数据库连接数留有余量 | 每个插件有自己的连接池；宿主下发连接信息时给插件设较小的连接池上限，可在配置中调整 |

安全边界：

- 插件拿到的是完整的数据库连接，"只操作自己的表"是约定，数据库层面不强制。安装插件等于信任它的代码。
- 签名的信任根：项目在配置中登记信任的公钥（团队或第三方作者）。当前内置市场索引提供官方源码模块；可下载插件及官方市场公钥随市场分发版本发布，不伪造或内置临时团队私钥。未签名或签名不受信任的插件默认拒绝，开发模式下可通过配置允许。

## 7. 实施顺序

1. runa 与 oro 的前置改动（§1.1）。
2. aula core：模块系统、Kit、事件（通知、收集、请求）、注册表、前端出口、安装的三个状态、表结构同步与升级函数、`db:sync`、`aula gen module`。
3. aula-modules：system、install。
4. aula-starter：预装官方模块 + 示例模块，跑通"clone → 安装 → 登录 → 管理"。
5. runa/ai：模型注册表与协议驱动、工具注册表、Agent、UI 消息流输出（§2.4）、Oro 会话存储、向量库 `database` 驱动、rag。
6. aula-modules：ai（后台助手、工具审批、MCP Server）、knowledge。
7. 模块命令与市场索引：`aula module add / remove / eject`。
8. 插件：`aula plugin build`、go-plugin 加载、路由代理、事件跨进程、签名、运行时安装卸载、后台插件市场。

第 2 步里 `kit.Tools()` 需要 `runa/ai/tool`，这一个模块随第 2 步先做，runa/ai 的其余部分在第 5 步。

Lumi 一侧不需要前置改动：预构建基座、`config.json`、按 manifest 加载菜单与页面、`modules` 扩展、助手的审批与 Spec 渲染都已具备（已对照 `@duxweb/lumi-admin` 0.1.0 源码）。

## 8. 目录架构

### 8.1 runa/ai

```text
runa/ai/
├── go.mod                 # depends on eino
├── registry.go            # model registry: build models from config
├── usage.go               # usage accounting
├── model/                 # one module per protocol driver, wrapping eino-ext
│   ├── openai/
│   ├── claude/
│   └── gemini/
├── tool/                  # tool registry: schema, permission, risk (own go.mod, no eino)
│   └── crudtool/          # batch-register CRUD tools from a crud resource
├── agent/                 # Eino ADK runner with approval and audit hooks
├── uistream/              # AI SDK UI message stream output, Eino message -> UI message
├── session/
│   ├── session.go
│   └── orostore/
├── vector/
│   ├── vector.go
│   └── database/          # pgvector / BLOB
├── rag/
│   └── parser/            # text/Markdown, PDF, Office, OCR
└── mcp/                   # MCP server
```

### 8.2 aula

```text
aula/
├── go.mod
├── aula.go                # aula.New
├── core/
│   ├── module.go          # Module: Name, Depends, Pluggable, Register, Boot; adapter to runa Module
│   ├── kit/               # Kit and its backends: in-process and gRPC
│   ├── events.go          # kit.Events, aula.Request / aula.Handle
│   ├── registry/          # menus, menu overrides, settings, dicts, assets
│   ├── frontend/          # Lumi output: index.html, config, manifest, assets, embedded base
│   ├── plugin/            # loader: scan, verify, launch, register, proxy
│   └── setup/             # install flow, uninstalled state, db sync, seeds, upgrades, lock
├── cmd/aula/              # standalone tool: gen module, module add/remove/eject, plugin build
└── docs/
```

### 8.3 aula-modules

```text
aula-modules/
├── system/        # go.mod: github.com/duxweb/aula-modules/system
├── install/
├── ai/
├── knowledge/
└── README.md
```

每个模块（官方模块、`app/*`、第三方模块）统一：

```text
<module>/
├── module.go     # Name / Depends / Pluggable / Register / Boot
├── assets.go     # go:embed pages, locales (and ext when present)
├── contract/     # the only package other modules may import
├── internal/
│   ├── model/    # Oro models
│   ├── service/  # shared by API and tools
│   ├── api/
│   │   ├── admin/
│   │   └── web/  # optional
│   ├── tool/
│   └── listener/
├── seed/         # initial data, run once on install
├── upgrade/      # per-version upgrade functions
├── pages/        # Lumi page JSON (embed)
├── ext/          # optional Lumi custom components (plain ES modules)
└── locales/
```

### 8.4 aula-starter

```text
aula-starter/
├── main.go            # aula.New + modules.gen.go + app modules; plugins load at runtime
├── modules.gen.go     # market modules (written by aula module add/remove)
├── go.mod             # runa, oro, aula, preinstalled aula-modules
├── config/
│   ├── app.toml
│   ├── database.toml  # written by the install wizard
│   └── ai.toml
├── app/               # source modules
│   └── example/
├── plugins/           # plugin binaries
├── storage/           # uploads, SQLite, logs
├── public/            # optional overrides for Lumi config, theme, static files
├── Dockerfile
└── README.md
```
