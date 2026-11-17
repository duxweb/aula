# Frontend base and project builds

`base/` contains Aula's compiled Lumi Admin shell: `lumi-admin.js`,
`lumi-admin.css`, and lazy chunks. Go embeds these files in the Aula package,
so the default starter needs no Node.js installation or frontend build step.
Module pages, menus, translations, and extensions are registered separately.

## Choose a build

`FrontendConfig.Base` is the filesystem containing a complete build.
`FrontendConfig.BaseURL` is its public URL prefix. The filesystem root and the
public URL are independent; neither needs to refer to an Aula source checkout.

| Configuration | Build | Public URL |
| --- | --- | --- |
| Neither field set | Aula's embedded build | `/admin/lumi` |
| `Base` set | Project filesystem or embedded build | `/admin/lumi`, or a root-relative `BaseURL` |
| Only a root-relative `BaseURL` set | Aula's embedded build | The configured path |
| Only an absolute HTTP(S) `BaseURL` set | Externally hosted build | The configured URL |

For a project build on disk:

```go
app.Frontend(aula.FrontendConfig{
    ID:      "my-project",
    Title:   "My Admin",
    Base:    os.DirFS(filepath.Join(projectRoot, "web", "dist")),
    BaseURL: "/project-ui",
})
```

This serves the project's `web/dist/lumi-admin.js` at
`/project-ui/lumi-admin.js`. Admin pages still open at `/admin/*`, configuration
at `/admin/config.json`, and APIs at `/api/admin/*`. No framework files need to
be modified or copied into the Go module cache.

The build directory must contain:

```text
web/dist/
├── lumi-admin.js
├── lumi-admin.css
├── chunks/          # if emitted by the bundler
└── assets/          # if emitted by the bundler
```

Compile the project's customized Lumi entry using these two entry filenames,
and copy the entire output directory, including lazy chunks and assets. Use a
relative bundler base (`./` in Vite) so imports, preloads, fonts, and images
resolve under the configured URL or CDN prefix. The entry should keep Lumi's
`data-config` bootstrap and extension runtime contract; module JavaScript pages
and extension modules use that runtime's React instance.

For example, in a customized Lumi source checkout with dependencies installed
and the UI/Admin package styles built, compile the existing base entry directly
into your starter project:

```sh
pnpm --filter @duxweb/lumi-admin exec vite build \
  --config vite.base.config.ts --base=./ \
  --outDir=/path/to/your-starter/web/dist
```

Use your own output directory. This optional build command uses the project's
chosen Lumi sources; the default Go starter still uses the bundled build.

Aula checks for both entry files at startup. A custom build replaces the whole
embedded build: missing files return 404. Entry filenames use `Cache-Control:
no-cache` so a deployed rebuild can be revalidated. Keep old hashed chunks
available during rolling deployments for clients still using the previous entry.

## Starter configuration

The starter accepts these environment variables:

| Variable | Meaning |
| --- | --- |
| `AULA_FRONTEND_DIR` | A build directory; relative paths resolve under `AULA_ROOT`, which defaults to the current directory |
| `AULA_FRONTEND_URL` | A root-relative asset prefix, default `/admin/lumi`, or an absolute HTTP(S) URL |

After compiling your frontend to `web/dist` in your own starter project:

```sh
AULA_FRONTEND_DIR=web/dist AULA_FRONTEND_URL=/project-ui go run .
```

An absolute build directory also works. Its machine-specific location belongs
in local environment configuration. `go.mod` and public source files need no
local checkout paths.

For a CDN, omit `AULA_FRONTEND_DIR` and point to the directory containing the two
entry files:

```sh
AULA_FRONTEND_URL=https://cdn.example.com/my-admin/v1 go run .
```

The CDN must allow cross-origin ES module requests. A local filesystem and a
CDN URL cannot be configured together. Local URL prefixes cannot overlap Aula's
configuration, API, module asset, upload, or translation routes.

The starter also mounts project `public/` files: for example,
`public/admin/brand.svg` is served at `/admin/brand.svg`, and
`public/admin/assets/system/pages/administrators.json` overrides the corresponding
module page. Project public files can be committed; generated `web/dist/` is
ignored by default.

## Embed a project build

For a single-binary deployment, the starter can embed its own build instead of
reading a disk directory. Add this to a Go file in the starter's root package:

```go
package main

import (
    "embed"
    "io/fs"
)

//go:embed all:web/dist
var projectFrontend embed.FS

func projectFrontendFS() (fs.FS, error) {
    return fs.Sub(projectFrontend, "web/dist")
}
```

In `main`, obtain `files, err := projectFrontendFS()`, handle the error, and set
`config := frontendConfig(root)` followed by `config.Base = files`. Pass
`config` to `Frontend`. Build the frontend before `go build .`; embed paths are
relative to this project package. Leave `AULA_FRONTEND_DIR` unset and use a local
`AULA_FRONTEND_URL` for this mode.

## Update Aula's bundled build

Framework maintainers can refresh `base/` from a compiled Lumi base, built with
relative asset URLs as above:

```sh
AULA_BASE_SOURCE=/path/to/lumi/packages/admin/dist/base \
  AULA_BASE_VERSION='@duxweb/lumi-admin 0.1.0' go generate .
```

The generator copies the complete build, records its version, preserves the
license, and removes obsolete chunks. Check in the generated `base/` files.
Starter projects use `FrontendConfig.Base` for their own builds; updating the
framework's bundled files is a separate maintenance operation.
