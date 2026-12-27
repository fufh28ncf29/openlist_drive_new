"""Prepare a disposable Go workspace. No upstream code is fetched by the app."""
from pathlib import Path
import json, shutil, subprocess, sys

core, mobile, work = [Path(p).resolve() for p in sys.argv[1:]]
pins = ["4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9", "74d1977d2bdcf6d5c6abc03c661486c0bcff1a52"]
for folder, pin in zip([core,mobile],pins):
    if subprocess.check_output(["git","-C",folder,"rev-parse","HEAD"],text=True).strip()!=pin:
        raise SystemExit("unexpected source revision")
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
# Only API routes are used. Do not load an upstream web distribution.
router=up/"server/router.go"
code=router.read_text()
static="static.Static(g, func(handlers ...gin.HandlerFunc) {\n\t\te.NoRoute(handlers...)\n\t})"
if static not in code:
    raise SystemExit("unexpected upstream router")
router.write_text(code.replace(static,""))
def mod(*args):
    subprocess.run(["go","mod","edit",*args],cwd=drive,check=True)
manifest=json.loads(subprocess.check_output(["go","mod","edit","-json"],cwd=up))
mod("-go="+manifest["Go"],"-require=github.com/OpenListTeam/OpenList/v4@v4.0.0","-replace=github.com/OpenListTeam/OpenList/v4="+str(up))
for r in manifest.get("Replace",[]):
    def ref(m):
        return m["Path"]+("@"+m["Version"] if m.get("Version") else "")
    mod("-replace="+ref(r["Old"])+"="+ref(r["New"]))
