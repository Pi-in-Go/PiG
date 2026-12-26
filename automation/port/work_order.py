#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Build a deterministic JSON port-factory work order from an upstream commit range, commit list, or mirror trees.

Computes (rather than asking a model to discover):
  - the NET upstream diff of the ticket group (applying listed commits cleanly when
    interleaved commits exist on the same files, and recording interleaved_commits),
  - changed upstream source files with PORT_MAP status, validated Go targets (resolving
    bare filenames against row directories or reporting unresolved_targets), async marks,
    and public export marks (including inside exported declarations and deleted files),
  - changed upstream test files (with hashes and mapped Go test files),
  - direct caller packages of the Go targets via `go list -e`,
  - forbidden paths (integrator-only shared ledgers) and locked_paths,
  - lint-baseline hits in scope, OS CI tiers, SDK parity requirements,
  - exact red/green test and gate commands (including `make interface-go-drift`).

Fails closed on missing/invalid inputs, empty diffs, or empty owned targets.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Any

# Default in-scope upstream package roots when test/parity/upstreampackages/packages.json
# is absent (e.g. minimal fixture repos in unit tests).
DEFAULT_IN_SCOPE_DIRS = [
    "packages/agent",
    "packages/ai",
    "packages/chord",
    "packages/codemode",
    "packages/coding-agent",
    "packages/durable",
    "packages/env",
    "packages/evals",
    "packages/mcp",
    "packages/schema",
    "packages/telemetry",
    "packages/tui",
]

# Shared integrator-only ledgers and generated files that workers must never edit.
FORBIDDEN_PATHS = [
    ".upstream/pin",
    "docs/parity/PORT_MAP.md",
    "docs/parity/DIVERGENCES.md",
    "docs/parity/DIVERGENCE-IDS.txt",
    "docs/parity/KNOWN-GAPS-0.3.x.md",
    "test/parity/upstream-sync/",
    "test/parity/interfaces/",
    "test/parity/generated/",
    "test/parity/ledgers/",
    "test/parity/families.toml",
    "test/parity/known-gaps.toml",
    "automation/ci/portlint/baseline.toml",
    "automation/ci/perflint/baseline/baseline.toml",
    "automation/ci/divguard/baseline.toml",
    "automation/ci/allocbase/baseline/baseline.toml",
    "automation/ci/anytrap/baseline.toml",
]

BASELINE_FILES = [
    ("portlint", "automation/ci/portlint/baseline.toml"),
    ("perflint", "automation/ci/perflint/baseline/baseline.toml"),
    ("divguard", "automation/ci/divguard/baseline.toml"),
    ("allocbase", "automation/ci/allocbase/baseline/baseline.toml"),
    ("anytrap", "automation/ci/anytrap/baseline.toml"),
]

ASYNC_RE = re.compile(r"\b(?:async|await|Promise|AbortSignal|setTimeout|setInterval|queueMicrotask)\b")
EXPORT_RE = re.compile(
    r"^\s*export\s+(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?"
    r"(?:async\s+)?(?:function|class|interface|type|const|let|var|enum|\{|\*)"
)
GO_PATH_RE = re.compile(r"[A-Za-z0-9_./*-]+\.go(?::\d+)?")
TICKET_RE = re.compile(r"\b(ERNDL-\d+)\b|(?<![A-Za-z0-9_])(#\d+)\b")
SDK_TARGETS_ALL = ["sdk", "sdk-ts", "sdk-py", "sdk-rs", "sdk-lisp"]
_HUNK_RE = re.compile(r"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)")
EMPTY_TREE_SHA = "4b825dc642cb6eb9a060e54bf8d69288f00904eb"


class WorkOrderError(RuntimeError):
    """Raised when work-order inputs or git/repo state are invalid."""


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


def _matches_glob(path: str, pattern: str) -> bool:
    if any(ch in pattern for ch in "*?["):
        return _glob_to_regex(pattern).match(path) is not None
    return path == pattern


_GIT_DIFF_SAFE_FLAGS = ("--no-ext-diff", "--no-textconv", "--text")


def _git_env(base_env: dict[str, str] | None = None) -> dict[str, str]:
    env = (base_env if base_env is not None else os.environ).copy()
    env["GIT_NO_REPLACE_OBJECTS"] = "1"
    return env

def _run(
    cmd: list[str],
    *,
    cwd: Path | None = None,
    env: dict[str, str] | None = None,
    input_text: str | None = None,
    check: bool = True,
) -> subprocess.CompletedProcess[str]:
    try:
        proc = subprocess.run(
            cmd,
            cwd=str(cwd) if cwd is not None else None,
            env=_git_env(env) if cmd and cmd[0] == "git" else env,
            input=input_text,
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=False,
        )
    except FileNotFoundError as exc:
        tool = cmd[0] if cmd else "<unknown>"
        raise WorkOrderError(
            f"required tool {tool!r} not found on PATH; cannot run {' '.join(cmd)}"
        ) from exc
    if check and proc.returncode != 0:
        msg = proc.stderr.strip() or proc.stdout.strip() or f"exit status {proc.returncode}"
        raise WorkOrderError(f"command failed ({' '.join(cmd)}): {msg}")
    return proc


def _git_cmd_for_upstream(upstream_repo: Path, args: list[str]) -> list[str]:
    if (upstream_repo / ".git").exists():
        return ["git", "-c", "core.quotePath=false", "-C", str(upstream_repo), *args]
    return ["git", "-c", "core.quotePath=false", f"--git-dir={upstream_repo}", *args]


def _git_upstream(upstream_repo: Path, args: list[str]) -> str:
    return _run(_git_cmd_for_upstream(upstream_repo, args)).stdout


def _git_repo(repo_root: Path, args: list[str]) -> str:
    return _run(["git", "-c", "core.quotePath=false", "-C", str(repo_root), *args]).stdout


def _is_git_repo_dir(cand: Path) -> bool:
    return (cand / ".git").exists() or ((cand / "HEAD").is_file() and (cand / "objects").is_dir())


def _is_extracted_mirror_dir(cand: Path) -> bool:
    return cand.is_dir() and not _is_git_repo_dir(cand) and (cand / "packages").is_dir()


def resolve_upstream_repo(repo_root: Path, explicit: str | None) -> Path:
    """Resolve the upstream git repository path without hard-coding machine-specific caches.

    If `.upstream/current` is an extracted mirror directory (not a git repo), raises a
    clear error explaining that `--range`/`--commits` require a git repo (`--upstream-repo`
    or `PIG_UPSTREAM_REPO`), while `--upstream-base-tree` / `--upstream-head-tree` can diff
    extracted mirrors directly.
    """
    candidates: list[Path] = []
    if explicit:
        candidates.append(Path(explicit).expanduser())
    else:
        env_val = os.environ.get("PIG_UPSTREAM_REPO")
        if env_val:
            candidates.append(Path(env_val).expanduser())
        candidates.extend([
            repo_root / ".upstream" / "current",
            repo_root / ".upstream" / "repo.git",
            repo_root / ".upstream",
        ])

    extracted_mirrors: list[Path] = []
    for cand in candidates:
        if not cand.exists():
            continue
        if _is_git_repo_dir(cand):
            return cand.resolve()
        if _is_extracted_mirror_dir(cand):
            extracted_mirrors.append(cand.resolve())

    if extracted_mirrors:
        mirror_str = str(extracted_mirrors[0])
        raise WorkOrderError(
            f"found extracted upstream mirror at {mirror_str} (not a git repository); "
            f"--range/--commits require a git repository via --upstream-repo <path> or PIG_UPSTREAM_REPO, "
            f"or use --upstream-base-tree <old-dir> [--upstream-head-tree <new-dir>] to diff extracted mirrors"
        )

    tried = ", ".join(str(c) for c in candidates)
    raise WorkOrderError(
        f"upstream git repository not found (tried: {tried}); pass --upstream-repo <path> "
        f"or set PIG_UPSTREAM_REPO"
    )


