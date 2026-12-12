#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
PORT="${BENCH_PORT:-18380}"
DRIVER="${BENCH_DRIVER:-sqlite}"
SEED="${BENCH_SEED:-2000}"
if [[ ! $SEED =~ ^[0-9]+$ ]] || (( 10#$SEED < 1000 )); then
  echo "BENCH_SEED must include at least the 1000 rows targeted by updates" >&2
  exit 1
fi
SOAK_DURATION="${SOAK_DURATION:-60s}"
LADDER_DURATION="${LADDER_DURATION:-5s}"
RESULTS="${BENCH_RESULTS:-${ROOT}/results}"
mkdir -p "${ROOT}/bin" "${RESULTS}"

"${ROOT}/../../scripts/check-http-backlog.sh" 1024 || echo "Continuing to measure actual connection failures." >&2

echo "=== Building stress-server & loadgen ==="
(cd "${ROOT}" && GOWORK=off CGO_ENABLED=1 go build -mod=readonly -o bin/stress-server ./server && GOWORK=off go build -mod=readonly -o bin/loadgen ./loadgen)

cleanup() {
  if [ -n "${SERVER_PID:-}" ]; then
    kill "${SERVER_PID}" 2>/dev/null || true
    wait "${SERVER_PID}" 2>/dev/null || true
  fi
  if [[ -n "${scratch:-}" ]]; then
    rm -rf "$scratch"
  fi
}
trap cleanup EXIT

case "$DRIVER" in
  mysql)
    DSN="${BENCH_DSN:?Use a fresh disposable MySQL database}"
    ;;
  sqlite)
    scratch=$(mktemp -d)
    DSN="$scratch/stress.db"
    ;;
  *) echo "Unsupported driver" >&2; exit 1 ;;
esac

echo "=== Starting Aula stress-server (${DRIVER}, port ${PORT}) ==="
BENCH_PORT="${PORT}" BENCH_DRIVER="${DRIVER}" BENCH_DSN="${DSN}" BENCH_SEED="${SEED}" \
  "${ROOT}/bin/stress-server" >"${RESULTS}/server.log" 2>&1 &
SERVER_PID=$!

for _ in $(seq 1 100); do
  kill -0 "$SERVER_PID"
  if curl -sf "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done
kill -0 "$SERVER_PID"
curl -sf "http://127.0.0.1:${PORT}/healthz" >/dev/null

TOKEN="aula-stress-bearer-token-v1"
BASE="http://127.0.0.1:${PORT}"

# Warmup
oha -w -z 2s -c 32 --no-tui -H "Authorization: Bearer ${TOKEN}" "${BASE}/api/admin/items?page=1&pageSize=20&status=active" >/dev/null 2>&1 || true
oha -w -z 2s -c 32 --no-tui -H "Authorization: Bearer ${TOKEN}" "${BASE}/api/admin/dashboard" >/dev/null 2>&1 || true

echo "=== Phase 1: Concurrency Ladder (16 -> 1024) ==="
for c in 16 64 128 256 512 1024; do
  oha -w -z "${LADDER_DURATION}" -c "${c}" --no-tui --output-format json \
    -H "Authorization: Bearer ${TOKEN}" \
    "${BASE}/api/admin/items?page=1&pageSize=20&status=active" >"${RESULTS}/ladder_items_c${c}.json"
  curl -sf "${BASE}/debug/metrics" >"${RESULTS}/ladder_items_c${c}_metrics.json"

  oha -w -z "${LADDER_DURATION}" -c "${c}" --no-tui --output-format json \
    -H "Authorization: Bearer ${TOKEN}" \
    "${BASE}/api/admin/dashboard" >"${RESULTS}/ladder_dash_c${c}.json"
done

echo "=== Phase 2: Mixed Read/Write Workload (70% Read / 20% Cached / 10% Write) ==="
"${ROOT}/bin/loadgen" -url "${BASE}" -token "${TOKEN}" -c 128 -d 15s -out "${RESULTS}/mixed_c128.json"
"${ROOT}/bin/loadgen" -url "${BASE}" -token "${TOKEN}" -c 256 -d 15s -out "${RESULTS}/mixed_c256.json"

