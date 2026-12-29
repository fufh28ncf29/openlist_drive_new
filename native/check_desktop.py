"""Launch the production WebView, without a dev server or a real user profile."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile

TAURI = Path(__file__).resolve().parents[1] / "frontend/src-tauri"


def check(exe):
    if not exe.is_file() or not exe.with_name("drive-sidecar" + exe.suffix).is_file():
        raise RuntimeError("missing desktop executable or adjacent Sidecar")
    if not exe.with_name("openlist" + exe.suffix).is_file():
        raise RuntimeError("missing adjacent official OpenList binary")
    with tempfile.TemporaryDirectory(prefix="drive-webview-", ignore_cleanup_errors=True) as path:
        env = dict(os.environ, DRIVE_UI_PROBE=path)
        result = subprocess.run([exe, "--verify-startup"], cwd=path, env=env, timeout=120)
        result.check_returncode()
        if not (Path(path) / "ready").is_file():
            raise RuntimeError("WebView closed before the private mount rendered")
        print("Production WebView loaded official OpenList and rendered the private mount")


if __name__ == "__main__":
    app = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else TAURI / "target/release" / ("openlist-drive.exe" if os.name == "nt" else "openlist-drive")
    check(app)
