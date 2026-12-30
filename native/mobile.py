"""Generate the locked Tauri project once and refresh its native dependencies."""
from pathlib import Path
import argparse
import os
import shutil
import subprocess
import xml.etree.ElementTree as ET

from prepare import BIN, ROOT, TARGETS, TAURI

ANDROID = "http://schemas.android.com/apk/res/android"
ET.register_namespace("android", ANDROID)
ET.register_namespace("tools", "http://schemas.android.com/tools")


def wire_android(project):
    main = project / "app/src/main"
    manifest = main / "AndroidManifest.xml"
    doc = ET.parse(manifest)
    root = doc.getroot()
    application = root.find("application")
    if application is None:
        raise ValueError("missing Android application")
    key = "{" + ANDROID + "}"
    if not any(v.get(key+"name") == "android.permission.INTERNET" for v in root.findall("uses-permission")):
        root.insert(0, ET.Element("uses-permission", {key+"name": "android.permission.INTERNET"}))
    application.set(key+"icon", "@mipmap/ic_launcher")
    application.set(key+"networkSecurityConfig", "@xml/drive_network_security")
    application.attrib.pop(key+"usesCleartextTraffic", None)
    policy = main / "res/xml/drive_network_security.xml"
    policy.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(ROOT / "native/android/network_security_config.xml", policy)
    ET.indent(doc)
    doc.write(manifest, encoding="utf-8", xml_declaration=True)
    # Tauri starts the Rust runtime during super.onCreate. Install the
    # provider first. Recreating an Activity does not create another Go VM.
    vault = main / "java/drive/host/AndroidVault.java"
    vault.parent.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(ROOT / "native/android/AndroidVault.java", vault)
    shutil.copyfile(ROOT / "native/player/NativePlayer.java", vault.with_name("NativePlayer.java"))
    gradle = project / "app/build.gradle.kts"
    base = gradle.read_text(encoding="utf-8").split("// Drive native playback")[0]
    extra = """// Drive native playback
dependencies {
    implementation("androidx.media3:media3-exoplayer:1.6.1")
    implementation("androidx.media3:media3-ui:1.6.1")
    implementation("androidx.media3:media3-datasource-okhttp:1.6.1")
    implementation("org.jellyfin.media3:media3-ffmpeg-decoder:1.6.1+2")
}
"""
    if os.environ.get("TEMPORARY_KEY") == "true":
        suffix = ".preview%dr%d" % (int(os.environ["GITHUB_RUN_ID"]),int(os.environ["GITHUB_RUN_ATTEMPT"]))
        extra += 'android { defaultConfig { applicationIdSuffix = "' + suffix + '" } }\n'
        strings = main / "res/values/strings.xml"
        if strings.is_file():
            labels = ET.parse(strings)
            for label in labels.findall("string"):
                if label.get("name") in ("app_name","main_activity_title"):
                    label.text = "OpenList Drive Test " + os.environ["GITHUB_RUN_NUMBER"]
            labels.write(strings, encoding="utf-8", xml_declaration=True)
    gradle.write_text(base.rstrip()+"\n"+extra, encoding="utf-8")
    activity, = (main / "java").rglob("MainActivity.kt")
    code = activity.read_text(encoding="utf-8")
    hook = "drive.host.AndroidVault.install(BuildConfig.DEBUG)\n    drive.host.NativePlayer.install(this)"
    if hook not in code:
        if code.count("super.onCreate(savedInstanceState)") != 1:
            raise ValueError("unexpected Tauri Activity")
        activity.write_text(code.replace("super.onCreate(savedInstanceState)",
                            hook + "\n    super.onCreate(savedInstanceState)"), encoding="utf-8")
    rules = project / "app/proguard-rules.pro"
    keep = (
        "-keep class drive.host.AndroidVault { *; }\n"
        "-keep class drive.host.NativePlayer { *; }\n"
        "-keep class org.jellyfin.media3.decoder.ffmpeg.** { *; }"
    )
    if keep not in rules.read_text(encoding="utf-8"):
        with rules.open("a", encoding="utf-8") as handle:
            handle.write("\n" + keep + "\n")
    libs = main / "jniLibs/arm64-v8a"
    libs.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(BIN / TARGETS["android"] / "libdrive.so", libs / "libdrive.so")


def generate(target):
    out = TAURI / "gen" / ("android" if target == "android" else "apple")
    cli = ROOT / "frontend/node_modules/.bin" / ("tauri.cmd" if os.name == "nt" else "tauri")
    if not out.exists():
        subprocess.run([cli, target, "init", "--ci", "--skip-targets-install"],
                       cwd=ROOT / "frontend", check=True)
    # Before init the CLI writes only to icons/. Regenerate into the real
    # resource directories so template launcher icons cannot survive init.
    subprocess.run([cli, "icon", "logo.svg"], cwd=ROOT / "frontend", check=True)
    if target == "android":
        wire_android(out)
    elif not list(out.glob("*.xcodeproj/project.pbxproj")):
        raise SystemExit("missing Xcode project")
    artwork = (out / "app/src/main/res" if target == "android"
               else out / "Assets.xcassets/AppIcon.appiconset")
    pattern = "mipmap-*/ic_launcher.png" if target == "android" else "*.png"
    if not any(p.stat().st_size > 0 for p in artwork.glob(pattern)):
        raise SystemExit(f"missing launcher artwork in {artwork}")
    print(out)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("target", choices=TARGETS)
    generate(parser.parse_args().target)
