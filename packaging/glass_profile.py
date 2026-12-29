"""Offline, read-only Glass snapshot to OpenList Drive's personal-data format."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import sqlite3
import sys
import tempfile

TABLES = {
    "favorites": ("remote_path",),
    "photo_sources": ("id", "remote_path"),
    "library_scopes": ("scope_id", "root_path", "kind"),
    "playback_progress": ("remote_path", "position_sec", "duration_sec"),
    "music_playlists": ("playlist_id", "name", "tracks_json"),
    "book_highlights": ("id", "remote_path", "cfi"),
    "asset_tags": ("remote_path",),
}

OPTIONAL_COLUMNS = {
    "favorites": ("deleted",),
    "photo_sources": ("deleted",),
    "library_scopes": ("deleted",),
    "playback_progress": ("cfi_or_page", "kind", "bookmarks_json", "watched", "deleted"),
    "music_playlists": ("deleted",),
    "book_highlights": ("color", "quote", "note", "chapter", "deleted"),
    "asset_tags": ("deleted",),
}

KIND_MAP = {
    "photos": "photos",
    "photo": "photos",
    "movies": "movies",
    "movie": "movies",
    "series": "series",
    "tv": "series",
    "personal": "personal",
    "video_personal": "personal",
    "anime": "anime",
    "music": "music",
    "books": "books",
    "book": "books",
}

UUID_RE = re.compile(r"^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")
PDF_PAGE_RE = re.compile(r"^(?:page\s*[:=\s]\s*)?([1-9][0-9]{0,6})$", re.IGNORECASE)
MAX_CFI_LENGTH = 2048


def canonical_site_key(site):
    return site.lower() if UUID_RE.match(site) else site


def site_matches(candidate, target):
    if not isinstance(candidate, str):
        return False
    if UUID_RE.match(target):
        return candidate.lower() == target.lower()
    return candidate == target


def checked(value, allow_trailing_slash=False):
    if not isinstance(value, str) or not value:
        raise ValueError("invalid_path")
    if any(ord(ch) < 32 or ord(ch) == 127 for ch in value):
        raise ValueError("invalid_path")
    if allow_trailing_slash and value != "/" and value.endswith("/") and not value.endswith("//"):
        value = value[:-1]
    if (not value.startswith("/") or value.startswith("//")
            or "\\" in value or "\0" in value or ".." in PurePosixPath(value).parts
            or str(PurePosixPath(value)) != value):
        raise ValueError("invalid_path")
    return value


def digest(file):
    h = hashlib.sha256()
    with file.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(block)
    return h.hexdigest()


def _split_cfi_top_level(s, sep):
    parts = []
    depth = 0
    start = 0
    i = 0
    n = len(s)
    while i < n:
        ch = s[i]
        if ch == "^":
            i += 2
            if i > n:
                return None
            continue
        if ch == "[":
            if depth != 0:
                return None
            depth = 1
        elif ch == "]":
            if depth != 1:
                return None
            depth = 0
        elif depth == 0 and ch == sep:
            parts.append(s[start:i])
            start = i + 1
        i += 1
    if depth != 0:
        return None
    parts.append(s[start:])
    return parts


def _parse_int_prefix(s):
    i = 0
    n = len(s)
    while i < n and "0" <= s[i] <= "9":
        i += 1
    if i == 0 or i > 9:
        return None, ""
    return int(s[:i]), s[i:]


def _parse_cfi_assertion(s):
    if len(s) < 2 or s[0] != "[":
        return None
    i = 1
    n = len(s)
    has_raw = False
    in_params = False
    param_buf = []

    def check_param(p):
        if "=" not in p:
            return False
        k, v = p.split("=", 1)
        if not k or not v:
            return False
        if k == "s" and v not in ("a", "b"):
            return False
        return True

    while i < n:
        ch = s[i]
        if ch == "^":
            i += 1
            if i >= n:
                return None
            if in_params:
                param_buf.append(s[i])
            else:
                has_raw = True
            i += 1
            continue
        if ch == "]":
            if in_params and not check_param("".join(param_buf)):
                return None
            if not has_raw and not in_params:
                return None
            return s[i + 1:]
        if ch == ";":
            if in_params:
                if not check_param("".join(param_buf)):
                    return None
                param_buf = []
            else:
                in_params = True
            i += 1
            continue
        if in_params:
            param_buf.append(ch)
        else:
            has_raw = True
        i += 1
    return None


def _parse_cfi_steps(s, package_only=False):
    if s == "":
        return []
    steps = []
    while s:
        if s[0] != "/":
            return None
        s = s[1:]
        num, s = _parse_int_prefix(s)
        if num is None or num < 0:
            return None
        has_offset = False
        if s and s[0] == "[":
            s = _parse_cfi_assertion(s)
            if s is None:
                return None
        if s and s[0] == ":":
            if package_only or num % 2 == 0:
                return None
            off, s = _parse_int_prefix(s[1:])
            if off is None or off < 0:
                return None
            has_offset = True
            if s and s[0] == "[":
                s = _parse_cfi_assertion(s)
                if s is None:
                    return None
            if s:
                return None
        if s and s[0] != "/":
            return None
        if num % 2 != 0 and s:
            return None
        steps.append((num, has_offset))
    return steps


def _parse_range_branch(parent_steps, branch):
    if not branch:
        return False
    if branch[0] == ":":
        if not parent_steps or parent_steps[-1][1] or parent_steps[-1][0] % 2 == 0:
            return False
        off, rem = _parse_int_prefix(branch[1:])
        if off is None or off < 0:
            return False
        if rem:
            rem = _parse_cfi_assertion(rem)
            if rem != "":
                return False
        return True
    if parent_steps and parent_steps[-1][1]:
        return False
    sub = _parse_cfi_steps(branch, package_only=False)
    return bool(sub)


def is_valid_epub_cfi(raw):
    """Mirror backend/internal/media/books.ParseCFI grammar strictly without guessing chapters."""
    if not isinstance(raw, str) or not (0 < len(raw) <= MAX_CFI_LENGTH):
        return False
    if any(ord(ch) < 32 or ord(ch) == 127 for ch in raw):
        return False
    if not (raw.startswith("epubcfi(") and raw.endswith(")")):
        return False
    inner = raw[len("epubcfi("):-1]
    if not inner:
        return False
    parts = _split_cfi_top_level(inner, ",")
    if parts is None:
        return False
    if len(parts) == 1:
        bang = _split_cfi_top_level(parts[0], "!")
        if bang is None or len(bang) not in (1, 2):
            return False
        pkg = _parse_cfi_steps(bang[0], package_only=True)
        if not pkg or len(pkg) != 2 or any(n < 2 or n % 2 != 0 for n, _ in pkg):
            return False
        if len(bang) == 2:
            local = _parse_cfi_steps(bang[1], package_only=False)
            if not local:
                return False
        return True
    if len(parts) == 3:
        bang = _split_cfi_top_level(parts[0], "!")
        if bang is None or len(bang) != 2:
            return False
        if _split_cfi_top_level(parts[1], "!") != [parts[1]] or _split_cfi_top_level(parts[2], "!") != [parts[2]]:
            return False
        pkg = _parse_cfi_steps(bang[0], package_only=True)
        if not pkg or len(pkg) != 2 or any(n < 2 or n % 2 != 0 for n, _ in pkg):
            return False
        parent_steps = _parse_cfi_steps(bang[1], package_only=False)
        if parent_steps is None:
            return False
        return _parse_range_branch(parent_steps, parts[1]) and _parse_range_branch(parent_steps, parts[2])
    return False


def parse_pdf_page(value):
    if isinstance(value, int) and not isinstance(value, bool):
        return value if 1 <= value <= 1000000 else None
    if not isinstance(value, str):
        return None
    m = PDF_PAGE_RE.match(value.strip())
    if not m:
        return None
    page = int(m.group(1))
    return page if 1 <= page <= 1000000 else None


def clean_optional_text(value, limit):
    if value is None:
        return ""
    if not isinstance(value, str):
        raise ValueError("invalid_text")
    if len(value.encode("utf-8")) > limit:
        raise ValueError("text_too_long")
    return value


def snapshot(source, target, checkpointed):
    source = Path(source)
    wal = Path(str(source) + "-wal")
    journal = Path(str(source) + "-journal")
    if source.is_symlink() or wal.is_symlink() or journal.exists():
        raise ValueError("需要已关闭且无待恢复事务的常规数据库")
    with source.open("rb") as stream:
        header = stream.read(20)
    if not header.startswith(b"SQLite format 3\0") or len(header) != 20:
        raise ValueError("无法识别 SQLite 数据库")
    if header[18] == 2 and not wal.exists() and not checkpointed:
        raise ValueError("缺少 WAL。仅在确认已完整检查点后使用 --checkpointed")
    files = [source, wal] if wal.exists() else [source]
    stamps = [f.stat() for f in files]
    parts = []
    for f in files:
        out = target if f == source else Path(str(target) + "-wal")
        shutil.copyfile(f, out)
        parts.append(digest(out))
    if (wal.exists() != (wal in files) or journal.exists()
            or any(f.stat().st_mtime_ns != st.st_mtime_ns or f.stat().st_size != st.st_size
                   or f.stat().st_ino != st.st_ino or digest(f) != part
                   for f, st, part in zip(files, stamps, parts))):
        raise ValueError("数据库仍在变化，请退出旧客户端后再试")
    return hashlib.sha256(":".join(parts).encode()).hexdigest()


def stable_key(parts):
    return hashlib.sha256(json.dumps(parts, separators=(",", ":")).encode()).hexdigest()[:32]


def library_entry(site_key, kind_raw, root_raw):
    if not isinstance(kind_raw, str):
        return [], "unknown_kind"
    kind = KIND_MAP.get(kind_raw.strip().lower())
    if not kind:
        return [], "unknown_kind"
    p = checked(root_raw, allow_trailing_slash=True)
    key = stable_key([site_key, "libraries", kind, p])
    return [("libraries", key, {"root": {"path": p}, "kind": kind, "recursive": True, "exclude": []})], "review_scope"


def build_pending_highlight(cfi, quote="", note="", color="", chapter=""):
    val = {"cfi": cfi}
    if quote:
        val["quote"] = quote
    if note:
        val["note"] = note
    if color:
        val["color"] = color
    if chapter:
        val["chapterHint"] = chapter
    return val


def build_pdf_highlight(page, quote="", note="", color=""):
    val = {"page": page, "start": 0, "end": 0}
    if quote:
        val["quote"] = quote
    if note:
        val["note"] = note
    if color:
        val["color"] = color
    return val


def convert_bookmarks_json(site_key, remote_path, raw_json):
    """Parse playback_progress.bookmarks_json into per-bookmark conversion results."""
    if raw_json is None:
        return []
    text = raw_json.strip() if isinstance(raw_json, str) else ""
    if text in ("", "[]"):
        return []
    try:
        items = json.loads(text)
    except (ValueError, TypeError):
        return [(remote_path + "#bookmarks", [], "invalid_bookmarks_json")]
    if not isinstance(items, list) or len(items) > 1000:
        return [(remote_path + "#bookmarks", [], "invalid_bookmarks_json")]
    is_epub = remote_path.lower().endswith(".epub")
    is_pdf = remote_path.lower().endswith(".pdf")
    results = []
    for idx, bm in enumerate(items):
        old_key = "%s#bookmark:%d" % (remote_path, idx)
        if not isinstance(bm, dict):
            results.append((old_key, [], "ambiguous_bookmark"))
            continue
        if bm.get("deleted"):
            results.append((old_key, [], "deleted"))
            continue
        try:
            quote = clean_optional_text(bm.get("quote"), 65536)
            note = clean_optional_text(bm.get("note") or bm.get("label") or bm.get("title"), 65536)
            color = clean_optional_text(bm.get("color"), 32)
            chapter = clean_optional_text(bm.get("chapter"), 512)
        except ValueError:
            results.append((old_key, [], "invalid_or_unresolved"))
            continue
        bm_id = bm.get("id")
        ident = str(bm_id) if isinstance(bm_id, (str, int)) and str(bm_id) else str(idx)
        cfi = bm.get("cfi")
        if is_epub and isinstance(cfi, str) and is_valid_epub_cfi(cfi):
            mark_key = stable_key([site_key, "playback_progress:bookmark", remote_path, ident, cfi])
            val = build_pending_highlight(cfi, quote=quote, note=note, color=color, chapter=chapter)
            results.append((old_key, [("highlights", mark_key + ":" + remote_path, val)], "pending_cfi_resolution"))
            continue
        page = parse_pdf_page(bm.get("page"))
        if is_pdf and page is not None:
            mark_key = stable_key([site_key, "playback_progress:bookmark", remote_path, ident, str(page)])
            val = build_pdf_highlight(page, quote=quote, note=note, color=color)
            results.append((old_key, [("highlights", mark_key + ":" + remote_path, val)], "ok"))
            continue
        results.append((old_key, [], "ambiguous_bookmark"))
    return results


def tombstone_keys(table, row, key, site_key):
    """Return deterministic (scope, key) identifiers for soft-deleted rows to detect cross-DB conflicts."""
    try:
        if table == "favorites":
            return [("favorites", checked(row["remote_path"]))]
        if table == "library_scopes":
            kind = KIND_MAP.get(str(row.get("kind", "")).strip().lower())
            if kind:
                p = checked(row["root_path"], allow_trailing_slash=True)
                return [("libraries", stable_key([site_key, "libraries", kind, p]))]
        if table == "photo_sources":
            p = checked(row["remote_path"], allow_trailing_slash=True)
            return [("libraries", stable_key([site_key, "libraries", "photos", p]))]
        if table == "playback_progress":
            return [("progress", checked(row["remote_path"]))]
        if table == "music_playlists":
            return [("playlists", key)]
        if table == "book_highlights":
            p = checked(row["remote_path"])
            return [("highlights", key + ":" + p)]
    except (ValueError, TypeError, KeyError):
        return []
    return []


def convert_row(table, row, key, site_key=""):
    if row.get("deleted"):
        return [], "deleted"
    if table == "favorites":
        p = checked(row["remote_path"])
        return [("favorites", p, p)], "ok"
    if table in ("library_scopes", "photo_sources"):
        kind = row.get("kind", "photos") if table == "library_scopes" else "photos"
        root = row.get("root_path") if table == "library_scopes" else row.get("remote_path")
        return library_entry(site_key, kind, root)
    if table == "playback_progress":
        p = checked(row["remote_path"])
        cfi_raw = row.get("cfi_or_page")
        cfi_str = cfi_raw.strip() if isinstance(cfi_raw, str) else ""
        kind_raw = row.get("kind")
        kind = kind_raw.strip().lower() if isinstance(kind_raw, str) else ""
        watched = row.get("watched")
        if cfi_str:
            if p.lower().endswith(".epub") and is_valid_epub_cfi(cfi_str):
                state = {"cfi": cfi_str, "completed": bool(watched) if watched in (0, 1) else False}
                return [("progress", p, state)], "pending_cfi_resolution"
            pdf_page = parse_pdf_page(cfi_str) if p.lower().endswith(".pdf") else None
            if pdf_page is not None:
                state = {"page": pdf_page, "completed": bool(watched) if watched in (0, 1) else False}
                return [("progress", p, state)], "ok"
            return [], "ambiguous_reading_position"
        if kind == "book":
            # Glass stores a 0..1 fraction in position_sec for books without a CFI/page; never emit as milliseconds.
            return [], "ambiguous_reading_position"
        pos_raw, total_raw = row.get("position_sec"), row.get("duration_sec")
        if pos_raw is None or total_raw is None:
            return [], "invalid_time"
        pos, total = float(pos_raw), float(total_raw)
        if not all(math.isfinite(n) and 0 <= n <= 1e7 for n in (pos, total)) or (total and pos > total):
            return [], "invalid_time"
        if not total and not pos:
            return [], "unknown_position"
        state = {"positionMs": round(pos * 1000), "completed": False}
        if total:
            state["durationMs"] = round(total * 1000)
        out = [("progress", p, state)]
        if watched in (0, 1):
            state["completed"] = bool(watched)
            out.append(("watched", p, {"watched": state["completed"]}))
        return out, "ok"
    if table == "music_playlists":
        name = row.get("name")
        if not isinstance(name, str) or not name.strip() or len(name.encode("utf-8")) > 256:
            return [], "invalid_playlist"
        raw_tracks = row.get("tracks_json")
        if not isinstance(raw_tracks, str):
            return [], "invalid_tracks"
        paths = json.loads(raw_tracks)
        if not isinstance(paths, list) or len(paths) > 10000:
            return [], "invalid_tracks"
        return [("playlists", key, {"name": name, "trackIds": [checked(p) for p in paths]})], "ok"
    if table == "book_highlights":
        p = checked(row["remote_path"])
        cfi = row.get("cfi") or ""
        if not isinstance(cfi, str):
            return [], "cfi_requires_chapter_mapping"
        cfi = cfi.strip()
        quote = clean_optional_text(row.get("quote"), 65536)
        note = clean_optional_text(row.get("note"), 65536)
        color = clean_optional_text(row.get("color"), 32)
        chapter = clean_optional_text(row.get("chapter"), 512)
        if p.lower().endswith(".epub") and is_valid_epub_cfi(cfi):
            val = build_pending_highlight(cfi, quote=quote, note=note, color=color, chapter=chapter)
            return [("highlights", key + ":" + p, val)], "pending_cfi_resolution"
        pdf_page = parse_pdf_page(cfi) if p.lower().endswith(".pdf") else None
        if pdf_page is not None:
            val = build_pdf_highlight(pdf_page, quote=quote, note=note, color=color)
            return [("highlights", key + ":" + p, val)], "ok"
        return [], "cfi_requires_chapter_mapping"
    return [], "descriptive_metadata_not_user_tags"


def _canonical_json(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":"), allow_nan=False)


def _read_single_db(source, site, site_key, checkpointed):
    with tempfile.TemporaryDirectory() as tmp:
        copy = Path(tmp) / "snapshot.db"
        fingerprint = snapshot(source, copy, checkpointed)
        options = "?mode=ro" if Path(str(copy) + "-wal").exists() else "?mode=ro&immutable=1"
        db = sqlite3.connect(copy.as_uri() + options, uri=True)
        try:
            db.execute("PRAGMA query_only=ON")
            db.execute("PRAGMA trusted_schema=OFF")
            if db.execute("PRAGMA quick_check").fetchone() != ("ok",):
                raise ValueError("数据库完整性检查失败")
            tables = dict(db.execute("SELECT name,sql FROM sqlite_master WHERE type='table'"))
            unsupported = []
            records = []
            where_clause = "LOWER(site_id)=LOWER(?)" if UUID_RE.match(site) else "site_id=?"
            for table, required in TABLES.items():
                if table not in tables:
                    continue
                if not tables[table].upper().startswith("CREATE TABLE"):
                    raise ValueError("不支持虚拟表")
                columns = {r[1] for r in db.execute("PRAGMA table_info(" + table + ")")}
                if not set(required + ("site_id",)) <= columns:
                    unsupported.append(table)
                    continue
                opt = [c for c in OPTIONAL_COLUMNS[table] if c in columns]
                fields = list(required) + opt
                sql = "SELECT " + ",".join(fields) + " FROM " + table + " WHERE " + where_clause + " ORDER BY " + required[0]
                for values in db.execute(sql, (site,)):
                    row = dict(zip(fields, values))
                    key = stable_key([site_key, table, str(values[0])])
                    try:
                        items, reason = convert_row(table, row, key, site_key=site_key)
                    except (ValueError, TypeError, OverflowError):
                        items, reason = [], "invalid_or_unresolved"
                    tombstones = tombstone_keys(table, row, key, site_key) if reason == "deleted" else []
                    records.append((table, values[0], items, reason, tombstones))
                    if table == "playback_progress" and not row.get("deleted"):
                        try:
                            p = checked(row["remote_path"])
                        except ValueError:
                            p = None
                        if p is not None:
                            for bm_key, bm_items, bm_reason in convert_bookmarks_json(site_key, p, row.get("bookmarks_json")):
                                records.append(("playback_progress:bookmarks", bm_key, bm_items, bm_reason, []))
            if "gallery_settings" in tables:
                if not tables["gallery_settings"].upper().startswith("CREATE TABLE"):
                    raise ValueError("不支持虚拟表")
                columns = {r[1] for r in db.execute("PRAGMA table_info(gallery_settings)")}
                if "sources" not in columns:
                    unsupported.append("gallery_settings")
                else:
                    order = " ORDER BY id" if "id" in columns else " ORDER BY rowid"
                    for (raw_sources,) in db.execute("SELECT sources FROM gallery_settings" + order):
                        if not isinstance(raw_sources, str):
                            continue
                        try:
                            parsed = json.loads(raw_sources)
                        except (ValueError, TypeError):
                            records.append(("gallery_settings", "sources", [], "invalid_or_unresolved", []))
                            continue
                        if not isinstance(parsed, list):
                            records.append(("gallery_settings", "sources", [], "invalid_or_unresolved", []))
                            continue
                        for idx, item in enumerate(parsed):
                            if not isinstance(item, dict):
                                continue
                            sid = item.get("SiteId") if "SiteId" in item else item.get("siteId")
                            if not site_matches(sid, site):
                                continue
                            old_id = item.get("Id") if "Id" in item else item.get("id", str(idx))
                            root = item.get("RemotePath") if "RemotePath" in item else item.get("remotePath")
                            try:
                                items, reason = library_entry(site_key, "photos", root)
                            except (ValueError, TypeError):
                                items, reason = [], "invalid_or_unresolved"
                            records.append(("gallery_settings", str(old_id), items, reason, []))
            return fingerprint, records, unsupported
        finally:
            db.close()


def convert_many(sources, site, checkpointed=False):
    if not sources:
        raise ValueError("至少需要一个 Glass 数据库")
    site_key = canonical_site_key(site)
    source_meta = []
    report = {"source": "", "site": site, "rows": [], "unsupported": [], "conflicts": []}
    entries_by_id = {}
    entry_order = []
    tombstoned = {}
    conflicted = set()
    skipped = 0

    def retract(eid, reason_info):
        nonlocal skipped
        if eid in entries_by_id:
            del entries_by_id[eid]
            skipped += 1
        conflicted.add(eid)
        report["conflicts"].append(reason_info)

    for src in sources:
        src_path = Path(src)
        fp, records, unsupported = _read_single_db(src_path, site, site_key, checkpointed)
        source_meta.append({"name": src_path.name, "sha256": fp})
        for tbl in unsupported:
            if tbl not in report["unsupported"]:
                report["unsupported"].append(tbl)
        for table, old_key, items, reason, tombstones in records:
            if reason == "deleted":
                row_status = "deleted"
                for eid in tombstones:
                    tombstoned[eid] = (src_path.name, table, old_key)
                    if eid in entries_by_id:
                        prev = entries_by_id[eid]
                        retract(eid, {
                            "scope": eid[0],
                            "key": eid[1],
                            "reason": "active_vs_deleted",
                            "first": {"source": prev[2], "table": prev[3], "oldKey": prev[4]},
                            "second": {"source": src_path.name, "table": table, "oldKey": old_key},
                        })
                        row_status = "cross_db_conflict"
                report["rows"].append({"table": table, "oldKey": old_key, "status": row_status, "keys": []})
                skipped += 1
                continue
            if not items:
                report["rows"].append({"table": table, "oldKey": old_key, "status": reason, "keys": []})
                skipped += 1
                continue
            accepted_keys = []
            row_status = reason
            for scope, k, v in items:
                eid = (scope, k)
                canon = _canonical_json(v)
                if eid in conflicted:
                    row_status = "cross_db_conflict"
                    skipped += 1
                    continue
                if eid in tombstoned:
                    prev = tombstoned[eid]
                    retract(eid, {
                        "scope": scope,
                        "key": k,
                        "reason": "deleted_vs_active",
                        "first": {"source": prev[0], "table": prev[1], "oldKey": prev[2]},
                        "second": {"source": src_path.name, "table": table, "oldKey": old_key},
                    })
                    row_status = "cross_db_conflict"
                    skipped += 1
                    continue
                if eid in entries_by_id:
                    prev_canon, _, prev_src, prev_tbl, prev_old = entries_by_id[eid]
                    if prev_canon == canon:
                        row_status = "duplicate_scope" if scope == "libraries" else "duplicate_identical"
                        continue
                    retract(eid, {
                        "scope": scope,
                        "key": k,
                        "reason": "value_mismatch",
                        "first": {"source": prev_src, "table": prev_tbl, "oldKey": prev_old},
                        "second": {"source": src_path.name, "table": table, "oldKey": old_key},
                    })
                    row_status = "cross_db_conflict"
                    skipped += 1
                    continue
                entries_by_id[eid] = (canon, {"scope": scope, "key": k, "value": v}, src_path.name, table, old_key)
                entry_order.append(eid)
                accepted_keys.append(k)
            report["rows"].append({"table": table, "oldKey": old_key, "status": row_status, "keys": accepted_keys})

    if not report["rows"]:
        raise ValueError("没有找到指定站点的可识别记录，请核对站点 ID 和数据库版本")
    if len(source_meta) == 1:
        report["source"] = source_meta[0]["sha256"]
    else:
        report["source"] = hashlib.sha256(":".join(s["sha256"] for s in source_meta).encode()).hexdigest()
        report["sources"] = source_meta
    if not report["conflicts"]:
        del report["conflicts"]
    entries = [entries_by_id[eid][1] for eid in entry_order if eid in entries_by_id]
    profile = {"source": "Glass " + site, "entries": entries, "skipped": skipped}
    return {"format": "glass-profile-v1", "profile": profile}, report


def convert(source, site, checkpointed=False):
    return convert_many([source], site, checkpointed=checkpointed)


def _atomic_write_outputs(out_dir, files):
    out_dir.mkdir(mode=0o700)
    staged = []
    try:
        for name, body in files:
            tmp_path = out_dir / (".tmp-" + name)
            fd = os.open(tmp_path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
            staged.append((tmp_path, out_dir / name))
            with os.fdopen(fd, "wb") as f:
                f.write(body)
                f.flush()
                os.fsync(f.fileno())
        for tmp_path, dst_path in staged:
            os.replace(tmp_path, dst_path)
    except Exception:
        for tmp_path, _ in staged:
            try:
                tmp_path.unlink()
            except OSError:
                pass
        raise


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("database", nargs="+", type=Path, help="一个或多个离线 Glass SQLite 数据库（如 metadata.db glass-engine.db）")
    cli.add_argument("--site", required=True, help="旧库中的 site_id")
    cli.add_argument("--out", type=Path, required=True, help="新建私有目录")
    cli.add_argument("--checkpointed", action="store_true", help="确认数据库已完整检查点，可不带 WAL")
    args = cli.parse_args()
    result, report = convert_many(args.database, args.site, args.checkpointed)
    data = json.dumps(result, ensure_ascii=False, allow_nan=False).encode()
    if len(data) > 16 << 20 or len(result["profile"]["entries"]) > 50000:
        cli.error("资料超出单次恢复上限，请先缩小源数据范围")
    _atomic_write_outputs(
        args.out,
        [("glass-profile.json", data), ("report.json", json.dumps(report, ensure_ascii=False, allow_nan=False).encode())],
    )
    # A redirected Windows stdout may use a legacy code page. The conversion
    # has already committed both files, so never fail on its Chinese summary.
    if not sys.stdout.isatty() and hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    print("已转换", len(result["profile"]["entries"]), "项。请在本地检查明文报告并妥善保管两个文件。")


if __name__ == "__main__":
    main()
