#!/usr/bin/env bash
set -euo pipefail

source_dir=${1:-${AULA_BASE_SOURCE:-}}
version=${2:-${AULA_BASE_VERSION:-}}
if [[ $# -gt 2 || -z $source_dir || -z $version ]]; then
    printf '%s\n' 'Usage: update-base.sh <built-base-directory> <version-label>' >&2
    printf '%s\n' 'For go generate, set AULA_BASE_SOURCE and AULA_BASE_VERSION.' >&2
    exit 1
fi

source_dir=$(cd "$source_dir" && pwd -P)
for entry in lumi-admin.js lumi-admin.css; do
    if [[ ! -f $source_dir/$entry ]]; then
        printf 'Missing frontend entry: %s/%s\n' "$source_dir" "$entry" >&2
        exit 1
    fi
done

project_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
target_dir="$project_dir/base"
stage_dir=$(mktemp -d "$project_dir/.aula-base.XXXXXX")
cleanup() {
    if [[ ! -d $target_dir && -d $stage_dir/previous ]]; then
        mv "$stage_dir/previous" "$target_dir"
    fi
    rm -r "$stage_dir"
}
trap cleanup EXIT

mkdir "$stage_dir/current"
cp -R "$source_dir/." "$stage_dir/current/"
if [[ ! -f $stage_dir/current/LICENSE.txt ]]; then
    cp "$target_dir/LICENSE.txt" "$stage_dir/current/LICENSE.txt"
fi
printf '%s\n' "$version" > "$stage_dir/current/VERSION"
mv "$target_dir" "$stage_dir/previous"
mv "$stage_dir/current" "$target_dir"
printf 'Updated embedded frontend base: %s\n' "$version"
