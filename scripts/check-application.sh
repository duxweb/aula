#!/usr/bin/env bash
# Run against a release checkout with the actual, published dependency graph.
set -euo pipefail
scripts=$(cd "$(dirname "$0")" && pwd)
cd "${1:?Pass an application module directory}"
export GOWORK=off
[[ -f go.mod && -f go.sum ]]
go mod edit -json | python3 -c '
import json, sys
if any(not r["New"].get("Version") for r in json.load(sys.stdin).get("Replace") or []):
    sys.exit("Local go.mod replacements are not allowed in an application release")'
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
