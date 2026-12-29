"""Prepare a disposable Go workspace. No upstream code is fetched by the app."""
from pathlib import Path
import hashlib, json, shutil, subprocess, sys, tarfile

core, mobile, work = [Path(p).resolve() for p in sys.argv[1:]]
pins = ["4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9", "74d1977d2bdcf6d5c6abc03c661486c0bcff1a52"]
def source(path, idx):
    if path.is_file():
        digest = [
            "bb2e96bfd79defe4fc598d7ec18a46141280247c5b2f0b82ee65e37c75715a42",
            "0ae323a660079ed3e187572abe2da4b7dcbedd4876f23c41ca4cb700947303af"
        ][idx]
        if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            raise SystemExit("unexpected upstream archive")
        target = work / ("source-" + str(idx))
        target.mkdir(parents=True)
        with tarfile.open(path) as archive:
            archive.extractall(target, filter="data")
        root, = target.iterdir()
        return root
    if subprocess.check_output(["git", "-C", path, "rev-parse", "HEAD"], text=True).strip() != pins[idx]:
        raise SystemExit("unexpected source revision")
    if subprocess.check_output(["git", "-C", path, "status", "--porcelain"]):
        raise SystemExit("expected a clean source checkout")
    return path

core, mobile = source(core, 0), source(mobile, 1)
base = Path(__file__).resolve().parent
drive = work / "backend"
shutil.copytree(base.parent,drive)
up = work / "core"
shutil.copytree(core,up,ignore=shutil.ignore_patterns(".git"))
lib = up / "openlistlib"
lib.mkdir()
src = mobile / "openlist-lib/openlistlib"
for unit in ["admin.go","server.go","runtime.go"]:
    shutil.copy2(src/unit,lib/unit)
shutil.copytree(src/"internal",lib/"internal")
shutil.copy2(base/"service.go.in",lib/"drive.go")
shutil.copy2(base/"adapter.go.in",drive/"internal/kernel/adapter.go")
# Supply a minimal embedded placeholder dist so upstream static.Static() boots
# without patching OpenList's server/router.go.
dist = up / "public/dist"
dist.mkdir(parents=True, exist_ok=True)
(dist / "index.html").write_text("<!doctype html><title>OpenList</title>", encoding="utf-8")
for sub in ("assets", "images", "streamer", "static"):
    folder = dist / sub
    folder.mkdir(exist_ok=True)
    (folder / ".keep").write_text("", encoding="utf-8")
def mod(*args):
    subprocess.run(["go","mod","edit",*args],cwd=drive,check=True)
manifest=json.loads(subprocess.check_output(["go","mod","edit","-json"],cwd=up))
mod("-go="+manifest["Go"],"-require=github.com/OpenListTeam/OpenList/v4@v4.0.0","-replace=github.com/OpenListTeam/OpenList/v4="+str(up))
for r in manifest.get("Replace",[]):
    def ref(m):
        return m["Path"]+("@"+m["Version"] if m.get("Version") else "")
    mod("-replace="+ref(r["Old"])+"="+ref(r["New"]))