if [[ -n "${RAMP_WORKERS:-}" ]]; then
  "${ROOT}/bin/loadgen" -url "${BASE}" -token "${TOKEN}" -c "$RAMP_WORKERS" -ramp 5s -d 15s -out "${RESULTS}/ramp.json"
fi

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
    http_errors = 0
    for code, cnt in d.get("statusCodeDistribution", {}).items():
        if not str(code).startswith("2"):
            http_errors += int(cnt)
    transport_errors = sum(map(int, d.get("errorDistribution", {}).values()))
    if not any(d.get("statusCodeDistribution", {}).values()) and not transport_errors:
        raise SystemExit(f"{path}: no requests recorded")
    return (
        d["summary"]["requestsPerSec"],
        pct.get("p50", 0) * 1000,
        pct.get("p95", 0) * 1000,
        pct.get("p99", 0) * 1000,
        http_errors, transport_errors,
    )

burst_errors = 0
print("\n### Phase 1: Concurrency Ladder — Authenticated DB Paginated Read (`GET /api/admin/items`)")
print("| Concurrency | RPS | P50 (ms) | P95 (ms) | P99 (ms) | Non-2xx | Transport Errors | Goroutines | HeapInuse (MB) | DB Open / Pool Waits / Queue Waits |")
print("| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |")
for c in (16, 64, 128, 256, 512, 1024):
    rps, p50, p95, p99, http_errors, transport_errors = parse_oha(os.path.join(res, f"ladder_items_c{c}.json"))
    m = json.load(open(os.path.join(res, f"ladder_items_c{c}_metrics.json")))
    burst_errors += http_errors + transport_errors
    print(f"| {c} | {rps:,.1f} | {p50:.2f} | {p95:.2f} | {p99:.2f} | {http_errors} | {transport_errors} | {int(m['goroutines'])} | {m['heap_inuse_mb']:.1f} | {int(m['db_open'])} / {int(m['db_wait_count'])} / {int(m['db_queue_wait_count'])} |")

print("\n### Phase 1b: Concurrency Ladder — Authenticated Cached Dashboard (`GET /api/admin/dashboard`)")
print("| Concurrency | RPS | P50 (ms) | P95 (ms) | P99 (ms) | Non-2xx | Transport Errors |")
print("| ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
for c in (16, 64, 128, 256, 512, 1024):
    rps, p50, p95, p99, http_errors, transport_errors = parse_oha(os.path.join(res, f"ladder_dash_c{c}.json"))
    burst_errors += http_errors + transport_errors
    print(f"| {c} | {rps:,.1f} | {p50:.2f} | {p95:.2f} | {p99:.2f} | {http_errors} | {transport_errors} |")

print("\n### Phase 3: Soak Samples")
soak = json.load(open(os.path.join(res, "soak.json")))
print("| Elapsed (s) | Goroutines | HeapInuse (MB) | RSS (MB) | DB Open | DB InUse | Queued |")
print("| ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
for s in soak.get("soak_samples", []):
    print(f"| {s['elapsed_sec']} | {s['goroutines']} | {s['heap_inuse_mb']:.2f} | {s['rss_mb']:.2f} | {s['db_open']} | {s['db_in_use']} | {s['db_queue_waiting']} |")
cd = soak.get("cooldown")
if cd:
    print(f"| +{cd['elapsed_sec']} (cooldown+GC) | {cd['goroutines']} | {cd['heap_inuse_mb']:.2f} | {cd['rss_mb']:.2f} | {cd['db_open']} | {cd['db_in_use']} | {cd['db_queue_waiting']} |")

checks = ["mixed_c128", "mixed_c256", "soak"]
if os.environ.get("RAMP_WORKERS"):
    checks.append("ramp")
for name in checks:
    with open(os.path.join(res, name + ".json")) as f:
        report = json.load(f)
    if not report["total_req"] or report["total_err"]:
        raise SystemExit(f"{name}: empty run or failed requests")
if burst_errors:
    print(f"Warning: {burst_errors} burst errors across the connection ladder", file=sys.stderr)
    if os.environ.get("STRICT_BURST") != "0":
        raise SystemExit("Connection burst gate failed")
if not cd or cd["db_in_use"] or cd["db_queue_waiting"]:
    raise SystemExit("Missing cooldown sample or database work still pending")
PY
