#!/usr/bin/env bash
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export BENCH_PORT="${BENCH_PORT:-18080}"
export BENCH_DB="${BENCH_DB:?BENCH_DB must be set}"
export BENCH_WORKERS="${BENCH_WORKERS:-8}"

PHP_BIN="${PHP_BIN:-$(command -v php)}"
mkdir -p "$DIR/runtime/logs"

exec "$PHP_BIN" -d opcache.enable=1 -d opcache.enable_cli=1 "$DIR/start.php" start
