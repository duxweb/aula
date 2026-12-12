"""Shared helpers for isolated Aula release drills."""
import contextlib
import http.client
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import sqlite3
import subprocess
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
def server(binary, root, *, graceful=False):
    env, port, token = launch(binary, root)
    proc = subprocess.Popen([binary], cwd=root, env=env, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL)

    def request(path, expected=200, data=None, auth=False, bearer=None):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=15)
        try:
            headers = {"Content-Type": "application/json"}
            if auth or bearer:
                headers["Authorization"] = "Bearer " + (token if auth else bearer)
            body = json.dumps(data) if data is not None else None
            conn.request("POST" if body is not None else "GET", path, body, headers)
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
        if graceful:
            check(proc.poll() is None, "Server stopped before shutdown was requested")
            proc.terminate()
            check(proc.wait(timeout=15) == 0, "Server failed to shut down gracefully")
    finally:
        if proc.poll() is None:
            proc.terminate()
            try:
                proc.wait(timeout=15)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise


def install(binary, root, database, monitor=True):
    password = "A9!" + secrets.token_hex(16)
    with server(binary, root) as (request, proc):
        request("/install")
        if monitor:
            request("/_ops/ready", 503)
        request("/api/admin/install/database", data=database)
        proc.wait(timeout=30)
    with server(binary, root) as (request, proc):
        request("/api/admin/install/complete", data={"username": "operator", "name": "Operator",
                                                     "password": password})
        proc.wait(timeout=30)
    return password


def login(request, password):
    response = request("/api/admin/login", data={"username": "operator", "password": password})
    token = json.loads(response)["data"]["token"]
    check(token, "Login returned an empty session")
    return token


def verify_session(request, token):
    user = json.loads(request("/api/admin/me", bearer=token))["data"]["user"]
    check(user["username"] == "operator", "Unexpected identity")


def snapshot_sqlite(root, backup):
    """Copy the stopped fixture, including committed pages still in its WAL."""
    database = root / "storage" / "aula.sqlite"
    check(database.is_file(), "The fixture database is missing")
    database_files = {database.name + suffix for suffix in ("", "-wal", "-shm", "-journal")}

    def ignore(directory, names):
        return database_files if Path(directory) == database.parent else set()

    shutil.copytree(root, backup, ignore=ignore)
    target = backup / database.relative_to(root)
    with contextlib.closing(sqlite3.connect(database.as_uri() + "?mode=ro", uri=True)) as source, \
            contextlib.closing(sqlite3.connect(target)) as dest:
        source.backup(dest)
        check(dest.execute("PRAGMA quick_check").fetchall() == [("ok",)], "SQLite backup check failed")
