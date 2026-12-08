#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Gate: verify test files, test helpers, oracles, and fixtures did not change between red_commit and head.

Exits non-zero when any locked path changed between `red_commit` and `head`:
  - `*_test.go`
  - anything under `testdata/`, `test/`, `*/oracle/`, `fixtures/`, `fixture/`,
    or `internal/testenv/`
  - `*.golden`, `*.snap`, or `*fixture*` (non-markdown)
  - any path, directory, or glob listed in the optional `--order <path>` JSON
    work order's `targets.locked_paths` and/or top-level `locked_paths` (unioned)

Fails closed on empty range (`red_commit == head`), non-ancestor `red_commit`,
duplicate JSON keys, or missing/invalid inputs. Prints one changed path per line.
"""
from __future__ import annotations

import argparse
import json
import os
import posixpath
import re
import subprocess
import sys
from pathlib import Path
from typing import Any

LOCKED_DIR_SEGMENTS = {"testdata", "fixtures", "fixture", "oracle"}
_GIT_DIFF_SAFE_FLAGS = ("--no-ext-diff", "--no-textconv", "--text")


class TestLockError(RuntimeError):
    """Raised when inputs or git revisions are missing or invalid."""


def _git_env() -> dict[str, str]:
    env = os.environ.copy()
    env["GIT_NO_REPLACE_OBJECTS"] = "1"
    return env


def _run_git(repo_root: Path, args: list[str]) -> str:
    proc = subprocess.run(
        ["git", "-c", "core.quotePath=false", "-C", str(repo_root), *args],
        text=True,
        encoding="utf-8",
        errors="replace",
        capture_output=True,
        env=_git_env(),
        check=False,
    )
    if proc.returncode != 0:
        msg = proc.stderr.strip() or proc.stdout.strip() or f"exit status {proc.returncode}"
        raise TestLockError(f"git {' '.join(args)} failed: {msg}")
    return proc.stdout


def _is_ancestor(repo_root: Path, ancestor: str, descendant: str) -> bool:
    proc = subprocess.run(
        ["git", "-C", str(repo_root), "merge-base", "--is-ancestor", ancestor, descendant],
        text=True,
        capture_output=True,
        env=_git_env(),
        check=False,
    )
    return proc.returncode == 0


def _normalize_rel_path(path: str) -> str:
    """Normalize a repo-relative path: collapse // and /./, strip leading ./ and trailing /."""
    raw = path.strip()
    if not raw:
        return ""
    norm = posixpath.normpath(raw)
    if norm == ".":
        return ""
    while norm.startswith("./"):
        norm = norm[2:]
    return norm.rstrip("/")


def _glob_to_regex(pattern: str) -> re.Pattern[str]:
    """Convert a path glob to regex where `*` and `?` do NOT cross `/`."""
    out: list[str] = ["^"]
    i = 0
    n = len(pattern)
    while i < n:
        ch = pattern[i]
        if ch == "*":
            if i + 1 < n and pattern[i + 1] == "*":
                if i + 2 < n and pattern[i + 2] == "/":
                    out.append("(?:.*/)?")
                    i += 3
                else:
                    out.append(".*")
                    i += 2
            else:
                out.append("[^/]*")
                i += 1
        elif ch == "?":
            out.append("[^/]")
            i += 1
        elif ch == "[":
            j = i + 1
            if j < n and pattern[j] in ("!", "^"):
                j += 1
            if j < n and pattern[j] == "]":
                j += 1
            while j < n and pattern[j] != "]":
                j += 1
            if j >= n:
                out.append(re.escape(ch))
                i += 1
            else:
                stuff = pattern[i + 1 : j].replace("\\", "\\\\")
                if stuff.startswith("!"):
                    stuff = "^" + stuff[1:]
                out.append(f"[{stuff}]")
                i = j + 1
        else:
            out.append(re.escape(ch))
            i += 1
    out.append("$")
    return re.compile("".join(out))


def _matches_rule(file_path: str, rule: str) -> bool:
    norm_file = _normalize_rel_path(file_path)
    norm_rule = _normalize_rel_path(rule)
    if not norm_file or not norm_rule:
        return False
    if any(ch in norm_rule for ch in "*?["):
        return _glob_to_regex(norm_rule).match(norm_file) is not None
    # Match exact file path OR any file under directory `norm_rule/...`
    # (so `shared`, `shared/`, `shared//`, `expected/./sub` all match files beneath them).
    return norm_file == norm_rule or norm_file.startswith(norm_rule + "/")


