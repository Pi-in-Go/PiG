#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Build a deterministic port-factory work order from an upstream commit range or list.

Computes (rather than asking a model to discover):
  - the NET upstream diff of the ticket group,
  - changed upstream source files with PORT_MAP status, Go targets, async marks,
    and public export marks,
  - changed upstream test files (with hashes and mapped Go test files),
  - direct caller packages of the Go targets via `go list`,
  - forbidden paths (integrator-only shared ledgers),
  - lint-baseline hits in scope, OS CI tiers, SDK parity requirements,
  - exact red/green test and gate commands.

Fails closed on missing or invalid inputs.
"""
from __future__ import annotations

import argparse
import fnmatch
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path
from typing import Any

import yaml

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
    "automation/ci/perflint/baseline.toml",
    "automation/ci/divguard/baseline.toml",
    "automation/ci/allocbase/baseline.toml",
    "automation/ci/anytrap/baseline.toml",
]

BASELINE_FILES = [
    ("portlint", "automation/ci/portlint/baseline.toml"),
    ("perflint", "automation/ci/perflint/baseline.toml"),
    ("divguard", "automation/ci/divguard/baseline.toml"),
    ("allocbase", "automation/ci/allocbase/baseline.toml"),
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


class WorkOrderError(RuntimeError):
    """Raised when work-order inputs or git/repo state are invalid."""


def _run(
    cmd: list[str],
    *,
    cwd: Path | None = None,
    check: bool = True,
) -> subprocess.CompletedProcess[str]:
    try:
        proc = subprocess.run(
            cmd,
            cwd=str(cwd) if cwd is not None else None,
            text=True,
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


def _git_upstream(upstream_repo: Path, args: list[str]) -> str:
    if (upstream_repo / ".git").exists():
        cmd = ["git", "-C", str(upstream_repo), *args]
    else:
        cmd = ["git", f"--git-dir={upstream_repo}", *args]
    return _run(cmd).stdout


def _git_repo(repo_root: Path, args: list[str]) -> str:
    return _run(["git", "-C", str(repo_root), *args]).stdout


def resolve_upstream_repo(repo_root: Path, explicit: str | None) -> Path:
    """Resolve the upstream git repository path without hard-coding machine-specific caches."""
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

    for cand in candidates:
        if not cand.exists():
            continue
        # Valid git repo if bare (HEAD + objects) or worktree (.git exists).
        is_git = (cand / ".git").exists() or ((cand / "HEAD").is_file() and (cand / "objects").is_dir())
        if is_git:
            return cand.resolve()

    tried = ", ".join(str(c) for c in candidates)
    raise WorkOrderError(
        f"upstream git repository not found (tried: {tried}); pass --upstream-repo <path> "
        f"or set PIG_UPSTREAM_REPO"
    )


def load_in_scope_dirs(repo_root: Path) -> list[str]:
    pkg_json = repo_root / "test" / "parity" / "upstreampackages" / "packages.json"
    if pkg_json.is_file():
        data = json.loads(pkg_json.read_text(encoding="utf-8"))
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


def parse_port_map(port_map_path: Path) -> dict[str, tuple[str, list[str]]]:
    """Parse docs/parity/PORT_MAP.md into {upstream_path: (status, [go_paths])}."""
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
        ["git", "-C", str(repo_root), "grep", "-n", "// Ports "],
        check=False,
    )
    if proc.returncode not in (0, 1):
        return result
    wanted = set(upstream_paths)
    for line in proc.stdout.splitlines():
        parts = line.split(":", 2)
        if len(parts) < 3:
            continue
        go_file, _, text = parts
        if not go_file.endswith(".go"):
            continue
        for up in wanted:
            if up in text and go_file not in result[up]:
                result[up].append(go_file)
    return result


def load_test_mapping(repo_root: Path) -> dict[str, list[str]]:
    """Load the latest test/parity/interfaces/test-mapping-*.json into {upstream_test: [go_test_files]}."""
    iface_dir = repo_root / "test" / "parity" / "interfaces"
    if not iface_dir.is_dir():
        return {}
    candidates = sorted(iface_dir.glob("test-mapping-*.json"))
    if not candidates:
        return {}
    data = json.loads(candidates[-1].read_text(encoding="utf-8"))
    mapping: dict[str, list[str]] = {}
    for entry in data.get("entries", []):
        up_path = entry.get("path")
        if not up_path:
            continue
        files: list[str] = []
        seen: set[str] = set()
        for ev in entry.get("evidence", []):
            go_file = ev.split("#", 1)[0]
            if go_file.endswith(".go") and go_file not in seen:
                seen.add(go_file)
                files.append(go_file)
        if files:
            mapping[up_path] = files
    return mapping


def resolve_commits(
    upstream_repo: Path,
    *,
    rev_range: str | None,
    commits: list[str],
) -> tuple[list[str], str, str]:
    """Return (ordered_full_shas, base_ref, head_ref) for the net diff.

    Commits are ordered oldest-first. For a range `A..B`, base_ref is `A` and head_ref is `B`.
    For an explicit commit list `[c1, ..., cn]`, commits are resolved and ordered oldest-first;
    base_ref is `<first>^` and head_ref is `<last>`.
    """
    if bool(rev_range) == bool(commits):
        raise WorkOrderError("specify exactly one of --range or --commits")

    if rev_range:
        if ".." not in rev_range:
            raise WorkOrderError(f"--range must be of the form <base>..<head>, got: {rev_range!r}")
        base_spec, head_spec = rev_range.split("..", 1)
        if not base_spec or not head_spec:
            raise WorkOrderError(f"invalid --range: {rev_range!r}")
        base_sha = _git_upstream(upstream_repo, ["rev-parse", "--verify", f"{base_spec}^{{commit}}"]).strip()
        head_sha = _git_upstream(upstream_repo, ["rev-parse", "--verify", f"{head_spec}^{{commit}}"]).strip()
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

    # Sort oldest-first using git ancestry (`merge-base --is-ancestor`), breaking ties
    # by commit timestamp. This handles rebased commits that share the same committer
    # timestamp (where `git rev-list --no-walk=sorted` does not distinguish ancestry).
    if len(resolved) > 1:
        def _is_ancestor(a: str, b: str) -> bool:
            cmd = (
                ["git", "-C", str(upstream_repo), "merge-base", "--is-ancestor", a, b]
                if (upstream_repo / ".git").exists()
                else ["git", f"--git-dir={upstream_repo}", "merge-base", "--is-ancestor", a, b]
            )
            return _run(cmd, check=False).returncode == 0

        ts_out = _git_upstream(
            upstream_repo,
            ["show", "-s", "--format=%H %ct", *resolved],
        )
        ts_map = {}
        for line in ts_out.splitlines():
            parts = line.split()
            if len(parts) == 2:
                ts_map[parts[0]] = int(parts[1])

        # Topological/ancestry insertion sort: oldest ancestor first.
        ordered: list[str] = []
        for sha in resolved:
            placed = False
            for i, existing in enumerate(ordered):
                if _is_ancestor(sha, existing):
                    ordered.insert(i, sha)
                    placed = True
                    break
                if not _is_ancestor(existing, sha) and ts_map.get(sha, 0) < ts_map.get(existing, 0):
                    ordered.insert(i, sha)
                    placed = True
                    break
            if not placed:
                ordered.append(sha)
        resolved = ordered

    first_sha = resolved[0]
    last_sha = resolved[-1]
    parent_proc = _run(
        (
            ["git", "-C", str(upstream_repo), "rev-parse", "--verify", f"{first_sha}^"]
            if (upstream_repo / ".git").exists()
            else ["git", f"--git-dir={upstream_repo}", "rev-parse", "--verify", f"{first_sha}^"]
        ),
        check=False,
    )
    if parent_proc.returncode == 0:
        base_sha = parent_proc.stdout.strip()
    else:
        # Root commit: diff against empty tree.
        base_sha = "4b825dc642cb6eb9a060e54bf8d69288f00904eb"
    return resolved, base_sha, last_sha


def compute_net_diff(
    upstream_repo: Path,
    *,
    commits: list[str],
    base_sha: str,
    head_sha: str,
    in_scope_dirs: list[str],
    use_range_diff: bool,
) -> tuple[str, dict[str, str]]:
    """Compute the net diff across the group for in-scope files.

    Returns (unified_diff_text, {path: status_word}).
    If commits are contiguous (or came from --range), uses `git diff base..head`.
    If commits are non-contiguous, restricts the net diff to paths touched by the
    listed commits, diffing `base_sha..head_sha` over those paths so intermediate
    rewrites cancel out while unrelated commits between them are excluded.
    """
    scope_prefixes = tuple(d.rstrip("/") + "/" for d in in_scope_dirs)

    if use_range_diff or len(commits) == 1:
        path_filter: list[str] = list(in_scope_dirs)
    else:
        # Collect exact in-scope paths touched by the listed commits.
        touched: set[str] = set()
        for sha in commits:
            ns = _git_upstream(
                upstream_repo,
                ["diff-tree", "--no-commit-id", "-r", "--name-only", "-M", sha],
            )
            for p in ns.splitlines():
                if p.startswith(scope_prefixes):
                    touched.add(p)
        if not touched:
            return "", {}
        path_filter = sorted(touched)

    ns_out = _git_upstream(
        upstream_repo,
        ["diff", "--name-status", "-M", base_sha, head_sha, "--", *path_filter],
    )
    status_map: dict[str, str] = {}
    status_words = {"A": "added", "M": "modified", "D": "deleted", "R": "renamed", "C": "copied", "T": "modified"}
    for line in ns_out.splitlines():
        if not line.strip():
            continue
        parts = line.split("\t")
        code = parts[0][0]
        path = parts[-1]
        if not path.startswith(scope_prefixes):
            continue
        status_map[path] = status_words.get(code, "modified")

    if not status_map:
        return "", {}

    diff_text = _git_upstream(
        upstream_repo,
        ["diff", "--no-color", "-M", base_sha, head_sha, "--", *sorted(status_map.keys())],
    )
    return diff_text, status_map


def analyze_diff_marks(diff_text: str) -> dict[str, tuple[bool, bool]]:
    """Scan unified diff hunks per file for async and public-export changes.

    Returns {path: (has_async_changes, is_public_api_change)}.
    """
    marks: dict[str, list[bool]] = {}
    current_path: str | None = None
    for line in diff_text.splitlines():
        if line.startswith("diff --git "):
            current_path = None
            continue
        if line.startswith("+++ "):
            raw = line[4:].strip()
            if raw == "/dev/null":
                current_path = None
            else:
                current_path = raw[2:] if raw.startswith("b/") else raw
                marks.setdefault(current_path, [False, False])
            continue
        if current_path is None:
            continue
        if line.startswith(("+", "-")) and not line.startswith(("+++", "---")):
            body = line[1:]
            if ASYNC_RE.search(body):
                marks[current_path][0] = True
            if EXPORT_RE.match(body):
                marks[current_path][1] = True
    return {p: (v[0], v[1]) for p, v in marks.items()}


def blob_sha256(upstream_repo: Path, rev: str, path: str) -> str:
    """Compute sha256:<hex> of path at rev in upstream_repo, or '' if absent."""
    cmd = (
        ["git", "-C", str(upstream_repo), "show", f"{rev}:{path}"]
        if (upstream_repo / ".git").exists()
        else ["git", f"--git-dir={upstream_repo}", "show", f"{rev}:{path}"]
    )
    proc = subprocess.run(cmd, capture_output=True, check=False)
    if proc.returncode != 0:
        return ""
    return "sha256:" + hashlib.sha256(proc.stdout).hexdigest()


def discover_direct_callers(repo_root: Path, go_files: list[str]) -> tuple[list[str], list[str]]:
    """Given repo-relative Go file paths, return (target_pkgs, direct_caller_pkgs).

    Uses `go list` on the main module. Target packages are returned as `./pkg` relative
    paths; direct caller packages are main-module packages whose Imports, TestImports,
    or XTestImports directly reference any target package.
    """
    go_mod = repo_root / "go.mod"
    if not go_mod.is_file() or not go_files:
        return [], []

    module_path = ""
    for line in go_mod.read_text(encoding="utf-8").splitlines():
        m = re.match(r"^\s*module\s+(\S+)", line)
        if m:
            module_path = m.group(1)
            break
    if not module_path:
        return [], []

    target_rel_dirs: set[str] = set()
    for gf in go_files:
        if not gf.endswith(".go") or "*" in gf:
            continue
        p = Path(gf)
        parent = p.parent.as_posix()
        if parent == ".":
            target_rel_dirs.add(".")
        elif (repo_root / parent).is_dir():
            target_rel_dirs.add(parent)

    if not target_rel_dirs:
        return [], []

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
            "-json=ImportPath,Imports,TestImports,XTestImports",
            "./...",
        ],
        cwd=repo_root,
        check=False,
    )
    if proc.returncode != 0:
        return target_pkgs, []

    decoder = json.JSONDecoder()
    text = proc.stdout
    idx = 0
    n = len(text)
    callers: set[str] = set()
    while idx < n:
        while idx < n and text[idx].isspace():
            idx += 1
        if idx >= n:
            break
        obj, idx = decoder.raw_decode(text, idx)
        imp_path = obj.get("ImportPath", "")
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

    return target_pkgs, sorted(callers)


def find_baseline_hits(repo_root: Path, owned_go_files: list[str]) -> list[dict[str, Any]]:
    """Find existing baseline.toml entries mentioning any owned Go file (grouped per baseline/file)."""
    if not owned_go_files:
        return []
    wanted = set(owned_go_files)
    grouped: dict[tuple[str, str, str], int] = {}
    file_re = re.compile(r'^\s*file\s*=\s*"([^"]+)"')
    check_re = re.compile(r'^\s*check\s*=\s*"([^"]+)"')
    for tool_name, rel_path in BASELINE_FILES:
        p = repo_root / rel_path
        if not p.is_file():
            continue
        cur_check = ""
        for raw in p.read_text(encoding="utf-8", errors="replace").splitlines():
            if raw.strip().startswith("[["):
                cur_check = ""
                continue
            cm = check_re.match(raw)
            if cm:
                cur_check = cm.group(1)
            fm = file_re.match(raw)
            if fm and fm.group(1) in wanted:
                key = (rel_path, tool_name, fm.group(1))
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
            if fnmatch.fnmatchcase(f, pat):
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
    return commits[0][:10]


def slugify(text: str) -> str:
    s = re.sub(r"[^A-Za-z0-9._-]+", "-", text.strip()).strip("-").lower()
    return s or "unit"


def build_work_order(
    *,
    repo_root: Path,
    upstream_repo: Path,
    rev_range: str | None,
    commits: list[str],
    group_id: str | None = None,
    diff_out: Path | None = None,
    repo_name: str = "PiG",
    env_wrapper: str = "automation/ci/with-isolated-pig-home.sh",
) -> dict[str, Any]:
    repo_root = repo_root.resolve()
    if not (repo_root / ".git").exists() and not (repo_root / "go.mod").exists():
        raise WorkOrderError(f"repo root does not look like a git/Go repo: {repo_root}")

    port_map_path = repo_root / "docs" / "parity" / "PORT_MAP.md"
    port_map = parse_port_map(port_map_path)
    in_scope_dirs = load_in_scope_dirs(repo_root)
    test_mapping = load_test_mapping(repo_root)

    ordered_commits, base_up_sha, head_up_sha = resolve_commits(
        upstream_repo, rev_range=rev_range, commits=commits
    )

    subjects: list[str] = []
    for sha in ordered_commits:
        subj = _git_upstream(upstream_repo, ["show", "-s", "--format=%s", sha]).strip()
        subjects.append(subj)

    work_id = derive_group_id(group_id, subjects, ordered_commits)
    slug = slugify(work_id)

    base_branch = _git_repo(repo_root, ["rev-parse", "--abbrev-ref", "HEAD"]).strip()
    base_sha = _git_repo(repo_root, ["rev-parse", "HEAD"]).strip()

    diff_text, status_map = compute_net_diff(
        upstream_repo,
        commits=ordered_commits,
        base_sha=base_up_sha,
        head_sha=head_up_sha,
        in_scope_dirs=in_scope_dirs,
        use_range_diff=bool(rev_range),
    )
    marks = analyze_diff_marks(diff_text)

    if diff_out is not None:
        diff_out.parent.mkdir(parents=True, exist_ok=True)
        diff_out.write_text(diff_text, encoding="utf-8")
        diff_file_value = str(diff_out)
    else:
        diff_file_value = f"work-orders/{slug}.patch"

    src_paths = sorted(p for p in status_map if classify_file(p) == "src")
    test_paths = sorted(p for p in status_map if classify_file(p) == "test")
    doc_paths = sorted(p for p in status_map if classify_file(p) == "doc")

    ports_targets = find_ports_comment_targets(repo_root, src_paths)

    changed_src_files: list[dict[str, Any]] = []
    owned_go_set: set[str] = set()
    owned_test_set: set[str] = set()
    any_async = False
    any_public_api = False

    for p in src_paths:
        pm_status, pm_go = port_map.get(p, ("UNMAPPED", []))
        combined_go: list[str] = []
        seen_go: set[str] = set()
        for gf in [*pm_go, *ports_targets.get(p, [])]:
            if gf not in seen_go:
                seen_go.add(gf)
                combined_go.append(gf)
                if gf.endswith("_test.go"):
                    owned_test_set.add(gf)
                else:
                    owned_go_set.add(gf)
        has_async, is_pub = marks.get(p, (False, False))
        any_async = any_async or has_async
        any_public_api = any_public_api or is_pub
        changed_src_files.append({
            "path": p,
            "status": status_map[p],
            "port_map_status": pm_status,
            "go_targets": combined_go,
            "has_async_changes": has_async,
            "is_public_api_change": is_pub,
        })

    changed_test_files: list[dict[str, Any]] = []
    for p in test_paths:
        go_tests = test_mapping.get(p, [])
        for gt in go_tests:
            owned_test_set.add(gt)
        changed_test_files.append({
            "path": p,
            "status": status_map[p],
            "upstream_hash": blob_sha256(upstream_repo, head_up_sha, p),
            "mapped_go_tests": go_tests,
        })

    owned_go_files = sorted(owned_go_set)
    owned_test_files = sorted(owned_test_set)
    all_owned = owned_go_files + owned_test_files

    target_pkgs, direct_caller_pkgs = discover_direct_callers(repo_root, owned_go_files)
    baseline_hits = find_baseline_hits(repo_root, owned_go_files)
    os_ci_tiers = compute_os_ci_tiers(repo_root, all_owned)

    sdk_parity_required = any(
        f.startswith(("extensions/", "coding/extension/", "ai/", "agent/", "tui/"))
        for f in owned_go_files
    )
    sdk_targets = list(SDK_TARGETS_ALL) if sdk_parity_required else []

    read_only_context = sorted(set(src_paths + test_paths + doc_paths))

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
        gate_cmds.append("PIG_GATE_CACHE=0 make interface-go")
    if baseline_hits:
        gate_cmds.append("PIG_GATE_CACHE=0 make port-lint perf-lint")

    changelog_path = f"changelog.d/{slug}-{ordered_commits[-1][:10]}.md"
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
            "commit_sha": ordered_commits[-1],
            "base_sha": base_up_sha,
            "subject": subjects[0] if subjects else "",
            "subjects": subjects,
            "diff_file": diff_file_value,
            "net_diff_lines": len(diff_text.splitlines()),
            "changed_src_files": changed_src_files,
            "changed_test_files": changed_test_files,
            "changed_doc_files": doc_paths,
        },
        "targets": {
            "owned_go_files": owned_go_files,
            "owned_test_files": owned_test_files,
            "target_pkgs": target_pkgs,
            "direct_caller_pkgs": direct_caller_pkgs,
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


def render_yaml(order: dict[str, Any]) -> str:
    return yaml.safe_dump(order, sort_keys=False, allow_unicode=True, width=120)


def parse_args(argv: list[str]) -> argparse.Namespace:
    ap = argparse.ArgumentParser(
        description="Build a YAML port-factory work order from an upstream commit range or list."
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
        help="Optional file path to write the computed net upstream diff.",
    )
    ap.add_argument(
        "--output",
        "-o",
        default=None,
        help="Optional file path to write the YAML work order (defaults to stdout).",
    )
    return ap.parse_args(argv)


def main(argv: list[str] | None = None) -> int:
    ns = parse_args(sys.argv[1:] if argv is None else argv)
    try:
        repo_root = Path(ns.repo).expanduser().resolve()
        if not repo_root.is_dir():
            raise WorkOrderError(f"repo directory does not exist: {repo_root}")
        upstream_repo = resolve_upstream_repo(repo_root, ns.upstream_repo)
        diff_out = Path(ns.diff_out).expanduser() if ns.diff_out else None
        order = build_work_order(
            repo_root=repo_root,
            upstream_repo=upstream_repo,
            rev_range=ns.rev_range,
            commits=ns.commits,
            group_id=ns.group,
            diff_out=diff_out,
        )
        out_text = render_yaml(order)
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
