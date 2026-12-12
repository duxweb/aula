# Offline Go dependency notices

Use Python 3.9+ and the Go 1.27+ toolchain that built the binary. Keep its original module cache available. The output directory must be new.

```sh
GOWORK=off python3 scripts/go-notices.py ./dist/server ./dist/notices --strict
python3 scripts/test-go-notices.py
```

The script reads `go version -m -json` without executing the binary. It disables network module and toolchain downloads. For each linked dependency it recomputes Go's `h1` checksum over the cached module ZIP and compares it with the embedded sum. Versioned replacements use their effective module. Local replacements are flagged without reading or printing their paths. The application module and build flags are omitted.

- `manifest.json` records the binary SHA-256, Go version, modules, checksums, document SHA-256 values and review issues.
- `THIRD_PARTY_NOTICES.txt` contains the matching Go toolchain documents and verified module-level license and notice files. Original document bytes are preserved.
- `--strict` exits with status 1 after writing the report if any entry needs review. Without it, the same issues are reported with status 0. Invalid input or output exits with status 2.

Review the report before distribution. Conventional file names and documents under `LICENSES/` and `NOTICES/` are recognized. Inspect package-specific exceptions, embedded assets, native libraries, application licensing, and any missing sources separately. This inventory does not determine license compatibility.

## Reviewed upstream documents

Keep [the evidence directory](go-notices-evidence/index.json) next to the script. Its index pins the effective module name, version, Go checksum, Git revision, archived declaration or reference file, and SHA-256 digests. Supplemental documents are used only after the module ZIP, the reference inside it and the supplied bytes all match. The manifest retains the original empty document's name and digest when applicable. A missing or altered supplemental text and any unrelated empty document still require review.

The following paths were traced with `GOWORK=off go list -mod=readonly -deps -f '{{.ImportPath}} {{join .Imports " "}}' .` from both application roots on Darwin arm64 and Linux amd64. Inspect import edges when updating dependencies. A runtime switch can leave an imported package in a binary.

| Reviewed modules | Import path and evidence |
| --- | --- |
| Eino Ark embedding v0.1.2, Ollama model v0.1.9, OpenAI model v0.1.13, Qwen model v0.1.9 and OpenAI ACL v0.1.17 | The AI event package registers Runa's corresponding model drivers. OpenAI embeddings import the ACL. Each reviewed module has an Apache 2.0 source header, for example [Ark](https://github.com/cloudwego/eino-ext/blob/a8b9bf1ee434bfaec9e4f16eccd479d7ad36e26a/components/embedding/ark/embedding.go). The index links all five files and the repository license at each exact revision. The four distinct commits have identical license bytes. |
| Go-DomDistiller v0.0.0-20240926050704-25b8d046ffb4 and [v1.0.0](https://github.com/markusmobius/go-domdistiller/tree/v1.0.0) | Both versions point to the same Git commit and contain identical files. The index verifies their two distinct Go checksums separately. Knowledge enables Trafilatura's fallback for HTML extraction. The [port's README](https://github.com/markusmobius/go-domdistiller/blob/25b8d046ffb4053bf68345d6fa59bc9ae1961ad8/README.md#licenses) identifies Chromium and Boilerpipe. [The port added an empty license file](https://github.com/markusmobius/go-domdistiller/commit/eb7a7fca109a39d90b7e2fc9adaf0b2531ad647f). The supplemental [Chromium LICENSE](https://chromium.googlesource.com/chromium/dom-distiller/+/3eef8a0ce4d9a15043edd5fe9e66d49e68abb76d/LICENSE) is the upstream document in effect at that addition. The exact Chromium revision used by the port is unspecified. Its ZIP also contains the port's MIT license and Boilerpipe documents. |
| Volcengine SDK v1.0.23 | Runa's Ark driver imports Eino Ark. The Volcengine Go SDK's credentials and signer packages require the older SDK's `base` and `service/sts` packages. [The original tag](https://github.com/volcengine/volc-sdk-golang/tree/4bf191d3bd51e910227bea27a2db6d3a337fae4c) predates [the license addition](https://github.com/volcengine/volc-sdk-golang/commit/fc8fa8aac8ee5eb7f4b2c37d0a70c575d012b454). Keep the warning on those binaries. Obtain confirmation for that version or rebuild and retest with a licensed release. Removing the Ark driver would change available chat and embedding providers. |

## Volcengine rebuild options

The following SDK versions supply both files in their own verified module archives. The [changelog](https://github.com/volcengine/volc-sdk-golang/blob/e69ff130577c4e10fb42081eff68b48c5674b21e/Changelog) records the retraction of v1.0.97.

| Version | Go checksum | Sources at the exact tag revision |
| --- | --- | --- |
| v1.0.262 | `h1:57Q6K87dldzYhSEVxuD6LXyh5wMJhyCIhfwZG374kXw=` | [LICENSE](https://github.com/volcengine/volc-sdk-golang/blob/30bcafbcaee8ad49343c11831da0331bcf7b9e4f/LICENSE) and [Open Source Notice.txt](https://github.com/volcengine/volc-sdk-golang/blob/30bcafbcaee8ad49343c11831da0331bcf7b9e4f/Open%20Source%20Notice.txt) |
| v1.0.98 | `h1:iBQxH1/DBVhliJpDnGFWcMQ8k0FeAaFWAw4yrcZ5+bE=` | [LICENSE](https://github.com/volcengine/volc-sdk-golang/blob/e69ff130577c4e10fb42081eff68b48c5674b21e/LICENSE) and [Open Source Notice.txt](https://github.com/volcengine/volc-sdk-golang/blob/e69ff130577c4e10fb42081eff68b48c5674b21e/Open%20Source%20Notice.txt) |

Both revisions have the same SHA-256 values for these files.

- `LICENSE` — `9ce1782286b13bd4c848b22cd6a6aa6315c4e325b51451089fe557af2fb12e23`
- `Open Source Notice.txt` — `e975e68bcfd64595c9dfbeda810b046523563504f71364916ac57c306faf6820`

Regenerate notices for every new binary. Review the [Apache redistribution terms](https://www.apache.org/licenses/LICENSE-2.0#redistribution) and each project's notices alongside the actual distribution.
