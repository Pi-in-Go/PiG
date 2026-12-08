#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Gate: verify test files and fixtures did not change between red_commit and head.

Exits non-zero when any `*_test.go` file, `testdata/` file, or fixture path changed
between `red_commit` and `head`. Prints one changed path per line. Fails closed on
missing or invalid input.
"""
from __future__ import annotations

import argparse
import subprocess
import sys
from pathlib import Path

FIXTURE_DIRS = {"testdata", "fixtures", "fixture"}


class TestLockError(RuntimeError):
    """Raised when inputs or git revisions are missing or invalid."""


def _run_git(repo_root: Path, args: list[str]) -> str:
    proc = subprocess.run(
        ["git", "-C", str(repo_root), *args],
        text=True,
        capture_output=True,
        check=False,
    )
    if proc.returncode != 0:
        msg = proc.stderr.strip() or proc.stdout.strip() or f"exit status {proc.returncode}"
        raise TestLockError(f"git {' '.join(args)} failed: {msg}")
    return proc.stdout


def is_locked_test_path(path: str) -> bool:
    """Return True if path is a Go test file, testdata file, or test fixture."""
    norm = path.lstrip("./")
    if not norm:
        return False
    p = Path(norm)
    name = p.name
    lower_name = name.lower()
    if lower_name.endswith("_test.go"):
        return True
    if any(part.lower() in FIXTURE_DIRS for part in p.parts[:-1]):
        return True
    if lower_name.endswith((".golden", ".snap")):
        return True
    if "fixture" in lower_name and not lower_name.endswith(".md"):
        return True
    return False


def check_test_lock(repo_root: Path, red_commit: str, head: str) -> list[str]:
    """Return sorted list of locked test/fixture paths modified between red_commit and head."""
    if not red_commit or not red_commit.strip():
        raise TestLockError("red_commit must be non-empty")
    if not head or not head.strip():
        raise TestLockError("head must be non-empty")

    red_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{red_commit}^{{commit}}"]).strip()
    head_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{head}^{{commit}}"]).strip()

    # Check both old and new paths for renames (-M with --name-status) so renaming a
    # locked test file out of *_test.go or out of testdata/ is also caught.
    ns_out = _run_git(repo_root, ["diff", "--name-status", "-M", f"{red_sha}..{head_sha}"])
    changed: set[str] = set()
    for line in ns_out.splitlines():
        if not line.strip():
            continue
        parts = line.split("\t")
        code = parts[0]
        paths = parts[1:]
        if code.startswith(("R", "C")) and len(paths) >= 2:
            old_p, new_p = paths[0], paths[1]
            if is_locked_test_path(old_p) or is_locked_test_path(new_p):
                changed.add(f"{old_p} -> {new_p}")
        elif paths:
            p = paths[0]
            if is_locked_test_path(p):
                changed.add(p)

    return sorted(changed)


def parse_args(argv: list[str]) -> argparse.Namespace:
    ap = argparse.ArgumentParser(
        description="Fail if any *_test.go, testdata/, or fixture file changed between red_commit and head."
    )
    ap.add_argument("red_commit", help="Commit SHA/ref of the red (failing tests) commit.")
    ap.add_argument("head", help="Commit SHA/ref of the green (candidate) head commit.")
    ap.add_argument(
        "--repo",
        default=".",
        help="Path to the git repository root (default: current directory).",
    )
    return ap.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    ns = parse_args(sys.argv[1:] if argv is None else argv)
    try:
        repo_root = Path(ns.repo).expanduser().resolve()
        if not repo_root.is_dir():
            raise TestLockError(f"repo directory does not exist: {repo_root}")
        changed = check_test_lock(repo_root, ns.red_commit, ns.head)
    except TestLockError as exc:
        print(f"test_lock: error: {exc}", file=sys.stderr)
        return 2

    if changed:
        for path in changed:
            print(path)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
