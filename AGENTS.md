# Repository Guide for AI Agents

Aula (`github.com/duxweb/aula`) is a modular Go 1.27+ full-stack application framework built on Runa (microkernel), Oro (generic ORM), and Lumi (JSON-driven admin UI).

## Build, Format & Test

- `gofmt -l .` (must be empty for modified files)
- `go vet ./...`
- `go test -race -count=1 ./...`
- Skills live in `.agents/skills/` (`aula`, `aula-ui`, `lumi`, `runa`, `oro`). Keep synced copies in sibling repos (`dux-js`, `runa`, `dux-orm`) identical when updating shared skills.

## Global English-First Code Standard

Aula is a global software framework:

- **All source code (Go/JS/TS), comments, built-in prompts, assistant presets, tool names/descriptions, error messages, and test names/fixtures MUST be written in English.**
- Non-English UI strings belong strictly in locale files (`locales/<locale>.json`, e.g. `locales/zh-CN.json`) or localized documentation (`*.zh-CN.md`, `docs/src/content/docs/zh-cn/`).
- Registered AI tools automatically expose `lumi.agent.tool.<toolName>` in `/admin/i18n/<locale>` from `ToolMeta.LabelKey` / `ToolMeta.Label` (with explicit locale entries taking priority).
