#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
PORT="${BENCH_PORT:-18380}"
DRIVER="${BENCH_DRIVER:-mysql}"
MYSQL_HOST="${MYSQL_HOST:-127.0.0.1}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
MYSQL_USER="${MYSQL_USER:-root}"
MYSQL_PASS="${MYSQL_PASS:-root}"
MYSQL_DB="${MYSQL_DB:-aula_stress}"
SOAK_DURATION="${SOAK_DURATION:-60s}"
LADDER_DURATION="${LADDER_DURATION:-5s}"
RESULTS="${ROOT}/results"
mkdir -p "${ROOT}/bin" "${RESULTS}"

echo "=== Building stress-server & loadgen ==="
(cd "${ROOT}" && GOWORK=off go mod tidy && GOWORK=off CGO_ENABLED=1 go build -o bin/stress-server ./server && GOWORK=off go build -o bin/loadgen ./loadgen)

cleanup() {
  if [ -n "${SERVER_PID:-}" ]; then
    kill "${SERVER_PID}" 2>/dev/null || true
    wait "${SERVER_PID}" 2>/dev/null || true
  fi
  if [ "${DRIVER}" = "mysql" ]; then
    mysql -h "${MYSQL_HOST}" -P "${MYSQL_PORT}" -u "${MYSQL_USER}" "-p${MYSQL_PASS}" -e "DROP DATABASE IF EXISTS \`${MYSQL_DB}\`;" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

if [ "${DRIVER}" = "mysql" ]; then
  echo "=== Preparing disposable MySQL database (${MYSQL_DB}) ==="
  mysql -h "${MYSQL_HOST}" -P "${MYSQL_PORT}" -u "${MYSQL_USER}" "-p${MYSQL_PASS}" \
    -e "DROP DATABASE IF EXISTS \`${MYSQL_DB}\`; CREATE DATABASE \`${MYSQL_DB}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;" >/dev/null 2>&1
  DSN="${MYSQL_USER}:${MYSQL_PASS}@tcp(${MYSQL_HOST}:${MYSQL_PORT})/${MYSQL_DB}?parseTime=true&multiStatements=true&clientFoundRows=true"
else
  DSN="${RESULTS}/stress.db"
  rm -f "${DSN}" "${DSN}-wal" "${DSN}-shm"
fi

echo "=== Starting Aula stress-server (${DRIVER}, port ${PORT}) ==="
BENCH_PORT="${PORT}" BENCH_DRIVER="${DRIVER}" BENCH_DSN="${DSN}" BENCH_SEED=2000 BENCH_MAX_OPEN_CONNS=64 \
  "${ROOT}/bin/stress-server" >"${RESULTS}/server.log" 2>&1 &
SERVER_PID=$!

for _ in $(seq 1 100); do
  if curl -sf "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done
curl -sf "http://127.0.0.1:${PORT}/healthz" >/dev/null

TOKEN="aula-stress-bearer-token-v1"
BASE="http://127.0.0.1:${PORT}"

# Warmup
oha -z 2s -c 32 --no-tui -H "Authorization: Bearer ${TOKEN}" "${BASE}/api/admin/items?page=1&pageSize=20&status=active" >/dev/null 2>&1 || true
oha -z 2s -c 32 --no-tui -H "Authorization: Bearer ${TOKEN}" "${BASE}/api/admin/dashboard" >/dev/null 2>&1 || true

echo "=== Phase 1: Concurrency Ladder (16 -> 1024) ==="
for c in 16 64 128 256 512 1024; do
  oha -z "${LADDER_DURATION}" -c "${c}" --no-tui --output-format json \
    -H "Authorization: Bearer ${TOKEN}" \
    "${BASE}/api/admin/items?page=1&pageSize=20&status=active" >"${RESULTS}/ladder_items_c${c}.json"
  curl -sf "${BASE}/debug/metrics" >"${RESULTS}/ladder_items_c${c}_metrics.json"

  oha -z "${LADDER_DURATION}" -c "${c}" --no-tui --output-format json \
    -H "Authorization: Bearer ${TOKEN}" \
    "${BASE}/api/admin/dashboard" >"${RESULTS}/ladder_dash_c${c}.json"
done

echo "=== Phase 2: Mixed Read/Write Workload (70% Read / 20% Cached / 10% Write) ==="
"${ROOT}/bin/loadgen" -url "${BASE}" -token "${TOKEN}" -c 128 -d 15s -out "${RESULTS}/mixed_c128.json"
"${ROOT}/bin/loadgen" -url "${BASE}" -token "${TOKEN}" -c 256 -d 15s -out "${RESULTS}/mixed_c256.json"

echo "=== Phase 3: Soak & Leak Stability (${SOAK_DURATION}, c=128) ==="
"${ROOT}/bin/loadgen" -url "${BASE}" -token "${TOKEN}" -c 128 -d "${SOAK_DURATION}" -sample 10s -pid "${SERVER_PID}" -out "${RESULTS}/soak.json"

echo "=== Phase 4: Go -race Concurrency Stress Test ==="
(cd "${ROOT}" && GOWORK=off go test -race -count=1 -v ./...) | tee "${RESULTS}/race.txt"

python3 - "${RESULTS}" <<'PY'
import json, os, sys

res = sys.argv[1]

def parse_oha(path):
    d = json.load(open(path))
    pct = d.get("latencyPercentiles", {})
    errs = 0
    for code, cnt in d.get("statusCodeDistribution", {}).items():
        if not str(code).startswith("2"):
            errs += int(cnt)
    for msg, cnt in d.get("errorDistribution", {}).items():
        if "deadline" not in msg.lower():
            errs += int(cnt)
    return (
        d["summary"]["requestsPerSec"],
        pct.get("p50", 0) * 1000,
        pct.get("p95", 0) * 1000,
        pct.get("p99", 0) * 1000,
        errs,
    )

print("\n### Phase 1: Concurrency Ladder — Authenticated DB Paginated Read (`GET /api/admin/items`)")
print("| Concurrency | RPS | P50 (ms) | P95 (ms) | P99 (ms) | HTTP Errors | Goroutines | HeapInuse (MB) | DB Open / WaitCount |")
print("| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |")
for c in (16, 64, 128, 256, 512, 1024):
    rps, p50, p95, p99, errs = parse_oha(os.path.join(res, f"ladder_items_c{c}.json"))
    m = json.load(open(os.path.join(res, f"ladder_items_c{c}_metrics.json")))
    print(f"| {c} | {rps:,.1f} | {p50:.2f} | {p95:.2f} | {p99:.2f} | {errs} | {int(m['goroutines'])} | {m['heap_inuse_mb']:.1f} | {int(m['db_open'])} / {int(m['db_wait_count'])} |")

print("\n### Phase 1b: Concurrency Ladder — Authenticated Cached Dashboard (`GET /api/admin/dashboard`)")
print("| Concurrency | RPS | P50 (ms) | P95 (ms) | P99 (ms) | HTTP Errors |")
print("| ---: | ---: | ---: | ---: | ---: | ---: |")
for c in (16, 64, 128, 256, 512, 1024):
    rps, p50, p95, p99, errs = parse_oha(os.path.join(res, f"ladder_dash_c{c}.json"))
    print(f"| {c} | {rps:,.1f} | {p50:.2f} | {p95:.2f} | {p99:.2f} | {errs} |")

print("\n### Phase 3: Soak Samples")
soak = json.load(open(os.path.join(res, "soak.json")))
print("| Elapsed (s) | Goroutines | HeapInuse (MB) | RSS (MB) | DB Open | DB InUse |")
print("| ---: | ---: | ---: | ---: | ---: | ---: |")
for s in soak.get("soak_samples", []):
    print(f"| {s['elapsed_sec']} | {s['goroutines']} | {s['heap_inuse_mb']:.2f} | {s['rss_mb']:.2f} | {s['db_open']} | {s['db_in_use']} |")
cd = soak.get("cooldown")
if cd:
    print(f"| +{cd['elapsed_sec']} (cooldown+GC) | {cd['goroutines']} | {cd['heap_inuse_mb']:.2f} | {cd['rss_mb']:.2f} | {cd['db_open']} | {cd['db_in_use']} |")
PY