def resolve_upstream_mirror_tree(repo_root: Path, explicit: str | None) -> Path:
    """Resolve an extracted upstream mirror directory (defaults to `.upstream/current`)."""
    cand = Path(explicit).expanduser() if explicit else (repo_root / ".upstream" / "current")
    if not cand.is_dir():
        raise WorkOrderError(f"upstream mirror directory not found: {cand}")
    return cand.resolve()


def load_in_scope_dirs(repo_root: Path) -> list[str]:
    pkg_json = repo_root / "test" / "parity" / "upstreampackages" / "packages.json"
    if pkg_json.is_file():
        try:
            data = json.loads(pkg_json.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError) as exc:
            raise WorkOrderError(f"failed to parse {pkg_json}: {exc}") from exc
        if not isinstance(data, dict):
            raise WorkOrderError(f"{pkg_json} must be a JSON object")
        dirs = [p["root"] for p in data.get("packages", []) if isinstance(p, dict) and p.get("root")]
        if dirs:
            return sorted(dirs)
    return list(DEFAULT_IN_SCOPE_DIRS)


def classify_file(path: str) -> str:
    """Return 'doc', 'test', or 'src' for an upstream file path."""
    lower = path.lower()
    if lower.endswith(".md"):
        return "doc"
    if (
        lower.endswith(".test.ts")
        or lower.endswith(".test.tsx")
        or "/test/" in lower
        or "/tests/" in lower
    ):
        return "test"
    return "src"


def _list_tracked_repo_files(repo_root: Path) -> set[str]:
    """Return set of tracked repo-relative file paths (falling back to filesystem walk if not git)."""
    if (repo_root / ".git").exists():
        proc = _run(
            ["git", "-c", "core.quotePath=false", "-C", str(repo_root), "ls-files", "-z"],
            check=False,
        )
        if proc.returncode == 0:
            return {p for p in proc.stdout.split("\0") if p}
    out: set[str] = set()
    for p in repo_root.rglob("*.go"):
        if p.is_file():
            out.add(p.relative_to(repo_root).as_posix())
    return out


def _is_overly_broad_glob(pattern: str) -> bool:
    """Return True if a glob is recursive (`**`), a bare root wildcard (`*`, `*.go`),
    or a directory-wide catch-all (`dir/*`, `dir/`)."""
    if "**" in pattern:
        return True
    stripped = pattern.rstrip("/")
    if not stripped:
        return True
    if pattern.endswith("/") or stripped.endswith("/*"):
        return True
    if "/" not in stripped and any(ch in stripped for ch in "*?["):
        return True
    return False


def _is_safe_repo_rel(rel: str) -> bool:
    """Return True iff `rel` is a normalized, repo-relative path that does not escape repo root."""
    if not rel or rel.startswith("/"):
        return False
    parts = rel.split("/")
    if any(part in ("", ".", "..") for part in parts):
        return False
    return True


def _validate_and_resolve_go_targets(
    raw_targets: list[str],
    repo_root: Path,
    tracked_files: set[str],
) -> tuple[list[str], list[str]]:
    """Validate Go target tokens from PORT_MAP.md against tracked repo files.

    Returns `(resolved_targets, unresolved_targets)`.
    - Only tracked files inside `repo_root` are accepted (never untracked files or `../...`).
    - Overly broad globs (`**`, `*`, `*.go`, `dir/*`) are rejected into `unresolved_targets`.
    - A directory-qualified glob token is accepted ONLY if it matches at least one tracked file.
    - A path with a directory separator is accepted ONLY if it is in `tracked_files`.
    - A bare filename or bare glob (no `/`, e.g. `bash_group_*.go`, `default_*.go`) is
      accepted at repo root if tracked there; otherwise it is resolved ONLY when the row's
      explicit targets all live in a SINGLE directory. If the row spans multiple directories
      (ambiguous), the bare token is placed in `unresolved_targets` instead of guessing.
    """
    resolved: list[str] = []
    seen_resolved: set[str] = set()
    bare_candidates: list[str] = []
    unresolved: list[str] = []

    def _is_tracked(rel: str) -> bool:
        return _is_safe_repo_rel(rel) and rel in tracked_files

    def _add_resolved(rel: str) -> None:
        if rel not in seen_resolved:
            seen_resolved.add(rel)
            resolved.append(rel)

    # First pass: handle directory-qualified globs and explicit directory paths.
    for tok in raw_targets:
        clean = tok.strip()
        while clean.startswith("./"):
            clean = clean[2:]
        if not clean:
            continue
        if clean.startswith("/") or ".." in clean.split("/"):
            unresolved.append(clean)
            continue
        has_glob = any(ch in clean for ch in "*?[")
        if "/" not in clean:
            # Defer bare filenames AND bare globs (e.g. `bash_group_*.go`) to pass 2,
            # rejecting recursive `**` or catch-all `*` / `*.go` immediately.
            if has_glob and ("**" in clean or clean in ("*", "*.go")):
                unresolved.append(clean)
            else:
                bare_candidates.append(clean)
        elif has_glob:
            if _is_overly_broad_glob(clean):
                unresolved.append(clean)
            else:
                pat = _glob_to_regex(clean)
                if any(pat.match(f) for f in tracked_files):
                    _add_resolved(clean)
                else:
                    unresolved.append(clean)
        else:
            if _is_tracked(clean):
                _add_resolved(clean)
            else:
                unresolved.append(clean)

    # Collect distinct directories from explicitly resolved targets in this row.
    row_dirs: list[str] = []
    seen_dirs: set[str] = set()
    for r in resolved:
        parent = Path(r).parent.as_posix()
        if parent and parent != "." and parent not in seen_dirs:
            seen_dirs.add(parent)
            row_dirs.append(parent)

    single_row_dir = row_dirs[0] if len(row_dirs) == 1 else None

    # Second pass: resolve bare filenames and bare globs ONLY against a single unambiguous row dir.
    for bare in bare_candidates:
        has_glob = any(ch in bare for ch in "*?[")
        if has_glob:
            if single_row_dir is None:
                unresolved.append(bare)
                continue
            qualified = f"{single_row_dir}/{bare}"
            if _is_overly_broad_glob(qualified):
                unresolved.append(bare)
                continue
            pat = _glob_to_regex(qualified)
            if any(pat.match(f) for f in tracked_files):
                _add_resolved(qualified)
            else:
                unresolved.append(bare)
        else:
            if _is_tracked(bare):
                _add_resolved(bare)
                continue
            if single_row_dir is not None and _is_tracked(f"{single_row_dir}/{bare}"):
                _add_resolved(f"{single_row_dir}/{bare}")
            else:
                unresolved.append(bare)

    return resolved, unresolved


