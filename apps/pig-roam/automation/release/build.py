#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Stage a release from an extracted PiG Roam source tree. Signing runs separately."""

import argparse
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

_RELEASE_DIR = Path(__file__).resolve().parent
if str(_RELEASE_DIR) not in sys.path:
    sys.path.insert(0, str(_RELEASE_DIR))

from mygo_pin import resolve_mygo_cli


STAGE = Path.cwd() / "stage"
DESKTOP = Path("cmd/pig-roam-desktop")
ANDROID = ["bash", "automation/release/android-binary.sh"]
SERVER = "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
NOTICES = ("LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.md")


def dependencies(go, package, cwd, env):
    # Ask Go for the modules that provide packages on this target, not the
    # entire module graph. The desktop module replaces PiG Roam with this tree.
    template = ('{{if and .Module (not .Module.Main) (ne .Module.Path "github.com/Pi-in-Go/PiG/apps/pig-roam")}}'
                '{{.Module.Path}}@{{.Module.Version}}\t{{.Module.Dir}}{{end}}')
    output = subprocess.check_output([*go, "list", "-deps", "-f", template, package],
                                     cwd=cwd, env=env, encoding="utf-8")
    return {line for line in output.splitlines() if line}


def stage_notices(modules):
    for name in NOTICES:
        shutil.copyfile(name, STAGE / name)
    goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], encoding="utf-8").strip())
    with (STAGE / "THIRD_PARTY_NOTICES.md").open("ab") as out:
        def append(title, path):
            out.write(f"\n### {title}\n\n~~~~\n".encode())
            out.write(path.read_bytes())
            out.write(b"\n~~~~\n")

        append("Go", goroot / "LICENSE")
        for module in sorted(modules):
            name, directory = module.split("\t")
            root = Path(directory)
            licenses = [p for p in root.glob("LICENSE*") if p.is_file()]
            if not licenses:
                raise SystemExit(f"Missing license for {name}")
            licenses.extend(root.glob("LICENSES/*.txt"))
            licenses.extend(p for p in (root / "NOTICE", root / "THIRD_PARTY_NOTICES.md") if p.is_file())
            for path in sorted(licenses):
                append(f"{name}: {path.relative_to(root).as_posix()}", path)


def package(goos, arch, version, ldflags, out, *flags):
    # Run the pinned CLI on the host even when the target is another platform.
    # It gives the app what mygo.json says of it: name, icon, version, links.
    mygo_cli = resolve_mygo_cli(DESKTOP / "go.mod")
    env = dict(os.environ, MYGO_LDFLAGS=ldflags)
    env.pop("GOOS", None)
    env.pop("GOARCH", None)
    subprocess.run(["go", "run", mygo_cli, "build", "-platform", f"{goos}/{arch}",
                    "-version", version, *flags, "-o", out], cwd=DESKTOP, env=env, check=True)
    return Path(out) / f"{goos}-{arch}"


def darwin_app(arch, version, stamps):
    # Include notices in the app before MyGo seals its resources ad hoc.
    resources = DESKTOP / "resources"
    resources.mkdir()
    try:
        for name in NOTICES:
            shutil.copyfile(STAGE / name, resources / name)
        with tempfile.TemporaryDirectory(dir=STAGE) as out:
            built = package("darwin", arch, version, stamps, out, "-sign", "-", "-skip-dmg", "-skip-notarize")
            app = STAGE / "PiG Roam.app"
            (built / app.name).rename(app)
    finally:
        shutil.rmtree(resources)


def windows_app(arch, version, stamps):
    with tempfile.TemporaryDirectory(dir=STAGE) as out:
        # CLI invocations go through pig-roam-cli.exe (via bin/pig-roam.cmd), so the desktop binary is a pure GUI app with no console window.
        built = package("windows", arch, version, f"-H=windowsgui {stamps}", out, "-skip-installer")
        exe = built / "PiG Roam.exe"
        if "VS_VERSION_INFO".encode("utf-16-le") not in exe.read_bytes():
            raise SystemExit("The Windows app has no version information")
        exe.rename(STAGE / "pig-roam.exe")


def linux_app(arch, version, stamps):
    with tempfile.TemporaryDirectory(dir=STAGE) as out:
        built = package("linux", arch, version, stamps, out)
        # Icon themes hold sizes up to 512.
        for source, name in (("pig-roam", "pig-roam"), ("pig-roam.desktop", "pig-roam.desktop"),
                             ("pig-roam-512x512.png", "pig-roam.png")):
            (built / source).rename(STAGE / name)


def build(goos, arch, version, sha):
    STAGE.mkdir()
    os.environ.update(GOWORK="off", CGO_ENABLED="0")
    env = dict(os.environ, GOOS=goos, GOARCH=arch)
    stamps = f"-X {SERVER}.Version={version} -X {SERVER}.Build={sha}"
    flags = ["-trimpath", "-ldflags", f"-s -w {stamps}"]
    ext = ".exe" if goos == "windows" else ""
    cli = STAGE / ("pig-roam-cli" + ext)
    go = ANDROID if goos == "android" else ["go"]
    subprocess.run([*go, "build", *flags, "-o", cli, "./cmd/pig-roam"], env=env, check=True)
    if goos == "android":
        subprocess.run([*ANDROID, "check", cli], check=True)
    modules = dependencies(go, "./cmd/pig-roam", ".", env)
    if goos != "android":
        modules.update(dependencies(["go"], ".", DESKTOP, env))
    stage_notices(modules)
    if goos == "darwin":
        # A standalone Mach-O should not carry the app bundle's resource seal.
        subprocess.run(["go", "build", *flags, "-o", STAGE / "pig-roam", "."],
                       cwd=DESKTOP, env=env, check=True)
        darwin_app(arch, version, stamps)
    elif goos == "windows":
        windows_app(arch, version, stamps)
    elif goos == "linux":
        linux_app(arch, version, stamps)


def installer(version):
    root = Path(os.environ["RUNNER_TEMP"]) / "nsis/nsis-3.13"
    nsis = root / "Bin/makensis.exe"
    if not nsis.is_file():
        nsis = root / "makensis.exe"
    if not nsis.is_file():
        raise SystemExit("Verified NSIS archive did not contain makensis.exe")
    Path("installer").mkdir(exist_ok=True)
    prefix = "/" if os.name == "nt" else "-"
    subprocess.run([nsis, f"{prefix}NOCD", f"{prefix}DVERSION={version}",
                    "automation/release/installer.nsi"], check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("build", "installer"))
    parser.add_argument("goos", choices=("linux", "darwin", "windows", "android"))
    parser.add_argument("goarch", choices=("amd64", "arm64"))
    parser.add_argument("version")
    parser.add_argument("sha")
    args = parser.parse_args()
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?", args.version):
        parser.error("expected a release version without the v prefix")
    if not re.fullmatch(r"[0-9a-fA-F]{7,64}", args.sha):
        parser.error("expected a commit SHA")
    if args.action == "installer":
        if args.goos != "windows":
            parser.error("the installer requires a staged Windows build")
        installer(args.version)
    else:
        if args.goos == "android" and args.goarch != "arm64":
            parser.error("Termux requires android/arm64")
        build(args.goos, args.goarch, args.version, args.sha)


if __name__ == "__main__":
    main()
