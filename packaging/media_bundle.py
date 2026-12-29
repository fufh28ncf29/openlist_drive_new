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
        [("x64", "x86_64-w64-mingw32-full", "win32-x64", "rclone-v1.76.1-windows-amd64.zip")]
        if WIN
        else [
            ("arm64", "macos-15-arm", "darwin-arm64", "rclone-v1.76.1-osx-arm64.zip"),
            ("x86_64", "macos-15-intel", "darwin-x64", "rclone-v1.76.1-osx-amd64.zip"),
        ]
    )
    for arch, tag, ff, rclone_key in entries:
        folder = OUT if WIN else OUT / arch
        folder.mkdir(exist_ok=True)
        for tool in ["ffmpeg", "ffprobe"]:
            path = folder / (tool + (".exe" if WIN else ""))
            shutil.copyfile(fetch(tool + "-" + ff), path)
            path.chmod(0o755)
            if not WIN:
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
    shutil.copyfile(Path(__file__).with_name("media-lock.json"), OUT / "sources.json")
    (OUT / "NOTICE.txt").write_text(
        "OpenList https://github.com/OpenListTeam/OpenList/tree/v4.2.10 (AGPL-3.0)\n"
        "rclone https://github.com/rclone/rclone/tree/v1.76.1 (MIT)\n"
        "mpv https://github.com/mpv-player/mpv/tree/v0.42.0\n"
        "FFmpeg and FFprobe https://ffmpeg.org/releases/ffmpeg-6.1.1.tar.xz\n"
        "Builds https://github.com/eugeneware/ffmpeg-static/releases/tag/b6.1.1\n"
        "See sources.json for binary URLs and SHA-256 values.\n"
        "https://www.gnu.org/licenses/agpl-3.0.txt\n"
        "https://www.gnu.org/licenses/gpl-3.0.txt\n",
        encoding="utf-8",
    )
    verify(OUT)


if __name__ == "__main__":
    stage()