def parse_port_map(port_map_path: Path) -> dict[str, tuple[str, list[str]]]:
    """Parse docs/parity/PORT_MAP.md into {upstream_path: (status, [raw_go_tokens])}."""
    if not port_map_path.is_file():
        raise WorkOrderError(f"PORT_MAP.md not found: {port_map_path}")
    mapping: dict[str, tuple[str, list[str]]] = {}
    with port_map_path.open(encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if not line.startswith("|"):
                continue
            cells = [c.strip() for c in line.strip("|").split("|")]
            if len(cells) < 3:
                continue
            m = re.match(r"^`([^`]+)`$", cells[0])
            if not m:
                continue
            upstream_path = m.group(1)
            pig_cell = cells[1]
            status = cells[2]
            go_targets: list[str] = []
            seen: set[str] = set()
            for match in GO_PATH_RE.findall(pig_cell):
                clean = match.split(":", 1)[0]
                if clean not in seen:
                    seen.add(clean)
                    go_targets.append(clean)
            mapping[upstream_path] = (status, go_targets)
    return mapping


def find_ports_comment_targets(repo_root: Path, upstream_paths: list[str]) -> dict[str, list[str]]:
    """Find Go files in repo_root carrying `// Ports <upstream_path>` comments."""
    result: dict[str, list[str]] = {p: [] for p in upstream_paths}
    if not upstream_paths:
        return result
    proc = _run(
        ["git", "-c", "core.quotePath=false", "-C", str(repo_root), "grep", "-z", "-n", "// Ports "],
        check=False,
    )
    if proc.returncode not in (0, 1):
        return result
    wanted = set(upstream_paths)
    for line in proc.stdout.splitlines():
        # With `git grep -z -n`, format is `<file>\0<lineno>\0<text>`
        parts = line.split("\0", 2)
        if len(parts) < 3:
            continue
        go_file, _, text = parts
        if not go_file.endswith(".go"):
            continue
        # Extract exact path tokens following `// Ports` (do not match substrings like `a.ts` in `a.tsx`).
        m_ports = re.search(r"//\s*Ports\b(.*)$", text)
        if not m_ports:
            continue
        tokens = {tok.strip(".,;:()[]{}\"'`") for tok in m_ports.group(1).split()}
        for up in wanted:
            if up in tokens and go_file not in result[up]:
                result[up].append(go_file)
    return result


def _semver_sort_key(path: Path) -> tuple[tuple[int, ...], str]:
    m = re.search(r"v?(\d+(?:\.\d+)*)", path.name)
    if m:
        nums = tuple(int(x) for x in m.group(1).split("."))
        return (nums, path.name)
    return ((0,), path.name)


def load_test_mapping(repo_root: Path) -> dict[str, list[str]]:
    """Load the latest test/parity/interfaces/test-mapping-*.json into {upstream_test: [go_test_files]}."""
    iface_dir = repo_root / "test" / "parity" / "interfaces"
    if not iface_dir.is_dir():
        return {}
    candidates = sorted(iface_dir.glob("test-mapping-*.json"), key=_semver_sort_key)
    if not candidates:
        return {}
    latest = candidates[-1]
    try:
        data = json.loads(latest.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise WorkOrderError(f"failed to parse {latest}: {exc}") from exc
    if not isinstance(data, dict):
        raise WorkOrderError(f"{latest} must be a JSON object")
    mapping: dict[str, list[str]] = {}
    for entry in data.get("entries", []):
        if not isinstance(entry, dict):
            continue
        up_path = entry.get("path")
        if not up_path:
            continue
        files: list[str] = []
        seen: set[str] = set()
        for ev in entry.get("evidence", []):
            if not isinstance(ev, str):
                continue
            go_file = ev.split("#", 1)[0]
            if go_file.endswith(".go") and go_file not in seen:
                seen.add(go_file)
                files.append(go_file)
        if files:
            mapping[up_path] = files
    return mapping


def _parse_name_status_z(output: str) -> list[tuple[str, str, str | None]]:
    """Parse `git diff/diff-tree --name-status -z` output into [(status_code, p1, p2_or_None)]."""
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


def _is_upstream_ancestor(upstream_repo: Path, a: str, b: str) -> bool:
    return _run(
        _git_cmd_for_upstream(upstream_repo, ["merge-base", "--is-ancestor", a, b]),
        check=False,
    ).returncode == 0


def resolve_commits(
    upstream_repo: Path,
    *,
    rev_range: str | None,
    commits: list[str],
) -> tuple[list[str], str, str]:
    """Return (ordered_full_shas, base_ref, head_ref) for the net diff."""
    if bool(rev_range) == bool(commits):
        raise WorkOrderError("specify exactly one of --range or --commits")

    if rev_range:
        if ".." not in rev_range or "..." in rev_range:
            raise WorkOrderError(f"--range must be of the form <base>..<head>, got: {rev_range!r}")
        base_spec, head_spec = rev_range.split("..", 1)
        if not base_spec or not head_spec:
            raise WorkOrderError(f"invalid --range: {rev_range!r}")
        base_sha = _git_upstream(upstream_repo, ["rev-parse", "--verify", f"{base_spec}^{{commit}}"]).strip()
        head_sha = _git_upstream(upstream_repo, ["rev-parse", "--verify", f"{head_spec}^{{commit}}"]).strip()
        if base_sha == head_sha:
            raise WorkOrderError(f"empty commit range: {rev_range!r} resolves to the same commit {head_sha}")
        if not _is_upstream_ancestor(upstream_repo, base_sha, head_sha):
            raise WorkOrderError(
                f"base commit {base_spec} ({base_sha[:12]}) is not an ancestor of head {head_spec} ({head_sha[:12]})"
            )
        log_out = _git_upstream(
            upstream_repo,
            ["rev-list", "--reverse", f"{base_sha}..{head_sha}"],
        ).strip()
        shas = [s for s in log_out.splitlines() if s]
        if not shas:
            raise WorkOrderError(f"commit range {rev_range!r} resolved to 0 commits")
        return shas, base_sha, head_sha

    resolved: list[str] = []
    for c in commits:
        sha = _git_upstream(upstream_repo, ["rev-parse", "--verify", f"{c}^{{commit}}"]).strip()
        if sha not in resolved:
            resolved.append(sha)
    if not resolved:
        raise WorkOrderError("no valid commits resolved")

    if len(resolved) > 1:
        ts_out = _git_upstream(
            upstream_repo,
            ["show", "-s", "--format=%H %ct", *resolved],
        )
        ts_map: dict[str, int] = {}
        for line in ts_out.splitlines():
            parts = line.split()
            if len(parts) == 2:
                ts_map[parts[0]] = int(parts[1])

        ordered: list[str] = []
        for sha in resolved:
            placed = False
            for i, existing in enumerate(ordered):
                if _is_upstream_ancestor(upstream_repo, sha, existing):
                    ordered.insert(i, sha)
                    placed = True
                    break
                if not _is_upstream_ancestor(upstream_repo, existing, sha) and ts_map.get(sha, 0) < ts_map.get(existing, 0):
                    ordered.insert(i, sha)
                    placed = True
                    break
            if not placed:
                ordered.append(sha)
        resolved = ordered

    first_sha = resolved[0]
    last_sha = resolved[-1]
    parent_proc = _run(
        _git_cmd_for_upstream(upstream_repo, ["rev-parse", "--verify", f"{first_sha}^"]),
        check=False,
    )
    if parent_proc.returncode == 0:
        base_sha = parent_proc.stdout.strip()
    else:
        base_sha = EMPTY_TREE_SHA
    return resolved, base_sha, last_sha


def _status_map_from_name_status(
    entries: list[tuple[str, str, str | None]],
    scope_prefixes: tuple[str, ...],
) -> tuple[dict[str, str], dict[str, str]]:
    """Return `(status_map, rename_from_map)` filtered to `scope_prefixes`.

    `rename_from_map` maps `new_path -> old_path` whenever a rename/copy occurs so
    PORT_MAP lookup can preserve Go targets from the old path as well as the new path.
    """
    status_words = {"A": "added", "M": "modified", "D": "deleted", "R": "renamed", "C": "copied", "T": "modified"}
    status_map: dict[str, str] = {}
    rename_from: dict[str, str] = {}
    for code_full, p1, p2 in entries:
        code = code_full[0]
        if p2 is not None:
            old_p, new_p = p1, p2
            old_in = old_p.startswith(scope_prefixes)
            new_in = new_p.startswith(scope_prefixes)
            if not old_in and not new_in:
                continue
            if new_in:
                status_map[new_p] = status_words.get(code, "renamed")
                if old_in:
                    rename_from[new_p] = old_p
            elif old_in and code == "R":
                # Renamed out of scope -> effectively deleted from in-scope tree.
                status_map[old_p] = "deleted"
        else:
            if not p1.startswith(scope_prefixes):
                continue
            status_map[p1] = status_words.get(code, "modified")
    return status_map, rename_from


def _build_applied_commit_list_diff(
    upstream_repo: Path,
    *,
    commits: list[str],
    base_sha: str,
    in_scope_dirs: list[str],
) -> tuple[str, dict[str, str], dict[str, str]]:
    """Build the net diff of an explicit commit list by applying ONLY those commits' patches
    in order onto `base_sha` in a temporary index/worktree.

    Guarantees unlisted interleaved commits touching the same files are NEVER included.
    """
    scope_prefixes = tuple(d.rstrip("/") + "/" for d in in_scope_dirs)

    with tempfile.TemporaryDirectory(prefix="pig-work-order-apply-") as tmp_dir:
        tmp_path = Path(tmp_dir)
        tmp_repo = tmp_path / "work"
        tmp_repo.mkdir()
        _run(["git", "-C", str(tmp_repo), "init", "-q"])
        _run(["git", "-C", str(tmp_repo), "config", "user.name", "work-order"])
        _run(["git", "-C", str(tmp_repo), "config", "user.email", "work-order@local"])
        _run(["git", "-C", str(tmp_repo), "config", "commit.gpgsign", "false"])

        # Collect all paths touched by the listed commits (both sides of renames).
        touched_paths: set[str] = set()
        for sha in commits:
            ns_out = _git_upstream(
                upstream_repo,
                ["diff-tree", "--no-commit-id", "-r", "--name-status", "-z", "-M", "--root", sha],
            )
            for _, p1, p2 in _parse_name_status_z(ns_out):
                if p1.startswith(scope_prefixes):
                    touched_paths.add(p1)
                if p2 is not None and p2.startswith(scope_prefixes):
                    touched_paths.add(p2)

        if not touched_paths:
            return "", {}, {}

        # Materialize the base_sha state of all touched paths into tmp_repo.
        if base_sha != EMPTY_TREE_SHA:
            for rel in sorted(touched_paths):
                proc = subprocess.run(
                    _git_cmd_for_upstream(upstream_repo, ["show", f"{base_sha}:{rel}"]),
                    capture_output=True,
                    check=False,
                )
                if proc.returncode == 0:
                    dest = tmp_repo / rel
                    dest.parent.mkdir(parents=True, exist_ok=True)
                    dest.write_bytes(proc.stdout)

        _run(["git", "-C", str(tmp_repo), "add", "-A"])
        _run(["git", "-C", str(tmp_repo), "commit", "--allow-empty", "-q", "-m", "base"])
        tmp_base = _run(["git", "-C", str(tmp_repo), "rev-parse", "HEAD"]).stdout.strip()

        # Apply each listed commit's patch (restricted to in_scope_dirs) in order.
        for sha in commits:
            parent_proc = _run(
                _git_cmd_for_upstream(upstream_repo, ["rev-parse", "--verify", f"{sha}^"]),
                check=False,
            )
            parent_ref = parent_proc.stdout.strip() if parent_proc.returncode == 0 else EMPTY_TREE_SHA
            patch_proc = subprocess.run(
                _git_cmd_for_upstream(
                    upstream_repo,
                    ["diff", *_GIT_DIFF_SAFE_FLAGS, "--binary", "-M", parent_ref, sha, "--", *in_scope_dirs],
                ),
                capture_output=True,
                env=_git_env(),
                check=False,
            )
            if patch_proc.returncode != 0:
                msg = patch_proc.stderr.decode("utf-8", errors="replace").strip() or f"exit status {patch_proc.returncode}"
                raise WorkOrderError(f"git diff for {sha[:12]} failed: {msg}")
            patch_bytes = patch_proc.stdout
            if not patch_bytes.strip():
                continue
            apply_proc = subprocess.run(
                ["git", "-c", "core.quotePath=false", "-C", str(tmp_repo), "apply", "--3way", "--index"],
                input=patch_bytes,
                capture_output=True,
                env=_git_env(),
                check=False,
            )
            if apply_proc.returncode != 0:
                # Fallback without --3way (e.g. when blob ancestors aren't in tmp_repo).
                apply_proc2 = subprocess.run(
                    ["git", "-c", "core.quotePath=false", "-C", str(tmp_repo), "apply", "--index"],
                    input=patch_bytes,
                    capture_output=True,
                    env=_git_env(),
                    check=False,
                )
                if apply_proc2.returncode != 0:
                    msg = (
                        apply_proc2.stderr.decode("utf-8", errors="replace").strip()
                        or apply_proc.stderr.decode("utf-8", errors="replace").strip()
                        or "git apply failed"
                    )
                    raise WorkOrderError(
                        f"failed to apply commit {sha[:12]} cleanly onto base {base_sha[:12]} "
                        f"(likely conflict with interleaved commit): {msg}"
                    )

        _run(["git", "-C", str(tmp_repo), "commit", "--allow-empty", "-q", "-m", "applied"])
        tmp_head = _run(["git", "-C", str(tmp_repo), "rev-parse", "HEAD"]).stdout.strip()

        ns_out = _run(
            ["git", "-c", "core.quotePath=false", "-C", str(tmp_repo), "diff", *_GIT_DIFF_SAFE_FLAGS, "--name-status", "-z", "-M", tmp_base, tmp_head]
        ).stdout
        entries = _parse_name_status_z(ns_out)
        status_map, rename_from = _status_map_from_name_status(entries, scope_prefixes)
        if not status_map:
            return "", {}, {}

        diff_paths = sorted(set(status_map.keys()) | set(rename_from.values()))
        diff_text = _run(
            [
                "git",
                "-c",
                "core.quotePath=false",
                "-C",
                str(tmp_repo),
                "diff",
                *_GIT_DIFF_SAFE_FLAGS,
                "--no-color",
                "-M",
                tmp_base,
                tmp_head,
                "--",
                *diff_paths,
            ]
        ).stdout
        return diff_text, status_map, rename_from


def compute_net_diff(
    upstream_repo: Path,
    *,
    commits: list[str],
    base_sha: str,
    head_sha: str,
    in_scope_dirs: list[str],
    use_range_diff: bool,
) -> tuple[str, dict[str, str], dict[str, str], list[dict[str, str]]]:
    """Compute the net diff across the group for in-scope files.

    Returns `(unified_diff_text, status_map, rename_from_map, interleaved_commits)`.
    """
    scope_prefixes = tuple(d.rstrip("/") + "/" for d in in_scope_dirs)
    interleaved_commits: list[dict[str, str]] = []

    if not use_range_diff and len(commits) > 1:
        # Check whether there are unlisted commits between first and last that touch
        # any in-scope path touched by the listed commits.
        listed_set = set(commits)
        touched_by_group: set[str] = set()
        for sha in commits:
            ns = _git_upstream(
                upstream_repo,
                ["diff-tree", "--no-commit-id", "-r", "--name-status", "-z", "-M", "--root", sha],
            )
            for _, p1, p2 in _parse_name_status_z(ns):
                if p1.startswith(scope_prefixes):
                    touched_by_group.add(p1)
                if p2 is not None and p2.startswith(scope_prefixes):
                    touched_by_group.add(p2)

        if not touched_by_group:
            return "", {}, {}, []

        # Find commits in base_sha..head_sha not in listed_set.
        between_out = _git_upstream(
            upstream_repo,
            ["rev-list", "--reverse", f"{base_sha}..{head_sha}"],
        )
        unlisted = [s for s in between_out.splitlines() if s and s not in listed_set]
        if unlisted:
            for u_sha in unlisted:
                u_ns = _git_upstream(
                    upstream_repo,
                    ["diff-tree", "--no-commit-id", "-r", "--name-status", "-z", "-M", "--root", u_sha],
                )
                u_paths: set[str] = set()
                for _, p1, p2 in _parse_name_status_z(u_ns):
                    u_paths.add(p1)
                    if p2 is not None:
                        u_paths.add(p2)
                overlap = sorted(u_paths & touched_by_group)
                if overlap:
                    subj = _git_upstream(upstream_repo, ["show", "-s", "--format=%s", u_sha]).strip()
                    interleaved_commits.append({
                        "sha": u_sha,
                        "subject": subj,
                        "overlapping_paths": overlap,
                    })

        # Build the net diff by applying ONLY the listed commits' patches so
        # unlisted commits (even interleaved on the same file) are excluded.
        diff_text, status_map, rename_from = _build_applied_commit_list_diff(
            upstream_repo,
            commits=commits,
            base_sha=base_sha,
            in_scope_dirs=in_scope_dirs,
        )
        return diff_text, status_map, rename_from, interleaved_commits

    # Range mode or single commit: direct git diff base_sha..head_sha.
    ns_out = _git_upstream(
        upstream_repo,
        ["diff", *_GIT_DIFF_SAFE_FLAGS, "--name-status", "-z", "-M", base_sha, head_sha, "--", *in_scope_dirs],
    )
    entries = _parse_name_status_z(ns_out)
    status_map, rename_from = _status_map_from_name_status(entries, scope_prefixes)
    if not status_map:
        return "", {}, {}, []

    diff_paths = sorted(set(status_map.keys()) | set(rename_from.values()))
    diff_text = _git_upstream(
        upstream_repo,
        ["diff", *_GIT_DIFF_SAFE_FLAGS, "--no-color", "-M", base_sha, head_sha, "--", *diff_paths],
    )
    return diff_text, status_map, rename_from, []


def compute_tree_diff(
    base_tree: Path,
    head_tree: Path,
    in_scope_dirs: list[str],
) -> tuple[str, dict[str, str], dict[str, str]]:
    """Compute net diff between two extracted upstream mirror directories."""
    scope_prefixes = tuple(d.rstrip("/") + "/" for d in in_scope_dirs)

    def _collect_files(root: Path) -> dict[str, Path]:
        out: dict[str, Path] = {}
        for d in in_scope_dirs:
            sub = root / d
            if not sub.is_dir():
                continue
            for p in sub.rglob("*"):
                if p.is_file():
                    rel = p.relative_to(root).as_posix()
                    if rel.startswith(scope_prefixes):
                        out[rel] = p
        return out

    with tempfile.TemporaryDirectory(prefix="pig-work-order-tree-") as tmp_dir:
        tmp_repo = Path(tmp_dir) / "work"
        tmp_repo.mkdir()
        _run(["git", "-C", str(tmp_repo), "init", "-q"])
        _run(["git", "-C", str(tmp_repo), "config", "user.name", "work-order"])
        _run(["git", "-C", str(tmp_repo), "config", "user.email", "work-order@local"])
        _run(["git", "-C", str(tmp_repo), "config", "commit.gpgsign", "false"])

        base_files = _collect_files(base_tree)
        for rel, src in sorted(base_files.items()):
            dest = tmp_repo / rel
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dest)
        _run(["git", "-C", str(tmp_repo), "add", "-A"])
        _run(["git", "-C", str(tmp_repo), "commit", "--allow-empty", "-q", "-m", "base"])
        tmp_base = _run(["git", "-C", str(tmp_repo), "rev-parse", "HEAD"]).stdout.strip()

        # Clear in-scope files and copy head_tree.
        for d in in_scope_dirs:
            sub = tmp_repo / d
            if sub.exists():
                shutil.rmtree(sub)
        head_files = _collect_files(head_tree)
        for rel, src in sorted(head_files.items()):
            dest = tmp_repo / rel
            dest.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src, dest)
        _run(["git", "-C", str(tmp_repo), "add", "-A"])
        _run(["git", "-C", str(tmp_repo), "commit", "--allow-empty", "-q", "-m", "head"])
        tmp_head = _run(["git", "-C", str(tmp_repo), "rev-parse", "HEAD"]).stdout.strip()

        ns_out = _run(
            ["git", "-c", "core.quotePath=false", "-C", str(tmp_repo), "diff", *_GIT_DIFF_SAFE_FLAGS, "--name-status", "-z", "-M", tmp_base, tmp_head]
        ).stdout
        entries = _parse_name_status_z(ns_out)
        status_map, rename_from = _status_map_from_name_status(entries, scope_prefixes)
        if not status_map:
            return "", {}, {}

        diff_paths = sorted(set(status_map.keys()) | set(rename_from.values()))
        diff_text = _run(
            [
                "git",
                "-c",
                "core.quotePath=false",
                "-C",
                str(tmp_repo),
                "diff",
                *_GIT_DIFF_SAFE_FLAGS,
                "--no-color",
                "-M",
                tmp_base,
                tmp_head,
                "--",
                *diff_paths,
            ]
        ).stdout
        return diff_text, status_map, rename_from


