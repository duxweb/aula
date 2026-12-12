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
