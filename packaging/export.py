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
import tarfile
import tempfile
from zipfile import ZipFile

ROOT = Path(__file__).resolve().parents[1]
WEB = ROOT / "frontend"
TAURI = WEB / "src-tauri"
RELEASE = TAURI / "target/release"
OUT = ROOT / "device-output"
CONFIG = json.loads((TAURI / "tauri.conf.json").read_text())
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
        names = archive.namelist()
        info, = [
            item for item in names
            if item.startswith("Payload/") and item.endswith(".app/Info.plist") and item.count("/") == 2
        ]
        app_prefix = info.rsplit("/", 1)[0] + "/"
        if any(x in n for n in names for x in ("PlugIns/", ".appex", "embedded.mobileprovision", "_CodeSignature")):
            raise ValueError("unsigned LiveContainer IPA contains forbidden signing/extension artifacts")
        plist = plistlib.loads(archive.read(info))
        if plist["CFBundleIdentifier"] != CONFIG["identifier"]:
            raise ValueError("wrong iOS bundle")
        if not plist.get("NSAppTransportSecurity", {}).get("NSAllowsLocalNetworking"):
            raise ValueError("missing local networking policy")
        if plist.get("UIDeviceFamily") != [1, 2]:
            raise ValueError("expected universal iPhone/iPad UIDeviceFamily [1, 2]")
        exe = archive.getinfo(app_prefix + plist["CFBundleExecutable"])
        if exe.file_size < 512 * 1024 or exe.file_size >= 25 * 1024 * 1024 or archive.testzip() is not None:
            raise ValueError("missing/oversized main executable or invalid IPA")
        if not ((exe.external_attr >> 16) & 0o111):
            raise ValueError("main iOS executable missing execute permission bit")
        engine_plist_path = app_prefix + "Frameworks/DriveEngine.framework/Info.plist"
        engine_bin_path = app_prefix + "Frameworks/DriveEngine.framework/DriveEngine"
        if engine_plist_path not in names or engine_bin_path not in names:
            raise ValueError("missing deferred DriveEngine.framework for LiveContainer")
        engine_plist = plistlib.loads(archive.read(engine_plist_path))
        if engine_plist.get("CFBundlePackageType") != "FMWK":
            raise ValueError("invalid DriveEngine.framework package type")
        engine_info = archive.getinfo(engine_bin_path)
        if engine_info.file_size < 10 * 1024 * 1024 or not ((engine_info.external_attr >> 16) & 0o111):
            raise ValueError("invalid DriveEngine binary or execute bit")
        vlc_plist_path = app_prefix + "Frameworks/MobileVLCKit.framework/Info.plist"
        vlc_bin_path = app_prefix + "Frameworks/MobileVLCKit.framework/MobileVLCKit"
        if vlc_plist_path not in names or vlc_bin_path not in names:
            raise ValueError("missing MobileVLCKit.framework for compatible iOS video playback")
        vlc_info = archive.getinfo(vlc_bin_path)
        if vlc_info.file_size < 1024 * 1024 or not ((vlc_info.external_attr >> 16) & 0o111):
            raise ValueError("invalid MobileVLCKit binary or execute bit")


def stage_mobile_vlc(frameworks_dir, app_dir):
    import media_bundle
    archive = media_bundle.fetch("MobileVLCKit-3.7.3.tar.xz")
    with tempfile.TemporaryDirectory() as tmp:
        t = Path(tmp)
        with tarfile.open(archive) as tar:
            tar.extractall(t, filter="data")
        candidates = [
            p for p in t.rglob("MobileVLCKit.framework")
            if p.is_dir() and "simulator" not in str(p).lower() and "ios-arm64" in str(p).lower()
        ]
        if not candidates:
            candidates = [p for p in t.rglob("MobileVLCKit.framework") if p.is_dir() and "simulator" not in str(p).lower()]
        if not candidates:
            raise RuntimeError("MobileVLCKit.framework not found in archive")
        dest = frameworks_dir / "MobileVLCKit.framework"
        if dest.exists():
            shutil.rmtree(dest)
        run("ditto", candidates[0], dest)
        # Drop legacy 32-bit armv7/armv7s slices (~62 MB) and build-time headers from the shipped iOS 15+ IPA.
        vlc_bin = dest / "MobileVLCKit"
        thin_bin = dest / "MobileVLCKit.arm64"
        run("xcrun", "lipo", vlc_bin, "-thin", "arm64", "-output", thin_bin)
        thin_bin.replace(vlc_bin)
        for dev_dir in ("Headers", "PrivateHeaders", "Modules"):
            target = dest / dev_dir
            if target.is_dir():
                shutil.rmtree(target)
        copying = [p for p in t.rglob("*") if p.is_file() and p.name.lower() == "copying.txt"]
        if copying:
            shutil.copy2(copying[0], app_dir / "COPYING-VLC.txt")
        return dest


