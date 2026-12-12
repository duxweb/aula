#!/usr/bin/env python3
"""Promote an isolated PostgreSQL standby under two running Aula processes."""
import argparse
from contextlib import contextmanager
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

from release_app import check, install, login, server, verify_session


def eventually(test, message, timeout=45):
    deadline = time.monotonic() + timeout
    while not test():
        check(time.monotonic() < deadline, message)
        time.sleep(.1)


class Cluster:
    """A private pair with no TCP listeners and a stable client socket directory."""

    def __init__(self, root):
        self.root = root
        self.env = {"PATH": os.environ["PATH"], "HOME": str(root), "LC_ALL": "C"}
        self.active = root / "active"
        self.dsn = f"host={self.active} port=5432 dbname=postgres user=aula sslmode=disable connect_timeout=3"

    def run(self, *args, timeout=90):
        cmd = subprocess.run(args, cwd=self.root, env=self.env, stdout=subprocess.PIPE,
                             text=True, check=True, timeout=timeout)
        return cmd.stdout.strip()

    def sql(self, name, query):
        return self.run("psql", "-XAtqw", "-v", "ON_ERROR_STOP=1", "-U", "aula",
                        "-d", "postgres", "-h", self.root / name, "-p", "5432", "-c", query, timeout=15)

    def ctl(self, name, *args):
        return self.run("pg_ctl", "-D", self.root / name / "data", "-w", "-t", "60", *args)

    def start(self, name):
        directory = self.root / name
        self.ctl(name, "-l", directory / "postgres.log", "-o",
                 f"-k {directory} -p 5432 -c listen_addresses='' -c autovacuum=on", "start")

    def initialize(self):
        primary = self.root / "primary"
        standby = self.root / "standby"
        primary.mkdir()
        standby.mkdir()
        self.run("initdb", "-D", primary / "data", "-U", "aula", "--no-locale",
                 "--encoding=UTF8", "--auth-local=trust", "--auth-host=reject")
        self.start("primary")
        self.active.symlink_to(primary)
        self.run("pg_basebackup", "-D", standby / "data", "-R", "-c", "fast", "-X", "stream",
                 "-w", "-h", primary, "-p", "5432", "-U", "aula")
        self.start("standby")
        check(self.sql("standby", "SELECT pg_is_in_recovery()") == "t", "Expected a standby")
        self.sql("primary", "ALTER SYSTEM SET synchronous_standby_names = '*'")
        self.sql("primary", "ALTER SYSTEM SET synchronous_commit = 'remote_apply'")
        self.sql("primary", "SELECT pg_reload_conf()")
        eventually(lambda: self.sql("primary", "SELECT count(*) FROM pg_stat_replication "
                                    "WHERE state='streaming' AND sync_state='sync'") == "1",
                   "Standby did not join synchronous replication")
        check(self.sql("primary", "SHOW synchronous_commit") == "remote_apply", "Replication mode mismatch")
        print("Synchronous standby ready on PostgreSQL", self.sql("primary", "SHOW server_version"), flush=True)

    def promote(self):
        check(not (self.root / "primary/data/postmaster.pid").exists(), "Old primary is not fenced")
        self.ctl("standby", "promote")
        check(self.sql("standby", "SELECT pg_is_in_recovery()") == "f", "Promotion failed")
        target = self.root / "next"
        target.symlink_to(self.root / "standby")
        target.replace(self.active)

    def close(self):
        for name in ("primary", "standby"):
            if (self.root / name / "data/postmaster.pid").exists():
                self.ctl(name, "-m", "immediate", "stop")


@contextmanager
def cluster():
    check(os.geteuid() != 0, "Run the drill as an unprivileged user")
    for tool in ("psql", "postgres", "pg_ctl", "pg_basebackup", "initdb"):
        check(shutil.which(tool), f"Missing {tool} on PATH")
    root = Path(tempfile.mkdtemp(dir="/tmp", prefix="aula-pg-"))
    pair = Cluster(root)
    try:
        pair.initialize()
        yield pair
    finally:
        pair.close()
        shutil.rmtree(root)


def exercise(binary, pair):
    a, b = pair.root / "first", pair.root / "second"
    a.mkdir()
    password = install(binary, a, {"driver": "pgsql", "dsn": pair.dsn})
    shutil.copytree(a, b)

    with server(binary, a) as (left, first), server(binary, b, graceful=True) as (right, second):
        token = login(left, password)
        verify_session(right, token)
        for request in (left, right):
            request("/_ops/ready")
        started = time.monotonic()
        pair.ctl("primary", "-m", "immediate", "stop")
        for request in (left, right):
            request("/_ops/health")
            request("/_ops/ready", 503)
        pair.promote()
        for request in (left, right):
            request("/_ops/ready")
            verify_session(request, token)
        new_token = login(right, password)
        check(new_token != token, "The new login reused the old session")
        verify_session(left, new_token)
        check(first.poll() is None and second.poll() is None, "An application exited during failover")
        elapsed = time.monotonic() - started
        print(f"Both replicas recovered, retained the old session and committed a new session in {elapsed:.3f}s")
        first.kill()
        first.wait(timeout=10)
        verify_session(right, new_token)
        with server(binary, a, graceful=True) as (restarted, _):
            restarted("/_ops/ready")
            verify_session(restarted, new_token)
            verify_session(restarted, token)
            verify_session(right, token)
            right("/api/admin/logout", data={}, bearer=token)
            restarted("/api/admin/me", 401, bearer=token)
            right("/api/admin/me", 401, bearer=token)
            verify_session(restarted, new_token)
            verify_session(right, new_token)
            print("Both replicas observed revocation immediately and retained the other session")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda path: Path(path).resolve(strict=True))
    args = parser.parse_args()
    with cluster() as pair:
        exercise(args.binary, pair)


if __name__ == "__main__":
    main()
