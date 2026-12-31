# SPDX-License-Identifier: MIT
"""Resolve the pinned MyGo CLI toolchain from cmd/pig-roam-desktop/go.mod."""

import json
import os
from pathlib import Path
import re
import subprocess


MYGO_MODULE = "github.com/egoist/mygo"
MYGO_CLI_PACKAGE = "github.com/egoist/mygo/cmd/mygo"
DEFAULT_DESKTOP_GO_MOD = Path(__file__).resolve().parents[2] / "cmd/pig-roam-desktop/go.mod"

_VERSION_RE = re.compile(
    r"^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$"
)


def _inspect_go_mod(path: Path) -> dict:
    if not path.is_file():
        raise SystemExit(f"Could not read desktop go.mod at {path}")

    env = dict(os.environ, GOWORK="off")
    try:
        proc = subprocess.run(
            ["go", "mod", "edit", "-json", str(path)],
            capture_output=True,
            text=True,
            encoding="utf-8",
            env=env,
            check=False,
        )
    except OSError as exc:
        raise SystemExit(f"Could not run go mod edit -json for {path}: {exc}") from exc

    if proc.returncode != 0:
        detail = (proc.stderr or proc.stdout).strip()
        raise SystemExit(f"Could not parse {path} with go mod edit -json: {detail}")

    try:
        data = json.loads(proc.stdout)
    except json.JSONDecodeError as exc:
        raise SystemExit(f"Invalid JSON from go mod edit -json for {path}: {exc}") from exc

    if not isinstance(data, dict):
        raise SystemExit(f"Unexpected JSON structure from go mod edit -json for {path}")
    return data


def read_mygo_version(go_mod: Path | str = DEFAULT_DESKTOP_GO_MOD) -> str:
    """Return the exact pinned github.com/egoist/mygo version from go.mod."""
    path = Path(go_mod).resolve()
    data = _inspect_go_mod(path)

    for entry in data.get("Replace") or ():
        if isinstance(entry, dict) and (entry.get("Old") or {}).get("Path") == MYGO_MODULE:
            raise SystemExit(f"Unsupported replace directive for {MYGO_MODULE} in {path}")

    matches = [
        entry
        for entry in (data.get("Require") or ())
        if isinstance(entry, dict) and entry.get("Path") == MYGO_MODULE
    ]
    if not matches:
        raise SystemExit(f"Missing require for {MYGO_MODULE} in {path}")
    if len(matches) > 1:
        versions = [entry.get("Version") for entry in matches]
        raise SystemExit(
            f"Expected a single require for {MYGO_MODULE} in {path}, found {len(matches)}: {versions}"
        )

    entry = matches[0]
    if entry.get("Indirect"):
        raise SystemExit(
            f"Expected direct require for {MYGO_MODULE} in {path}, found indirect"
        )

    version = entry.get("Version")
    if not isinstance(version, str) or version == "v0.0.0" or not _VERSION_RE.fullmatch(version):
        raise SystemExit(
            f"Unexpected {MYGO_MODULE} version pin {version!r} in {path}"
        )
    return version


def resolve_mygo_cli(go_mod: Path | str = DEFAULT_DESKTOP_GO_MOD) -> str:
    """Return the pinned `go run` package spec for the MyGo CLI."""
    return f"{MYGO_CLI_PACKAGE}@{read_mygo_version(go_mod)}"
