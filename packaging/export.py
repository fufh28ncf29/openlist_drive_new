"""Export test installers from validated binaries. Only invoked by manual device builds."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import sys
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
WEB = ROOT / "frontend"
TAURI = WEB / "src-tauri"
RELEASE = TAURI / "target/release"
OUT = ROOT / "device-output"
CONFIG = json.loads((TAURI/"tauri.conf.json").read_text())
PRODUCT = CONFIG["productName"]


def run(*cmd, cwd=WEB):
    subprocess.run(cmd, cwd=cwd, check=True)


def tauri(*args):
    cli = WEB / "node_modules/@tauri-apps/cli/tauri.js"
    run("node", cli, *args)


def single(folder, pattern):
    paths = list(folder.glob(pattern))
    if len(paths) != 1:
        raise RuntimeError(f"expected one {pattern} in {folder}, found {len(paths)}")
    return paths[0]


def validate_ipa(path):
    with ZipFile(path) as archive:
        info, = [item for item in archive.namelist() if item.startswith("Payload/") and
                 item.endswith(".app/Info.plist") and item.count("/") == 2]
        plist = plistlib.loads(archive.read(info))
        if plist["CFBundleIdentifier"] != CONFIG["identifier"]:
            raise ValueError("wrong iOS bundle")
        if not plist.get("NSAppTransportSecurity",{}).get("NSAllowsLocalNetworking"):
            raise ValueError("missing local networking policy")
        exe = archive.getinfo(info.rsplit("/",1)[0]+"/"+plist["CFBundleExecutable"])
        if exe.file_size < 1024*1024 or archive.testzip() is not None:
            raise ValueError("missing executable or invalid IPA")


def ios():
    tauri("ios","build","--ci","--no-sign","--build-number",str(build_number()))
    bundle = single(TAURI / "gen/apple", "**/*.ipa")
    validate_ipa(bundle)
    shutil.copy2(bundle, OUT / "OpenListDrive-iOS-arm64-unsigned.ipa")


def build_number():
    n = int(os.environ.get("GITHUB_RUN_NUMBER","1"))
    if not 0 < n < 100000000:
        raise ValueError("invalid build number")
    return n


def android():
    project = TAURI / "gen/android"
    # Use the exact libraries compiled and checked in mobile_check.py.
    code = 1000000 + build_number()
    (project / "app/tauri.properties").write_text(
        f"tauri.android.versionCode={code}\ntauri.android.versionName={CONFIG['version']}\n")
    run("bash","gradlew","--no-daemon","--no-configuration-cache","--max-workers=2",
        ":app:assembleArm64Release","-x",":app:rustBuildArm64Release",cwd=project)
    unsigned = single(project / "app/build/outputs/apk", "**/*release-unsigned.apk")
    with ZipFile(unsigned) as archive:
        for lib in ("libdrive.so","libdrive_shell.so"):
            archive.getinfo("lib/arm64-v8a/"+lib)
        if archive.testzip() is not None:
            raise ValueError("invalid APK")
    shutil.copyfile(unsigned, Path(os.environ["RUNNER_TEMP"]) / "drive-unsigned.apk")


def desktop(target):
    mac = target == "macos"
    tauri("bundle","--ci","--config",'{"bundle":{"active":true}}',"--bundles","app" if mac else "nsis")
    if mac:
        app = single(RELEASE / "bundle/macos","*.app")
        side = app / "Contents/MacOS/drive-sidecar"
        run("codesign","--force","--sign","-",side)
        run("codesign","--force","--sign","-",app)
        run("codesign","--verify","--deep","--strict",app)
        info = plistlib.loads((app/"Contents/Info.plist").read_bytes())
        run(sys.executable,ROOT/"native/check_desktop.py",side.parent/info["CFBundleExecutable"])
        stage = Path(os.environ["RUNNER_TEMP"]) / "disk"
        stage.mkdir()
        run("ditto",app,stage/app.name)
        (stage/"Applications").symlink_to("/Applications")
        dmg = OUT / "OpenListDrive-macOS-arm64.dmg"
        run("hdiutil","create","-volname",PRODUCT,"-fs","HFS+","-format","UDZO","-srcfolder",stage,dmg)
        run("hdiutil","verify",dmg)
    else:
        exe = single(RELEASE / "bundle/nsis","*.exe")
        inventory = subprocess.check_output(["7z","l",exe],text=True,errors="replace").lower()
        for name in ("drive-sidecar.exe","openlist-drive.exe"):
            if name not in inventory:
                raise ValueError("missing installer component: "+name)
        shutil.copy2(exe,OUT/"OpenListDrive-Windows-x64-setup.exe")


def checksums():
    artifacts = [f for f in OUT.iterdir() if f.suffix in {".exe",".dmg",".apk",".ipa"}]
    if len(artifacts)!=1:
        raise ValueError("expected exactly one device artifact")
    with artifacts[0].open("rb") as source:
        digest=hashlib.file_digest(source,"sha256").hexdigest()
    (OUT/"SHA256SUMS.txt").write_text(f"{digest}  {artifacts[0].name}\n",encoding="utf-8")
    (OUT/"SOURCE.txt").write_text(os.environ["GITHUB_SHA"]+"\n",encoding="utf-8")


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("target",choices=["windows","macos","ios","android","checksums"])
    platform=parser.parse_args().target
    OUT.mkdir(exist_ok=True)
    if platform=="android":
        android()
    elif platform=="ios":
        ios()
    elif platform=="checksums":
        checksums()
    else:
        desktop(platform)
