"""Build the Go host library/sidecar and stage the official desktop OpenList binary."""
import argparse
import os
from pathlib import Path
import platform
import plistlib
import shutil
import subprocess
import sys
import tempfile
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
TAURI = ROOT / "frontend/src-tauri"
BIN = TAURI / "binaries"
TARGETS = {"ios": "aarch64-apple-ios", "android": "aarch64-linux-android"}
UPSTREAM = [("OpenList", "4df9d8dbb9023b534bb9a8763a6da35a6e0e03a9"),
            ("OpenList-Mobile", "74d1977d2bdcf6d5c6abc03c661486c0bcff1a52")]
sys.path.insert(0, str(ROOT / "packaging"))
import media_bundle  # noqa: E402


def output(*args):
    return subprocess.check_output(args, text=True).strip()


def download(work):
    for repo, rev in UPSTREAM:
        path = work / (repo + ".tar.gz")
        with urllib.request.urlopen(f"https://codeload.github.com/OpenListTeam/{repo}/tar.gz/{rev}", timeout=120) as src, path.open("wb") as dst:
            shutil.copyfileobj(src, dst)
        yield path  # link.py verifies digests before extraction


def android_cc():
    ndk = os.environ.get("NDK_HOME") or os.environ.get("ANDROID_NDK_HOME")
    if not ndk:
        raise SystemExit("NDK_HOME is required")
    system = {"Darwin": "darwin", "Windows": "windows", "Linux": "linux"}[platform.system()]
    path = Path(ndk) / "toolchains/llvm/prebuilt" / (system + "-x86_64") / "bin/aarch64-linux-android26-clang"
    return str(path) + (".cmd" if system == "windows" else "")


def openlist_lock_key(goos, goarch):
    mapping = {
        ("windows", "amd64"): "openlist-v4.2.10-windows-amd64.zip",
        ("darwin", "arm64"): "openlist-v4.2.10-darwin-arm64.tar.gz",
        ("darwin", "amd64"): "openlist-v4.2.10-darwin-amd64.tar.gz",
        ("linux", "amd64"): "openlist-v4.2.10-linux-amd64.tar.gz",
    }
    key = mapping.get((goos, goarch))
    if not key:
        raise SystemExit(f"no pinned official OpenList binary for {goos}/{goarch}")
    return key


