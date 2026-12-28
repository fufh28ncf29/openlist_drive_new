"""Build only the Go host library/sidecar. Never bundle, sign or publish an app."""
import argparse
import os
from pathlib import Path
import platform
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


def build(args, work):
    env = os.environ.copy()
    tags = ["nodynamic"]
    source = ROOT / "backend"
    if not args.stub:
        core, mobile = args.sources or download(work)
        linked = work / "linked"
        subprocess.run([sys.executable, ROOT / "backend/host/link.py", core, mobile, linked], check=True, env=env)
        source = linked / "backend"
        tags += ["openlist_real", "openlist_embedded"]
    flags = ["-trimpath"]
    if args.target == "desktop":
        host = next(v.split()[1] for v in output("rustc", "-vV").splitlines() if v.startswith("host:"))
        if not host.startswith(("x86_64-", "aarch64-")):
            raise SystemExit("unsupported host " + host)
        env.update(GOARCH="arm64" if host.startswith("aarch64") else "amd64",
                   GOOS=output("go", "env", "GOHOSTOS"))
        if env["GOOS"] == "windows":
            env["CGO_ENABLED"] = "0"
        dest = BIN / ("drive-sidecar-" + host + (".exe" if "windows" in host else ""))
        package = "./cmd/drive-sidecar"
    else:
        env.update(GOOS=args.target, GOARCH="arm64", CGO_ENABLED="1")
        tags.append("drive_cgo")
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
    if not args.stub:
        flags.append("-mod=mod")
    dest.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(["go", "build", *flags, "-tags", ",".join(tags), "-o", dest, package],
                   cwd=source, check=True, env=env)
    print(dest)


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
