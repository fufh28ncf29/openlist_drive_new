import sqlite3
import tempfile
import unittest
from pathlib import Path
from glass_profile import convert, digest


class GlassTests(unittest.TestCase):
    def test_live_snapshot_and_isolation(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / "glass-engine.db"
            db = sqlite3.connect(source)
            db.executescript("""
            PRAGMA journal_mode=WAL;
            CREATE TABLE favorites(site_id, remote_path, deleted);
            INSERT INTO favorites VALUES ('a','/one',0),('a','/old',1),('b','/private',0);
            CREATE TABLE playback_progress(site_id,remote_path,position_sec,duration_sec,cfi_or_page);
            INSERT INTO playback_progress VALUES ('a','/two',3.5,9,''),('a','/book',1,3,'opaque');
            CREATE TABLE music_playlists(site_id,playlist_id,name,tracks_json);
            INSERT INTO music_playlists VALUES ('a','list','music','["/one"]');
            """)
            wal = Path(str(source) + "-wal")
            before = digest(source), digest(wal)
            result, report = convert(source, "a")
            self.assertEqual(before, (digest(source), digest(wal)))
            self.assertEqual((result, report), convert(source, "a"))
            self.assertEqual(len(result["profile"]["entries"]), 3)
            self.assertEqual(result["profile"]["skipped"], 2)
            self.assertNotIn("private", str(report))
            self.assertIn("3500", str(result))
            db.execute("PRAGMA wal_checkpoint(TRUNCATE)")
            db.close()
            single = Path(tmp) / "metadata.db"
            single.write_bytes(source.read_bytes())
            with self.assertRaises(ValueError):
                convert(single, "a")
            self.assertEqual(convert(single, "a", True)[0], result)

    def test_invalid_source(self):
        with tempfile.TemporaryDirectory() as tmp:
            db = Path(tmp) / "metadata.db"
            db.write_bytes(b"invalid")
            with self.assertRaises(ValueError):
                convert(db, "a")
