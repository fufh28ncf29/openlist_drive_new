"""Prepare the second macOS architecture on an Intel or Apple Silicon runner."""
import os
import platform
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
BIN = ROOT / "frontend/src-tauri/binaries"
TARGET = "universal-apple-darwin"


def run(*args, cwd=ROOT, env=None):
    subprocess.run(args, cwd=cwd, env=env, check=True)


def prepare():
    if sys.platform != "darwin" or platform.machine() not in ("arm64","x86_64"):
        raise RuntimeError("expected a macOS runner")
    arch = "x86_64" if platform.machine() == "arm64" else "arm64"
    triple = ("x86_64" if arch == "x86_64" else "aarch64") + "-apple-darwin"
    run("rustup","target","add",triple)
    with tempfile.TemporaryDirectory() as tmp:
        linked = Path(tmp)/"linked"
        run(sys.executable,"backend/host/link.py","pinned-core","pinned-lib",linked)
        env = dict(os.environ,GOOS="darwin",GOARCH="amd64" if arch == "x86_64" else arch,
                   CGO_ENABLED="1",CC="clang -arch "+arch,CXX="clang++ -arch "+arch)
        run("go","build","-trimpath","-mod=mod","-tags","nodynamic,openlist_real,openlist_embedded",
            "-o",BIN/("drive-sidecar-"+triple),"./cmd/drive-sidecar",cwd=linked/"backend",env=env)
    fat = BIN / ("drive-sidecar-"+TARGET)
    run("lipo","-create",BIN/"drive-sidecar-x86_64-apple-darwin",
        BIN/"drive-sidecar-aarch64-apple-darwin","-output",fat)
    run("lipo",fat,"-verify_arch","arm64","x86_64")
    run("codesign","--force","--sign","-",fat)


if __name__=="__main__":
    prepare()
