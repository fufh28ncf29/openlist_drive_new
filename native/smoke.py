"""Smoke test the real desktop parent pipe, official OpenList full drivers, restart and persisted data."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import urllib.request
from urllib.parse import urlencode

from prepare import BIN, output


def launch(exe, openlist_bin, profile):
    env = os.environ.copy()
    env["DRIVE_OPENLIST"] = str(openlist_bin)
    with subprocess.Popen([exe, "-data", profile], stdout=subprocess.PIPE, stdin=subprocess.PIPE, env=env) as child:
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
            drivers = get("/sites/local/drivers")
            if len(drivers) < 90:
                raise RuntimeError(f"expected full official drivers (>=90), got {len(drivers)}")
            items = get("/files?" + urlencode({"siteId": "local", "path": "/本机文件"}))["items"]
            child.stdin.close()
            if child.wait(timeout=15) != 0:
                raise RuntimeError("sidecar did not exit cleanly")
            return [v["name"] for v in items], len(drivers)
        finally:
            if child.poll() is None:
                child.kill()


if __name__ == "__main__":
    target = next(v.split()[1] for v in output("rustc", "-vV").splitlines() if v.startswith("host:"))
    ext = ".exe" if "windows" in target else ""
    binary = BIN / ("drive-sidecar-" + target + ext)
    openlist_bin = BIN / ("openlist-" + target + ext)
    if not openlist_bin.is_file():
        raise RuntimeError(f"missing official openlist binary: {openlist_bin}")
    with tempfile.TemporaryDirectory() as folder:
        root = Path(folder)
        _, count = launch(binary, openlist_bin, root)
        (root / "OpenList/Files/probe.txt").write_text("drive")
        result, _ = launch(binary, openlist_bin, root)
        if result != ["probe.txt"]:
            raise RuntimeError("managed mount was not restored")
    print(f"Real official OpenList kernel ({count} drivers), parent pipe and profile restart passed")
