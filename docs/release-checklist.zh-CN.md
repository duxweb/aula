# 多仓库发版与 Tag 检查清单

本清单说明当 6 个关联仓库准备正式对外发布时，如何按 Go 模块依赖顺序打 tag 并推送，使 [scripts/check-release.sh](file:///Volumes/Web/aula/scripts/check-release.sh) 在 `GOWORK=off` 下全部通过。

## 依赖顺序（严格自底向上）

```
1. dux-orm (github.com/duxweb/oro)
      ↓
2. runa (github.com/duxweb/runa + core + ai/* + 其余子模块)
      ↓
3. dux-js (@duxweb/lumi / lumi-ui / lumi-admin → 产物已同步至 aula/base)
      ↓
4. aula (github.com/duxweb/aula)
      ↓
5. aula-modules (system / install / ai / knowledge / data / extensions)
      ↓
6. aula-starter (github.com/duxweb/aula-starter)
```

## 逐步执行清单

### 第 1 步：`dux-orm`（建议 `v0.1.4`）
1. 确认 `go test -race -count=1 ./...` 与 `go vet ./...` 全通过。
2. 推送 `main` 并打 tag `v0.1.4`：`git tag v0.1.4 && git push origin main v0.1.4`。

### 第 2 步：`runa`（建议 `v0.1.5`）
本次 `runa` 新增了零依赖子模块 `core/go.mod` 与完整 `ai/*` 子模块族，需统一打对应子目录 tag（Go 多模块规则：`<subdir>/v0.1.5`）：
1. 将根模块及各子模块 `go.mod` 中 `github.com/duxweb/oro` 升至 `v0.1.4`，并将内部 `github.com/duxweb/runa/*` 升至 `v0.1.5`。
2. 推送 `main`，并为根模块与每个含 `go.mod` 的子目录打 `v0.1.5` tag，关键新增子模块包括：
   - `v0.1.5`、`core/v0.1.5`
   - `ai/v0.1.5`、`ai/agent/v0.1.5`、`ai/mcp/v0.1.5`、`ai/rag/v0.1.5`、`ai/session/v0.1.5`、`ai/session/orostore/v0.1.5`
   - `ai/tool/v0.1.5`、`ai/tool/crudtool/v0.1.5`、`ai/uistream/v0.1.5`、`ai/vector/v0.1.5`、`ai/vector/database/v0.1.5`
   - `ai/model/{ark,claude,deepseek,gemini,ollama,openai,qwen}/v0.1.5`
   - 其余已有子模块（`route/v0.1.5`、`event/v0.1.5`、`crud/v0.1.5`、`auth/v0.1.5`、`storage/v0.1.5`、`storage/s3/v0.1.5` 等）。
3. 推送全部 tag 至 `origin`，等待 Go module proxy 可解析 `github.com/duxweb/runa/core@v0.1.5` 与 `github.com/duxweb/runa/ai/tool@v0.1.5`。

### 第 3 步：`dux-js`
1. 确认 `vitest run`（145/145 文件、1,199/1,199 用例）与 `node scripts/verify-ui-upstream.mjs` 全通过。
2. 如需发布 npm 包，执行 `pnpm pack:packages` 并按包发布；已编译的 `dist/base/` 产物已同步到 `aula/base/`。

### 第 4 步：`aula`（建议 `v0.1.1` 或 `v0.2.0`）
1. 将 `aula/go.mod` 中的 `github.com/duxweb/oro` 更新为 `v0.1.4`，`github.com/duxweb/runa` 与 `github.com/duxweb/runa/*`（含 `core`、`ai/tool`）更新为 `v0.1.5`。
2. 运行 `scripts/check-release.sh`（自动设置 `GOWORK=off`，执行 `go mod download`、`go mod tidy -diff`、`go test -mod=readonly ./...`），确认全部通过。
3. 推送 `main` 并打 tag（如 `v0.2.0`）。

### 第 5 步：`aula-modules` & 第 6 步：`aula-starter`
1. 更新 `aula-modules/*/go.mod` 与 `aula-starter/go.mod` 中的 `aula`、`oro`、`runa/*` 版本，跑通 `GOWORK=off go test ./...`。
2. 按序打 tag 并推送。