def strip_signature(binary):
    if subprocess.run(["codesign", "-dv", str(binary)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
        run("codesign", "--remove-signature", binary)


def ios():
    tauri("ios", "build", "--ci", "--no-sign", "--build-number", str(build_number()))
    raw_ipa = single(TAURI / "gen/apple", "**/*.ipa")
    engine_src = TAURI / "binaries/aarch64-apple-ios/DriveEngine.framework"
    if not (engine_src / "DriveEngine").is_file():
        raise RuntimeError("missing DriveEngine.framework; run native/prepare.py ios first")

    with tempfile.TemporaryDirectory(prefix="drive-ios-lc-") as tmp:
        stage = Path(tmp)
        run("ditto", "-x", "-k", raw_ipa, stage)
        app_dir = single(stage / "Payload", "*.app")
        # Remove signing/extension artifacts that interfere with LiveContainer & sideload resigning.
        for junk in ("_CodeSignature", "embedded.mobileprovision", "PlugIns"):
            target = app_dir / junk
            if target.is_dir():
                shutil.rmtree(target)
            elif target.exists():
                target.unlink()

        frameworks = app_dir / "Frameworks"
        frameworks.mkdir(exist_ok=True)
        engine_dst = frameworks / "DriveEngine.framework"
        if engine_dst.exists():
            shutil.rmtree(engine_dst)
        run("ditto", engine_src, engine_dst)
        vlc_dst = stage_mobile_vlc(frameworks, app_dir)

        info = plistlib.loads((app_dir / "Info.plist").read_bytes())
        exe = app_dir / info["CFBundleExecutable"]
        for binary in (exe, engine_dst / "DriveEngine", vlc_dst / "MobileVLCKit"):
            binary.chmod(0o755)
            run("xcrun", "lipo", binary, "-verify_arch", "arm64")
            strip_signature(binary)
        for fw in (engine_dst, vlc_dst):
            sig = fw / "_CodeSignature"
            if sig.is_dir():
                shutil.rmtree(sig)

        # Verify LiveContainer structural invariants (modeled on OpenListDrive-Glass).
        linked = subprocess.check_output(["xcrun", "otool", "-L", str(exe)], text=True)
        if "DriveEngine" in linked or "Openlistlib" in linked:
            raise RuntimeError("main iOS executable must not eagerly link DriveEngine/Openlistlib")
        load_cmds = subprocess.check_output(["xcrun", "otool", "-l", str(exe)], text=True)
        if "@loader_path/Frameworks" not in load_cmds:
            raise RuntimeError("main iOS executable missing @loader_path/Frameworks LC_RPATH")
        if exe.stat().st_size >= 25 * 1024 * 1024:
            raise RuntimeError(f"main iOS executable unexpectedly large: {exe.stat().st_size}")

        # Exercise a changed bundle ID and deep re-signing in a disposable copy (never shipped).
        with tempfile.TemporaryDirectory(prefix="drive-ios-resign-") as check_tmp:
            check_app = Path(check_tmp) / app_dir.name
            run("ditto", app_dir, check_app)
            run("plutil", "-replace", "CFBundleIdentifier", "-string", "test.resign.lc", check_app / "Info.plist")
            run("codesign", "--force", "--sign", "-", "--timestamp=none", check_app / "Frameworks/MobileVLCKit.framework")
            run("codesign", "--force", "--sign", "-", "--timestamp=none", check_app / "Frameworks/DriveEngine.framework")
            run("codesign", "--force", "--sign", "-", "--timestamp=none", check_app)
            run("codesign", "--verify", "--deep", "--strict", "--verbose=2", check_app)

        out_ipa = OUT / "OpenListDrive-iOS-arm64-unsigned.ipa"
        if out_ipa.exists():
            out_ipa.unlink()
        run("zip", "-qry", out_ipa, "Payload", cwd=stage)
    validate_ipa(out_ipa)


def build_number():
    n = int(os.environ.get("GITHUB_RUN_NUMBER", "1"))
    if not 0 < n < 100000000:
        raise ValueError("invalid build number")
    return n


def validate_android_lib(library):
    # Check each ELF LOAD segment, independently of ZIP entry alignment.
    header = subprocess.check_output(
        ["readelf", "-h", "-lW", library],
        env=dict(os.environ, LC_ALL="C"), text=True,
    )
    pages = [
        int(line.split()[-1], 16) for line in header.splitlines()
        if line.lstrip().startswith("LOAD ")
    ]
    if "AArch64" not in header or not pages or min(pages) < 16384:
        raise ValueError(f"invalid ARM64 or 16 KiB alignment: {library.name}")


def android():
    project = TAURI / "gen/android"
    # Use the exact libraries compiled and checked in mobile_check.py.
    code = 1000000 + build_number()
    (project / "app/tauri.properties").write_text(
        f"tauri.android.versionCode={code}\ntauri.android.versionName={CONFIG['version']}\n",
    )
    run(
        "bash", "gradlew", "--no-daemon", "--no-configuration-cache", "--max-workers=2",
        ":app:assembleArm64Release", "-x", ":app:rustBuildArm64Release", cwd=project,
    )
    unsigned = single(project / "app/build/outputs/apk", "**/*release-unsigned.apk")
    with ZipFile(unsigned) as archive:
        for lib in ("libdrive.so", "libdrive_shell.so", "libffmpegJNI.so"):
            with tempfile.TemporaryDirectory() as tmp:
                validate_android_lib(Path(archive.extract("lib/arm64-v8a/" + lib, tmp)))
        if archive.testzip() is not None:
            raise ValueError("invalid APK")
    shutil.copyfile(unsigned, Path(os.environ["RUNNER_TEMP"]) / "drive-unsigned.apk")


def desktop(target):
    mac = target == "macos"
    universal = mac and os.getenv("UNIVERSAL_MAC") == "true"
    target_args = ["--target", "universal-apple-darwin"] if universal else []
    import media_bundle
    media_bundle.stage()
    bundle = {"active": True}
    if not mac:
        bundle["resources"] = {"DriveMedia/": "DriveMedia/"}
    tauri("bundle", *target_args, "--ci", "--config", json.dumps({"bundle": bundle}), "--bundles", "app" if mac else "nsis")
    if mac:
        release = TAURI / "target/universal-apple-darwin/release" if universal else RELEASE
        app = single(release / "bundle/macos", "*.app")
        media = app / "Contents/Resources/DriveMedia"
        run("ditto", media_bundle.OUT, media)
        media_bundle.verify(media)
        side = app / "Contents/MacOS/drive-sidecar"
        ol = app / "Contents/MacOS/openlist"
        archs = ["arm64", "x86_64"] if universal else ["arm64"]
        for helper in (side, ol):
            run("lipo", helper, "-verify_arch", *archs)
            run("codesign", "--force", "--sign", "-", helper)
        run("codesign", "--force", "--sign", "-", app)
        run("codesign", "--verify", "--deep", "--strict", app)
        info = plistlib.loads((app / "Contents/Info.plist").read_bytes())
        run("lipo", side.parent / info["CFBundleExecutable"], "-verify_arch", *archs)
        run(sys.executable, ROOT / "native/check_desktop.py", side.parent / info["CFBundleExecutable"])
        stage = Path(os.environ["RUNNER_TEMP"]) / "disk"
        stage.mkdir()
        run("ditto", app, stage / app.name)
        (stage / "Applications").symlink_to("/Applications")
        dmg = OUT / ("OpenListDrive-macOS-universal.dmg" if universal else "OpenListDrive-macOS-arm64.dmg")
        run("hdiutil", "create", "-volname", PRODUCT, "-fs", "HFS+", "-format", "UDZO", "-srcfolder", stage, dmg)
        run("hdiutil", "verify", dmg)
    else:
        exe = single(RELEASE / "bundle/nsis", "*.exe")
        with tempfile.TemporaryDirectory() as temp:
            # Run the exact payload extracted from the installer in isolation.
            run("7z", "x", "-y", "-o" + temp, exe)
            app = single(Path(temp), "**/openlist-drive.exe")
            media_bundle.verify(app.parent / "DriveMedia")
            run(sys.executable, ROOT / "native/check_desktop.py", app)
        shutil.copy2(exe, OUT / "OpenListDrive-Windows-x64-setup.exe")


def checksums():
    artifacts = [f for f in OUT.iterdir() if f.suffix in {".exe", ".dmg", ".apk", ".ipa"}]
    if len(artifacts) != 1:
        raise ValueError("expected exactly one device artifact")
    with artifacts[0].open("rb") as source:
        # Keep the validation suite usable with the Python supplied by macOS.
        checksum = hashlib.sha256()
        for block in iter(lambda: source.read(1024 * 1024), b""):
            checksum.update(block)
        digest = checksum.hexdigest()
    (OUT / "SHA256SUMS.txt").write_text(f"{digest}  {artifacts[0].name}\n", encoding="utf-8")
    (OUT / "SOURCE.txt").write_text(os.environ["GITHUB_SHA"] + "\n", encoding="utf-8")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("target", choices=["windows", "macos", "ios", "android", "checksums"])
    platform_arg = parser.parse_args().target
    OUT.mkdir(exist_ok=True)
    if platform_arg == "android":
        android()
    elif platform_arg == "ios":
        ios()
    elif platform_arg == "checksums":
        checksums()
    else:
        desktop(platform_arg)
