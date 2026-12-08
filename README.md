<p align="center">
  <img src="assets/readme/hero.svg" alt="Aula — Single-binary modular Go admin and application platform built on Runa, Oro, and Lumi" width="100%" />
</p>

<p align="center">
  <strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a> ·
  <a href="./benchmarks/framework-bench/README.md">Benchmarks</a> ·
  <a href="./docs/modules.md">Guides</a> ·
  <a href="./LICENSE">MIT License</a>
</p>

---

## Proof: Cross-Framework Benchmarks

Measured on **Apple M4 Pro (14-core, 64 GB RAM, macOS arm64)** with `oha 1.17.0` against an identical 1,000-row SQLite WAL database (`PRAGMA journal_mode=WAL; synchronous=NORMAL; busy_timeout=5000`), 3-round medians per scenario, zero mocked results.

<p align="center">
  <img src="assets/readme/benchmark-chart.svg" alt="Cross-framework paginated database read throughput comparison showing Aula at 47,624 RPS" width="100%" />
</p>

| Framework | Runtime | `GET /api/ping` RPS | `GET /api/items` RPS (P99) | `POST /api/items` RPS (P99) | RSS (MB) | Errors |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| **Aula (Go + Oro)** | Go 1.27.4 | 95,849 | **47,624** (1.78 ms) | 19,261 (**3.31 ms**) | 48.8 | 0 |
| **Goravel** | Go 1.27.4 | **136,153** | 46,817 (**1.66 ms**) | **22,065** (3.53 ms) | 45.8 | 2 |
| **Laravel for Go** | Go 1.27.4 | 107,809 | 26,516 (2.76 ms) | 21,909 (3.96 ms) | 42.0 | 0 |
| **Gin** | Go 1.27.4 | 95,245 | 22,528 (6.14 ms) | 20,068 (4.07 ms) | 59.5 | 0 |
| **Axum** | Rust 1.100 | 105,609 | 42,089 (5.49 ms) | 7,371 (39.27 ms) | **10.5** | 0 |
| **Loco.rs** | Rust 1.100 | 103,541 | 42,420 (4.90 ms) | 6,610 (39.27 ms) | 18.8 | 0 |
| **Laravel for Rust** | Rust 1.100 | 81,602 | 28,092 (11.70 ms) | 5,455 (44.35 ms) | 34.3 | 0 |
| **Webman** | PHP 8.4 (8w) | 90,312 | 23,465 (35.67 ms) | 11,895 (20.53 ms) | 147.5 | 0 |
| **Laravel PHP** | PHP 8.4 FPM+Nginx | 5,965 | 3,402 (18.49 ms) | 2,087 (32.93 ms) | 317.0 | 0 |

> Full methodology, exact framework versions, cold-start times, internal Go micro-benchmarks, and one-command local reproduction live in [`benchmarks/framework-bench/README.md`](./benchmarks/framework-bench/README.md).

### Concurrency Stress & Soak Stability (MySQL 8.4)

Tested with Bearer auth, RBAC checks, `aula.Cache` singleflight, and a 64-connection **MySQL 8.4.13** pool across `c = 16 → 1024`, mixed 70/20/10 read/write load, 60s soak sampling, and `go test -race`:

<p align="center">
  <img src="assets/readme/stress-ladder.svg" alt="Aula concurrency ladder throughput chart from 16 to 1024 concurrent connections on MySQL 8.4 and aula.Cache" width="100%" />
</p>

- **Cached RBAC Dashboard**: peaks at **138,394 RPS** (`c = 512`, P99 `10.35 ms`, **0 errors**), holding **135,218 RPS** at `c = 1024` (**0 errors**).
- **MySQL 8.4 Paginated Read**: sustains **25,395 RPS** at `c = 512` (P99 `61.49 ms`, **0 errors**).
- **60s Mixed R/W Soak (`c = 128`)**: **227,877 requests**, **0 errors**; after 5s cooldown + GC, Goroutines returned cleanly to `70`, `HeapInuse` to `15.35 MB`, `RSS` stayed flat at `159.25 MB`, and `DB InUse` returned to `0` (zero leaks).
- **Core Go `-benchmem`**: `MenuTrail` (1,024 nodes) **99.6 ns / 312 B / 4 allocs** · `LocaleHTTP 304` (4,096 keys) **2,548 ns / 3,068 B / 32 allocs** · `AdminReadCycle` **241.7 µs**.
- Full performance, `-benchmem`, and 4-phase stress reports: [`docs/performance.md`](./docs/performance.md) · [`benchmarks/stress-bench/README.md`](./benchmarks/stress-bench/README.md).

---

## What Aula Is

*Aula* is Latin for the hall where affairs are governed. It combines the DuxWeb Go & React stack into one production-ready modular admin platform that ships as a **single binary**:

- **Zero frontend build required**: embeds the prebuilt [Lumi](https://github.com/duxweb/lumi) JSON-driven admin shell (`base/`, 4.8 MB) while still supporting custom project builds or CDN hosting.
- **Modular from day one**: register Go business modules with dependency ordering, recursive menus, explicit page & route RBAC, module-scoped assets, OpenAPI 3.1, and signed gRPC process plugins.
- **Built for AI workflows**: ships native MCP tool catalogs, approval workflows, and an AI UI bridge so assistants can inspect and operate admin pages safely under RBAC.

## Architecture

<p align="center">
  <img src="assets/readme/architecture.svg" alt="Aula architecture connecting Lumi JSON Admin UI, Aula core on Runa, and Oro ORM" width="100%" />
</p>

## Quick Start

Requires **Go 1.27+**.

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

Run it directly:

```bash
go run . serve
```

## The DuxWeb Family

| Project | Role | Repository |
| --- | --- | --- |
| **Runa** | Micro-kernel Go web framework | [duxweb/runa](https://github.com/duxweb/runa) |
| **Oro** | Typed Go ORM with structural isolation | [duxweb/oro](https://github.com/duxweb/oro) |
| **Lumi** | JSON-driven React UI & Admin framework | [duxweb/lumi](https://github.com/duxweb/lumi) |
| **Aula** | Single-binary modular admin platform | `github.com/duxweb/aula` |
| **Aula Modules** | Official `system`, `install`, `ai`, `knowledge`, `data`, `extensions` modules | `github.com/duxweb/aula-modules` |

## Documentation

- [Performance, benchmarks & stress guide](./docs/performance.md)
- [Modules, permissions, and commands](./docs/modules.md)
- [Admin JSON pages & custom JS extensions](./docs/admin-pages.md)
- [Frontend base builds and paths](./docs/frontend.md)
- [Signed process plugins and market](./docs/plugins.md)
- [AI, knowledge, and MCP integration](./docs/ai.md)
- [Storage drivers and uploads](./docs/storage.md)
- [Homepage and HTTP responses](./docs/http.md)
- [Installation and database setup](./docs/installation.md)
- [Development dependencies & verification](./docs/development.md)

### AI Agent Skills

Install the complete Aula full-stack skills chain (`aula`, `aula-ui`, `lumi`, `oro`, `runa`) in one command:

```sh
npx skills add duxweb/aula
```

Validate Lumi JSON pages and manifests from the CLI with `npx -y @duxweb/lumi-check <page.json> --kind spec --json`.

## License

MIT
