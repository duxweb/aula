<p align="center">
  <a href="https://duxweb.github.io/aula/zh-cn/">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="assets/brand/logo-dark.svg" />
      <source media="(prefers-color-scheme: light)" srcset="assets/brand/logo-brand.svg" />
      <img src="assets/brand/logo-brand.svg" alt="Aula" width="72" height="72" />
    </picture>
  </a>
</p>

<h1 align="center">Aula</h1>

<p align="center">
  <strong>AI 驱动的单二进制 Go 后台开发框架</strong><br />
  基于 <strong>Runa</strong>（微内核）、<strong>Oro</strong>（泛型 ORM）与 <strong>Lumi</strong>（免编译 JSON UI）构建
</p>

<p align="center">
  <a href="https://duxweb.github.io/aula/zh-cn/">中文文档</a> ·
  <a href="https://duxweb.github.io/aula/">Docs</a> ·
  <a href="https://duxweb.github.io/lumi/demo/">在线演示</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#ai-帮你开发官方-skills">AI Skills</a> ·
  <a href="https://duxweb.github.io/aula/zh-cn/performance/">性能基准</a> ·
  <a href="./LICENSE">MIT 协议</a>
</p>

<p align="center">
  <a href="./README.md">English</a> | <strong>简体中文</strong>
</p>

<p align="center">
  <a href="https://github.com/duxweb/aula/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/duxweb/aula/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/duxweb/aula/actions/workflows/pages.yml"><img alt="Docs" src="https://github.com/duxweb/aula/actions/workflows/pages.yml/badge.svg"></a>
  <a href="https://pkg.go.dev/github.com/duxweb/aula"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/duxweb/aula.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MIT-black.svg"></a>
  <img alt="Go" src="https://img.shields.io/badge/go-1.27+-00ADD8.svg">
</p>

---

## 界面预览

<p align="center">
  <img src="assets/readme/preview-dashboard-zh.png" alt="Aula 管理后台 — 暗色零构建仪表盘浏览器预览" width="100%" />
</p>

<table>
  <tr>
    <td width="50%">
      <img src="assets/readme/preview-ai-agent-zh.png" alt="Aula 内置 RBAC AI Agent 助手工作台" width="100%" />
      <p align="center"><sub><strong>后台原生 AI 助手</strong> — 表格行级一键引用、RBAC 权限管控与高危审批流</sub></p>
    </td>
    <td width="50%">
      <img src="assets/readme/preview-light-zh.png" alt="Aula 克制亮色主题仪表盘" width="100%" />
      <p align="center"><sub><strong>亮暗双色极简主题</strong> — 内嵌 143 个强契约免编译组件</sub></p>
    </td>
  </tr>
</table>

<p align="center">
  无需部署，直接在浏览器体验真实后台：<a href="https://duxweb.github.io/lumi/demo/"><strong>在线交互演示 →</strong></a>
</p>

---

## 核心优势

*Aula* 源自拉丁语「议事之厅」，是一套 **AI 驱动的 Go 后台开发框架**，以**单二进制**即可完整交付：

