# Signed process plugins

A module must explicitly implement `Pluggable() bool` before packaging.
The CLI probes its public `Module` type, builds an executable, signs the
manifest and creates a `tar.gz` package.

```sh
aula plugin keygen --out .aula/signing.key
aula plugin build ./app/shop --version v0.1.0 --key .aula/signing.key
```

Use `--os`, `--arch` and `--out` for another platform/output directory. Relative
output/key paths use the project root. Existing packages/private keys are not
overwritten. Keep the private key private; share the generated `.pub.json` file.

## Starter configuration

Copy trusted public keys into `config/plugin-keys.json`, or select a file with
`AULA_PLUGIN_KEYS`. It maps key identifiers to base64 Ed25519 public keys.
A developer's signing key is not automatically trusted by a host.

`AULA_MODULE_MARKET` selects a local or HTTP(S) index. The initial official
index distributes source modules. Downloadable plugin artifacts and an official
market signing key require a market release; no private market key is shipped.

The Plugins page supports upload, market installation, enable, disable,
restart and uninstall. A signed package with the same name upgrades the plugin.
Verification checks digest, signed metadata, platform, protocol, Aula version
and module dependencies.

Schema inspection runs in a temporary process while the current version stays
online. Unsafe changes reject the upgrade. A later startup failure restores
the previous package and enabled state. Uninstall retains business tables.
A crash removes runtime registrations; Enable/Restart starts the process again.

Menus and JSON routes refresh without a browser reload. Changes involving
`ext/index.js` ask the user to reload the application.

## Runtime contract

- Use MySQL or PostgreSQL. Source modules also support SQLite.
- Each child opens the shared database with five pooled connections by default.
  Reserve connection capacity for the host and all enabled children.
- HTTP routes stream over a private socket, or authenticated loopback transport
  on Windows. Upload/download bodies and SSE are proxied.
- Admin routes retain host authentication/permissions. Public routes stay under
  the module's own `/api/<name>/` or `/<name>/` prefix.
- Configuration, named storage disks, cache pools, logging, permissions, tools
  and serializable events use the bidirectional host bridge.
- Individual storage bridge file operations are bounded to 20 MiB. Streaming
  HTTP responses are not buffered in full.
- Queued listeners require an external dispatcher and
  `PluginConfig.ExternalQueue=true`. Consumers dispatch through the shared Runa
  event registry; process listeners execute through RPC.
- Executable model/vector/parser driver collections require source modules.

The host replaces client authentication/context headers with server identity
and declared scope values. Installing a plugin establishes trust in its code;
children receive the configured database credentials.

Unsigned packages are rejected by default. The starter permits
`AULA_ALLOW_UNSIGNED_PLUGINS=true` only together with `AULA_DEV=true`.
