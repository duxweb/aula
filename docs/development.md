# Development and release dependencies

## Local development

From the Aula module, supply the checkouts being changed:

```sh
./scripts/dev-go.sh ../runa ../dux-orm -- test ./...
```

From the starter, invoke the helper in the Aula checkout:

```sh
../aula/scripts/dev-go.sh ../aula ../aula-modules ../runa ../dux-orm -- run .
```

Pass the actual paths to your checkouts. They are arguments to an optional
local development command and never appear in published dependency files.

Replace each independently versioned module that is under development,
including nested modules such as `github.com/duxweb/runa/route`. Replacing the
Runa root alone does not replace nested modules. Replacements in a dependency's
`go.mod` are not inherited by its consumers.

## Public releases

Local integration tests do not prove that a public checkout builds. Aula, the
official module releases, and the new Runa AI tool module must be published
before the starter can consume them without local replacements. At the time
of verification, `go mod download` reports that the Aula and aula-modules
GitHub repositories cannot be found and that the `runa/ai/tool/v0.1.4` tag is
an unknown revision.

Release in dependency order:

1. Publish the Oro and Runa changes Aula uses. If a version already exists,
   publish a new version and update consumers; do not move an existing tag.
   Runa nested modules need directory-prefixed tags, such as `ai/tool/vX.Y.Z`
   and `route/vX.Y.Z`.
2. Update Aula to those published versions, tidy its module, run checks without
   local replacements, and publish Aula.
3. Update and publish all official modules with directory-prefixed tags:
   `system/v0.1.0`, `install/v0.1.0`, `ai/v0.1.0`, `knowledge/v0.1.0`,
   `data/v0.1.0`, and `extensions/v0.1.0`.
   Publish the AI contracts before the knowledge module that consumes them.
4. Update the starter to those versions, tidy its module, and verify a clean
   checkout with the other repositories absent.

The tag workflow runs the published-dependency check. Run it locally with
`./scripts/check-release.sh` from the Aula checkout.

## AI Agent Skills

Install the full Aula development skills chain (`aula`, `aula-ui`, `lumi`, `oro`, `runa`) for Claude Code, Cursor, Codex, Antigravity, or other Agent Skills clients:

```sh
npx skills add duxweb/aula
```
