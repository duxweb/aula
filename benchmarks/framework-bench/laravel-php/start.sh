#!/usr/bin/env bash
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export BENCH_PORT="${BENCH_PORT:-18080}"
export BENCH_DB="${BENCH_DB:?BENCH_DB must be set}"
BENCH_WORKERS="${BENCH_WORKERS:-8}"

PHP_BIN="${PHP_BIN:-$(command -v php)}"
if [[ -x "/opt/homebrew/Cellar/php@8.4/8.4.28/sbin/php-fpm" ]]; then
    PHP_FPM_BIN="${PHP_FPM_BIN:-/opt/homebrew/Cellar/php@8.4/8.4.28/sbin/php-fpm}"
else
    PHP_FPM_BIN="${PHP_FPM_BIN:-$(command -v php-fpm)}"
fi
NGINX_BIN="${NGINX_BIN:-$(command -v nginx)}"

# Cache Laravel config and routes for production benchmark performance (picks up current BENCH_DB)
"$PHP_BIN" "$DIR/artisan" config:cache >/dev/null
"$PHP_BIN" "$DIR/artisan" route:cache >/dev/null

RUN_DIR="$(mktemp -d "${TMPDIR:-/tmp}/laravel-bench.XXXXXX")"
FPM_PID=""
NGINX_PID=""

cleanup() {
    if [[ -n "$NGINX_PID" ]] && kill -0 "$NGINX_PID" 2>/dev/null; then
        kill -TERM "$NGINX_PID" 2>/dev/null || true
        wait "$NGINX_PID" 2>/dev/null || true
    fi
    if [[ -n "$FPM_PID" ]] && kill -0 "$FPM_PID" 2>/dev/null; then
        kill -TERM "$FPM_PID" 2>/dev/null || true
        wait "$FPM_PID" 2>/dev/null || true
    fi
    rm -rf "$RUN_DIR"
}
trap cleanup EXIT INT TERM

FPM_SOCK="$RUN_DIR/php-fpm.sock"

cat >"$RUN_DIR/php-fpm.conf" <<EOF
[global]
pid = $RUN_DIR/php-fpm.pid
error_log = $RUN_DIR/php-fpm.log
daemonize = no

[www]
listen = $FPM_SOCK
listen.mode = 0660
pm = static
pm.max_children = $BENCH_WORKERS
clear_env = no
catch_workers_output = no
EOF

cat >"$RUN_DIR/nginx.conf" <<EOF
worker_processes auto;
pid $RUN_DIR/nginx.pid;
error_log $RUN_DIR/nginx-error.log warn;

events {
    worker_connections 2048;
}

http {
    default_type application/octet-stream;
    access_log off;
    sendfile on;
    tcp_nopush on;
    tcp_nodelay on;
    keepalive_timeout 65;

    client_body_temp_path $RUN_DIR/client_body;
    proxy_temp_path $RUN_DIR/proxy;
    fastcgi_temp_path $RUN_DIR/fastcgi;
    uwsgi_temp_path $RUN_DIR/uwsgi;
    scgi_temp_path $RUN_DIR/scgi;

    server {
        listen 127.0.0.1:${BENCH_PORT};
        server_name _;
        root $DIR/public;
        index index.php;

        location / {
            try_files \$uri \$uri/ /index.php?\$query_string;
        }

        location ~ \.php\$ {
            fastcgi_pass unix:$FPM_SOCK;
            fastcgi_index index.php;
            fastcgi_param SCRIPT_FILENAME \$realpath_root\$fastcgi_script_name;
            fastcgi_param QUERY_STRING \$query_string;
            fastcgi_param REQUEST_METHOD \$request_method;
            fastcgi_param CONTENT_TYPE \$content_type;
            fastcgi_param CONTENT_LENGTH \$content_length;
            fastcgi_param SCRIPT_NAME \$fastcgi_script_name;
            fastcgi_param REQUEST_URI \$request_uri;
            fastcgi_param DOCUMENT_URI \$document_uri;
            fastcgi_param DOCUMENT_ROOT \$document_root;
            fastcgi_param SERVER_PROTOCOL \$server_protocol;
            fastcgi_param REQUEST_SCHEME \$scheme;
            fastcgi_param GATEWAY_INTERFACE CGI/1.1;
            fastcgi_param SERVER_SOFTWARE nginx;
            fastcgi_param REMOTE_ADDR \$remote_addr;
            fastcgi_param REMOTE_PORT \$remote_port;
            fastcgi_param SERVER_ADDR \$server_addr;
            fastcgi_param SERVER_PORT \$server_port;
            fastcgi_param SERVER_NAME \$server_name;
            fastcgi_param REDIRECT_STATUS 200;
            fastcgi_keep_conn on;
        }
    }
}
EOF

"$PHP_FPM_BIN" -F -y "$RUN_DIR/php-fpm.conf" \
    -d opcache.enable=1 \
    -d opcache.validate_timestamps=0 \
    -d opcache.memory_consumption=128 \
    -d opcache.interned_strings_buffer=16 \
    -d opcache.max_accelerated_files=20000 &
FPM_PID=$!

# Wait briefly for php-fpm socket to appear
for _ in $(seq 1 50); do
    if [[ -S "$FPM_SOCK" ]]; then
        break
    fi
    sleep 0.05
done

"$NGINX_BIN" -g "daemon off;" -c "$RUN_DIR/nginx.conf" -p "$RUN_DIR/" &
NGINX_PID=$!

wait "$NGINX_PID"
