<p align="center">
  <a href="https://duxweb.github.io/aula/">
    <picture>
      <source media="(prefers-color-scheme: dark)" srcset="assets/brand/logo-dark.svg" />
      <source media="(prefers-color-scheme: light)" srcset="assets/brand/logo-brand.svg" />
      <img src="assets/brand/logo-brand.svg" alt="Aula" width="72" height="72" />
    </picture>
  </a>
</p>

<h1 align="center">Aula</h1>

<p align="center">
  <strong>AI-Driven Single-Binary Go Admin Framework</strong><br />
  Built on <strong>Runa</strong> (Microkernel), <strong>Oro</strong> (Generic ORM), and <strong>Lumi</strong> (Zero-Build JSON UI)
</p>

<p align="center">
  <a href="https://duxweb.github.io/aula/">Docs</a> ·
  <a href="https://duxweb.github.io/aula/zh-cn/">中文文档</a> ·
  <a href="https://duxweb.github.io/lumi/demo/">Live Demo</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#ai-agent-skills">AI Skills</a> ·
  <a href="https://duxweb.github.io/aula/performance/">Benchmarks</a> ·
  <a href="./LICENSE">MIT License</a>
</p>

<p align="center">
  <strong>English</strong> | <a href="./README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/duxweb/aula/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/duxweb/aula/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/duxweb/aula/actions/workflows/pages.yml"><img alt="Docs" src="https://github.com/duxweb/aula/actions/workflows/pages.yml/badge.svg"></a>
  <a href="https://pkg.go.dev/github.com/duxweb/aula"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/duxweb/aula.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-MIT-black.svg"></a>
  <img alt="Go" src="https://img.shields.io/badge/go-1.27+-00ADD8.svg">
</p>

---

## Interface Preview

<p align="center">
  <img src="assets/readme/preview-dashboard-en.png" alt="Aula Admin — Zero-Build Dark Dashboard in macOS Browser" width="100%" />
</p>

<table>
  <tr>
    <td width="50%">
      <img src="assets/readme/preview-ai-agent-en.png" alt="Aula Built-in RBAC AI Agent Workspace" width="100%" />
      <p align="center"><sub><strong>Built-in RBAC AI Agent</strong> — Row quick-quote, scoped tools &amp; approvals</sub></p>
    </td>
    <td width="50%">
      <img src="assets/readme/preview-light-en.png" alt="Aula Monochrome Light Theme" width="100%" />
      <p align="center"><sub><strong>Monochrome Light &amp; Dark Themes</strong> — 143 typed zero-build components</sub></p>
    </td>
  </tr>
</table>

<p align="center">
  Try the interactive admin directly in your browser: <a href="https://duxweb.github.io/lumi/demo/"><strong>Live Demo →</strong></a>
</p>

---

## Why Aula

*Aula* (Latin for the hall where affairs are governed) is an **AI-Driven Go Admin Framework** shipped as a **single binary**:

