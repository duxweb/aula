#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
PORT="${BENCH_PORT:-18280}"
ROUNDS="${BENCH_ROUNDS:-3}"
DURATION="${BENCH_DURATION:-6s}"
WARMUP="${BENCH_WARMUP:-2s}"
RESULTS_DIR="${ROOT}/results"
mkdir -p "${RESULTS_DIR}"

sum_tree_rss_kb() {
  local root_pid="$1"
  python3 - "$root_pid" <<'PY'
import subprocess, sys
root = int(sys.argv[1])
out = subprocess.check_output(["ps", "-eo", "pid=,ppid=,rss="], text=True)
children = {}
rss = {}
for line in out.splitlines():
    parts = line.split()
    if len(parts) != 3:
        continue
    p, pp, r = int(parts[0]), int(parts[1]), int(parts[2])
    children.setdefault(pp, []).append(p)
    rss[p] = r
total = 0
stack = [root]
seen = set()
while stack:
    cur = stack.pop()
    if cur in seen:
        continue
    seen.add(cur)
    total += rss.get(cur, 0)
    stack.extend(children.get(cur, []))
print(total)
PY
}

kill_tree() {
  local root_pid="$1"
  python3 - "$root_pid" <<'PY'
import os, signal, subprocess, sys
root = int(sys.argv[1])
out = subprocess.check_output(["ps", "-eo", "pid=,ppid="], text=True)
children = {}
for line in out.splitlines():
    parts = line.split()
    if len(parts) != 2:
        continue
    p, pp = int(parts[0]), int(parts[1])
    children.setdefault(pp, []).append(p)
order = []
stack = [root]
seen = set()
while stack:
    cur = stack.pop()
    if cur in seen:
        continue
    seen.add(cur)
    order.append(cur)
    stack.extend(children.get(cur, []))
for p in reversed(order):
    try:
        os.kill(p, signal.SIGTERM)
    except ProcessLookupError:
        pass
PY
  sleep 0.5
  kill -9 "${root_pid}" 2>/dev/null || true
  wait "${root_pid}" 2>/dev/null || true
}

run_target() {
  local name="$1"
  local cmd="$2"
  local db="${RESULTS_DIR}/${name}.db"
  "${ROOT}/seed.sh" "${db}" >/dev/null

  echo "=== Benchmarking ${name} ==="
  local t0 t1 cold_ms pid
  t0=$(python3 -c 'import time; print(int(time.time()*1000))')

  (
    export BENCH_PORT="${PORT}"
    export BENCH_DB="${db}"
    export BENCH_WORKERS=8
    export APP_ENV=production
    export APP_DEBUG=false
    export APP_URL="http://127.0.0.1:${PORT}"
    exec bash -c "${cmd}"
  ) >"${RESULTS_DIR}/${name}.server.log" 2>&1 &
  pid=$!

  local ready=0
  for _ in $(seq 1 200); do
    if curl -sf "http://127.0.0.1:${PORT}/api/ping" >/dev/null 2>&1; then
      ready=1
      break
    fi
    sleep 0.05
  done
  t1=$(python3 -c 'import time; print(int(time.time()*1000))')
  cold_ms=$((t1 - t0))

  if [ "${ready}" -ne 1 ]; then
    echo "ERROR: ${name} failed to start on port ${PORT}" >&2
    tail -n 30 "${RESULTS_DIR}/${name}.server.log" >&2 || true
    kill_tree "${pid}"
    return 1
  fi

  # Warmup
  oha -z "${WARMUP}" -c 32 --no-tui "http://127.0.0.1:${PORT}/api/ping" >/dev/null 2>&1 || true
  oha -z "${WARMUP}" -c 16 --no-tui "http://127.0.0.1:${PORT}/api/items?page=1&pageSize=20&status=active" >/dev/null 2>&1 || true

  local rss_kb
  rss_kb=$(sum_tree_rss_kb "${pid}")

  for r in $(seq 1 "${ROUNDS}"); do
    oha -z "${DURATION}" -c 64 --no-tui --output-format json \
      "http://127.0.0.1:${PORT}/api/ping" >"${RESULTS_DIR}/${name}.s1.r${r}.json"
  done
  for r in $(seq 1 "${ROUNDS}"); do
    oha -z "${DURATION}" -c 32 --no-tui --output-format json \
      "http://127.0.0.1:${PORT}/api/items?page=1&pageSize=20&status=active" >"${RESULTS_DIR}/${name}.s2.r${r}.json"
  done
  for r in $(seq 1 "${ROUNDS}"); do
    oha -z "${DURATION}" -c 16 --no-tui --output-format json \
      -m POST -H "Content-Type: application/json" \
      -d '{"name":"Bench Item","price":199,"status":"active"}' \
      "http://127.0.0.1:${PORT}/api/items" >"${RESULTS_DIR}/${name}.s3.r${r}.json"
  done

  printf '{"name":"%s","cold_ms":%d,"rss_kb":%d}\n' "${name}" "${cold_ms}" "${rss_kb}" >"${RESULTS_DIR}/${name}.meta.json"

  kill_tree "${pid}"
  rm -f "${db}" "${db}-wal" "${db}-shm"
  sleep 0.5
}

