#!/usr/bin/env python3
"""Verify the bundled frontend evidence and exercise the offline Go notice collector."""

import hashlib
import io
import json
import os
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile
import unittest
import zipfile


SCRIPT = Path(__file__).with_name("go-notices.py").resolve()
REPORT = runpy.run_path(str(SCRIPT))


class FrontendEvidenceTest(unittest.TestCase):
    def test_embedded_notices(self):
        base = SCRIPT.parent.parent / "base"
        self.assertTrue((base / "LICENSE.txt").read_text().strip())
        notices = (base / "THIRD_PARTY_NOTICES.json").read_bytes()
        inventory = json.loads(notices)
        review = json.loads((base / "LICENSE_REVIEW.json").read_bytes())
        self.assertEqual(review["noticesSha256"], hashlib.sha256(notices).hexdigest())
        self.assertEqual(inventory["formatVersion"], 1)
        self.assertEqual(review["formatVersion"], 1)
        packages = {f'{p["name"]}@{p["version"]}': p for p in inventory["packages"]}
        self.assertTrue(packages)
        self.assertEqual(len(packages), len(inventory["packages"]))
        decisions = {d["id"]: d for d in review["decisions"]}
        self.assertEqual(len(decisions), len(review["decisions"]))
        self.assertFalse({key for key, p in packages.items() if p["flags"]} - decisions.keys())
        for record in inventory["sourceLicenses"]:
            self.assertEqual(hashlib.sha256(record["text"].encode()).hexdigest(), record["sha256"])
        for key, decision in decisions.items():
            with self.subTest(package=key):
                self.assertEqual(decision["status"], "verified")
                self.assertEqual(decision["originalFlags"], packages[key]["flags"])
                documents = packages[key]["evidence"] + inventory["sourceLicenses"]
                self.assertTrue(any(doc["file"] == decision["file"] and doc["text"].strip()
                                    and hashlib.sha256(doc["text"].encode()).hexdigest() == decision["sha256"]
                                    for doc in documents))


class NoticesTest(unittest.TestCase):
    def test_reviewed_evidence(self):
        index = REPORT["evidence_index"]()
        for key, item in index.items():
            self.assertIn(item["revision"], item["reference"])
            self.assertNotIn((key[0], "v999.0.0", key[2]), index)
            self.assertNotIn((key[0], key[1], "unexpected checksum"), index)
            entry = {"module": key[0], "version": key[1], "issues": []}
            docs = {}
            if "empty_document" in item:
                docs[item["empty_document"]] = b""
            REPORT["supplement"](entry, docs, item, item["declaration_sha256"])
            text = io.BytesIO()
            REPORT["snapshot"](entry, docs, text)
            self.assertIn(item["reference"].encode(), text.getvalue())
            if "file" in item:
                self.assertFalse(entry["issues"])
                self.assertEqual(hashlib.sha256(docs[item["file"]]).hexdigest(), item["sha256"])
                self.assertIn(item["source"].encode(), text.getvalue())
            else:
                self.assertIn("upstream licensing unresolved", entry["issues"])
        self.assertEqual(REPORT["notice_kind"]("Open Source Notice.txt"), "notice")

    def test_invalid_evidence_keeps_original_issues(self):
        index = REPORT["evidence_index"]()
        item = next(value for value in index.values() if "empty_document" in value)
        for change, declaration, original in [
            ({"sha256": "bad checksum"}, item["declaration_sha256"], b""),
            ({"file": "LICENSE-Missing"}, item["declaration_sha256"], b""),
            ({}, "bad declaration", b""),
            ({}, item["declaration_sha256"], b"Existing text"),
        ]:
            entry = {"issues": []}
            docs = {item["empty_document"]: original}
            REPORT["supplement"](entry, docs, {**item, **change}, declaration)
            self.assertTrue(entry["issues"])
            self.assertNotIn("upstream", entry)
            self.assertEqual(docs, {item["empty_document"]: original})

        entry = {"module": item["module"], "issues": []}
        docs = {item["empty_document"]: b"", "NOTICE": b""}
        REPORT["supplement"](entry, docs, item, item["declaration_sha256"])
        REPORT["snapshot"](entry, docs, io.BytesIO())
        self.assertEqual(entry["issues"], ["empty or binary document: NOTICE"])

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
                archive.writestr(prefix + "Open Source Notice.txt", "Additional notice")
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
            self.assertIn(b"Additional notice", texts)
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