def build_ios_framework(archive_path, target_dir):
    """Wrap libdrive.a in an embedded dynamic framework for LiveContainer compatibility.

    LiveContainer loads the guest main binary with dlopen(); keeping Go's static archive
    and runtime constructors out of the main binary lets Rust set GODEBUG=asyncpreemptoff=1
    before dynamically loading DriveEngine.framework via dlopen().
    """
    fw = target_dir / "DriveEngine.framework"
    if fw.exists():
        shutil.rmtree(fw)
    fw.mkdir(parents=True)
    engine = fw / "DriveEngine"
    sdk = output("xcrun", "--sdk", "iphoneos", "--show-sdk-path")
    cc = output("xcrun", "--sdk", "iphoneos", "-f", "clang")
    exports = [
        flag
        for sym in ("_Start", "_DriveFree", "_Suspend", "_Resume", "_Stop")
        for flag in ("-Wl,-exported_symbol," + sym,)
    ]
    frameworks = [
        flag
        for name in (
            "Security",
            "CoreFoundation",
            "SystemConfiguration",
            "Foundation",
            "CoreGraphics",
            "QuartzCore",
            "AVKit",
            "AVFoundation",
            "CoreMedia",
            "UIKit",
        )
        for flag in ("-framework", name)
    ]
    cmd = [
        cc,
        "-dynamiclib",
        "-isysroot", sdk,
        "-arch", "arm64",
        "-miphoneos-version-min=15.0",
        "-Wl,-install_name,@rpath/DriveEngine.framework/DriveEngine",
        "-Wl,-rpath,@loader_path/..",
        "-Wl,-force_load," + str(archive_path),
        "-Wl,-no_adhoc_codesign",
        *exports,
        "-lobjc",
        "-lsqlite3",
        "-lresolv",
        "-lz",
        "-liconv",
        *frameworks,
        "-o", str(engine),
    ]
    subprocess.run(cmd, check=True)
    engine.chmod(0o755)
    subprocess.run(["xcrun", "lipo", str(engine), "-verify_arch", "arm64"], check=True)
    symbols = output("xcrun", "nm", "-gU", str(engine))
    for sym in ("_Start", "_DriveFree", "_Suspend", "_Resume", "_Stop"):
        if f" {sym}" not in symbols:
            raise RuntimeError(f"DriveEngine missing exported symbol {sym}")
    linked = output("xcrun", "otool", "-L", str(engine))
    if "libsqlite3" not in linked:
        raise RuntimeError("DriveEngine missing libsqlite3 link")
    if subprocess.run(["codesign", "-dv", str(engine)], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
        subprocess.run(["codesign", "--remove-signature", str(engine)], check=True)
    info = {
        "CFBundleName": "DriveEngine",
        "CFBundleExecutable": "DriveEngine",
        "CFBundleIdentifier": "app.openlist.drive.unified.engine",
        "CFBundlePackageType": "FMWK",
        "CFBundleInfoDictionaryVersion": "6.0",
        "CFBundleVersion": "1",
        "CFBundleShortVersionString": "0.3.0",
        "MinimumOSVersion": "15.0",
        "CFBundleSupportedPlatforms": ["iPhoneOS"],
    }
    (fw / "Info.plist").write_bytes(plistlib.dumps(info))
    print(fw)


def build(args, work):
    env = os.environ.copy()
    tags = ["nodynamic"]
    source = ROOT / "backend"
    flags = ["-trimpath"]
    if args.target == "desktop":
        host = next(v.split()[1] for v in output("rustc", "-vV").splitlines() if v.startswith("host:"))
        if not host.startswith(("x86_64-", "aarch64-")):
            raise SystemExit("unsupported host " + host)
        goarch = "arm64" if host.startswith("aarch64") else "amd64"
        goos = output("go", "env", "GOHOSTOS")
        env.update(GOARCH=goarch, GOOS=goos)
        if goos == "windows":
            env["CGO_ENABLED"] = "0"
        if not args.stub:
            tags.append("openlist_real")
            ext = ".exe" if "windows" in host else ""
            ol_dest = BIN / ("openlist-" + host + ext)
            media_bundle.stage_openlist(openlist_lock_key(goos, goarch), ol_dest)
            print(ol_dest)
        dest = BIN / ("drive-sidecar-" + host + (".exe" if "windows" in host else ""))
        package = "./cmd/drive-sidecar"
    else:
        core, mobile = args.sources or download(work)
        linked = work / "linked"
        subprocess.run([sys.executable, ROOT / "backend/host/link.py", core, mobile, linked], check=True, env=env)
        source = linked / "backend"
        tags += ["openlist_real", "openlist_embedded", "drive_cgo"]
        flags.append("-mod=mod")
        env.update(GOOS=args.target, GOARCH="arm64", CGO_ENABLED="1")
        target = BIN / TARGETS[args.target]
        package = "./mobile/cbridge"
        if args.target == "android":
            env.update(CC=android_cc(), CGO_LDFLAGS="-Wl,-z,max-page-size=16384")
            flags.append("-buildmode=c-shared")
            dest = target / "libdrive.so"
        else:
            sdk = output("xcrun", "--sdk", "iphoneos", "--show-sdk-path")
            cc = output("xcrun", "--sdk", "iphoneos", "-f", "clang")
            opts = f'-isysroot "{sdk}" -arch arm64 -miphoneos-version-min=15.0'
            env.update(CC=cc, CGO_CFLAGS=opts, CGO_LDFLAGS=opts + " -lsqlite3")
            tags += ["sqlite_cgo_compat", "libsqlite3", "sqlite_omit_load_extension"]
            flags.append("-buildmode=c-archive")
            dest = target / "libdrive.a"
    dest.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(["go", "build", *flags, "-tags", ",".join(tags), "-o", dest, package],
                   cwd=source, check=True, env=env)
    print(dest)
    if args.target == "ios":
        build_ios_framework(dest, dest.parent)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("target", choices=["desktop", *TARGETS])
    parser.add_argument("--sources", nargs=2, metavar=("CORE", "MOBILE"), type=Path)
    parser.add_argument("--stub", action="store_true", help="desktop UI debugging only")
    options = parser.parse_args()
    if options.stub and (options.target != "desktop" or options.sources):
        parser.error("stub only supports standalone desktop development")
    with tempfile.TemporaryDirectory(prefix="drive-link-") as temp:
        build(options, Path(temp))
