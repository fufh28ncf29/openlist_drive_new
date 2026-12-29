"""Offline, read-only Glass snapshot to OpenList Drive's personal-data format."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path, PurePosixPath
import shutil
import sqlite3
import tempfile

TABLES = {
    "favorites": ("remote_path",),
    "photo_sources": ("id", "remote_path"),
    "library_scopes": ("scope_id", "root_path", "kind"),
    "playback_progress": ("remote_path", "position_sec", "duration_sec", "cfi_or_page"),
    "music_playlists": ("playlist_id", "name", "tracks_json"),
    "book_highlights": ("id", "remote_path", "cfi"),
    "asset_tags": ("remote_path",),
}


def checked(value):
    if (not isinstance(value, str) or not value.startswith("/") or value.startswith("//")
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


def convert_row(table, row, key):
    if row.get("deleted"):
        return [], "deleted"
    if table == "favorites":
        p = checked(row["remote_path"])
        return [("favorites", p, p)], "ok"
    if table in ("library_scopes", "photo_sources"):
        kind = row.get("kind", "photos")
        if kind not in ("photos", "movies", "music", "personal", "anime", "books", "series"):
            return [], "unknown_kind"
        p = checked(row.get("root_path", row.get("remote_path")))
        return [("libraries", key, {"root": {"path": p}, "kind": kind,
                                     "recursive": True, "exclude": []})], "review_scope"
    if table == "playback_progress":
        p = checked(row["remote_path"])
        pos, total = float(row["position_sec"]), float(row["duration_sec"])
        if not all(math.isfinite(n) and 0 <= n <= 1e7 for n in (pos, total)) or (total and pos > total):
            return [], "invalid_time"
        if row["cfi_or_page"] or row.get("bookmarks_json", "[]") not in ("", "[]"):
            return [], "ambiguous_reading_position"
        if not total and not pos:
            return [], "unknown_position"
        state = {"positionMs": round(pos * 1000), "completed": False}
        if total:
            state["durationMs"] = round(total * 1000)
        out = [("progress", p, state)]
        if row.get("watched") in (0, 1):
            state["completed"] = bool(row["watched"])
            out.append(("watched", p, {"watched": state["completed"]}))
        return out, "ok"
    if table == "music_playlists":
        paths = json.loads(row["tracks_json"])
        if not isinstance(paths, list) or len(paths) > 10000:
            return [], "invalid_tracks"
        return [("playlists", key, {"name": row["name"], "trackIds": [checked(p) for p in paths]})], "ok"
    if table == "book_highlights":
        return [], "cfi_requires_chapter_mapping"
    return [], "descriptive_metadata_not_user_tags"


def convert(source, site, checkpointed=False):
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
            report = {"source": fingerprint, "site": site, "rows": [], "unsupported": []}
            profile = {"source": "Glass " + site, "entries": [], "skipped": 0}
            for table, required in TABLES.items():
                if table not in tables:
                    continue
                if not tables[table].upper().startswith("CREATE TABLE"):
                    raise ValueError("不支持虚拟表")
                columns = {r[1] for r in db.execute("PRAGMA table_info(" + table + ")")}
                if not set(required + ("site_id",)) <= columns:
                    report["unsupported"].append(table)
                    continue
                fields = list(required) + sorted(columns & {"deleted", "bookmarks_json", "watched"})
                sql = "SELECT " + ",".join(fields) + " FROM " + table + " WHERE site_id=? ORDER BY " + required[0]
                for values in db.execute(sql, (site,)):
                    row = dict(zip(fields, values))
                    # Stable across new WAL generations. The report binds each import to its snapshot.
                    key = hashlib.sha256(json.dumps([site, table, str(values[0])]).encode()).hexdigest()[:32]
                    try:
                        items, reason = convert_row(table, row, key)
                    except (ValueError, TypeError, OverflowError):
                        items, reason = [], "invalid_or_unresolved"
                    report["rows"].append({"table": table, "oldKey": values[0], "status": reason,
                                           "keys": [v[1] for v in items]})
                    profile["skipped"] += int(not items)
                    profile["entries"].extend({"scope": scope, "key": k, "value": v} for scope, k, v in items)
            if not report["rows"]:
                raise ValueError("没有找到指定站点的可识别记录，请核对站点 ID 和数据库版本")
            return {"format": "glass-profile-v1", "profile": profile}, report
        finally:
            db.close()


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("database", type=Path)
    cli.add_argument("--site", required=True, help="旧库中的 site_id")
    cli.add_argument("--out", type=Path, required=True, help="新建私有目录")
    cli.add_argument("--checkpointed", action="store_true", help="确认数据库已完整检查点，可不带 WAL")
    args = cli.parse_args()
    result, report = convert(args.database, args.site, args.checkpointed)
    data = json.dumps(result, ensure_ascii=False, allow_nan=False).encode()
    if len(data) > 16 << 20 or len(result["profile"]["entries"]) > 50000:
        cli.error("资料超出单次恢复上限，请先缩小源数据范围")
    args.out.mkdir(mode=0o700)
    for name, body in [("glass-profile.json", data), ("report.json", json.dumps(report, allow_nan=False).encode())]:
        with os.fdopen(os.open(args.out / name, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "wb") as f:
            f.write(body)
    print("已转换", len(result["profile"]["entries"]), "项。请在本地检查明文报告并妥善保管两个文件。")


if __name__ == "__main__":
    main()
