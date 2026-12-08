<p align="center">
  <img src="assets/readme/hero-zh.svg" alt="Aula — 基于 Runa、Oro 与 Lumi 的单二进制模块化 Go 管理平台" width="100%" />
</p>

<p align="center">
  <a href="./README.md">English</a> · <strong>简体中文</strong> ·
  <a href="./benchmarks/framework-bench/README.md">性能基准</a> ·
  <a href="./docs/modules.md">开发指南</a> ·
  <a href="./LICENSE">MIT 协议</a>
</p>

---

## 实测对比：跨语言全栈框架基准测试

以下数据在 **Apple M4 Pro（14 核 / 64 GB RAM，macOS arm64）** 本机静默环境下，使用 `oha 1.17.0` 针对同一份 1,000 行 SQLite WAL 数据库（`journal_mode=WAL; synchronous=NORMAL; busy_timeout=5000`）连续运行 3 轮取中位数，完整脚本可一键复现。

<p align="center">
  <img src="assets/readme/benchmark-chart.svg" alt="跨框架分页查询吞吐对比图：Aula 达到 47,624 RPS" width="100%" />
</p>

| 框架 | 运行时 | `GET /api/ping` RPS | `GET /api/items` RPS（P99） | `POST /api/items` RPS（P99） | 常驻内存 (MB) | 错误数 |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| **Aula (Go + Oro)** | Go 1.27.4 | 95,849 | **47,624**（1.78 ms） | 19,261（**3.31 ms**） | 48.8 | 0 |
| **Goravel** | Go 1.27.4 | **136,153** | 46,817（**1.66 ms**） | **22,065**（3.53 ms） | 45.8 | 2 |
| **Laravel for Go** | Go 1.27.4 | 107,809 | 26,516（2.76 ms） | 21,909（3.96 ms） | 42.0 | 0 |
| **Gin** | Go 1.27.4 | 95,245 | 22,528（6.14 ms） | 20,068（4.07 ms） | 59.5 | 0 |
| **Axum** | Rust 1.100 | 105,609 | 42,089（5.49 ms） | 7,371（39.27 ms） | **10.5** | 0 |
| **Loco.rs** | Rust 1.100 | 103,541 | 42,420（4.90 ms） | 6,610（39.27 ms） | 18.8 | 0 |
| **Laravel for Rust** | Rust 1.100 | 81,602 | 28,092（11.70 ms） | 5,455（44.35 ms） | 34.3 | 0 |
| **Webman** | PHP 8.4（8 进程） | 90,312 | 23,465（35.67 ms） | 11,895（20.53 ms） | 147.5 | 0 |
| **Laravel PHP** | PHP 8.4 FPM+Nginx | 5,965 | 3,402（18.49 ms） | 2,087（32.93 ms） | 317.0 | 0 |

> 完整测试方法、精确框架版本、冷启动耗时、Aula 内部 Go 微基准与一键复现脚本见 [`benchmarks/framework-bench/README.md`](./benchmarks/framework-bench/README.md)。

### 并发压力与长稳泄漏测试（MySQL 8.4）

在携带 Bearer 鉴权、RBAC 权限校验、`aula.Cache` singleflight 与 64 连接 **MySQL 8.4.13** 连接池的真实全栈链路上，完成 `c = 16 → 1024` 阶梯并发、70/20/10 混合读写、60 秒长稳采样与 `go test -race` 验证：

<p align="center">
  <img src="assets/readme/stress-ladder.svg" alt="Aula 在 MySQL 8.4 与 aula.Cache 下的 16 到 1024 阶梯并发吞吐与延迟图" width="100%" />
</p>

