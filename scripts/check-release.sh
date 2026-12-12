#!/usr/bin/env bash
set -euo pipefail
export GOWORK=off
go mod edit -json | python3 -c '
import json, sys
for replacement in json.load(sys.stdin).get("Replace") or []:
    if not replacement["New"].get("Version"):
        sys.exit("go.mod contains a filesystem replacement for " + replacement["Old"]["Path"])
'
git ls-files --error-unmatch -- go.sum >/dev/null
python3 -B scripts/test-go-notices.py FrontendEvidenceTest
if [[ ${1:-} == --metadata-only ]]; then
    exit 0
fi
go mod download
go mod tidy -diff
go test -mod=readonly ./...