1. **Out-of-the-Box Full Stack** — Combines a standardized admin workspace with the high-performance **[Runa](https://github.com/duxweb/runa)** Go micro-kernel, **[Oro](https://github.com/duxweb/oro)** generic ORM, and embedded zero-build **[Lumi](https://github.com/duxweb/lumi)** React admin (`4.8 MB`) in one deployable binary.
2. **Modern AI Agent Workspace** — An AI Agent is deeply integrated inside the admin interface with RBAC-scoped MCP tools, a live UI bridge, and approval workflows — so querying, filtering, editing, and daily admin operations can all be delegated to AI safely.
3. **Automated Route-to-Docs & ACLs** — Define Go routes once (`kit.Admin()` / `kit.API()`) to automatically generate OpenAPI 3.1 specs & interactive docs (`/api/admin/docs`, `/api/docs`), admin RBAC permission trees, and visual public API route-tree authorization (`kit.APIRoutes()`).
4. **Zero-Build JSON Pages** — Author pages declaratively against Lumi's standardized schema (**143 native components & 24 actions**) with zero frontend build steps, eliminating AI UI drift and slashing development token cost; drop down to custom JS whenever needed.
5. **Modular & Pluggable Architecture** — Organize features into dependency-ordered Go modules with recursive menus, explicit RBAC, i18n, module assets, unified multi-domain stats (`kit.Stats()`), and Ed25519-signed out-of-process gRPC plugins.
6. **AI Develops Features for You (`npx skills add duxweb/aula`)** — Install the official 5-skill full-stack chain so Claude Code, Cursor, Codex, and Antigravity build Oro models, Aula APIs, and `lumi-check`-validated JSON pages accurately on the first pass.

---

## Quick Start

Requires **Go 1.27+**. Zero Node.js build setup needed.

### Option 1 — Run the Full Starter Admin (Recommended)

```bash
git clone https://github.com/duxweb/aula-starter.git && cd aula-starter
go run .
```

Open `http://localhost:8080/install` (or `/admin`) to complete the visual database & admin setup wizard, then enter `/admin`, `/api/admin/docs`, and the built-in AI Agent.

### Option 2 — Embed Aula in Any Go Project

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

### Test data

Under `go test`, `aula.New()` uses a separate temporary data directory per application without changing the configuration or public paths. After a manual `Freeze`, register `t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })` to release resources and remove that directory. An explicit `runa.DataPath(...)` remains caller-owned. For a native `runa.New(...)` test, use `runa.DataPath(t.TempDir())`. Normal builds keep the default `data/` path.

### Single sidebar

Set `FrontendConfig.App` to `map[string]any{"layout": "single", "subtitle": "Operations"}` for a single navigation column. The embedded Lumi shell remembers the desktop fold state. Add `"sidebar": map[string]any{"collapsible": false}` for an always-expanded desktop menu. The default layout remains dual.

## AI Agent Skills

Equip your AI coding assistant (Claude Code, Cursor, Codex, Antigravity) with the complete Aula full-stack rules (`aula`, `aula-ui`, `lumi`, `oro`, `runa`) in one command:

```sh
npx skills add duxweb/aula
```

Validate Lumi JSON pages and manifests from the CLI:

```sh
npx -y @duxweb/lumi-check <page.json> --kind spec --json
```

See the [AI-Assisted Dev Guide](https://duxweb.github.io/aula/advanced/ai-dev/) for the full 143-component catalog and development workflow.

---

## Architecture

<p align="center">
  <img src="assets/readme/architecture.svg" alt="Aula Architecture connecting Lumi JSON Admin, Runa-powered Aula Core, and Oro ORM" width="100%" />
</p>

## DuxWeb Ecosystem Matrix

| Project | Role | Repository |
| --- | --- | --- |
| **Runa** | Micro-kernel Go web framework | [duxweb/runa](https://github.com/duxweb/runa) |
| **Oro** | Typed Go ORM with structural isolation | [duxweb/oro](https://github.com/duxweb/oro) |
| **Lumi** | JSON-driven React UI & Admin framework | [duxweb/lumi](https://github.com/duxweb/lumi) |
| **Aula** | Single-binary AI-native modular admin platform | `github.com/duxweb/aula` |
| **Aula Modules** | Official `system`, `install`, `ai`, `knowledge`, `data`, `extensions` modules | [duxweb/aula-modules](https://github.com/duxweb/aula-modules) |
| **Aula Starter** | Ready-to-run starter project | [duxweb/aula-starter](https://github.com/duxweb/aula-starter) |

## Documentation

Full bilingual documentation site powered by `@duxweb/vela`: **[duxweb.github.io/aula](https://duxweb.github.io/aula/)** · **[中文文档](https://duxweb.github.io/aula/zh-cn/)**.

- [Quick Start](https://duxweb.github.io/aula/guide/quick-start/) · [First CRUD Module](https://duxweb.github.io/aula/guide/first-module/) · [Install & Deploy](https://duxweb.github.io/aula/guide/deployment/)
- [Modules & Lifecycle](https://duxweb.github.io/aula/backend/modules/) · [Models & ORM](https://duxweb.github.io/aula/backend/database/) · [Admin API & CRUD](https://duxweb.github.io/aula/backend/admin-api/)
- [RBAC & Data Scope](https://duxweb.github.io/aula/backend/rbac-scope/) · [Menus, Dicts & Widgets](https://duxweb.github.io/aula/backend/admin-meta/) · [Events, Jobs & Storage](https://duxweb.github.io/aula/backend/infra/)
- [JSON Pages](https://duxweb.github.io/aula/ui/json-pages/) · [Common UI Patterns](https://duxweb.github.io/aula/ui/patterns/) · [JS Extensions & Base](https://duxweb.github.io/aula/ui/js-extensions/)
- [Open API & Stats](https://duxweb.github.io/aula/advanced/api-stats/) · [Signed Plugins](https://duxweb.github.io/aula/advanced/plugins/) · [AI-Assisted Dev](https://duxweb.github.io/aula/advanced/ai-dev/) · [Built-in AI & MCP](https://duxweb.github.io/aula/advanced/ai-agent/)
- [CLI & Testing](https://duxweb.github.io/aula/reference/cli-testing/) · [Official Modules](https://duxweb.github.io/aula/reference/modules/) · [Performance Benchmarks](https://duxweb.github.io/aula/performance/)

## Performance & Stress Verification

Powered by Runa + Oro, Aula delivers **139,594 RPS** pure HTTP JSON (`1.04 ms` P99, #1 among Go frameworks) and **54,446 RPS** paginated DB reads (`1.61 ms` P99, `47.2 MB` RSS, `0` errors) under fair 9-framework benchmarking, and sustains **138,394 RPS** on authenticated cached dashboards under MySQL 8.4 concurrency stress testing with zero leaks over a 60-second soak.

- Full 9-framework comparison, MySQL 8.4 stress ladder & `-benchmem` details: **[Performance Guide](https://duxweb.github.io/aula/performance/)** · [`benchmarks/framework-bench/README.md`](./benchmarks/framework-bench/README.md) · [`benchmarks/stress-bench/README.md`](./benchmarks/stress-bench/README.md).

## License

MIT