def _file_has_enclosing_export(
    source_text: str,
    changed_lines_1based: set[int],
) -> bool:
    """Return True if any changed line sits inside an `export ...` declaration block
    (e.g. adding a field `b: number;` inside `export interface Opts { ... }`)."""
    if not source_text or not changed_lines_1based:
        return False
    lines = source_text.splitlines()
    # Track top-level brace depth and whether the current top-level block started with `export`.
    depth = 0
    in_export_block = False
    for idx, line in enumerate(lines, start=1):
        if depth == 0:
            in_export_block = bool(EXPORT_RE.match(line))
        if idx in changed_lines_1based and in_export_block:
            return True
        # Update brace depth (approximate, ignoring braces in single-line comments).
        code_part = line.split("//", 1)[0]
        depth += code_part.count("{") - code_part.count("}")
        if depth < 0:
            depth = 0
        if depth == 0:
            in_export_block = False
    return False


def analyze_diff_marks(
    diff_text: str,
    *,
    get_file_content: Any | None = None,
) -> dict[str, tuple[bool, bool]]:
    """Scan unified diff hunks per file for async and public-export changes.

    Handles:
      - hunk-counted parsing (never confused by `+++ /dev/null` in string literals),
      - deleted files (`+++ /dev/null` falls back to `--- a/<path>` so deleting an
        `export function gone()` is still flagged as `is_public_api_change=True`),
      - edits inside an `export interface/type/class/enum/function` body (via hunk
        context header and enclosing-block check on file content).

    Returns `{path: (has_async_changes, is_public_api_change)}`.
    """
    marks: dict[str, list[bool]] = {}
    changed_new_lines: dict[str, set[int]] = {}
    changed_old_lines: dict[str, set[int]] = {}

    lines = diff_text.splitlines()
    i = 0
    n = len(lines)
    old_path: str | None = None
    new_path: str | None = None
    current_path: str | None = None
    in_header = False

    while i < n:
        line = lines[i]
        if line.startswith("diff --git "):
            old_path = None
            new_path = None
            current_path = None
            in_header = True
            i += 1
            continue

        if in_header:
            if line.startswith("--- "):
                raw = line[4:].strip()
                if raw != "/dev/null":
                    old_path = raw[2:] if raw.startswith("a/") else raw
                i += 1
                continue
            if line.startswith("+++ "):
                raw = line[4:].strip()
                if raw == "/dev/null":
                    new_path = None
                    current_path = old_path
                else:
                    new_path = raw[2:] if raw.startswith("b/") else raw
                    current_path = new_path
                if current_path is not None:
                    marks.setdefault(current_path, [False, False])
                i += 1
                continue
            hm = _HUNK_RE.match(line)
            if hm:
                in_header = False
            else:
                i += 1
                continue

        hm = _HUNK_RE.match(line)
        if hm:
            old_line = int(hm.group(1))
            old_rem = int(hm.group(2)) if hm.group(2) is not None else 1
            new_line = int(hm.group(3))
            new_rem = int(hm.group(4)) if hm.group(4) is not None else 1
            hunk_ctx = hm.group(5).strip()
            if current_path is not None and hunk_ctx and EXPORT_RE.match(hunk_ctx):
                marks.setdefault(current_path, [False, False])[1] = True
            i += 1
            while i < n and (old_rem > 0 or new_rem > 0):
                hline = lines[i]
                if hline.startswith("\\"):
                    i += 1
                    continue
                if hline.startswith("+"):
                    body = hline[1:]
                    if current_path is not None:
                        m_entry = marks.setdefault(current_path, [False, False])
                        if ASYNC_RE.search(body):
                            m_entry[0] = True
                        if EXPORT_RE.match(body):
                            m_entry[1] = True
                        changed_new_lines.setdefault(current_path, set()).add(new_line)
                    new_line += 1
                    new_rem -= 1
                elif hline.startswith("-"):
                    body = hline[1:]
                    if current_path is not None:
                        m_entry = marks.setdefault(current_path, [False, False])
                        if ASYNC_RE.search(body):
                            m_entry[0] = True
                        if EXPORT_RE.match(body):
                            m_entry[1] = True
                        changed_old_lines.setdefault(current_path, set()).add(old_line)
                    old_line += 1
                    old_rem -= 1
                else:
                    old_line += 1
                    old_rem -= 1
                    new_line += 1
                    new_rem -= 1
                i += 1
            continue

        i += 1

    # Enclosing-export check for files not already marked public-API-changed.
    if get_file_content is not None:
        for path, m_entry in marks.items():
            if m_entry[1]:
                continue
            new_lns = changed_new_lines.get(path)
            if new_lns:
                src = get_file_content("head", path)
                if _file_has_enclosing_export(src, new_lns):
                    m_entry[1] = True
                    continue
            old_lns = changed_old_lines.get(path)
            if old_lns:
                src = get_file_content("base", path)
                if _file_has_enclosing_export(src, old_lns):
                    m_entry[1] = True

    return {p: (v[0], v[1]) for p, v in marks.items()}


