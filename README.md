<h1 align="center">Aula</h1>

<p align="center"><strong>A ready-to-run admin system built on Runa, Oro and Lumi.</strong></p>

<p align="center"><strong>English</strong> · <a href="./README.zh-CN.md">简体中文</a></p>

> Status: the core, four official modules, CLI and process plugins are implemented and locally tested. Public dependency releases are pending; see the release checks before distributing the starter.

*Aula* is Latin for the hall where a court met to govern: the place where affairs are run. Aula brings the DuxWeb frameworks together into one admin product you can deploy as is or extend with your own modules.

## The family

| Project | Role |
| --- | --- |
| **Runa** | Go web framework |
| **Oro** | Go ORM |
| **Lumi** | JSON-driven admin frontend (`@duxweb/lumi`) |
| **Aula** | The admin system that combines them |

Runa, Oro and Lumi are libraries for developers. Aula is a product: it ships the features every admin needs and leaves room for business modules.

## Current core

- Adapts Aula modules to the Runa lifecycle and dependency ordering.
- Provides typed request events, permission-named admin routes, recursive menus, module-scoped assets, and OpenAPI 3.1 output.
- Filters menu entries when their alias matches a registered route name.
- Serves the embedded Lumi admin base or a project's own build, configuration, manifests, module pages, and translations.
- Handles database setup, schema previews and synchronization, seeds, and upgrades.

The starter includes `system`, `install`, `ai` and `knowledge`: automatic installation/restarts, administrator management, AI providers/models/assistants, approvals, MCP tokens, document ingestion and knowledge search. Signed process plugins support installation, upgrade, disable, uninstall and recovery through the admin interface.

The frontend base can come from a project directory, an embedded filesystem, or a CDN. See [frontend builds and paths](./docs/frontend.md) for the build contract and starter configuration.

## Development dependencies

Published modules use versioned dependencies. Cross-repository development uses temporary modfiles with local `replace` directives; published configuration does not depend on sibling repositories. See [development and release dependencies](./docs/development.md) for the local helper and release prerequisites. Public dependency downloads must pass before a clean checkout can be advertised as ready to run.

## Guides

- [Modules, permissions and commands](./docs/modules.md)
- [Signed plugins and the market](./docs/plugins.md)
- [AI, knowledge and MCP](./docs/ai.md)
- [System storage and upload methods](./docs/storage.md)
- [Homepage and HTTP responses](./docs/http.md)
- [Installation database preparation](./docs/installation.md)
- [Local verification and release boundary](./docs/verification.md)
- [Architecture plan](./plan/README.md)

## License

MIT
