"""Sign only an already-built APK. No keystore is uploaded or passed to Gradle."""
import base64
import os
from pathlib import Path
import secrets
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]


def main():
    encoded = os.environ.pop("ANDROID_KEYSTORE_BASE64", "")
    alias = os.environ.pop("ANDROID_KEY_ALIAS", "")
    password = os.environ.pop("ANDROID_KEYSTORE_PASSWORD", "")
    key_password = os.environ.pop("ANDROID_KEY_PASSWORD", "") or password
    ephemeral = not any([encoded,alias,password,key_password])
    if ephemeral and os.environ.get("TEMPORARY_KEY") != "true":
        raise RuntimeError("No persistent Android signing key configured. Temporary signing is opt-in.")
    if not ephemeral and not all([encoded,alias,password,key_password]):
        raise RuntimeError("Incomplete Android signing configuration")
    android = Path(os.environ["ANDROID_HOME"])
    temp = Path(os.environ["RUNNER_TEMP"])
    versions = [path for path in (android / "build-tools").iterdir()
                if all(v.isdigit() for v in path.name.split(".")) and (path/"apksigner").exists()]
    tools = max(versions, key=lambda p: tuple(map(int, p.name.split("."))))
    out = ROOT / "device-output"
    out.mkdir(exist_ok=True)
    apk = out / ("OpenListDrive-Android-arm64-temporary.apk" if ephemeral else "OpenListDrive-Android-arm64.apk")
    with tempfile.TemporaryDirectory(dir=temp) as folder:
        store = Path(folder)/"signing.keystore"
        aligned = Path(folder)/"aligned.apk"
        subprocess.run([tools/"zipalign","-P","16","-f","4",temp/"drive-unsigned.apk",aligned],check=True)
        if ephemeral:
            alias="device-test"
            password=key_password=secrets.token_urlsafe(32)
            print("::warning::One-time Android signature. This APK cannot update a build signed with another key.")
            subprocess.run(["keytool","-genkeypair","-keystore",store,"-alias",alias,
                "-keyalg","RSA","-keysize","3072","-validity","3650","-dname","CN=OpenList Drive Device Test",
                "-storepass:env","STORE_PASS","-keypass:env","KEY_PASS"],
                env=dict(os.environ,STORE_PASS=password,KEY_PASS=key_password),check=True)
        else:
            store.write_bytes(base64.b64decode("".join(encoded.split()),validate=True))
            store.chmod(0o600)
        subprocess.run([tools/"apksigner","sign","--ks",store,"--ks-key-alias",alias,
            "--ks-pass","env:STORE_PASS","--key-pass","env:KEY_PASS","--out",apk,aligned],
            env=dict(os.environ,STORE_PASS=password,KEY_PASS=key_password),check=True)
    if os.environ.get("TEMPORARY_KEY") == "true":
        label = subprocess.check_output([tools/"aapt","dump","badging",apk],text=True)
        expected = ".preview" + os.environ["GITHUB_RUN_ID"] + "r" + os.environ["GITHUB_RUN_ATTEMPT"]
        if expected + "'" not in label.splitlines()[0]:
            raise RuntimeError("test package not isolated")
        print(label.splitlines()[0])
    subprocess.run([tools/"zipalign","-c","-P","16","4",apk],check=True)
    subprocess.run([tools/"apksigner","verify","--verbose","--print-certs",apk],check=True)


if __name__=="__main__":
    main()