def blob_sha256(upstream_repo: Path, rev: str, path: str) -> str:
    """Compute sha256:<hex> of path at rev in upstream_repo, or '' if absent."""
    proc = subprocess.run(
        _git_cmd_for_upstream(upstream_repo, ["show", f"{rev}:{path}"]),
        capture_output=True,
        check=False,
    )
    if proc.returncode != 0:
        return ""
    return "sha256:" + hashlib.sha256(proc.stdout).hexdigest()


def file_sha256(path: Path) -> str:
    if not path.is_file():
        return ""
    return "sha256:" + hashlib.sha256(path.read_bytes()).hexdigest()


def discover_direct_callers(
    repo_root: Path,
    go_files: list[str],
    tracked_files: set[str],
) -> tuple[list[str], list[str], list[str]]:
    """Given repo-relative Go file paths, return `(target_pkgs, direct_caller_pkgs, caller_warnings)`.

    Uses `go list -e` on the main module so one broken/OS-gated package does not
    silently drop all callers; any package list errors are returned in `caller_warnings`.
    """
    go_mod = repo_root / "go.mod"
    if not go_mod.is_file() or not go_files:
        return [], [], []

    module_path = ""
    for line in go_mod.read_text(encoding="utf-8").splitlines():
        m = re.match(r"^\s*module\s+(\S+)", line)
        if m:
            module_path = m.group(1)
            break
    if not module_path:
        return [], [], []

    target_rel_dirs: set[str] = set()
    for gf in go_files:
        if any(ch in gf for ch in "*?["):
            pat = _glob_to_regex(gf)
            for tf in tracked_files:
                if tf.endswith(".go") and pat.match(tf):
                    parent = Path(tf).parent.as_posix()
                    target_rel_dirs.add("." if parent == "." else parent)
            continue
        if not gf.endswith(".go"):
            continue
        parent = Path(gf).parent.as_posix()
        if parent == ".":
            if (repo_root / gf).is_file():
                target_rel_dirs.add(".")
        elif (repo_root / parent).is_dir():
            target_rel_dirs.add(parent)

    if not target_rel_dirs:
        return [], [], []

    target_import_paths = {
        module_path if d == "." else f"{module_path}/{d}" for d in target_rel_dirs
    }
    target_pkgs = sorted("." if d == "." else f"./{d}" for d in target_rel_dirs)

    go_bin = shutil.which("go")
    if go_bin is None:
        raise WorkOrderError(
            "required tool 'go' not found on PATH; cannot compute direct caller packages via `go list`"
        )

    proc = _run(
        [
            go_bin,
            "list",
            "-e",
            "-json=ImportPath,Imports,TestImports,XTestImports,Error",
            "./...",
        ],
        cwd=repo_root,
        check=False,
    )
    if proc.returncode != 0 and not proc.stdout.strip():
        msg = proc.stderr.strip() or f"exit status {proc.returncode}"
        raise WorkOrderError(f"`go list -e ./...` failed: {msg}")

    decoder = json.JSONDecoder()
    text = proc.stdout
    idx = 0
    n = len(text)
    callers: set[str] = set()
    warnings: list[str] = []
    while idx < n:
        while idx < n and text[idx].isspace():
            idx += 1
        if idx >= n:
            break
        try:
            obj, idx = decoder.raw_decode(text, idx)
        except json.JSONDecodeError as exc:
            raise WorkOrderError(f"failed to parse `go list -e` JSON output: {exc}") from exc
        imp_path = obj.get("ImportPath", "")
        if obj.get("Error"):
            err_obj = obj["Error"]
            err_msg = err_obj.get("Err") if isinstance(err_obj, dict) else str(err_obj)
            if err_msg:
                warnings.append(f"{imp_path or '<unknown>'}: {err_msg}")
        if not imp_path or imp_path in target_import_paths:
            continue
        all_imps = (
            set(obj.get("Imports") or [])
            | set(obj.get("TestImports") or [])
            | set(obj.get("XTestImports") or [])
        )
        if all_imps & target_import_paths:
            if imp_path == module_path:
                callers.add(".")
            elif imp_path.startswith(module_path + "/"):
                callers.add("./" + imp_path[len(module_path) + 1 :])
            else:
                callers.add(imp_path)

    return target_pkgs, sorted(callers), warnings


