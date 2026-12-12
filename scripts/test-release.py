"""Regression tests for the isolated release drills."""
import json
import sqlite3
import subprocess
import tempfile
import unittest
from contextlib import closing
from pathlib import Path

from release_app import snapshot_sqlite


class ApplicationMetadataTest(unittest.TestCase):
    def test_manifest_versions_match_independent_requirements(self):
        script = Path(__file__).with_name("check-application.sh").resolve()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            path = "github.com/duxweb/aula-modules/knowledge"
            (root / "go.mod").write_text(f"module example.com/demo\n\nrequire {path} v0.1.2\n")
            (root / "go.sum").touch()
            manifest = root / "aula.modules.json"

            def run():
                return subprocess.run(["bash", script, root, "--metadata-only"],
                                      capture_output=True, text=True, timeout=20)

            self.assertEqual(run().returncode, 0)
            entries = [{"name": "demo", "path": "example.com/demo/app/demo", "local": True},
                       {"name": "knowledge", "path": path, "version": "v0.1.1"}]
            manifest.write_text(json.dumps(entries))
            stale = run()
            self.assertNotEqual(stale.returncode, 0)
            self.assertIn(path, stale.stderr)
            self.assertIn("v0.1.2", stale.stderr)
            entries[1]["version"] = "v0.1.2"
            manifest.write_text(json.dumps(entries))
            self.assertEqual(run().returncode, 0)
            (root / "go.mod").write_text("module example.com/demo\n")
            self.assertNotEqual(run().returncode, 0)


class SQLiteSnapshotTest(unittest.TestCase):
    def test_committed_wal_pages_survive_without_copying_sidecars(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "source"
            storage = root / "storage"
            storage.mkdir(parents=True)
            (storage / "install.lock").write_text("installed")
            db = storage / "aula.sqlite"
            backup = Path(tmp) / "snapshot"
            with closing(sqlite3.connect(db)) as writer:
                self.assertEqual(writer.execute("PRAGMA journal_mode=WAL").fetchone(), ("wal",))
                writer.execute("CREATE TABLE events(id INTEGER)")
                writer.commit()
                writer.execute("PRAGMA wal_checkpoint(TRUNCATE)")
                writer.execute("INSERT INTO events VALUES (1)")
                writer.commit()
                writer.execute("INSERT INTO events VALUES (2)")
                self.assertGreater((storage / "aula.sqlite-wal").stat().st_size, 0)
                snapshot_sqlite(root, backup)
                self.assertTrue(writer.in_transaction)
                self.assertEqual(writer.execute("SELECT count(*) FROM events").fetchone(), (2,))
            self.assertEqual({p.name for p in (backup / "storage").iterdir()}, {"aula.sqlite", "install.lock"})
            restored = backup / "storage" / db.name
            with closing(sqlite3.connect(restored.as_uri() + "?immutable=1", uri=True)) as reader:
                self.assertEqual(reader.execute("SELECT id FROM events").fetchall(), [(1,)])

    def test_missing_database_is_never_created_by_the_drill(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            with self.assertRaisesRegex(RuntimeError, "missing"):
                snapshot_sqlite(root, root / "backup")
            self.assertFalse((root / "storage").exists())


if __name__ == "__main__":
    unittest.main()
