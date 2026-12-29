"""Prepare universal macOS sidecar and official OpenList binaries."""
import os
import platform
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
BIN = ROOT / "frontend/src-tauri/binaries"
TARGET = "universal-apple-darwin"
sys.path.insert(0, str(ROOT / "packaging"))
import media_bundle  # noqa: E402


def run(*args, cwd=ROOT, env=None):
    subprocess.run(args, cwd=cwd, env=env, check=True)


def prepare():
    if sys.platform != "darwin" or platform.machine() not in ("arm64", "x86_64"):
        raise RuntimeError("expected a macOS runner")
    arch = "x86_64" if platform.machine() == "arm64" else "arm64"
    triple = ("x86_64" if arch == "x86_64" else "aarch64") + "-apple-darwin"
    goarch = "amd64" if arch == "x86_64" else "arm64"
    run("rustup", "target", "add", triple)
    env = dict(
        os.environ,
        GOOS="darwin",
        GOARCH=goarch,
        CGO_ENABLED="1",
        CC="clang -arch " + arch,
        CXX="clang++ -arch " + arch,
    )
    run(
        "go", "build", "-trimpath", "-tags", "nodynamic,openlist_real",
        "-o", BIN / ("drive-sidecar-" + triple), "./cmd/drive-sidecar",
        cwd=ROOT / "backend", env=env,
    )
    fat_sidecar = BIN / ("drive-sidecar-" + TARGET)
    run(
        "lipo", "-create",
        BIN / "drive-sidecar-x86_64-apple-darwin",
        BIN / "drive-sidecar-aarch64-apple-darwin",
        "-output", fat_sidecar,
    )
    run("lipo", fat_sidecar, "-verify_arch", "arm64", "x86_64")
    run("codesign", "--force", "--sign", "-", fat_sidecar)

    # Combine official prebuilt OpenList arm64 + amd64 into a universal binary.
    ol_arm = BIN / "openlist-aarch64-apple-darwin"
    ol_x64 = BIN / "openlist-x86_64-apple-darwin"
    if not ol_arm.is_file():
        media_bundle.stage_openlist("openlist-v4.2.10-darwin-arm64.tar.gz", ol_arm)
    if not ol_x64.is_file():
        media_bundle.stage_openlist("openlist-v4.2.10-darwin-amd64.tar.gz", ol_x64)
    fat_ol = BIN / ("openlist-" + TARGET)
    run("lipo", "-create", ol_x64, ol_arm, "-output", fat_ol)
    run("lipo", fat_ol, "-verify_arch", "arm64", "x86_64")
    run("codesign", "--force", "--sign", "-", fat_ol)


if __name__ == "__main__":
    prepare()
