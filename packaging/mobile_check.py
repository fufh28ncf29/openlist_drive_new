"""Validate native app entry points using production assets, without exporting an IPA or APK."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[1]
TAURI = ROOT / "frontend/src-tauri"
ANDROID = TAURI / "gen/android"
APPLE = TAURI / "gen/apple"
APP_ID = json.loads((TAURI/"tauri.conf.json").read_text())["identifier"]
TARGET = {"android":"aarch64-linux-android", "ios":"aarch64-apple-ios"}


def run(*args, cwd=TAURI, env=None):
    subprocess.run(args, cwd=cwd, env=env, check=True)


def apple_project():
    # Xcode's final link of the Rust static library needs the Go C archive's
    # native dependencies too. The cargo rustc-link-lib flags alone cover the dylib.
    project, = APPLE.glob("*.xcodeproj/project.pbxproj")
    source = project.read_text()
    mark = "/* drive-native-libs */"
    if mark not in source:
        token = "buildSettings = {"
        if token not in source or "OTHER_LDFLAGS =" in source:
            raise RuntimeError("review updated Xcode linker settings")
        source = source.replace(token, token + '\n\t\t\t\t' + mark +
            ' OTHER_LDFLAGS = ("$(inherited)", "-lsqlite3", "-lresolv", "-framework", "SystemConfiguration", "-framework", "CoreFoundation", "-framework", "AVFoundation", "-framework", "AVKit", "-framework", "CoreMedia",);')
        project.write_text(source)
    run("xcodebuild", "-list", "-project", project.parent, cwd=APPLE)


def compile_rust(platform):
    env = os.environ.copy()
    if platform == "android":
        classes = ANDROID / "app/src/main/java" / APP_ID.replace(".", "/") / "generated"
        classes.mkdir(exist_ok=True, parents=True)
        env.update(TAURI_ANDROID_PROJECT_PATH=str(ANDROID),
                   TAURI_ANDROID_PACKAGE_UNESCAPED=APP_ID,
                   WRY_ANDROID_PACKAGE=APP_ID, WRY_ANDROID_LIBRARY="drive_shell",
                   WRY_ANDROID_KOTLIN_FILES_OUT_DIR=str(classes))
    else:
        env.update(TAURI_IOS_PROJECT_PATH=str(APPLE))
    run("cargo","build","--release","--lib","--locked","--features","tauri/custom-protocol",
        "--target",TARGET[platform],env=env)
    return TAURI / "target" / TARGET[platform] / "release"


def android_check(release):
    modules = ANDROID / "app/src/main/jniLibs/arm64-v8a"
    shutil.copyfile(release / "libdrive_shell.so", modules / "libdrive_shell.so")
    for name in ["libdrive_shell.so", "libdrive.so"]:
        run("readelf", "-h", "-lW", modules/name)
        from export import validate_android_lib
        validate_android_lib(modules/name)
    run("bash", "gradlew", "--no-daemon", "--no-configuration-cache", "--max-workers=2",
        ":app:compileArm64ReleaseKotlin", ":app:compileArm64ReleaseJavaWithJavac",
        ":app:mergeArm64ReleaseNativeLibs", ":app:lintVitalArm64Release", "-x", ":app:rustBuildArm64Release", cwd=ANDROID)
    merged = ANDROID / "app/build/intermediates/merged_native_libs/arm64Release"
    for name in ["libdrive_shell.so", "libdrive.so"]:
        if not list(merged.glob("**/arm64-v8a/"+name)):
            raise RuntimeError("missing Android library after merge: "+name)


def ios_check(release):
    sdk = subprocess.check_output(["xcrun","--sdk","iphoneos","--show-sdk-path"], text=True).strip()
    clang = subprocess.check_output(["xcrun","--sdk","iphoneos","--find","clang"], text=True).strip()
    swift = Path(clang).parents[1] / "lib/swift/iphoneos"
    main, = APPLE.glob("Sources/*/main.mm")
    frameworks = ["AVFoundation","AVKit","CoreMedia","CoreFoundation","SystemConfiguration","CoreGraphics","Metal","MetalKit",
                  "QuartzCore","Security","UIKit","WebKit","Foundation"]
    binary = release / "drive-ios-probe"
    run("xcrun","--sdk","iphoneos","clang++","-target","arm64-apple-ios15.0",
        "-isysroot",sdk,"-L"+sdk+"/usr/lib/swift","-L"+str(swift),main,release/"libdrive_shell.a",
        "-lsqlite3","-lresolv","-lz","-liconv","-Wl,-dead_strip",
        *(opt for framework in frameworks for opt in ("-framework",framework)), "-o",binary)
    run("xcrun","otool","-L",binary)


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("target",choices=TARGET)
    parser.add_argument("--project-only",action="store_true")
    args=parser.parse_args()
    if args.target=="ios":
        apple_project()
    if not args.project_only:
        output=compile_rust(args.target)
        (android_check if args.target=="android" else ios_check)(output)
