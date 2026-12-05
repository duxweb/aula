# Modules and project commands

Run the CLI from a starter project. Build it with `go build -o aula ./cmd/aula`
in the Aula repository, or install a published CLI version.

```sh
aula gen module shop
aula module list
aula module add shop
aula module remove shop
aula module eject system
```

`aula.modules.json` records managed modules. The CLI writes `modules.gen.go`;
the starter calls `projectModules()`. Application modules can also be registered
directly with `Use`. Generation creates a registered sample page, assets,
locales and a permissioned API route.

The embedded market index lists the four official source modules. Set
`AULA_MODULE_MARKET` or use `aula module add --market <file-or-url> <name>` for
another index. Entries contain `name`, `description`, `path`, `version` and
optional platform-specific `downloads`.

Adding a source module runs `go get`; removing it updates registration and
runs `go mod tidy`. Metadata is restored on failure. Removal retains source
files and business tables. Eject copies the selected version to `app/<name>`
and adds a project-relative replacement. The public module path and contract
imports remain unchanged. This intentional project customization differs from
temporary replacements used to develop framework repositories.

## Permissions and extension boundaries

Route names are permission identifiers. A page menu alias exactly matching a
route name uses that permission. Menus have no separate permission field.
Directories support arbitrary nesting and disappear when filtering removes
their visible children. Menu paths address frontend pages; APIs use
`/api/admin`.

`Kit.Web()` registers public site routes. The default welcome page at `/` is
a fallback; a CMS module's normal homepage or catch-all route takes priority.
See [homepage and HTTP responses](http.md) for exact-root patterns and content
negotiation.

Typed route helpers, or `Schema(route.TypedSchema[Input, Output]())`, describe
OpenAPI input/output. `OpenAPI()` serves OpenAPI 3.1 at
`/api/admin/openapi.json` and Scalar at `/api/admin/docs`.

Keep private models/services under `internal/`. Other modules import the public
`contract` package and exchange serializable events. Request handlers may return
`ErrNoHandler` to let the next handler try. Notifications are isolated by default;
transactional notifications use `Events().EmitOnCommitContext`.

Register setting defaults with `Kit.Settings().Register`; `Get` merges
persisted values over them and works without a system handler. Dictionaries
are described in [Admin pages](admin-pages.md#dictionaries). Settings page
sections are described in [Admin pages](admin-pages.md#settings).

Modules add to the admin by event, so a plugin process extends it the same way
a built-in module does:

- **App options.** `Kit.AppConfig(func(ctx, can) map[string]any)` adds keys to the
  manifest's `app` for one reader. An example is the assistant panel while AI is
  switched on. It listens on `aula.app.config`. The payload carries the reader,
  and `can` checks a permission through the host. A module that fails to answer
  is logged and skipped.
- **Settings sections.** `Kit.AddSettingsSection` and `Kit.ValidateSettings` use
  `aula.settings.sections` and `aula.settings.validate`.
- **Assistant mentions.** `Kit.AddAssistantMention` and
  `Kit.CollectAssistantMentions` use `aula.assistant.mentions` so modules (such
  as user management, orders or knowledge bases) and plugins can register `@`
  reference tabs backed by a DataProvider resource or static options, filtered
  by the reader's permissions.
- **Notices.** `Kit.Notify` and `Kit.ResolveNotice` send requests that the system
  module answers.
- **Realtime.** `Kit.Publish`, `PublishResource` and `RunActions` push
  `{channel, type, payload}` messages on the admin's single stream. A plugin
  forwards them to the host.

Executable collections stay in the host: `ai.model.drivers`,
`ai.vector.drivers` and `rag.parsers`. `Module.DatabaseExtensions()` declares
built-in Oro extensions before Setup opens the database: `audit`,
`softdelete` and `translation`. Translation configuration uses `default_locale`,
`fallback_locale`, `field_name` and `fields`; audit accepts `log_model`.

`Kit.ContextKeys("project_key")` declares extra serializable scope values for
events/process calls. Identity, language and trace ID propagate automatically.
Runa and the Kit share infrastructure registries.

Set `AULA_DEV=true` to read pages/locales from module source directories.
Deployment uses embedded assets. Project overrides live under
`public/admin/assets/<module>/`.

## Database lifecycle

Startup previews schemas, rejects unsafe changes, synchronizes safe changes,
then runs seeds/upgrades under the configured application lock.

```sh
go run . db:sync --plan
go run . db:sync
go run . event:list
```

`db:sync --plan` collects registered models without applying schema changes or
running seeds, upgrades, module lifecycle hooks or installed plugins. Keep module
`Register` methods declarative; custom registration code and other Runa providers
are not sandboxed. For SQLite, use a stable database or backup: preview rejects
a pending WAL or journal rather than printing a stale plan. When testing a
starter that includes the knowledge module, run from an isolated working directory
and set `AULA_KNOWLEDGE_INDEX=:memory:`. Its `Register` opens the search index;
setting only `AULA_ROOT` does not isolate that module's default index.

Aula's `App.Execute` and native Runa `App.Run` recognize the preview automatically.
When calling a native Runa app's `Execute` with arguments different from
`os.Args[1:]`, pass them before the first freeze:
`app.Execute(aula.WithCommandArgs(ctx, args), args)`. Passing only `args` to
native `Execute` is too late to prevent startup synchronization.

Use `SetupConfig.DisableAutoSync` for deployment-controlled synchronization.
The event list includes process listeners and the preferred request handler.
Equal-priority request handlers produce a warning.
