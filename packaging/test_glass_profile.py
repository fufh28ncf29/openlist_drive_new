import json
import os
import sqlite3
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from glass_profile import convert, convert_many, digest, is_valid_epub_cfi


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

    def test_invalid_source_and_hot_journal(self):
        with tempfile.TemporaryDirectory() as tmp:
            db = Path(tmp) / "metadata.db"
            db.write_bytes(b"invalid")
            with self.assertRaises(ValueError):
                convert(db, "a")

            live = Path(tmp) / "rollback.db"
            conn = sqlite3.connect(live)
            conn.executescript("CREATE TABLE favorites(site_id, remote_path); INSERT INTO favorites VALUES('a','/ok');")
            conn.close()
            Path(str(live) + "-journal").write_bytes(b"hot-journal")
            with self.assertRaises(ValueError):
                convert(live, "a")

    def test_truncated_uncommitted_wal_tail_recovery(self):
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / "glass-engine.db"
            conn = sqlite3.connect(source)
            conn.executescript("""
            PRAGMA journal_mode=WAL;
            CREATE TABLE favorites(site_id, remote_path, deleted);
            INSERT INTO favorites VALUES ('s1', '/committed.txt', 0);
            """)
            # Append simulated torn trailing bytes after the committed WAL frames (power cut mid-write).
            wal = Path(str(source) + "-wal")
            self.assertTrue(wal.exists())
            original_wal = wal.read_bytes()
            torn_db = Path(tmp) / "torn.db"
            torn_db.write_bytes(source.read_bytes())
            torn_wal = Path(str(torn_db) + "-wal")
            torn_wal.write_bytes(original_wal + b"\xde\xad\xbe\xef" * 17)
            conn.close()

            before = digest(torn_db), digest(torn_wal)
            result, report = convert(torn_db, "s1")
            self.assertEqual(before, (digest(torn_db), digest(torn_wal)))
            self.assertEqual(len(result["profile"]["entries"]), 1)
            self.assertEqual(result["profile"]["entries"][0]["key"], "/committed.txt")
            self.assertEqual(report["rows"][0]["status"], "ok")

    def test_cfi_bookmarks_and_legacy_schema_variants(self):
        self.assertTrue(is_valid_epub_cfi("epubcfi(/6/4[sp2]!/4/4[intro]/1:11)"))
        self.assertTrue(is_valid_epub_cfi("epubcfi(/6/4!/4/4,/1:0,/1:9)"))
        self.assertTrue(is_valid_epub_cfi("epubcfi(/6/2)"))
        self.assertFalse(is_valid_epub_cfi("epubcfi(/6,/2!/4/2/1:0,/4!/4/2/1:0)"))
        self.assertFalse(is_valid_epub_cfi("epubcfi(/6/4!)"))
        self.assertFalse(is_valid_epub_cfi("epubcfi(/6/4!/4/2[]/1:0)"))
        self.assertFalse(is_valid_epub_cfi("opaque"))

        site_lower = "550e8400-e29b-41d4-a716-446655440000"
        site_upper = site_lower.upper()
        with tempfile.TemporaryDirectory() as tmp:
            # v1 glass-engine.db schema: book_highlights lacks deleted/updated_at; library_scopes uses movie/tv/video_personal;
            # playback_progress uses kind='book' with 0..1 fraction, valid EPUB CFI, PDF page, and bookmarks_json.
            engine_db = Path(tmp) / "glass-engine.db"
            conn = sqlite3.connect(engine_db)
            conn.executescript(f"""
            PRAGMA journal_mode=WAL;
            CREATE TABLE library_scopes(scope_id TEXT PRIMARY KEY, site_id TEXT, root_path TEXT, kind TEXT);
            INSERT INTO library_scopes VALUES
                ('sc-1', '{site_lower}', '/Movies/', 'movie'),
                ('sc-2', '{site_lower}', '/Shows', 'tv'),
                ('sc-3', '{site_lower}', '/HomeVideo', 'video_personal'),
                ('sc-4', '{site_lower}', '/Books', 'books'),
                ('sc-bad', '{site_lower}', '/Weird', 'comic_unknown');
            CREATE TABLE book_highlights(id TEXT PRIMARY KEY, site_id TEXT, remote_path TEXT, cfi TEXT, color TEXT, quote TEXT, note TEXT, chapter TEXT, created_at REAL);
            INSERT INTO book_highlights VALUES
                ('h1', '{site_lower}', '/Books/novel.epub', 'epubcfi(/6/4[sp2]!/4/4[intro],/1:0,/1:9)', 'yellow', '山谷', '摘录', '第二章', 100),
                ('h2', '{site_lower}', '/Books/novel.epub', 'not-a-cfi', 'blue', 'bad', '', '', 101),
                ('h3', '{site_lower}', '/Books/notes.txt', 'epubcfi(/6/4!/4/2/1:0)', 'yellow', 'txt', '', '', 102),
                ('h4', '{site_lower}', '/Books/guide.pdf', 'page:7', 'green', '', '第七页', '', 103);
            CREATE TABLE playback_progress(site_id TEXT, remote_path TEXT, kind TEXT, position_sec REAL, duration_sec REAL, cfi_or_page TEXT, bookmarks_json TEXT);
            INSERT INTO playback_progress VALUES
                ('{site_lower}', '/Books/novel.epub', 'book', 0.42, 1.0, 'epubcfi(/6/4[sp2]!/4/4[intro]/1:11)',
                    '[{{"id":"bm1","cfi":"epubcfi(/6/2!/4/2/1:0)","note":"卷首"}},{{"id":"bm2","cfi":"opaque"}}]'),
                ('{site_lower}', '/Books/plain.txt', 'book', 0.5, 1.0, '', '[]'),
                ('{site_lower}', '/Books/guide.pdf', 'book', 0.3, 1.0, '12', '[{{"id":"p3","page":3,"note":"目录"}}]'),
                ('{site_lower}', '/Movies/a.mkv', 'video', 120.5, 3600.0, '', '[]');
            """)
            conn.close()

            # Legacy macOS/Windows metadata.db: uppercase UUID, photo_sources + Windows gallery_settings,
            # no deleted column on favorites, overlapping /Photos scope across both tables!
            meta_db = Path(tmp) / "metadata.db"
            mconn = sqlite3.connect(meta_db)
            gallery_json = json.dumps([
                {"Id": "win-g1", "SiteId": site_lower, "RemotePath": "/Photos/", "Title": "照片"},
                {"Id": "other-g", "SiteId": "11111111-1111-1111-1111-111111111111", "RemotePath": "/Private", "Title": "Other"},
            ])
            mconn.executescript(f"""
            PRAGMA journal_mode=WAL;
            CREATE TABLE favorites(site_id TEXT, remote_path TEXT, added_at REAL);
            INSERT INTO favorites VALUES ('{site_upper}', '/Books/novel.epub', 10);
            CREATE TABLE photo_sources(id TEXT PRIMARY KEY, site_id TEXT, remote_path TEXT, title TEXT);
            INSERT INTO photo_sources VALUES ('mac-p1', '{site_upper}', '/Photos', 'Photos');
            CREATE TABLE gallery_settings(id INTEGER PRIMARY KEY, sources TEXT);
            CREATE TABLE library_scopes(scope_id TEXT PRIMARY KEY, site_id TEXT, root_path TEXT, kind TEXT);
            INSERT INTO library_scopes VALUES ('win-sc-1', '{site_upper}', '/Movies', 'movie');
            """)
            mconn.execute("INSERT INTO gallery_settings VALUES (1, ?)", (gallery_json,))
            mconn.commit()
            mconn.close()

            result, report = convert_many([meta_db, engine_db], site_lower, checkpointed=True)
            entries = result["profile"]["entries"]
            by_scope = {}
            for e in entries:
                by_scope.setdefault(e["scope"], []).append(e)

            # Scopes: /Photos (deduped across photo_sources & gallery_settings!), /Movies (deduped across both DBs!),
            # /Shows -> series, /HomeVideo -> personal, /Books -> books; comic_unknown skipped.
            lib_pairs = sorted((e["value"]["kind"], e["value"]["root"]["path"]) for e in by_scope["libraries"])
            self.assertEqual(lib_pairs, [
                ("books", "/Books"),
                ("movies", "/Movies"),
                ("personal", "/HomeVideo"),
                ("photos", "/Photos"),
                ("series", "/Shows"),
            ])
            self.assertNotIn("/Private", str(report))

            # Progress: EPUB CFI pending, PDF page=12, MKV video 120500ms.
            # plain.txt book fraction 0.5/1.0 MUST NOT become positionMs=500!
            prog_map = {e["key"]: e["value"] for e in by_scope["progress"]}
            self.assertEqual(set(prog_map.keys()), {"/Books/novel.epub", "/Books/guide.pdf", "/Movies/a.mkv"})
            self.assertEqual(prog_map["/Books/novel.epub"]["cfi"], "epubcfi(/6/4[sp2]!/4/4[intro]/1:11)")
            self.assertNotIn("positionMs", prog_map["/Books/novel.epub"])
            self.assertEqual(prog_map["/Books/guide.pdf"]["page"], 12)
            self.assertEqual(prog_map["/Movies/a.mkv"]["positionMs"], 120500)

            # Highlights: h1 (pending EPUB CFI), h4 (PDF page 7), bm1 (pending EPUB CFI from bookmarks_json),
            # p3 (PDF page 3 from bookmarks_json). h2 (bad CFI), h3 (txt with CFI), bm2 (opaque) skipped!
            self.assertEqual(len(by_scope["highlights"]), 4)
            statuses = [r["status"] for r in report["rows"]]
            self.assertIn("duplicate_scope", statuses)
            self.assertIn("pending_cfi_resolution", statuses)
            self.assertIn("ambiguous_reading_position", statuses)
            self.assertIn("ambiguous_bookmark", statuses)
            self.assertIn("cfi_requires_chapter_mapping", statuses)
            self.assertIn("unknown_kind", statuses)
            self.assertEqual(len(report["sources"]), 2)

    def test_cross_db_conflicts_retracted_and_reported(self):
        with tempfile.TemporaryDirectory() as tmp:
            db1 = Path(tmp) / "metadata.db"
            db2 = Path(tmp) / "glass-engine.db"
            c1 = sqlite3.connect(db1)
            c1.executescript("""
            CREATE TABLE favorites(site_id, remote_path);
            INSERT INTO favorites VALUES ('s1', '/shared'), ('s1', '/deleted-in-two');
            CREATE TABLE playback_progress(site_id, remote_path, position_sec, duration_sec, cfi_or_page);
            INSERT INTO playback_progress VALUES ('s1', '/film.mp4', 10, 100, ''), ('s1', '/same.mp4', 20, 100, '');
            """)
            c1.close()
            c2 = sqlite3.connect(db2)
            c2.executescript("""
            CREATE TABLE favorites(site_id, remote_path, deleted);
            INSERT INTO favorites VALUES ('s1', '/shared', 0), ('s1', '/deleted-in-two', 1);
            CREATE TABLE playback_progress(site_id, remote_path, position_sec, duration_sec, cfi_or_page);
            INSERT INTO playback_progress VALUES ('s1', '/film.mp4', 55, 100, ''), ('s1', '/same.mp4', 20, 100, '');
            """)
            c2.close()

            result, report = convert_many([db1, db2], "s1")
            keys = {(e["scope"], e["key"]) for e in result["profile"]["entries"]}
            # Identical duplicates (/shared, /same.mp4) survive once; conflicting entries (/deleted-in-two, /film.mp4) are retracted!
            self.assertEqual(keys, {("favorites", "/shared"), ("progress", "/same.mp4")})
            conflict_keys = {(c["scope"], c["key"], c["reason"]) for c in report["conflicts"]}
            self.assertEqual(conflict_keys, {
                ("favorites", "/deleted-in-two", "active_vs_deleted"),
                ("progress", "/film.mp4", "value_mismatch"),
            })

    def test_cli_atomic_output_permissions(self):
        with tempfile.TemporaryDirectory() as tmp:
            src = Path(tmp) / "metadata.db"
            out_dir = Path(tmp) / "out"
            conn = sqlite3.connect(src)
            conn.executescript("CREATE TABLE favorites(site_id, remote_path); INSERT INTO favorites VALUES ('a','/ok');")
            conn.close()
            proc = subprocess.run(
                [sys.executable, str(Path(__file__).with_name("glass_profile.py")), str(src), "--site", "a", "--out", str(out_dir)],
                capture_output=True, encoding="utf-8", errors="replace",
                env={**os.environ, "PYTHONIOENCODING": "ascii"},
            )
            self.assertEqual(proc.returncode, 0, proc.stderr.strip())
            self.assertIn("已转换 1 项", proc.stdout)
            profile_path = out_dir / "glass-profile.json"
            report_path = out_dir / "report.json"
            self.assertTrue(profile_path.exists() and report_path.exists())
            if os.name == "nt":
                # Windows st_mode cannot describe a DACL. CPython 3.12.10
                # creates a protected directory for mkdir(mode=0o700).
                script = r"""
$ErrorActionPreference = 'Stop'
$dir = $env:GLASS_TEST_OUTPUT
$sid = [System.Security.Principal.SecurityIdentifier]
$me = [System.Security.Principal.WindowsIdentity]::GetCurrent().User.Value
$allowed = @('S-1-5-18', 'S-1-5-32-544', 'S-1-3-4', $me)
if (-not (Get-Acl -LiteralPath $dir).AreAccessRulesProtected) { throw 'unprotected output' }
foreach ($item in @($dir, (Join-Path $dir 'glass-profile.json'), (Join-Path $dir 'report.json'))) {
    $acl = Get-Acl -LiteralPath $item
    $rules = @($acl.GetAccessRules($true, $true, $sid) | Where-Object { $_.AccessControlType -eq 'Allow' })
    if (!$rules.Count) { throw 'missing access rules' }
    foreach ($rule in $rules) {
        if ($rule.IdentityReference.Value -notin $allowed) { throw 'unexpected reader' }
    }
}
"""
                subprocess.run(
                    ["powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script],
                    env={**os.environ, "GLASS_TEST_OUTPUT": str(out_dir)}, check=True,
                )
            else:
                self.assertEqual(out_dir.stat().st_mode & 0o777, 0o700)
                self.assertEqual(profile_path.stat().st_mode & 0o777, 0o600)
                self.assertEqual(report_path.stat().st_mode & 0o777, 0o600)
            self.assertFalse(list(out_dir.glob(".tmp-*")))
