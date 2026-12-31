"""Build PiG Roam with MyGo without changing the desktop project's config."""

import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

_RELEASE_DIR = Path(__file__).resolve().parents[1] / "release"
if str(_RELEASE_DIR) not in sys.path:
    sys.path.insert(0, str(_RELEASE_DIR))

from mygo_pin import resolve_mygo_cli


APP = Path(__file__).resolve().parents[2] / "cmd/pig-roam-desktop"


def required(name):
    value = os.environ.get(name)
    if not value:
        raise SystemExit(f"Set {name} before building")
    return value


def run(*args, **kwargs):
    subprocess.run(args, check=True, **kwargs)


def android(config, build, scratch):
    sdk = Path(required("ANDROID_HOME"))
    signer = sdk / "build-tools/36.0.0/apksigner"
    if not signer.is_file() or not (sdk / "platforms/android-36/android.jar").is_file():
        raise SystemExit("Install Android SDK platform 36 and build-tools 36.0.0")
    if not (Path(required("ANDROID_NDK_HOME")) / "source.properties").is_file():
        raise SystemExit("Set ANDROID_NDK_HOME to the installed NDK directory")
    java = Path(required("JAVA_HOME")) / "bin"
    alias = required("ANDROID_KEY_ALIAS")
    if alias.lower() == "androiddebugkey":
        raise SystemExit("An Android upload or distribution key is required")
    for key in ("ANDROID_KEYSTORE_PASSWORD", "ANDROID_KEY_PASSWORD"):
        os.environ["MYGO_" + key] = required(key)
        del os.environ[key]
    encoded = required("ANDROID_KEYSTORE_B64")
    del os.environ["ANDROID_KEYSTORE_B64"]
    store = scratch / "upload.jks"
    store.write_bytes(base64.b64decode("".join(encoded.split()), validate=True))
    config.setdefault("android", {}).update(
        keystore=str(store), keyAlias=alias, versionCode=int(build)
    )
    trust = ["-keystore", store, "-storepass:env", "MYGO_ANDROID_KEYSTORE_PASSWORD"]
    cert = subprocess.check_output(
        [java / "keytool", "-exportcert", *trust, "-alias", alias]
    )
    return signer, java / "jarsigner", trust, alias, hashlib.sha256(cert).hexdigest()


def verify_android(apk, aab, signer, jarsigner, trust, alias, fingerprint):
    info = subprocess.check_output([signer, "verify", "--print-certs", apk], text=True)
    digests = re.findall(r"^Signer #\d+ certificate SHA-256 digest: (\w+)$", info, re.M)
    if digests != [fingerprint] or "CN=Android Debug" in info:
        raise SystemExit("APK was not signed solely by the requested release key")
    # Trust the supplied upload key (normally self-signed), require every entry
    # to be signed by its alias, and treat unsigned bundles as failures.
    run(jarsigner, "-verify", "-strict", *trust, aab, alias)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", choices=("ios-sim", "ios-ipa", "android", "android-apk-debug"))
    target = parser.parse_args().target
    version = required("MOBILE_VERSION")
    build = required("MOBILE_BUILD")
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        raise SystemExit("MOBILE_VERSION must be major.minor.patch")
    if not re.fullmatch(r"[1-9][0-9]{0,9}", build) or int(build) > 2100000000:
        raise SystemExit("MOBILE_BUILD must be a positive integer up to 2100000000")
    out = Path(required("DIST_DIR")).resolve()
    mygo_cli = resolve_mygo_cli(APP / "go.mod")
    config = json.loads((APP / "mygo.json").read_text())
    # Stay inside the desktop Go module so its relative replace still resolves.
    config.update(main="..", icon=str(APP / config["icon"]))
    with tempfile.TemporaryDirectory() as tmp, tempfile.TemporaryDirectory(
        dir=APP, prefix=".mobile-"
    ) as project:
        scratch = Path(tmp)
        root = Path(project)
        # Don't expose unverified release packages in dist.
        destination = out if target == "ios-sim" else root / "out"
        if target in ("android", "android-apk-debug"):
            platform = "android"
            if target == "android":
                signing = android(config, build, scratch)
            else:
                # No release credentials or release outputs in a PR build.
                config["android"].pop("keystore", None)
                config["android"].pop("keyAlias", None)
        else:
            platform = "ios/simulator" if target == "ios-sim" else "ios"
            sdk = "iphonesimulator" if target == "ios-sim" else "iphoneos"
            if not shutil.which("xcrun") or subprocess.run(
                ["xcrun", "--sdk", sdk, "--show-sdk-path"], capture_output=True
            ).returncode:
                raise SystemExit(f"Install and select full Xcode with the {sdk} SDK")
            ios = config.setdefault("ios", {})
            ios.update(distribution="app-store", buildNumber=build)
            profile = os.environ.get("IOS_PROFILE")
            if target == "ios-ipa" and profile:
                ios["provisioningProfile"] = str(Path(profile).resolve())
        (root / "mygo.json").write_text(json.dumps(config))
        run(
            "go",
            "run",
            mygo_cli,
            "build",
            "-platform",
            platform,
            "-o",
            destination,
            "-version",
            version,
            cwd=root,
            env={**os.environ, "GOWORK": "off", "CGO_ENABLED": "1"},
        )
        if platform == "android":
            apk = destination / f"android/pig-roam-{version}.apk"
            if target == "android-apk-debug":
                debug = out / "android-debug/pig-roam.apk"
                debug.parent.mkdir(parents=True, exist_ok=True)
                shutil.move(apk, debug)
                print(debug)
                return
            aab = apk.with_suffix(".aab")
            verify_android(apk, aab, *signing)
            artifacts = (apk, aab)
        elif target == "ios-ipa":
            ipa = destination / f"ios-arm64/pig-roam-{version}.ipa"
            run("ditto", "-x", "-k", ipa, scratch)
            bundle = scratch / "Payload/PiG Roam.app"
            if not (bundle / "embedded.mobileprovision").is_file():
                raise SystemExit("Missing embedded App Store profile")
            run("codesign", "--verify", "--deep", "--strict", bundle)
            artifacts = (ipa,)
        else:
            return
        for artifact in artifacts:
            final = out / artifact.relative_to(destination)
            final.parent.mkdir(parents=True, exist_ok=True)
            shutil.move(artifact, final)
            print(final)


if __name__ == "__main__":
    main()
