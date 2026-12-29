"""Stage verified standalone players and conversion tools. No runtime downloads."""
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
LOCK = json.loads(Path(__file__).with_name("media-lock.json").read_text())
OUT = ROOT / "frontend/src-tauri/DriveMedia"
CACHE = Path(os.environ["RUNNER_TEMP"]) / "media-cache"
WIN = sys.platform == "win32"


def run(*cmd):
    subprocess.run(cmd, check=True, timeout=300)


def fetch(key):
    url, sha = LOCK[key]
    CACHE.mkdir(parents=True, exist_ok=True)
    p = CACHE / key
    def valid():
        with p.open("rb") as f:
            return hashlib.file_digest(f, "sha256").hexdigest() == sha
    if not p.is_file() or not valid():
        run("curl", "--proto", "=https", "-fsSL", "--retry", "4", "--retry-all-errors", url, "-o", p)
    if not valid():
        raise ValueError("invalid checksum: " + key)
    return p


def verify(folder):
    if WIN:
        player = folder / "mpv.exe"
        for tool in ("ffmpeg.exe","ffprobe.exe"):
            run(folder/tool, "-version")
    else:
        for arch in ["arm64","x86_64"]:
            for tool in ["ffmpeg","ffprobe","mpv.app/Contents/MacOS/mpv"]:
                run("lipo", folder/arch/tool, "-verify_arch", arch)
        local = folder / platform.machine()
        player = local/"mpv.app/Contents/MacOS/mpv"
        for tool in ("ffmpeg","ffprobe"):
            run(local/tool, "-version")
    run(player, "--no-config", "--version")
    # Decode a real, timestamped sample without a display or speaker.
    with tempfile.TemporaryDirectory() as tmp:
        sample = Path(tmp)/"check.mkv"
        ff = folder/"ffmpeg.exe" if WIN else local/"ffmpeg"
        run(ff,"-v","error","-f","lavfi","-i","color=s=160x90:d=1","-c:v","libx264",sample)
        subprocess.run([player,"--no-config","--player-operation-mode=cplayer","--idle=no",
                        "--keep-open=no","--force-window=no","--vo=null","--ao=null","--frames=2",sample],
                       stdin=subprocess.DEVNULL,timeout=40,check=True)


def stage():
    if OUT.exists():
        shutil.rmtree(OUT)
    OUT.mkdir()
    for arch, tag, ff in ([("x64","x86_64-w64-mingw32-full","win32-x64")] if WIN else
                          [("arm64","macos-15-arm","darwin-arm64"),("x86_64","macos-15-intel","darwin-x64")]):
        folder = OUT if WIN else OUT/arch
        folder.mkdir(exist_ok=True)
        for tool in ["ffmpeg","ffprobe"]:
            path = folder / (tool + (".exe" if WIN else ""))
            shutil.copyfile(fetch(tool+"-"+ff), path)
            path.chmod(0o755)
            if not WIN:
                run("codesign","--force","--sign","-",path)
        archive = fetch("mpv-v0.42.0-"+tag+".zip")
        with tempfile.TemporaryDirectory() as tmp:
            t = Path(tmp)
            if WIN:
                with ZipFile(archive) as z:
                    z.extractall(t)
                player, = t.rglob("mpv.exe")
                for path in player.parent.iterdir():
                    if path.suffix.lower() in (".dll",".exe",".com",".txt",".md") or path.name.startswith("LICENSE"):
                        shutil.copy2(path,folder/path.name)
            else:
                run("ditto","-x","-k",archive,t)
                for package in list(t.rglob("mpv.tar.gz")):
                    with tarfile.open(package) as tar:
                        tar.extractall(t, filter="data")
                app, = t.rglob("mpv.app")
                dest = folder/"mpv.app"
                run("ditto",app,dest)
                run("codesign","--force","--deep","--sign","-",dest)
                run("codesign","--verify","--deep","--strict",dest)
    shutil.copyfile(Path(__file__).with_name("media-lock.json"), OUT/"sources.json")
    (OUT/"NOTICE.txt").write_text(
        "mpv https://github.com/mpv-player/mpv/tree/v0.42.0\n"
        "FFmpeg and FFprobe https://ffmpeg.org/releases/ffmpeg-6.1.1.tar.xz\n"
        "Builds https://github.com/eugeneware/ffmpeg-static/releases/tag/b6.1.1\n"
        "See sources.json for binary URLs and SHA-256 values.\n"
        "https://www.gnu.org/licenses/gpl-3.0.txt\n", encoding="utf-8")
    verify(OUT)


if __name__ == "__main__":
    stage()
