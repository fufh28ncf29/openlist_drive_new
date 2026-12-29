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
import tempfile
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


def validate_android_lib(library):
    # Check each ELF LOAD segment, independently of ZIP entry alignment.
    header = subprocess.check_output(["readelf","-h","-lW",library],
        env=dict(os.environ,LC_ALL="C"),text=True)
    pages = [int(line.split()[-1],16) for line in header.splitlines()
             if line.lstrip().startswith("LOAD ")]
    if "AArch64" not in header or not pages or min(pages)<16384:
        raise ValueError(f"invalid ARM64 or 16 KiB alignment: {library.name}")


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
            with tempfile.TemporaryDirectory() as tmp:
                validate_android_lib(Path(archive.extract("lib/arm64-v8a/"+lib,tmp)))
        if archive.testzip() is not None:
            raise ValueError("invalid APK")
    shutil.copyfile(unsigned, Path(os.environ["RUNNER_TEMP"]) / "drive-unsigned.apk")


def desktop(target):
    mac = target == "macos"
    universal = mac and os.getenv("UNIVERSAL_MAC")=="true"
    target = ["--target","universal-apple-darwin"] if universal else []
    import media_bundle
    media_bundle.stage()
    bundle = {"active": True}
    if not mac:
        bundle["resources"] = {"DriveMedia/": "DriveMedia/"}
    tauri("bundle",*target,"--ci","--config",json.dumps({"bundle": bundle}),"--bundles","app" if mac else "nsis")
    if mac:
        release = TAURI/"target/universal-apple-darwin/release" if universal else RELEASE
        app = single(release / "bundle/macos","*.app")
        media = app/"Contents/Resources/DriveMedia"
        run("ditto",media_bundle.OUT,media)
        media_bundle.verify(media)
        side = app / "Contents/MacOS/drive-sidecar"
        archs = ["arm64","x86_64"] if universal else ["arm64"]
        run("lipo",side,"-verify_arch",*archs)
        run("codesign","--force","--sign","-",side)
        run("codesign","--force","--sign","-",app)
        run("codesign","--verify","--deep","--strict",app)
        info = plistlib.loads((app/"Contents/Info.plist").read_bytes())
        run("lipo",side.parent/info["CFBundleExecutable"],"-verify_arch",*archs)
        run(sys.executable,ROOT/"native/check_desktop.py",side.parent/info["CFBundleExecutable"])
        stage = Path(os.environ["RUNNER_TEMP"]) / "disk"
        stage.mkdir()
        run("ditto",app,stage/app.name)
        (stage/"Applications").symlink_to("/Applications")
        dmg = OUT / ("OpenListDrive-macOS-universal.dmg" if universal else "OpenListDrive-macOS-arm64.dmg")
        run("hdiutil","create","-volname",PRODUCT,"-fs","HFS+","-format","UDZO","-srcfolder",stage,dmg)
        run("hdiutil","verify",dmg)
    else:
        exe = single(RELEASE / "bundle/nsis","*.exe")
        with tempfile.TemporaryDirectory() as temp:
            # Run the exact payload extracted from the installer in isolation.
            run("7z","x","-y","-o"+temp,exe)
            app = single(Path(temp), "**/openlist-drive.exe")
            media_bundle.verify(app.parent/"DriveMedia")
            run(sys.executable,ROOT/"native/check_desktop.py",app)
        shutil.copy2(exe,OUT/"OpenListDrive-Windows-x64-setup.exe")


def checksums():
    artifacts = [f for f in OUT.iterdir() if f.suffix in {".exe",".dmg",".apk",".ipa"}]
    if len(artifacts)!=1:
        raise ValueError("expected exactly one device artifact")
    with artifacts[0].open("rb") as source:
        # Keep the validation suite usable with the Python supplied by macOS.
        checksum = hashlib.sha256()
        for block in iter(lambda: source.read(1024 * 1024), b""):
            checksum.update(block)
        digest = checksum.hexdigest()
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
