#!/usr/bin/env python3
"""Exercise a compiled Aula application in a private temporary SQLite root."""
import argparse
import contextlib
import http.client
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile
import time


def check(value, reason):
    if not value:
        raise RuntimeError(reason)


def launch(binary, root):
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        port = probe.getsockname()[1]
    token = secrets.token_hex(32)
    env = {k: os.environ[k] for k in ("PATH", "SYSTEMROOT", "TMPDIR") if k in os.environ}
    env.update(AULA_ROOT=str(root), AULA_ADDR=f"127.0.0.1:{port}",
               AULA_MONITOR_TOKEN=token, AULA_RESTART_MODE="supervisor", HOME=str(root))
    return env, port, token


@contextlib.contextmanager
def server(binary, root):
    env, port, token = launch(binary, root)
    proc = subprocess.Popen([binary], cwd=root, env=env, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL)

    def request(path, expected=200, data=None, auth=False):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=15)
        try:
            headers = {"Content-Type": "application/json"}
            if auth:
                headers["Authorization"] = "Bearer " + token
            conn.request("POST" if data else "GET", path, json.dumps(data) if data else None, headers)
            response = conn.getresponse()
            body = response.read()
            check(response.status == expected, f"{path} returned {response.status}, expected {expected}")
            return body
        finally:
            conn.close()

    try:
        deadline = time.monotonic() + 45
        while True:
            check(proc.poll() is None, "Application exited before startup")
            try:
                request("/api/admin/install/status")
                break
            except ConnectionRefusedError:
                check(time.monotonic() < deadline, "Application did not start")
                time.sleep(.1)
        yield request, proc
    finally:
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=15)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise


def validate(binary, root, monitor):
    with server(binary, root) as (request, _):
        state = json.loads(request("/api/admin/install/status"))["data"]
        check(state["state"] == "ready" and (not monitor or state["database_ready"]), "Database is not ready")
        if monitor:
            request("/_ops/health")
            request("/_ops/ready")
            request("/_ops/metrics", 401)
            metrics = request("/_ops/metrics", auth=True)
            check(b"runa_runtime_goroutines " in metrics and b"runa_http_requests_total{" in metrics,
                  "Runtime or HTTP metrics missing")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda name: Path(name).resolve(strict=True))
    parser.add_argument("--previous", type=lambda name: Path(name).resolve(strict=True))
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp) / "app"
        root.mkdir()
        initial = args.previous or args.binary
        with server(initial, root) as (request, proc):
            request("/install")
            if not args.previous:
                request("/_ops/ready", 503)
            request("/api/admin/install/database", data={"driver": "sqlite", "dsn": "storage/aula.sqlite"})
            proc.wait(timeout=30)
        with server(initial, root) as (request, proc):
            request("/api/admin/install/complete", data={"username": "operator", "name": "Operator",
                                                         "password": "A9!" + secrets.token_hex(16)})
            proc.wait(timeout=30)
        validate(initial, root, not args.previous)
        print("Installer, restarts and first boot passed")
        backup = Path(tmp) / "snapshot"
        shutil.copytree(root, backup)
        env, _, _ = launch(args.binary, root)
        for command in (["db:sync", "--plan"], ["db:sync"], ["db:sync"]):
            subprocess.run([args.binary, *command], cwd=root, env=env, stdout=subprocess.DEVNULL,
                           check=True, timeout=90)
        validate(args.binary, root, True)
        print("Preview, two migrations, readiness and authenticated metrics passed")
        restored = Path(tmp) / "restored"
        shutil.copytree(backup, restored)
        validate(initial, restored, not args.previous)
        print("Stopped snapshot restored into a separate root and booted successfully")


if __name__ == "__main__":
    main()
