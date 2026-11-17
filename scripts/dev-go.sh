#!/usr/bin/env bash
set -euo pipefail

usage() {
    cat <<'EOF'
Usage: dev-go.sh <checkout>... -- <build|list|run|test|vet> [arguments...]

Run from the Go module to build. Each checkout supplies local replacements
for its Go modules. Temporary module files are removed on exit; the current
module's go.mod and go.sum are never changed.
EOF
}

if [[ ! -f go.mod ]]; then
    printf '%s\n' 'Run this command from a Go module directory.' >&2
    exit 1
fi
if [[ $# -eq 0 ]]; then
    usage >&2
    exit 1
fi
if [[ $1 == --help ]]; then
    usage
    exit 0
fi

export GOWORK=off
dev_dir=$(mktemp -d "${TMPDIR:-/tmp}/aula-go.XXXXXX")
trap 'rm -rf "$dev_dir"' EXIT
dev_mod="$dev_dir/go.mod"
cp go.mod "$dev_mod"
if [[ -f go.sum ]]; then
    cp go.sum "$dev_dir/go.sum"
fi

while [[ $# -gt 0 && $1 != -- ]]; do
    checkout=$(cd "$1" && pwd -P)
    find "$checkout" \( -name .git -o -name node_modules -o -name vendor \) -prune -o -type f -name go.mod -print0 |
        while IFS= read -r -d '' module_file; do
            module=$(awk '$1 == "module" { gsub(/"/, "", $2); print $2; exit }' "$module_file")
            if [[ -z $module ]]; then
                printf 'Missing module directive: %s\n' "$module_file" >&2
                exit 1
            fi
            go mod edit -modfile="$dev_mod" "-replace=$module=${module_file%/go.mod}"
        done
    shift
done

if [[ $# -lt 2 || $1 != -- ]]; then
    usage >&2
    exit 1
fi
shift
command=$1
shift
case "$command" in
    build|list|run|test|vet)
        export GOFLAGS="${GOFLAGS:-} -mod=mod \"-modfile=$dev_mod\""
        go "$command" -mod=mod -modfile="$dev_mod" "$@"
        ;;
    *) usage >&2; exit 1 ;;
esac
