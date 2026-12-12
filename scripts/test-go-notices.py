#!/usr/bin/env python3
"""Build a tiny offline binary against a file proxy and exercise go-notices.py."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import zipfile


SCRIPT = Path(__file__).with_name("go-notices.py").resolve()


class NoticesTest(unittest.TestCase):
    def test_offline_binary(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            env = dict(os.environ, GOTOOLCHAIN="local", GOWORK="off", GOFLAGS="",
                       GOMODCACHE=str(root / "cache"), GOPROXY=(root / "proxy").as_uri(),
                       GOSUMDB="off", GONOPROXY="none", GOVCS="*:off", CGO_ENABLED="0")
            proxy = root / "proxy/example.org/!demo/@v"
            proxy.mkdir(parents=True)
            module = "module example.org/Demo\n\ngo 1.22\n"
            (proxy / "v1.0.0.mod").write_text(module)
            (proxy / "v1.0.0.info").write_text('{"Version":"v1.0.0","Time":"2025-01-01T00:00:00Z"}')
            with zipfile.ZipFile(proxy / "v1.0.0.zip", "w") as archive:
                prefix = "example.org/Demo@v1.0.0/"
                archive.writestr(prefix + "go.mod", module)
                archive.writestr(prefix + "demo.go", "package demo\n")
                archive.writestr(prefix + "LICENSE.md", "Sample license")
                archive.writestr(prefix + "NOTICE", "Sample notice")
            (root / "go.mod").write_text("module example.org/app\n\ngo 1.22\n\n"
                                         "require example.org/Demo v1.0.0\n")
            (root / "main.go").write_text('package main\nimport _ "example.org/Demo"\nfunc main() {}\n')

            def build():
                subprocess.run(["go", "build", "-mod=mod", "-o", "app", "."],
                               cwd=root, env=env, check=True)

            def report(name, expected):
                result = subprocess.run([sys.executable, str(SCRIPT), "app", name, "--strict"],
                                        cwd=root, env=env, capture_output=True)
                self.assertEqual(result.returncode, expected, result.stderr)
                manifest = (root / name / "manifest.json").read_bytes()
                notices = (root / name / "THIRD_PARTY_NOTICES.txt").read_bytes()
                self.assertNotIn(str(root).encode(), manifest + notices + result.stdout + result.stderr)
                return json.loads(manifest)["modules"][0], notices

            build()
            entry, texts = report("ok", 0)
            self.assertTrue(entry["verified"])
            self.assertIn(b"Sample license", texts)
            self.assertIn(b"Sample notice", texts)
            cached = root / "cache/cache/download/example.org/!demo/@v/v1.0.0.zip"
            cached.chmod(0o600)
            with zipfile.ZipFile(cached, "a") as archive:
                archive.writestr(prefix + "NOTICE.md", "Untrusted notice")
            entry, texts = report("bad", 1)
            self.assertIn("module checksum mismatch", entry["issues"])
            self.assertNotIn(b"Untrusted notice", texts)
            cached.unlink()
            entry, _ = report("missing", 1)
            self.assertIn("missing or invalid cached module archive", entry["issues"])

            # A versioned replacement must use its own checksum and documents.
            (proxy / "v1.1.0.mod").write_text(module)
            (proxy / "v1.1.0.info").write_text('{"Version":"v1.1.0","Time":"2025-02-01T00:00:00Z"}')
            with zipfile.ZipFile(proxy / "v1.1.0.zip", "w") as archive:
                prefix = "example.org/Demo@v1.1.0/"
                archive.writestr(prefix + "go.mod", module)
                archive.writestr(prefix + "demo.go", "package demo\n")
                archive.writestr(prefix + "NOTICE", "Replacement notice")
            original = (root / "go.mod").read_text()
            (root / "go.mod").write_text(original + "replace example.org/Demo => example.org/Demo v1.1.0\n")
            build()
            entry, texts = report("notice-only", 1)
            self.assertEqual(entry["version"], "v1.1.0")
            self.assertEqual(entry["requested_version"], "v1.0.0")
            self.assertIn("no module-level license found", entry["issues"])
            self.assertIn(b"Replacement notice", texts)
            (root / "go.mod").write_text(original)
            private = root / "private-project"
            private.mkdir()
            (private / "go.mod").write_text(module)
            (private / "demo.go").write_text("package demo\n")
            with (root / "go.mod").open("a") as config:
                config.write(f'replace example.org/Demo => "{private}"\n')
            build()
            entry, _ = report("local", 1)
            self.assertIn("local replacement or unversioned module", entry["issues"])


if __name__ == "__main__":
    unittest.main()