def find_baseline_hits(repo_root: Path, owned_go_files: list[str]) -> list[dict[str, Any]]:
    """Find existing baseline.toml entries mentioning any owned Go file (grouped per baseline/file)."""
    if not owned_go_files:
        return []
    grouped: dict[tuple[str, str, str], int] = {}
    file_re = re.compile(r'^\s*file\s*=\s*"([^"]+)"')
    for tool_name, rel_path in BASELINE_FILES:
        p = repo_root / rel_path
        if not p.is_file():
            continue
        for raw in p.read_text(encoding="utf-8", errors="replace").splitlines():
            fm = file_re.match(raw)
            if fm:
                hit_file = fm.group(1)
                if any(_matches_glob(hit_file, owned) for owned in owned_go_files):
                    key = (rel_path, tool_name, hit_file)
                    grouped[key] = grouped.get(key, 0) + 1
    return [
        {"baseline": rel_path, "tool": tool_name, "file": go_file, "count": count}
        for (rel_path, tool_name, go_file), count in sorted(grouped.items())
    ]


def compute_os_ci_tiers(repo_root: Path, owned_files: list[str]) -> list[str]:
    """Return CI OS tiers; linux always, plus macos/windows if any file matches os-specific-paths.txt."""
    tiers = ["linux"]
    os_paths_file = repo_root / "automation" / "ci" / "os-specific-paths.txt"
    if not os_paths_file.is_file() or not owned_files:
        return tiers
    patterns: list[str] = []
    for raw in os_paths_file.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        patterns.append(line)
    for f in owned_files:
        for pat in patterns:
            if _matches_glob(f, pat):
                return ["linux", "macos", "windows"]
    return tiers