TARGETS=()
[ -x "${ROOT}/bin/bench-aula" ] && TARGETS+=("aula|${ROOT}/bin/bench-aula")
[ -x "${ROOT}/bin/bench-laravel-go" ] && TARGETS+=("laravel-go|${ROOT}/bin/bench-laravel-go")
[ -x "${ROOT}/bin/bench-goravel" ] && TARGETS+=("goravel|${ROOT}/bin/bench-goravel")
[ -x "${ROOT}/bin/bench-gin" ] && TARGETS+=("gin|${ROOT}/bin/bench-gin")
[ -x "${ROOT}/axum/target/release/bench-axum" ] && TARGETS+=("axum|${ROOT}/axum/target/release/bench-axum")
[ -x "${ROOT}/laravel-rust/target/release/bench-laravel-rust" ] && TARGETS+=("laravel-rust|${ROOT}/laravel-rust/target/release/bench-laravel-rust")
[ -x "${ROOT}/loco/target/release/bench-loco" ] && TARGETS+=("loco|${ROOT}/loco/target/release/bench-loco")
[ -x "${ROOT}/webman/start.sh" ] && TARGETS+=("webman|${ROOT}/webman/start.sh")
[ -x "${ROOT}/laravel-php/start.sh" ] && TARGETS+=("laravel-php|${ROOT}/laravel-php/start.sh")

if [ "$#" -gt 0 ]; then
  FILTER="$*"
else
  FILTER=""
fi

for entry in "${TARGETS[@]}"; do
  name="${entry%%|*}"
  cmd="${entry#*|}"
  if [ -n "${FILTER}" ] && [[ " ${FILTER} " != *" ${name} "* ]]; then
    continue
  fi
  run_target "${name}" "${cmd}"
done

python3 - "${RESULTS_DIR}" "${ROUNDS}" <<'PY'
import glob, json, os, statistics, sys

res_dir = sys.argv[1]
rounds = int(sys.argv[2])

rows = []
for meta_path in sorted(glob.glob(os.path.join(res_dir, "*.meta.json"))):
    meta = json.load(open(meta_path))
    name = meta["name"]
    rec = {
        "name": name,
        "cold_ms": meta["cold_ms"],
        "rss_mb": round(meta["rss_kb"] / 1024.0, 1),
    }
    for s in ("s1", "s2", "s3"):
        rps_list, p50_list, p99_list, err_total = [], [], [], 0
        for r in range(1, rounds + 1):
            p = os.path.join(res_dir, f"{name}.{s}.r{r}.json")
            if not os.path.exists(p):
                continue
            d = json.load(open(p))
            rps_list.append(d["summary"]["requestsPerSec"])
            pct = d.get("latencyPercentiles", {})
            p50_list.append(pct.get("p50", 0.0) * 1000.0)
            p99_list.append(pct.get("p99", 0.0) * 1000.0)
            codes = d.get("statusCodeDistribution", {})
            for code, cnt in codes.items():
                if not str(code).startswith("2"):
                    err_total += int(cnt)
            for err_msg, cnt in d.get("errorDistribution", {}).items():
                if "deadline" not in err_msg.lower():
                    err_total += int(cnt)
        rec[f"{s}_rps"] = round(statistics.median(rps_list), 1) if rps_list else 0.0
        rec[f"{s}_p50"] = round(statistics.median(p50_list), 2) if p50_list else 0.0
        rec[f"{s}_p99"] = round(statistics.median(p99_list), 2) if p99_list else 0.0
        rec[f"{s}_err"] = err_total
    rows.append(rec)

with open(os.path.join(res_dir, "summary.json"), "w") as f:
    json.dump(rows, f, indent=2)

print("\n| Framework | S1 `/ping` RPS | S1 P99 (ms) | S2 `/items` RPS | S2 P99 (ms) | S3 `POST` RPS | S3 P99 (ms) | Cold Start (ms) | RSS (MB) | Errors |")
print("| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
for r in rows:
    errs = r["s1_err"] + r["s2_err"] + r["s3_err"]
    print(f"| {r['name']} | {r['s1_rps']:,.1f} | {r['s1_p99']:.2f} | {r['s2_rps']:,.1f} | {r['s2_p99']:.2f} | {r['s3_rps']:,.1f} | {r['s3_p99']:.2f} | {r['cold_ms']} | {r['rss_mb']:.1f} | {errs} |")
PY
