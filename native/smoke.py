"""Smoke test the real desktop parent pipe, a second launch and persisted data."""
import json
from pathlib import Path
import subprocess
import tempfile
import time
import urllib.request
from urllib.parse import urlencode

from prepare import BIN, output


def launch(exe, profile):
    with subprocess.Popen([exe, "-data", profile], stdout=subprocess.PIPE, stdin=subprocess.PIPE) as child:
        try:
            info = json.loads(child.stdout.readline())
            opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

            def get(path):
                req = urllib.request.Request(info["baseUrl"] + path,
                                             headers={"Authorization": "Bearer " + info["token"]})
                with opener.open(req, timeout=8) as response:
                    return json.load(response)["data"]

            end = time.monotonic() + 60
            while (health := get("/kernel"))["state"] == "starting" and time.monotonic() < end:
                time.sleep(.2)
            if health["state"] != "ready":
                raise RuntimeError(health)
            items = get("/files?" + urlencode({"siteId": "local", "path": "/本机文件"}))["items"]
            child.stdin.close()
            if child.wait(timeout=15) != 0:
                raise RuntimeError("sidecar did not exit cleanly")
            return [v["name"] for v in items]
        finally:
            if child.poll() is None:
                child.kill()


if __name__ == "__main__":
    target = next(v.split()[1] for v in output("rustc", "-vV").splitlines() if v.startswith("host:"))
    binary = BIN / ("drive-sidecar-" + target + (".exe" if "windows" in target else ""))
    with tempfile.TemporaryDirectory() as folder:
        root = Path(folder)
        launch(binary, root)
        (root / "OpenList/Files/probe.txt").write_text("drive")
        result = launch(binary, root)
        if result != ["probe.txt"]:
            raise RuntimeError("managed mount was not restored")
    print("Real kernel, parent pipe and profile restart passed")