def derive_group_id(explicit_id: str | None, subjects: list[str], commits: list[str]) -> str:
    if explicit_id:
        return explicit_id
    for subj in subjects:
        m = TICKET_RE.search(subj)
        if m:
            raw = m.group(1) or m.group(2)
            return raw.lstrip("#")
    if commits:
        return commits[0][:10]
    return "mirror-diff"


def slugify(text: str) -> str:
    s = re.sub(r"[^A-Za-z0-9._-]+", "-", text.strip()).strip("-").lower()
    return s or "unit"


def build_work_order(
    *,
    repo_root: Path,
    upstream_repo: Path | None = None,
    rev_range: str | None = None,
    commits: list[str] | None = None,
    upstream_base_tree: Path | None = None,
    upstream_head_tree: Path | None = None,
    group_id: str | None = None,
    diff_out: Path | None = None,
    repo_name: str = "PiG",
    env_wrapper: str = "automation/ci/with-isolated-pig-home.sh",
) -> dict[str, Any]:
    commits = list(commits or [])
    repo_root = repo_root.resolve()
    if not (repo_root / ".git").exists() and not (repo_root / "go.mod").exists():
        raise WorkOrderError(f"repo root does not look like a git/Go repo: {repo_root}")

    port_map_path = repo_root / "docs" / "parity" / "PORT_MAP.md"
    port_map = parse_port_map(port_map_path)
    in_scope_dirs = load_in_scope_dirs(repo_root)
    test_mapping = load_test_mapping(repo_root)
    tracked_files = _list_tracked_repo_files(repo_root)

    tree_mode = upstream_base_tree is not None or upstream_head_tree is not None
    if tree_mode:
        if rev_range or commits:
            raise WorkOrderError("cannot combine --upstream-base-tree/--upstream-head-tree with --range/--commits")
        if upstream_base_tree is None:
            raise WorkOrderError("--upstream-base-tree is required when diffing extracted mirror trees")
        base_tree = resolve_upstream_mirror_tree(repo_root, str(upstream_base_tree))
        head_tree = resolve_upstream_mirror_tree(
            repo_root, str(upstream_head_tree) if upstream_head_tree is not None else None
        )
        ordered_commits: list[str] = []
        base_up_sha = str(base_tree)
        head_up_sha = str(head_tree)
        subjects: list[str] = []
        interleaved_commits: list[dict[str, str]] = []
        diff_text, status_map, rename_from = compute_tree_diff(base_tree, head_tree, in_scope_dirs)

        def _get_tree_content(side: str, rel: str) -> str:
            root = head_tree if side == "head" else base_tree
            p = root / rel
            return p.read_text(encoding="utf-8", errors="replace") if p.is_file() else ""

        def _get_test_hash(rel: str) -> str:
            return file_sha256(head_tree / rel)
    else:
        if upstream_repo is None:
            raise WorkOrderError("upstream_repo is required for --range/--commits")
        ordered_commits, base_up_sha, head_up_sha = resolve_commits(
            upstream_repo, rev_range=rev_range, commits=commits
        )
        subjects = [
            _git_upstream(upstream_repo, ["show", "-s", "--format=%s", sha]).strip()
            for sha in ordered_commits
        ]
        diff_text, status_map, rename_from, interleaved_commits = compute_net_diff(
            upstream_repo,
            commits=ordered_commits,
            base_sha=base_up_sha,
            head_sha=head_up_sha,
            in_scope_dirs=in_scope_dirs,
            use_range_diff=bool(rev_range),
        )

        def _get_tree_content(side: str, rel: str) -> str:
            rev = head_up_sha if side == "head" else base_up_sha
            if rev == EMPTY_TREE_SHA:
                return ""
            proc = subprocess.run(
                _git_cmd_for_upstream(upstream_repo, ["show", f"{rev}:{rel}"]),
                text=True,
                encoding="utf-8",
                errors="replace",
                capture_output=True,
                env=_git_env(),
                check=False,
            )
            return proc.stdout if proc.returncode == 0 else ""

        def _get_test_hash(rel: str) -> str:
            return blob_sha256(upstream_repo, head_up_sha, rel)

    if not status_map or not diff_text.strip():
        raise WorkOrderError("no in-scope upstream changes found in the requested diff")

    work_id = derive_group_id(group_id, subjects, ordered_commits)
    slug = slugify(work_id)

    base_branch = _git_repo(repo_root, ["rev-parse", "--abbrev-ref", "HEAD"]).strip()
    base_sha = _git_repo(repo_root, ["rev-parse", "HEAD"]).strip()

    marks = analyze_diff_marks(diff_text, get_file_content=_get_tree_content)

    diff_file_value: str | None
    if diff_out is not None:
        diff_out.parent.mkdir(parents=True, exist_ok=True)
        diff_out.write_text(diff_text, encoding="utf-8")
        diff_file_value = str(diff_out)
    else:
        diff_file_value = None

    src_paths = sorted(p for p in status_map if classify_file(p) == "src")
    test_paths = sorted(p for p in status_map if classify_file(p) == "test")
    doc_paths = sorted(p for p in status_map if classify_file(p) == "doc")

    lookup_src_paths = sorted(set(src_paths) | {rename_from[p] for p in src_paths if p in rename_from})
    ports_targets = find_ports_comment_targets(repo_root, lookup_src_paths)

    changed_src_files: list[dict[str, Any]] = []
    owned_go_set: set[str] = set()
    owned_test_set: set[str] = set()
    unresolved_targets: list[dict[str, str]] = []
    any_async = False
    any_public_api = False

    for p in src_paths:
        old_p = rename_from.get(p)
        pm_status, pm_raw_go = port_map.get(p, ("UNMAPPED", []))
        if pm_status == "UNMAPPED" and old_p and old_p in port_map:
            pm_status, pm_raw_go = port_map[old_p]
        elif old_p and old_p in port_map:
            _, old_raw_go = port_map[old_p]
            pm_raw_go = list(dict.fromkeys([*pm_raw_go, *old_raw_go]))

        valid_pm_go, row_unresolved = _validate_and_resolve_go_targets(pm_raw_go, repo_root, tracked_files)
        for u in row_unresolved:
            unresolved_targets.append({"upstream_path": p, "token": u})

        ports_list = list(ports_targets.get(p, []))
        if old_p:
            for gf in ports_targets.get(old_p, []):
                if gf not in ports_list:
                    ports_list.append(gf)

        combined_go: list[str] = []
        seen_go: set[str] = set()
        for gf in [*valid_pm_go, *ports_list]:
            if gf not in seen_go:
                seen_go.add(gf)
                combined_go.append(gf)
                if gf.endswith("_test.go"):
                    owned_test_set.add(gf)
                else:
                    owned_go_set.add(gf)

        has_async, is_pub = marks.get(p, (False, False))
        if old_p and old_p in marks:
            o_async, o_pub = marks[old_p]
            has_async = has_async or o_async
            is_pub = is_pub or o_pub
        any_async = any_async or has_async
        any_public_api = any_public_api or is_pub
        entry: dict[str, Any] = {
            "path": p,
            "status": status_map[p],
            "port_map_status": pm_status,
            "go_targets": combined_go,
            "has_async_changes": has_async,
            "is_public_api_change": is_pub,
        }
        if old_p:
            entry["renamed_from"] = old_p
        if row_unresolved:
            entry["unresolved_targets"] = row_unresolved
        changed_src_files.append(entry)

    changed_test_files: list[dict[str, Any]] = []
    for p in test_paths:
        old_p = rename_from.get(p)
        go_tests = list(test_mapping.get(p, []))
        if old_p:
            for gt in test_mapping.get(old_p, []):
                if gt not in go_tests:
                    go_tests.append(gt)
        for gt in go_tests:
            owned_test_set.add(gt)
        t_entry: dict[str, Any] = {
            "path": p,
            "status": status_map[p],
            "upstream_hash": _get_test_hash(p),
            "mapped_go_tests": go_tests,
        }
        if old_p:
            t_entry["renamed_from"] = old_p
        changed_test_files.append(t_entry)

    owned_go_files = sorted(owned_go_set)
    owned_test_files = sorted(owned_test_set)
    all_owned = owned_go_files + owned_test_files

    target_pkgs, direct_caller_pkgs, caller_warnings = discover_direct_callers(
        repo_root, owned_go_files, tracked_files
    )
    baseline_hits = find_baseline_hits(repo_root, owned_go_files)
    os_ci_tiers = compute_os_ci_tiers(repo_root, all_owned)

    sdk_parity_required = any(
        f.startswith(("extensions/", "coding/extension/", "ai/", "agent/", "tui/"))
        for f in owned_go_files
    )
    sdk_targets = list(SDK_TARGETS_ALL) if sdk_parity_required else []

    read_only_context = sorted(set(src_paths + test_paths + doc_paths))
    locked_paths = sorted(owned_test_set)

    pkg_list = target_pkgs if target_pkgs else ["./..."]
    pkg_args = " ".join(pkg_list)
    caller_args = " ".join(direct_caller_pkgs)

    red_test_cmd = f"go test -count=1 {pkg_args}"
    green_test_cmds = [
        f"go vet {pkg_args}",
        f"go test -count=1 {pkg_args}",
        f"go test -race -count=1 {pkg_args}",
    ]
    if caller_args:
        green_test_cmds.append(f"go test -count=1 {caller_args}")

    gate_cmds = [
        f"PIG_GATE_CACHE=0 make lint-changed LINT_BASE={base_sha}",
        f"PIG_GATE_CACHE=0 make test-expectation-lint TEST_EXPECT_BASE={base_sha}",
        "PIG_GATE_CACHE=0 make divergence-quality divergence-consistency divergence-guard",
        f"go fix -diff {pkg_args}",
    ]
    if any_public_api:
        gate_cmds.append("PIG_GATE_CACHE=0 make interface-go-drift")
    if baseline_hits:
        gate_cmds.append("PIG_GATE_CACHE=0 make port-lint perf-lint")

    commit_suffix = ordered_commits[-1][:10] if ordered_commits else "mirror"
    changelog_path = f"changelog.d/{slug}-{commit_suffix}.md"
    ledger_rows_path = f"handoffs/next/rows/{slug}.md"

    return {
        "work_order_id": work_id,
        "repo": repo_name,
        "base_branch": base_branch,
        "base_sha": base_sha,
        "worker_branch": f"fix/follow-{slug}",
        "upstream": {
            "group": work_id,
            "commits": ordered_commits,
            "commit_sha": ordered_commits[-1] if ordered_commits else head_up_sha,
            "base_sha": base_up_sha,
            "subject": subjects[0] if subjects else "",
            "subjects": subjects,
            "interleaved_commits": interleaved_commits,
            "diff_file": diff_file_value,
            "net_diff_lines": len(diff_text.splitlines()),
            "changed_src_files": changed_src_files,
            "changed_test_files": changed_test_files,
            "changed_doc_files": doc_paths,
        },
        "targets": {
            "owned_go_files": owned_go_files,
            "owned_test_files": owned_test_files,
            "unresolved_targets": unresolved_targets,
            "locked_paths": locked_paths,
            "target_pkgs": target_pkgs,
            "direct_caller_pkgs": direct_caller_pkgs,
            "caller_discovery_warnings": caller_warnings,
            "read_only_context": read_only_context,
            "forbidden_paths": list(FORBIDDEN_PATHS),
            "required_symbols": [],
        },
        "constraints": {
            "sdk_parity_required": sdk_parity_required,
            "sdk_targets": sdk_targets,
            "divergence_allowed": False,
            "has_async_changes": any_async,
            "has_public_api_changes": any_public_api,
            "baseline_hits_in_scope": baseline_hits,
            "os_ci_tiers": os_ci_tiers,
            "changelog_required": bool(changed_src_files),
            "changelog_path": changelog_path,
            "ledger_rows_path": ledger_rows_path,
        },
        "commands": {
            "env_wrapper": env_wrapper,
            "red_test_cmd": red_test_cmd,
            "green_test_cmds": green_test_cmds,
            "gate_cmds": gate_cmds,
        },
        "report_schema": {
            "status": "READY | BLOCKED",
            "head_sha": "",
            "red_sha": "",
            "red_failure_excerpt": "",
            "command_results": [],
            "git_status_short": "",
            "files_touched": [],
            "dispositions": [],
            "blocker_or_open_questions": [],
        },
    }


