#!/usr/bin/env bash
# Run a disposable MySQL workload inside one Apple container on Apple silicon.
set -euo pipefail
umask 077

root=$(cd "$(dirname "$0")" && pwd -P)
duration=${SOAK_DURATION:-60s}
pool=${BENCH_MAX_OPEN_CONNS:-2}
cpus=${BENCH_CPUS:-1}
# MySQL Community 8.4.13, Linux ARM64. The guest has no network after the pull.
image=docker.io/library/mysql@sha256:2873e8d2292fdea6a376f8abb7b09ec40f9b9a89ceb670c5a876402f74b0e61a

[[ $(uname -s) == Darwin && $(uname -m) == arm64 ]] || { echo "Apple silicon is required" >&2; exit 1; }
[[ $cpus =~ ^[1-9][0-9]*$ ]] || { echo "Invalid BENCH_CPUS" >&2; exit 1; }
[[ $pool =~ ^[1-9][0-9]*$ ]] || { echo "Invalid BENCH_MAX_OPEN_CONNS" >&2; exit 1; }
[[ $duration =~ ^[1-9][0-9]*[smh]$ ]] || { echo "Use a positive number of seconds, minutes or hours" >&2; exit 1; }
container system status >/dev/null

results=${BENCH_RESULTS:-"$root/results"}
mkdir -p "$results"
report=$(mktemp -d "$results/apple.XXXXXXXX")
stage=$(mktemp -d)
name="aula-bench-$(basename "$stage" | tr '[:upper:]' '[:lower:]' | tr -cd '[:alnum:]')"
active=false
cleanup() {
    if [[ $active == true ]]; then
        container delete --force "$name" >/dev/null 2>&1 || true
    fi
    rm -rf "$stage"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
echo "Results in $report"
(
    cd "$root"
    export GOWORK=off GOOS=linux GOARCH=arm64 CGO_ENABLED=0 GOMAXPROCS=1
    go build -p 1 -trimpath -mod=readonly -ldflags="-s -w" -o "$stage/server" ./server
    go build -p 1 -trimpath -mod=readonly -ldflags="-s -w" -o "$stage/loadgen" ./loadgen
)
cp "$root/mysql-guest.sh" "$stage/guest.sh"
chmod 755 "$stage"
chmod 555 "$stage/server" "$stage/loadgen" "$stage/guest.sh"
active=true
status=0
container run --rm --name "$name" --platform linux/arm64 --progress none \
    --network none --no-dns --cpus "$cpus" --memory 1152M --user mysql --read-only --tmpfs /tmp \
    --mount "type=bind,source=$stage,target=/check,readonly" --env "BENCH_MAX_OPEN_CONNS=$pool" --env "BENCH_CPUS=$cpus" \
    --entrypoint /bin/bash "$image" /check/guest.sh "$duration" >"$report/guest.log" 2>&1 || status=$?
if [[ $status == 0 ]]; then active=false; fi
python3 - "$report" "$status" "$pool" "$cpus" <<'PY'
import json
from pathlib import Path
import sys

folder = Path(sys.argv[1])
log = (folder / "guest.log").read_text()
if "REPORT BEGIN\n" not in log or "\nREPORT END" not in log:
    sys.exit("Guest failed before producing a report. See " + str(folder / "guest.log"))
stats = json.loads(log.split("REPORT BEGIN\n", 1)[1].split("\nREPORT END", 1)[0])
stats["guest_cpus"] = int(sys.argv[4])
stats["db_pool_limit"] = int(sys.argv[3])
(folder / "soak.json").write_text(json.dumps(stats, indent=2) + "\n")
print(stats["total_attempts"], "attempts,", stats["total_err"], "errors")
if int(sys.argv[2]) or stats["total_err"] or stats["sample_errors"] or not stats["total_req"]:
    sys.exit("Workload failed. Inspect the saved diagnostics.")
samples = stats["soak_samples"] + [stats["cooldown"]]
if not stats["soak_samples"] or stats["cooldown"]["db_in_use"] or stats["cooldown"]["db_queue_waiting"] or any(s["db_open"] > int(sys.argv[3]) for s in samples):
    sys.exit("Database pool or sampling check failed")
posts = next(r["requests"] for r in stats["endpoints"] if r["endpoint"] == "POST /api/admin/items")
rows = list(map(int, log.split("\nROWS ", 1)[1].splitlines()[0].split()))
dashboard = json.loads(log.split("\nDASH ", 1)[1].splitlines()[0])
if rows != [2000 + posts, 1000 + posts, 2000 + posts] or rows[:2] != [dashboard["total_items"], dashboard["active_items"]]:
    sys.exit("Write reconciliation failed")
print("Verified", posts, "creates, unique codes, dashboard totals and database cooldown")
PY
