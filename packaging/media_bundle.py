"""Stage verified standalone players, rclone, OpenList and conversion tools. No runtime downloads."""
import hashlib
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import tarfile
import tempfile
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
LOCK = json.loads(Path(__file__).with_name("media-lock.json").read_text(encoding="utf-8"))
OUT = ROOT / "frontend/src-tauri/DriveMedia"
CACHE = Path(os.environ.get("RUNNER_TEMP") or tempfile.gettempdir()) / "media-cache"
WIN = sys.platform == "win32"


def run(*cmd):
    subprocess.run(cmd, check=True, timeout=300)


def sha256_file(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def fetch(key):
    url, sha = LOCK[key]
    CACHE.mkdir(parents=True, exist_ok=True)
    p = CACHE / key
    if not p.is_file() or sha256_file(p) != sha:
        run("curl", "--proto", "=https", "-fsSL", "--retry", "4", "--retry-all-errors", url, "-o", p)
    if sha256_file(p) != sha:
        raise ValueError("invalid checksum: " + key)
    return p


def extract_single_binary(archive, names, dest):
    with tempfile.TemporaryDirectory() as tmp:
        t = Path(tmp)
        if archive.suffix == ".zip":
            with ZipFile(archive) as z:
                z.extractall(t)
        else:
            with tarfile.open(archive) as tar:
                tar.extractall(t, filter="data")
        found = []
        for name in names:
            found.extend([p for p in t.rglob(name) if p.is_file()])
        if len(found) != 1:
            raise RuntimeError(f"expected one of {names} in {archive.name}, found {len(found)}")
        dest.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(found[0], dest)
        dest.chmod(0o755)
        return dest


def stage_openlist(key, dest):
    archive = fetch(key)
    names = ["openlist.exe"] if key.endswith(".zip") else ["openlist"]
    extract_single_binary(archive, names, dest)
    if sys.platform == "darwin":
        run("codesign", "--force", "--sign", "-", dest)
    return dest


UOSC_CONF = (
    "languages=zh-hans,en\n"
    "controls=menu,gap,<video,audio>subtitles,<has_audio>audio,gap,speed,space,"
    "command:replay_10:seek -10?后退 10 秒,play-pause,command:forward_10:seek 10?前进 10 秒,"
    "space,loop-file,gap,fullscreen\n"
    "controls_size=36\n"
    "controls_margin=10\n"
    "controls_spacing=5\n"
    "timeline_size=40\n"
    "timeline_style=line\n"
    "timeline_line_width=3\n"
    "timeline_border=0\n"
    "timeline_persistency=paused\n"
    "controls_persistency=paused\n"
    "top_bar=no-border\n"
    "top_bar_size=40\n"
    "top_bar_controls=right\n"
    "top_bar_title=yes\n"
    "border_radius=8\n"
    "color=foreground=f1f5f9,background=0b111b,background_text=ffffff,curtain=080c14,match=2dd4bf,heatmap=2dd4bf\n"
    "animation_duration=120\n"
    "autoload=no\n"
)

THUMBFAST_CONF = (
    "max_height=180\n"
    "max_width=320\n"
    "tone_mapping=auto\n"
    "spawn_first=no\n"
    "quit_after_inactivity=30\n"
    "network=yes\n"
    "audio=no\n"
    "hwdec=yes\n"
    "direct_io=no\n"
)

MPV_CONF = (
    "osc=no\n"
    "osd-bar=no\n"
    "border=no\n"
)


def stage_mpv_config(dest_root):
    cfg = dest_root / "mpv-config"
    if cfg.exists():
        shutil.rmtree(cfg)
    cfg.mkdir(parents=True, exist_ok=True)
    with ZipFile(fetch("uosc-5.13.0.zip")) as z:
        z.extractall(cfg)
    bin_dir = cfg / "scripts" / "uosc" / "bin"
    if bin_dir.is_dir():
        keep = "ziggy-windows.exe" if WIN else "ziggy-darwin"
        for item in list(bin_dir.iterdir()):
            if item.name != keep:
                item.unlink()
            elif not WIN:
                item.chmod(0o755)
                run("codesign", "--force", "--sign", "-", item)
    scripts = cfg / "scripts"
    scripts.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(fetch("thumbfast-330d25ff.lua"), scripts / "thumbfast.lua")
    opts = cfg / "script-opts"
    opts.mkdir(parents=True, exist_ok=True)
    (opts / "uosc.conf").write_text(UOSC_CONF, encoding="utf-8")
    (opts / "thumbfast.conf").write_text(THUMBFAST_CONF, encoding="utf-8")
    (cfg / "mpv.conf").write_text(MPV_CONF, encoding="utf-8")
    return cfg


def verify(folder):
    if WIN:
        player = folder / "mpv.exe"
        for tool in ("ffmpeg.exe", "ffprobe.exe"):
            run(folder / tool, "-version")
        run(folder / "rclone.exe", "version")
    else:
        for arch in ["arm64", "x86_64"]:
            for tool in ["ffmpeg", "ffprobe", "rclone", "mpv.app/Contents/MacOS/mpv"]:
                run("lipo", folder / arch / tool, "-verify_arch", arch)
        local = folder / platform.machine()
        player = local / "mpv.app/Contents/MacOS/mpv"
        for tool in ("ffmpeg", "ffprobe"):
            run(local / tool, "-version")
        run(local / "rclone", "version")
    for rel in ("mpv-config/scripts/uosc/main.lua", "mpv-config/scripts/thumbfast.lua", "mpv-config/script-opts/uosc.conf", "mpv-config/script-opts/thumbfast.conf"):
        if not (folder / rel).is_file():
            raise RuntimeError("missing staged mpv UI file: " + rel)
    run(player, "--no-config", "--version")
    # Decode a real, timestamped sample without a display or speaker.
    with tempfile.TemporaryDirectory() as tmp:
        sample = Path(tmp) / "check.mkv"
        ff = folder / "ffmpeg.exe" if WIN else local / "ffmpeg"
        run(ff, "-v", "error", "-f", "lavfi", "-i", "color=s=160x90:d=1", "-c:v", "libx264", sample)
        subprocess.run(
            [player, "--no-config", "--player-operation-mode=cplayer", "--idle=no",
             "--keep-open=no", "--force-window=no", "--vo=null", "--ao=null", "--frames=2", sample],
            stdin=subprocess.DEVNULL, timeout=40, check=True,
        )


def stage():
    if OUT.exists():
        shutil.rmtree(OUT)
    OUT.mkdir()
    entries = (
        [("x64", "x86_64-w64-mingw32-full", "win64-btbn", "rclone-v1.76.1-windows-amd64.zip")]
        if WIN
        else [
            ("arm64", "macos-15-arm", "darwin-arm64", "rclone-v1.76.1-osx-arm64.zip"),
            ("x86_64", "macos-15-intel", "darwin-x64", "rclone-v1.76.1-osx-amd64.zip"),
        ]
    )
    for arch, tag, ff, rclone_key in entries:
        folder = OUT if WIN else OUT / arch
        folder.mkdir(exist_ok=True)
        if WIN:
            ff_zip = fetch("ffmpeg-n8.1.4-win64-gpl-shared.zip")
            with tempfile.TemporaryDirectory() as tmp:
                t = Path(tmp)
                with ZipFile(ff_zip) as z:
                    z.extractall(t)
                ff_exe, = t.rglob("ffmpeg.exe")
                for item in ff_exe.parent.iterdir():
                    if item.name.lower() == "ffplay.exe":
                        continue
                    if item.suffix.lower() in (".exe", ".dll"):
                        shutil.copy2(item, folder / item.name)
        else:
            for tool in ["ffmpeg", "ffprobe"]:
                path = folder / tool
                shutil.copyfile(fetch(tool + "-" + ff), path)
                path.chmod(0o755)
                run("codesign", "--force", "--sign", "-", path)
        rclone_dest = folder / ("rclone.exe" if WIN else "rclone")
        extract_single_binary(fetch(rclone_key), ["rclone.exe" if WIN else "rclone"], rclone_dest)
        if not WIN:
            run("codesign", "--force", "--sign", "-", rclone_dest)
        archive = fetch("mpv-v0.42.0-" + tag + ".zip")
        with tempfile.TemporaryDirectory() as tmp:
            t = Path(tmp)
            if WIN:
                with ZipFile(archive) as z:
                    z.extractall(t)
                player, = t.rglob("mpv.exe")
                for path in player.parent.iterdir():
                    if path.suffix.lower() in (".dll", ".exe", ".com", ".txt", ".md") or path.name.startswith("LICENSE"):
                        shutil.copy2(path, folder / path.name)
            else:
                run("ditto", "-x", "-k", archive, t)
                for package in list(t.rglob("mpv.tar.gz")):
                    with tarfile.open(package) as tar:
                        tar.extractall(t, filter="data")
                app, = t.rglob("mpv.app")
                dest = folder / "mpv.app"
                run("ditto", app, dest)
                run("codesign", "--force", "--deep", "--sign", "-", dest)
                run("codesign", "--verify", "--deep", "--strict", dest)
    stage_mpv_config(OUT)
    shutil.copyfile(Path(__file__).with_name("media-lock.json"), OUT / "sources.json")
    (OUT / "NOTICE.txt").write_text(
        "OpenList https://github.com/OpenListTeam/OpenList/tree/v4.2.10 (AGPL-3.0)\n"
        "rclone https://github.com/rclone/rclone/tree/v1.76.1 (MIT)\n"
        "mpv https://github.com/mpv-player/mpv/tree/v0.42.0\n"
        "uosc https://github.com/tomasklaen/uosc/releases/tag/5.13.0 (LGPL-3.0)\n"
        "thumbfast https://github.com/po5/thumbfast/commit/330d25ff55c749046051370a2afe5cd045e8f9fe (MPL-2.0)\n"
        "Windows FFmpeg 8.1.4 GPL https://github.com/BtbN/FFmpeg-Builds/releases/tag/autobuild-2026-12-29-12-42\n"
        "macOS FFmpeg 6.1.1 https://github.com/eugeneware/ffmpeg-static/releases/tag/b6.1.1\n"
        "See sources.json for binary URLs and SHA-256 values.\n"
        "https://www.gnu.org/licenses/agpl-3.0.txt\n"
        "https://www.gnu.org/licenses/gpl-3.0.txt\n",
        encoding="utf-8",
    )
    verify(OUT)


if __name__ == "__main__":
    stage()