def _reject_duplicate_json_keys(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    obj: dict[str, Any] = {}
    for key, val in pairs:
        if key in obj:
            raise TestLockError(f"duplicate JSON key in work order: {key!r}")
        obj[key] = val
    return obj


def _validate_locked_list(raw: Any, field_name: str) -> list[str]:
    if raw is None:
        return []
    if not isinstance(raw, list):
        raise TestLockError(f"{field_name} must be a list")
    out: list[str] = []
    for idx, item in enumerate(raw):
        if not isinstance(item, str) or not item.strip():
            raise TestLockError(
                f"{field_name}[{idx}] must be a non-empty string, got {type(item).__name__}: {item!r}"
            )
        norm = _normalize_rel_path(item)
        if not norm:
            raise TestLockError(f"{field_name}[{idx}] normalizes to empty path: {item!r}")
        out.append(norm)
    return out


def load_order_locked_paths(order_path: Path) -> list[str]:
    if not order_path.is_file():
        raise TestLockError(f"work order file not found: {order_path}")
    try:
        raw_text = order_path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as exc:
        raise TestLockError(f"failed to read work order JSON {order_path}: {exc}") from exc
    try:
        data: Any = json.loads(raw_text, object_pairs_hook=_reject_duplicate_json_keys)
    except json.JSONDecodeError as exc:
        raise TestLockError(f"failed to parse work order JSON {order_path}: {exc}") from exc
    if not isinstance(data, dict):
        raise TestLockError(f"work order JSON must be an object: {order_path}")

    targets = data.get("targets")
    from_targets: list[str] = []
    if targets is not None:
        if not isinstance(targets, dict):
            raise TestLockError("targets must be an object")
        from_targets = _validate_locked_list(targets.get("locked_paths"), "targets.locked_paths")
    from_top = _validate_locked_list(data.get("locked_paths"), "locked_paths")

    # Union targets.locked_paths and top-level locked_paths so an empty list in one
    # never silently shadows a non-empty list in the other.
    out: list[str] = []
    seen: set[str] = set()
    for item in [*from_targets, *from_top]:
        if item not in seen:
            seen.add(item)
            out.append(item)
    return out


def is_locked_test_path(path: str, extra_locked: list[str] | None = None) -> bool:
    """Return True if path is a locked test file, test helper, oracle, or fixture."""
    norm = _normalize_rel_path(path)
    if not norm:
        return False
    if extra_locked and any(_matches_rule(norm, rule) for rule in extra_locked):
        return True

    p = Path(norm)
    parts_lower = [part.lower() for part in p.parts]
    dir_parts_lower = parts_lower[:-1]
    lower_name = parts_lower[-1]

    if lower_name.endswith("_test.go"):
        return True
    if any(part in LOCKED_DIR_SEGMENTS for part in dir_parts_lower):
        return True
    # Anything under top-level `test/` or any nested `/test/` directory.
    if "test" in dir_parts_lower:
        return True
    # Anything under `internal/testenv/`.
    if len(dir_parts_lower) >= 2 and dir_parts_lower[0] == "internal" and dir_parts_lower[1] == "testenv":
        return True
    if lower_name.endswith((".golden", ".snap")):
        return True
    if "fixture" in lower_name and not lower_name.endswith(".md"):
        return True
    return False


def _parse_name_status_z(output: str) -> list[tuple[str, str, str | None]]:
    tokens = output.split("\0")
    entries: list[tuple[str, str, str | None]] = []
    i = 0
    n = len(tokens)
    while i < n:
        status = tokens[i]
        if not status:
            i += 1
            continue
        i += 1
        if status.startswith(("R", "C")):
            if i + 1 < n:
                entries.append((status, tokens[i], tokens[i + 1]))
                i += 2
        else:
            if i < n:
                entries.append((status, tokens[i], None))
                i += 1
    return entries


def check_test_lock(
    repo_root: Path,
    red_commit: str,
    head: str,
    *,
    extra_locked: list[str] | None = None,
) -> list[str]:
    """Return sorted list of locked test/fixture paths modified between red_commit and head."""
    if not red_commit or not red_commit.strip():
        raise TestLockError("red_commit must be non-empty")
    if not head or not head.strip():
        raise TestLockError("head must be non-empty")

    red_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{red_commit}^{{commit}}"]).strip()
    head_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{head}^{{commit}}"]).strip()

    if red_sha == head_sha:
        raise TestLockError(
            f"empty range: red_commit {red_commit} and head {head} resolve to the same commit {red_sha}"
        )
    if not _is_ancestor(repo_root, red_sha, head_sha):
        raise TestLockError(
            f"red_commit {red_commit} ({red_sha[:12]}) is not an ancestor of head {head} ({head_sha[:12]})"
        )

    # Check both old and new paths for renames/copies (-M with --name-status -z)
    # so renaming a locked test file out of *_test.go or out of testdata/ is caught,
    # and non-ASCII paths are never C-quoted.
    ns_out = _run_git(
        repo_root,
        ["diff", *_GIT_DIFF_SAFE_FLAGS, "--name-status", "-z", "-M", f"{red_sha}..{head_sha}"],
    )
    entries = _parse_name_status_z(ns_out)
    if not entries:
        raise TestLockError(f"empty diff between {red_sha[:12]} and {head_sha[:12]}")

    changed: set[str] = set()
    for status, p1, p2 in entries:
        if status.startswith(("R", "C")) and p2 is not None:
            if is_locked_test_path(p1, extra_locked) or is_locked_test_path(p2, extra_locked):
                changed.add(f"{p1} -> {p2}")
        else:
            if is_locked_test_path(p1, extra_locked):
                changed.add(p1)

    return sorted(changed)


def parse_args(argv: list[str]) -> argparse.Namespace:
    ap = argparse.ArgumentParser(
        description="Fail if any locked test, testdata, test/, oracle/, testenv/, or fixture file changed between red_commit and head."
    )
    ap.add_argument("red_commit", help="Commit SHA/ref of the red (failing tests) commit.")
    ap.add_argument("head", help="Commit SHA/ref of the green (candidate) head commit.")
    ap.add_argument(
        "--repo",
        default=".",
        help="Path to the git repository root (default: current directory).",
    )
    ap.add_argument(
        "--order",
        "--work-order",
        dest="order",
        default=None,
        help="Optional JSON work order path whose locked_paths are also locked.",
    )
    return ap.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    ns = parse_args(sys.argv[1:] if argv is None else argv)
    try:
        repo_root = Path(ns.repo).expanduser().resolve()
        if not repo_root.is_dir():
            raise TestLockError(f"repo directory does not exist: {repo_root}")
        extra_locked: list[str] = []
        if ns.order:
            extra_locked = load_order_locked_paths(Path(ns.order).expanduser())
        changed = check_test_lock(repo_root, ns.red_commit, ns.head, extra_locked=extra_locked)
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
