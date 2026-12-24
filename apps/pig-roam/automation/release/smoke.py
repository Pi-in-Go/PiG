#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Check both native PiG Roam executables from a release archive."""

import argparse
import http.client
import json
import os
from pathlib import Path
import platform
import re
import shutil
import stat
import subprocess
import sys
import tarfile
import tempfile
import time
import zipfile


GOOS = {"darwin": "darwin", "linux": "linux", "win32": "windows"}[sys.platform]
MACHINE = platform.machine().lower()
GOARCH = {"x86_64": "amd64", "aarch64": "arm64"}.get(MACHINE, MACHINE)
BINARIES = ("pig-roam.exe", "pig-roam-cli.exe") if GOOS == "windows" else ("pig-roam", "pig-roam-cli")


def extract(archive: Path, version: str, dest: Path) -> None:
    root = f"pig-roam-{version}-{GOOS}-{GOARCH}"
    required = {*BINARIES, "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.md"}
    if GOOS == "windows":
        required.add("PiGRoamSetup.exe")
    if GOOS == "linux":
        required |= {"pig-roam.desktop", "pig-roam.png"}
    if GOOS == "darwin":
        required.add("PiG Roam.app/Contents/Info.plist")
    files = set()
    app_executable = False
    # Never use an archive-supplied path as a destination. Copy only the two
    # expected regular files into a new directory; reject links anywhere.
    is_zip = archive.suffix == ".zip"
    with (zipfile.ZipFile(archive) if is_zip else tarfile.open(archive, "r|gz")) as package:
        entries = package.infolist() if is_zip else package
        open_member = package.open if is_zip else package.extractfile
        for entry in entries:
            if is_zip:
                name, size, mode = entry.orig_filename, entry.file_size, entry.external_attr >> 16
                directory = entry.is_dir()
                if stat.S_IFMT(mode) not in (0, stat.S_IFDIR if directory else stat.S_IFREG):
                    raise SystemExit("Unexpected ZIP member type")
            else:
                name, size, mode = entry.name, entry.size, entry.mode
                directory = entry.isdir()
                if not directory and not entry.isfile():
                    raise SystemExit("Unexpected tar member type")
            parts = name.removesuffix("/").split("/")
            if parts[0] != root or any(p in ("", ".", "..") for p in parts) or re.search(r"[\\:\x00]", name):
                raise SystemExit(f"Unsafe archive path or unexpected package root (expected {root})")
            if directory:
                continue
            relative = "/".join(parts[1:])
            if not relative or relative in files:
                raise SystemExit("Expected unique regular files under the package root")
            files.add(relative)
            if relative in required and not size:
                raise SystemExit(f"Empty archive file: {relative}")
            if relative.startswith("PiG Roam.app/Contents/MacOS/") and size and mode & stat.S_IXUSR:
                app_executable = True
            if relative not in BINARIES:
                continue
            if GOOS != "windows" and not mode & stat.S_IXUSR:
                raise SystemExit(f"Missing executable bit on {relative}")
            target = dest / relative
            with open_member(entry) as source, target.open("xb") as out:
                shutil.copyfileobj(source, out)
            target.chmod(0o700)
    if missing := required - files:
        raise SystemExit(f"Missing archive files: {', '.join(sorted(missing))}")
    if GOOS == "darwin" and not app_executable:
        raise SystemExit("Missing PiG Roam.app executable")


def wait_for_port(server: subprocess.Popen, metadata: Path) -> int:
    # instance.json is replaced atomically once the listener has a port.
    # Neither this file nor the server's startup log is safe to print (owner link).
    deadline = time.monotonic() + 60
    while time.monotonic() < deadline:
        if server.poll() is not None:
            raise SystemExit(f"Server exited during startup (status {server.returncode})")
        try:
            instance = json.loads(metadata.read_bytes())
        except FileNotFoundError:
            instance = None
        if instance and instance.get("url"):
            match = re.fullmatch(r"http://127\.0\.0\.1:([1-9][0-9]{0,4})", instance["url"])
            if instance.get("pid") != server.pid or not match or int(match[1]) > 65535:
                raise SystemExit("Invalid server PID or loopback URL")
            return int(match[1])
        time.sleep(0.1)
    raise SystemExit("Timed out waiting for the isolated server")


def request(port: int, method: str, path: str) -> dict:
    # Direct connection only: no environment proxies or redirect following.
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=15)
    try:
        headers = {"Origin": f"http://127.0.0.1:{port}", "Content-Type": "application/json"}
        conn.request(method, path, body=b"{}" if method == "POST" else None, headers=headers)
        response = conn.getresponse()
        if response.status != 200:
            raise SystemExit(f"{method} {path} returned HTTP {response.status}")
        return json.load(response)
    finally:
        conn.close()


def smoke(binary: Path, root: Path, version: str, commit: str) -> None:
    home, workspace = root / "home", root / "work"
    home.mkdir(parents=True)
    workspace.mkdir()
    # Allow-list the environment rather than inheriting runner credentials,
    # provider settings, or the user's PiG Roam and harness directories.
    env = {
        "HOME": str(home), "USERPROFILE": str(home), "PIG_ROAM_ISOLATED_ROOT": str(root),
        "APPDATA": str(home / "Roaming"), "LOCALAPPDATA": str(home / "Local"),
        "TMPDIR": str(root), "TEMP": str(root), "TMP": str(root), "PATH": os.defpath,
    }
    if GOOS == "windows":
        env["SystemRoot"] = os.environ["SystemRoot"]
        env["PATH"] = str(Path(env["SystemRoot"]) / "System32")
    options = dict(cwd=workspace, env=env, stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def run(*args: str) -> bytes:
        return subprocess.run([binary, *args], **options, stdout=subprocess.PIPE, timeout=30, check=True).stdout

    if run("--version").strip() != f"pig-roam {version}".encode():
        raise SystemExit(f"{binary.name}: incorrect --version output")
    if not run("eat", "--help").startswith(b"Usage: pig-roam eat "):
        raise SystemExit(f"{binary.name}: missing eat usage")

    data = root / "data"
    command = [binary, "server", "--isolated-root", root, "--dir", data, "--host", "127.0.0.1", "--port", "0"]
    with subprocess.Popen(command, **options, stdout=subprocess.DEVNULL) as server:
        try:
            port = wait_for_port(server, data / "instance.json")
            health = request(port, "GET", "/api/health")
            stopped = request(port, "POST", "/api/runtime/stop")
            if stopped.get("ok") is not True or stopped.get("stopping") is not True or server.wait(timeout=20) != 0:
                raise SystemExit(f"{binary.name}: server did not stop cleanly")
            if health.get("ok") is not True or health.get("durableActive") is not True:
                raise SystemExit(f"{binary.name}: unhealthy server or inactive Durable storage")
            if health.get("version") != version or health.get("build") != commit:
                raise SystemExit(f"{binary.name}: incorrect server version or build SHA")
        finally:
            if server.poll() is None:
                server.kill()
    print(f"{binary.name}: version, eat help, isolated health and shutdown passed")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("version")
    parser.add_argument("commit")
    args = parser.parse_args()
    # macOS runner TMPDIR can exceed the Unix socket path limit by itself.
    with tempfile.TemporaryDirectory(prefix="pig-roam-smoke-", dir=None if GOOS == "windows" else "/tmp") as tmp:
        dest = Path(tmp).resolve()
        extract(args.archive, args.version, dest)
        for binary in BINARIES:
            smoke(dest / binary, dest / f"{binary}-state", args.version, args.commit)


if __name__ == "__main__":
    main()
