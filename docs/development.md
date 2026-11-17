# Development and release dependencies

Published `go.mod` files use versioned module dependencies. A public checkout
must not require sibling repositories, a developer's directory layout, or a
local `replace`. Commit each module's `go.sum`. Local `go.work` files and
`go.local.mod` / `go.local.sum` files are ignored.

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

The helper discovers Go modules in each supplied checkout, copies the current
module's `go.mod` and optional `go.sum` into a temporary directory, and runs
`go mod edit -modfile=... -replace=...` against that copy. It sets `GOWORK=off`
and passes `-modfile` to Go. The temporary files are removed on exit. It does
not change the current module's files or the global Go environment.

The equivalent manual workflow for one replacement is:

```sh
dev_dir=$(mktemp -d)
trap 'rm -r "$dev_dir"' EXIT
cp go.mod "$dev_dir/go.mod"
if [ -f go.sum ]; then cp go.sum "$dev_dir/go.sum"; fi
GOWORK=off go mod edit -modfile="$dev_dir/go.mod" \
  -replace=github.com/duxweb/runa=/path/to/runa
GOWORK=off go test -mod=mod -modfile="$dev_dir/go.mod" ./...
```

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
   `system/v0.1.0`, `install/v0.1.0`, `ai/v0.1.0` and `knowledge/v0.1.0`.
   Publish the AI contracts before the knowledge module that consumes them.
4. Update the starter to those versions, tidy its module, and verify a clean
   checkout with the other repositories absent.

For each module, run release checks with workspace mode disabled:

```sh
GOWORK=off go mod download
GOWORK=off go mod tidy -diff
GOWORK=off go test -mod=readonly ./...
```

Commit the versioned `go.mod` and `go.sum`. A release is ready only after
these commands succeed using published dependencies.

References: [Go module replacements](https://go.dev/ref/mod#go-mod-file-replace),
[workspace mode](https://go.dev/ref/mod#workspaces),
[alternate modfiles](https://go.dev/ref/mod#build-commands), and
[module version tags](https://go.dev/ref/mod#vcs-version).

The current changes also include Oro model JSON field names (`id`,
`created_at`, `updated_at`), schema inspector size/precision metadata, mutable
route batches, fallback routes, weighted Accept negotiation, context propagation,
conditional S3 copy/move, and Runa CRUD `ListDataField`. Consumers
need newly published versions containing these APIs; an older existing tag is
not a substitute for publishing the changed source. Official Aula lists use
`ListDataField("data")` to match Lumi while ordinary Runa CRUD keeps its
`items` default.
