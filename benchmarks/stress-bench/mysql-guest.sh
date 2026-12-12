#!/bin/bash
# Guest entry point of run-apple.sh. No host credentials or writable host mounts.
set -euo pipefail
[[ $UID != 0 && $(ls /sys/class/net) == lo && -x /check/server && -x /check/loadgen ]]
read -r quota period < /sys/fs/cgroup/cpu.max
[[ ${BENCH_CPUS:-1} =~ ^[1-9][0-9]*$ && $quota =~ ^[0-9]+$ && $period =~ ^[1-9][0-9]*$ ]]
(( quota == ${BENCH_CPUS:-1} * period ))
echo "Linux $(uname -r) $(uname -m), UID=$UID, CPU quota $(cat /sys/fs/cgroup/cpu.max)"
mysqld --version
cd /tmp
mkdir mysql-data
options=(--no-defaults --datadir=/tmp/mysql-data --socket=/tmp/mysql.sock --pid-file=/tmp/mysql.pid
    --skip-networking --mysqlx=OFF --secure-file-priv=NULL --skip-log-bin --innodb-buffer-pool-size=96M
    --innodb-redo-log-capacity=32M --innodb-flush-method=fsync --tmpdir=/tmp)
mysqld "${options[@]}" --initialize-insecure
mysqld "${options[@]}" &
database=$!
cleanup() {
    if [[ -n ${server:-} ]]; then
        kill "$server" 2>/dev/null || true
        wait "$server" || true
    fi
    kill "$database" 2>/dev/null || true
    wait "$database" || true
}
trap cleanup EXIT
sql=(mysql --no-defaults --protocol=socket --socket=/tmp/mysql.sock --batch --skip-column-names -u root)
for i in {1..150}; do
    kill -0 "$database"
    if "${sql[@]}" -e 'SELECT 1' >/dev/null 2>&1; then break; fi
    sleep .2
done
"${sql[@]}" -e 'CREATE DATABASE lab'
export BENCH_DSN='root@unix(/tmp/mysql.sock)/lab?parseTime=true&clientFoundRows=true'
export BENCH_DRIVER=mysql BENCH_SEED=2000 BENCH_PORT=18100 GOMAXPROCS=${BENCH_CPUS:-1}
url=http://127.0.0.1:$BENCH_PORT
/check/server >/dev/null &
server=$!
for i in {1..150}; do
    kill -0 "$server"
    if curl -sf --noproxy '*' "$url/healthz"; then break; fi
    sleep .2
done
kill -0 "$server"
curl --noproxy '*' -fsS "$url/healthz"
echo
status=0
/check/loadgen -url "$url" -c 128 -ramp 5s -d "$1" -out /tmp/report.json -pid "$server" -sample 10s || status=$?
echo 'REPORT BEGIN'
cat /tmp/report.json
echo
echo 'REPORT END'
rows=$("${sql[@]}" lab -e "SELECT COUNT(*),SUM(status='active'),COUNT(DISTINCT code) FROM stress_items")
echo "ROWS $rows"
dashboard=$(curl -fsS --noproxy '*' "$url/api/admin/dashboard" -H 'Authorization: Bearer aula-stress-bearer-token-v1')
echo "DASH $dashboard"
exit "$status"