- **带鉴权缓存看板（`aula.Cache` Singleflight）**：`c = 512` 峰值 **138,394 RPS**（P99 `10.35 ms`，**0 错误**），`c = 1024` 仍稳定 **135,218 RPS**（**0 错误**）。
- **MySQL 8.4 分页查询**：`c = 16 → 512` 全程 **0 错误**，最高 **25,395 RPS**（P99 `61.49 ms`）。
- **60 秒混合读写长稳（`c = 128`）**：累计 **227,877 次请求、0 错误**；停止压测冷却 5 秒 + GC 后，Goroutine 干净回落至 `70`、`HeapInuse` 回落至 `15.35 MB`、RSS 全程稳定在 `159.25 MB`、`DB InUse` 归零（零泄漏）。
- **核心 Go `-benchmem` 微基准**：`MenuTrail`（1,024 节点）**99.6 ns / 312 B / 4 allocs** · `LocaleHTTP 304`（4,096 词条）**2,548 ns / 3,068 B / 32 allocs** · `AdminReadCycle` **241.7 µs**。
- 完整性能对比、`-benchmem` 与 4 阶段压测指南见 [`docs/performance.md`](./docs/performance.md) · [`benchmarks/stress-bench/README.md`](./benchmarks/stress-bench/README.md)。

---

## Aula 是什么

*Aula* 源自拉丁语，意为「议事之厅」。它将 DuxWeb 生态的 Go 后端与 React 管理端整合成一个**单二进制可部署**的模块化后台产品平台：

- **零前端构建部署**：内嵌预构建的 [Lumi](https://github.com/duxweb/lumi) JSON 驱动管理端基础包（`base/`，4.8 MB），同时也支持自定义项目前端或 CDN 托管。
- **开箱即用的模块体系**：提供按依赖排序的 Go 模块生命周期、递归菜单、显式页面与路由 RBAC 鉴权、模块静态资源、OpenAPI 3.1 与签名 gRPC 进程插件。
- **面向 AI 时代设计**：内置 MCP 工具目录、审批流与 AI 界面桥接能力，让智能体在权限边界内安全检查并操作管理后台页面。

## 架构总览

<p align="center">
  <img src="assets/readme/architecture.svg" alt="Aula 架构图：连接 Lumi JSON 管理端、基于 Runa 的 Aula 核心与 Oro ORM" width="100%" />
</p>

## 快速开始

环境要求：**Go 1.27+**。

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
	app := aula.New().Module(HelloModule{})
	if err := app.Run(context.Background()); err != nil {
		log.Fatal(err)
	}
}
```

直接启动：

```bash
go run . serve
```

## DuxWeb 生态矩阵

| 项目 | 定位 | 仓库 |
| --- | --- | --- |
| **Runa** | 微内核 Go Web 框架 | [duxweb/runa](https://github.com/duxweb/runa) |
| **Oro** | 类型安全 Go ORM（双层结构隔离） | [duxweb/oro](https://github.com/duxweb/oro) |
| **Lumi** | JSON 驱动的 React UI 与管理端框架 | [duxweb/lumi](https://github.com/duxweb/lumi) |
| **Aula** | 单二进制模块化后台平台 | `github.com/duxweb/aula` |
| **Aula Modules** | 官方 `system` / `install` / `ai` / `knowledge` / `data` / `extensions` 模块 | `github.com/duxweb/aula-modules` |

## 开发文档

- [性能基准、`-benchmem` 与并发压测指南](./docs/performance.md)
- [模块、权限与命令](./docs/modules.md)
- [管理端 JSON 页面与自定义 JS 扩展](./docs/admin-pages.md)
- [前端基础包构建与路径](./docs/frontend.md)
- [签名进程插件与插件市场](./docs/plugins.md)
- [AI、知识库与 MCP 集成](./docs/ai.md)
- [存储驱动与上传策略](./docs/storage.md)
- [首页与 HTTP 响应约定](./docs/http.md)
- [安装引导与数据库准备](./docs/installation.md)
- [开发依赖与本地验证](./docs/development.md)

### AI Agent Skills

一键安装完整的 Aula 全栈 Skills 链路（`aula`、`aula-ui`、`lumi`、`oro`、`runa`）：

```sh
npx skills add duxweb/aula
```

JSON 页面与 Manifest 校验工具：`npx -y @duxweb/lumi-check <page.json> --kind spec --json`。

## 开源协议

MIT
