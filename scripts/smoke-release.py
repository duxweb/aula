#!/usr/bin/env python3
"""Exercise a compiled Aula application in a private temporary SQLite root."""
import argparse
import json
from pathlib import Path
import secrets
import shutil
import subprocess
import tempfile

from release_app import check, install, launch, login, server, snapshot_sqlite, verify_session


def apple_container(binary, previous):
    """Run the same drill in a disposable ARM64 guest with only loopback."""
    cli = shutil.which("container")
    check(cli, "Apple container CLI is missing from PATH")
    # Official Python 3.13.18 Alpine 3.25 ARM64 manifest, pinned independently of its tag.
    image = "docker.io/library/python@sha256:e4dcc09b7951be50edb3d2e10c9973d6577298b85460d77d3e431cb26e6db65b"
    name = "aula-check-" + secrets.token_hex(8)
    scripts = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory() as tmp:
        stage = Path(tmp).resolve() / "check"
        stage.mkdir()
        stage.chmod(0o755)
        for file in ("smoke-release.py", "release_app.py"):
            shutil.copyfile(scripts / file, stage / file)
            (stage / file).chmod(0o644)
        args = ["/check/smoke-release.py", "/check/candidate"]
        for source, target in ((binary, "candidate"), (previous, "previous")):
            if source:
                shutil.copyfile(source, stage / target)
                (stage / target).chmod(0o555)
        if previous:
            args.extend(["--previous", "/check/previous"])
        guard = """
import os, platform, socket, sys
if os.getuid() == 0 or platform.machine() != 'aarch64':
    sys.exit('Expected an unprivileged ARM64 guest')
if {name for _, name in socket.if_nameindex()} != {'lo'}:
    sys.exit('Expected only the loopback interface')
if os.path.exists('/usr/share/zoneinfo/Asia/Shanghai'):
    sys.exit('Guest time zone data was not masked')
print('Linux', platform.release(), platform.machine(), 'uid', os.getuid(), 'loopback only', flush=True)
os.execv(sys.executable, [sys.executable, '-B', *sys.argv[1:]])
"""
        command = [cli, "run", "--rm", "--name", name, "--platform", "linux/arm64",
                   "--network", "none", "--no-dns", "--cpus", "2", "--memory", "768M",
                   "--user", "65534:65534", "--read-only", "--tmpfs", "/tmp",
                   "--tmpfs", "/usr/share/zoneinfo", "--progress", "none",
                   "--mount", f"type=bind,source={stage},target=/check,readonly",
                   image, "python3", "-B", "-c", guard, *args]
        try:
            subprocess.run(command, check=True, timeout=600)
        except (subprocess.SubprocessError, KeyboardInterrupt):
            subprocess.run([cli, "delete", "--force", name], stdout=subprocess.DEVNULL,
                           stderr=subprocess.DEVNULL, timeout=30)
            raise


def validate(binary, root, monitor, password, saved_token=None):
    with server(binary, root, graceful=monitor) as (request, _):
        state = json.loads(request("/api/admin/install/status"))["data"]
        check(state["state"] == "ready" and (not monitor or state["database_ready"]), "Database is not ready")
        if monitor:
            request("/_ops/health")
            request("/_ops/ready")
            request("/_ops/metrics", 401)
            metrics = request("/_ops/metrics", auth=True)
            check(b"runa_runtime_goroutines " in metrics and b"runa_http_requests_total{" in metrics,
                  "Runtime or HTTP metrics missing")
        if saved_token:
            verify_session(request, saved_token)
        token = login(request, password)
        verify_session(request, token)
        request("/api/admin/logout", data={}, bearer=token)
        request("/api/admin/me", 401, bearer=token)
        if saved_token is None:
            return login(request, password)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda name: Path(name).resolve(strict=True))
    parser.add_argument("--previous", type=lambda name: Path(name).resolve(strict=True))
    parser.add_argument("--apple-container", action="store_true",
                        help="Run Linux ARM64 binaries with Apple container on macOS")
    args = parser.parse_args()
    if args.apple_container:
        return apple_container(args.binary, args.previous)
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp) / "app"
        root.mkdir()
        initial = args.previous or args.binary
        db = {"driver": "sqlite", "dsn": "storage/aula.sqlite"}
        password = install(initial, root, db, monitor=not args.previous)
        saved_token = validate(initial, root, not args.previous, password)
        print("Installer, restarts and first boot passed")
        backup = Path(tmp) / "snapshot"
        snapshot_sqlite(root, backup)
        root = Path(tmp) / "upgrade"
        shutil.copytree(backup, root)
        env, _, _ = launch(args.binary, root)
        for command in (["db:sync", "--plan"], ["db:sync"], ["db:sync"]):
            subprocess.run([args.binary, *command], cwd=root, env=env, stdout=subprocess.DEVNULL,
                           check=True, timeout=90)
        validate(args.binary, root, True, password, saved_token)
        print("Preview, two migrations, readiness, metrics, login, logout and graceful shutdown passed")
        restored = Path(tmp) / "restored"
        shutil.copytree(backup, restored)
        validate(initial, restored, not args.previous, password, saved_token)
        print("Stopped snapshot restored into a separate root and verified with the original login")


if __name__ == "__main__":
    main()