1. **开箱即用 · 全栈整合** — 集成标准化管理后台与高性能 **[Runa](https://github.com/duxweb/runa)** Go 微内核、**[Oro](https://github.com/duxweb/oro)** 泛型 ORM 以及免编译 **[Lumi](https://github.com/duxweb/lumi)** React 管理端（`4.8 MB`），无需前端构建链即可直接运行。
2. **现代化 AI Agent 后台** — AI Agent 深度融合在管理后台中，内置受 RBAC 权限管控的 MCP 工具目录、UI 桥接与敏感操作审批流——后台的查询、筛选、表单与运维**全部都可以让 AI 帮你安全操作**。
3. **路由即文档 · 全自动化** — 写好 Go 路由（`kit.Admin()` / `kit.API()`）即自动生成管理端与对外 API 两套 OpenAPI 3.1 交互文档（`/api/admin/docs`、`/api/docs`），并自动驱动后台 RBAC 权限树与对外 API 路由授权树（`kit.APIRoutes()`）。
4. **JSON 写页面 · 无需编译** — 基于 Lumi **143 个原生组件与 24 个动作引擎**的标准化 Schema 声明式编排页面，免前端编译构建，AI 生成界面统一不漂移并大幅节省开发 Token；复杂交互可按需扩展自定义 JS。
5. **高内聚模块化架构** — 按依赖拓扑排序的 Go 业务模块体系，自包含路由、菜单、RBAC 权限、多语言、静态资源、通用多域统计（`kit.Stats()`）与 Ed25519 签名进程插件。
6. **AI 帮你开发 · 官方 Skills 全链路** — 一键安装 `npx skills add duxweb/aula`，把全栈开发规范、143 个组件目录与 `lumi-check` 校验直接装进 AI 编程助手，让 AI 从建表、写接口到画 JSON 页面一次写对。

---

## 快速开始

环境要求：**Go 1.27+**，无需 Node.js 前端构建环境。

### 方式一：直接启动官方完整后台脚手架（推荐）

```bash
git clone https://github.com/duxweb/aula-starter.git && cd aula-starter
go run .
```

浏览器访问 `http://localhost:8080/install`（或 `/admin`）完成可视化数据库与管理员初始化后，即可体验 `/admin` 后台、`/api/admin/docs` 自动接口文档与内置 AI 助手。

### 方式二：在任意 Go 项目中引入 Aula

```bash
go get github.com/duxweb/aula
```

```go
package main

import (
	"context"
	"log"

	"github.com/duxweb/aula"
	"github.com/duxweb/runa/route"
)

type HelloModule struct{}

func (HelloModule) Name() string { return "hello" }

func (HelloModule) Register(_ context.Context, kit *aula.Kit) error {
	kit.Web().Get("/api/hello", func(c *route.Context) error {
		return c.JSON(map[string]any{"ok": true, "message": "Hello from Aula"})
	})
	return nil
}

func main() {
	app := aula.New().HTTPServer(":8080").Module(HelloModule{})
	if err := app.Run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
```

---

### 测试数据目录

`go test` 下，`aula.New()` 默认给每个应用使用独立的临时数据目录，不改变配置和静态资源路径。手动调用 `Freeze` 后，请用 `t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })` 在测试结束时关闭应用并清理临时目录。显式传入的 `runa.DataPath(...)` 仍由调用方管理。直接用 `runa.New(...)` 写测试时，可传入 `runa.DataPath(t.TempDir())`。正常构建仍默认使用 `data/`。

### 单栏导航

在 `FrontendConfig.App` 中设置 `map[string]any{"layout": "single", "subtitle": "运营管理后台"}` 即可启用单栏，Lumi 会记住桌面端的折叠状态。需要固定展开时加入 `"sidebar": map[string]any{"collapsible": false}`。未指定布局时仍使用双栏。

## AI 帮你开发（官方 Skills）

一行命令为 Claude Code / Cursor / Codex / Antigravity 装入完整的 Aula 全栈开发规范（`aula`、`aula-ui`、`lumi`、`oro`、`runa`）：

```sh
npx skills add duxweb/aula
```

使用 CLI 校验 Lumi JSON 页面与 Manifest：

```sh
npx -y @duxweb/lumi-check <page.json> --kind spec --json
```

完整组件清单与 AI 协作流程见 [AI 辅助开发指南](https://duxweb.github.io/aula/zh-cn/advanced/ai-dev/)。

---

## 架构总览

<p align="center">
  <img src="assets/readme/architecture.svg" alt="Aula 架构图：连接 Lumi JSON 管理端、基于 Runa 的 Aula 核心与 Oro ORM" width="100%" />
</p>

## DuxWeb 生态矩阵

| 项目 | 定位 | 仓库 |
| --- | --- | --- |
| **Runa** | 微内核 Go Web 框架 | [duxweb/runa](https://github.com/duxweb/runa) |
| **Oro** | 类型安全 Go ORM（双层结构隔离） | [duxweb/oro](https://github.com/duxweb/oro) |
| **Lumi** | JSON 驱动的 React UI 与管理端框架 | [duxweb/lumi](https://github.com/duxweb/lumi) |
| **Aula** | 单二进制 AI 原生模块化后台平台 | `github.com/duxweb/aula` |
| **Aula Modules** | 官方 `system` / `install` / `ai` / `knowledge` / `data` / `extensions` 模块 | [duxweb/aula-modules](https://github.com/duxweb/aula-modules) |
| **Aula Starter** | 开箱即用的官方启动脚手架 | [duxweb/aula-starter](https://github.com/duxweb/aula-starter) |

## 开发文档

完整双语文档站（基于 `@duxweb/vela`）：**[duxweb.github.io/aula/zh-cn/](https://duxweb.github.io/aula/zh-cn/)** · **[English Docs](https://duxweb.github.io/aula/)**。

- [快速开始](https://duxweb.github.io/aula/zh-cn/guide/quick-start/) · [首个 CRUD 模块](https://duxweb.github.io/aula/zh-cn/guide/first-module/) · [安装与部署](https://duxweb.github.io/aula/zh-cn/guide/deployment/)
- [模块与生命周期](https://duxweb.github.io/aula/zh-cn/backend/modules/) · [数据模型与 ORM](https://duxweb.github.io/aula/zh-cn/backend/database/) · [后台接口与 CRUD](https://duxweb.github.io/aula/zh-cn/backend/admin-api/)
- [权限与数据范围](https://duxweb.github.io/aula/zh-cn/backend/rbac-scope/) · [菜单、字典与看板](https://duxweb.github.io/aula/zh-cn/backend/admin-meta/) · [事件、任务与存储](https://duxweb.github.io/aula/zh-cn/backend/infra/)
- [JSON 页面开发](https://duxweb.github.io/aula/zh-cn/ui/json-pages/) · [常用页面范式](https://duxweb.github.io/aula/zh-cn/ui/patterns/) · [JS 扩展与前端包](https://duxweb.github.io/aula/zh-cn/ui/js-extensions/)
- [对外 API 与统计](https://duxweb.github.io/aula/zh-cn/advanced/api-stats/) · [签名插件开发](https://duxweb.github.io/aula/zh-cn/advanced/plugins/) · [AI 辅助开发](https://duxweb.github.io/aula/zh-cn/advanced/ai-dev/) · [后台 AI 与 MCP](https://duxweb.github.io/aula/zh-cn/advanced/ai-agent/)
- [CLI 与测试验证](https://duxweb.github.io/aula/zh-cn/reference/cli-testing/) · [官方模块目录](https://duxweb.github.io/aula/zh-cn/reference/modules/) · [性能基准](https://duxweb.github.io/aula/zh-cn/performance/)

## 性能基准与长稳验证

依托 Runa + Oro 高性能底座，Aula 在 9 框架同口径公平基准中实现 **139,594 RPS** 纯 HTTP JSON（P99 `1.04 ms`，Go 框架第 1）与 **54,446 RPS** 数据库分页读（P99 `1.61 ms`、常驻内存 `47.2 MB`、0 错误），在 MySQL 8.4 带鉴权缓存看板下达到 **138,394 RPS**，并通过 60 秒混合读写长稳零泄漏验证。

- 完整 9 框架横向对比、MySQL 8.4 阶梯压测与 `-benchmem` 数据见 **[性能基准指南](https://duxweb.github.io/aula/zh-cn/performance/)** · [`benchmarks/framework-bench/README.md`](./benchmarks/framework-bench/README.md) · [`benchmarks/stress-bench/README.md`](./benchmarks/stress-bench/README.md)。

## 开源协议

MIT