def render_json(order: dict[str, Any]) -> str:
    return json.dumps(order, indent=2, ensure_ascii=False) + "\n"


def parse_args(argv: list[str]) -> argparse.Namespace:
    ap = argparse.ArgumentParser(
        description="Build a JSON port-factory work order from an upstream commit range, commit list, or extracted mirror trees."
    )
    ap.add_argument(
        "--range",
        dest="rev_range",
        default=None,
        help="Upstream commit range <base>..<head>.",
    )
    ap.add_argument(
        "--commits",
        nargs="+",
        default=[],
        help="One or more upstream commit SHAs belonging to the ticket group.",
    )
    ap.add_argument(
        "--upstream-base-tree",
        default=None,
        help="Path to an older extracted upstream mirror directory to diff against --upstream-head-tree (or .upstream/current).",
    )
    ap.add_argument(
        "--upstream-head-tree",
        default=None,
        help="Path to the newer extracted upstream mirror directory (defaults to .upstream/current when --upstream-base-tree is set).",
    )
    ap.add_argument(
        "--group",
        default=None,
        help="Explicit work-order / ticket group id (otherwise derived from commit subjects).",
    )
    ap.add_argument(
        "--repo",
        default=".",
        help="Path to the target PiG repository root (default: current directory).",
    )
    ap.add_argument(
        "--upstream-repo",
        default=None,
        help="Path to the upstream Pi git repository (defaults to .upstream/current or $PIG_UPSTREAM_REPO).",
    )
    ap.add_argument(
        "--diff-out",
        default=None,
        help="Optional file path to write the computed net upstream diff (diff_file is null if omitted).",
    )
    ap.add_argument(
        "--output",
        "-o",
        default=None,
        help="Optional file path to write the JSON work order (defaults to stdout).",
    )
    return ap.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    ns = parse_args(sys.argv[1:] if argv is None else argv)
    try:
        repo_root = Path(ns.repo).expanduser().resolve()
        if not repo_root.is_dir():
            raise WorkOrderError(f"repo directory does not exist: {repo_root}")
        diff_out = Path(ns.diff_out).expanduser() if ns.diff_out else None
        if ns.upstream_base_tree or ns.upstream_head_tree:
            base_tree = Path(ns.upstream_base_tree).expanduser() if ns.upstream_base_tree else None
            head_tree = Path(ns.upstream_head_tree).expanduser() if ns.upstream_head_tree else None
            order = build_work_order(
                repo_root=repo_root,
                upstream_base_tree=base_tree,
                upstream_head_tree=head_tree,
                group_id=ns.group,
                diff_out=diff_out,
            )
        else:
            upstream_repo = resolve_upstream_repo(repo_root, ns.upstream_repo)
            order = build_work_order(
                repo_root=repo_root,
                upstream_repo=upstream_repo,
                rev_range=ns.rev_range,
                commits=ns.commits,
                group_id=ns.group,
                diff_out=diff_out,
            )
        out_text = render_json(order)
        if ns.output:
            out_path = Path(ns.output).expanduser()
            out_path.parent.mkdir(parents=True, exist_ok=True)
            out_path.write_text(out_text, encoding="utf-8")
        else:
            sys.stdout.write(out_text)
        return 0
    except WorkOrderError as exc:
        print(f"work_order: error: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
