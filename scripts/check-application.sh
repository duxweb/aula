#!/usr/bin/env bash
# Run against a release checkout with the actual, published dependency graph.
set -euo pipefail
scripts=$(cd "$(dirname "$0")" && pwd)
cd "${1:?Pass an application module directory}"
export GOWORK=off
[[ -f go.mod && -f go.sum ]]
go mod edit -json | python3 -c '
import json, sys
from pathlib import Path
mod = json.load(sys.stdin)
if any(not r["New"].get("Version") for r in mod.get("Replace") or []):
    sys.exit("Local go.mod replacements are not allowed in an application release")
manifest = Path("aula.modules.json")
if manifest.is_file():
    versions = {r["Path"]: r["Version"] for r in mod.get("Require") or []}
    for item in json.loads(manifest.read_text(encoding="utf-8")):
        path = item["path"]
        if item.get("local") or not path.startswith("github.com/duxweb/aula-modules/"):
            continue
        declared, required = item.get("version"), versions.get(path)
        if not required or declared != required:
            sys.exit(f"{path}: aula.modules.json declares {declared}, go.mod requires {required}")'
if [[ ${2:-} == --metadata-only ]]; then
    exit 0
fi
go mod download
go mod verify
go mod tidy -diff
go vet -mod=readonly ./...
go test -mod=readonly -race -count=1 ./...
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o "$out/app" .
python3 "$scripts/smoke-release.py" "$out/app" "${@:2}"
git diff --exit-code HEAD -- go.mod go.sum
