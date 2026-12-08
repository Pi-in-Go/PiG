#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Gate: check a worker's git diff against a port-factory work order.

Exits non-zero when:
  1. Any file touched in `base..head` is outside the work order's owned files
     (owned_go_files, owned_test_files, changelog_path, ledger_rows_path), or
     matches any forbidden_paths entry.
  2. Any added Go line in `base..head` introduces a placeholder:
       - panic("TODO"...) or panic("not implemented"...) (case-insensitive)
       - a bare TODO or FIXME comment (e.g. `// TODO`, `// FIXME`, `/* TODO */`)
  3. Any symbol listed in `targets.required_symbols` (or top-level `required_symbols`)
     is absent from the owned Go files at `head`.

Prints one line per finding. Fails closed on missing or invalid input.
"""
from __future__ import annotations

import argparse
import fnmatch
import re
import subprocess
import sys
from pathlib import Path
from typing import Any

import yaml

PLACEHOLDER_PATTERNS: list[tuple[str, re.Pattern[str]]] = [
    (
        "placeholder-panic",
        re.compile(r'\bpanic\s*\(\s*["`](?:todo|not\s+implemented)\b', re.IGNORECASE),
    ),
    (
        "todo-comment",
        re.compile(r"(?://|/\*)\s*(?:TODO|FIXME)\b"),
    ),
]


class ScopeCheckError(RuntimeError):
    """Raised when inputs or git state are missing or invalid."""


def _run_git(repo_root: Path, args: list[str]) -> str:
    proc = subprocess.run(
        ["git", "-C", str(repo_root), *args],
        text=True,
        capture_output=True,
        check=False,
    )
    if proc.returncode != 0:
        msg = proc.stderr.strip() or proc.stdout.strip() or f"exit status {proc.returncode}"
        raise ScopeCheckError(f"git {' '.join(args)} failed: {msg}")
    return proc.stdout


def load_work_order(path: Path) -> dict[str, Any]:
    if not path.is_file():
        raise ScopeCheckError(f"work order file not found: {path}")
    try:
        data = yaml.safe_load(path.read_text(encoding="utf-8"))
    except yaml.YAMLError as exc:
        raise ScopeCheckError(f"failed to parse work order YAML {path}: {exc}") from exc
    if not isinstance(data, dict):
        raise ScopeCheckError(f"work order YAML must be a mapping: {path}")
    targets = data.get("targets")
    if not isinstance(targets, dict):
        raise ScopeCheckError(f"work order YAML missing 'targets' mapping: {path}")
    return data


def _matches_path_rule(file_path: str, rule: str) -> bool:
    norm_file = file_path.lstrip("./")
    norm_rule = rule.lstrip("./")
    if not norm_rule:
        return False
    if norm_rule.endswith("/"):
        return norm_file.startswith(norm_rule)
    if any(ch in norm_rule for ch in "*?["):
        return fnmatch.fnmatchcase(norm_file, norm_rule)
    return norm_file == norm_rule


def _collect_allowed_and_forbidden(order: dict[str, Any]) -> tuple[list[str], list[str]]:
    targets = order.get("targets") or {}
    constraints = order.get("constraints") or {}
    allowed: list[str] = []
    for key in ("owned_go_files", "owned_test_files"):
        vals = targets.get(key) or []
        if not isinstance(vals, list):
            raise ScopeCheckError(f"targets.{key} must be a list")
        for v in vals:
            if isinstance(v, str) and v.strip():
                allowed.append(v.strip())
    for key in ("changelog_path", "ledger_rows_path"):
        v = constraints.get(key)
        if isinstance(v, str) and v.strip():
            allowed.append(v.strip())

    forbidden_raw = targets.get("forbidden_paths") or []
    if not isinstance(forbidden_raw, list):
        raise ScopeCheckError("targets.forbidden_paths must be a list")
    forbidden = [v.strip() for v in forbidden_raw if isinstance(v, str) and v.strip()]
    return allowed, forbidden


def _collect_required_symbols(order: dict[str, Any]) -> list[str]:
    targets = order.get("targets") or {}
    raw = targets.get("required_symbols")
    if raw is None:
        raw = order.get("required_symbols")
    if raw is None:
        return []
    if not isinstance(raw, list):
        raise ScopeCheckError("required_symbols must be a list")
    out: list[str] = []
    for item in raw:
        if isinstance(item, str) and item.strip():
            out.append(item.strip())
        elif isinstance(item, dict) and item.get("name"):
            name = str(item["name"]).strip()
            file_hint = str(item.get("file", "")).strip()
            out.append(f"{file_hint}:{name}" if file_hint else name)
    return out


def _symbol_regex(symbol_name: str) -> re.Pattern[str]:
    """Build a regex matching a Go declaration of `symbol_name` or `Receiver.Method`."""
    if "." in symbol_name:
        recv, method = symbol_name.split(".", 1)
        recv_esc = re.escape(recv)
        method_esc = re.escape(method)
        return re.compile(
            rf"^\s*func\s*\(\s*[A-Za-z_][A-Za-z0-9_]*\s+\*?{recv_esc}(?:\[[^\]]+\])?\s*\)\s*{method_esc}\b"
            rf"|^\s*func\s*\(\s*\*?{recv_esc}(?:\[[^\]]+\])?\s*\)\s*{method_esc}\b",
            re.MULTILINE,
        )
    esc = re.escape(symbol_name)
    return re.compile(
        rf"^\s*(?:func(?:\s*\([^)]*\))?\s+{esc}\b"
        rf"|type\s+{esc}\b"
        rf"|(?:var|const)\s+{esc}\b"
        rf"|{esc}\s*(?:=|[A-Za-z_*\[])"  # inside grouped const/var block
        rf")",
        re.MULTILINE,
    )


def _strip_go_comments_for_symbol_scan(src: str) -> str:
    # Remove /* ... */ and // ... comments so commented-out declarations don't satisfy required_symbols.
    no_block = re.sub(r"/\*.*?\*/", "", src, flags=re.DOTALL)
    return re.sub(r"//[^\n]*", "", no_block)


def check_scope(repo_root: Path, order: dict[str, Any], rev_range: str) -> list[str]:
    """Run all scope, placeholder, and required-symbol checks. Returns list of finding lines."""
    if ".." not in rev_range:
        raise ScopeCheckError(f"git range must be <base>..<head>, got: {rev_range!r}")
    base_spec, head_spec = rev_range.split("..", 1)
    if not base_spec or not head_spec:
        raise ScopeCheckError(f"invalid git range: {rev_range!r}")

    base_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{base_spec}^{{commit}}"]).strip()
    head_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{head_spec}^{{commit}}"]).strip()

    allowed, forbidden = _collect_allowed_and_forbidden(order)
    findings: list[str] = []

    # 1. File ownership & forbidden path checks.
    names_out = _run_git(repo_root, ["diff", "--name-only", "-M", f"{base_sha}..{head_sha}"])
    touched_files = [line.strip() for line in names_out.splitlines() if line.strip()]

    for path in touched_files:
        matched_forbidden = next((r for r in forbidden if _matches_path_rule(path, r)), None)
        if matched_forbidden is not None:
            findings.append(f"FORBIDDEN_PATH {path} (matches {matched_forbidden})")
            continue
        if not any(_matches_path_rule(path, r) for r in allowed):
            findings.append(f"OUT_OF_SCOPE {path}")

    # 2. Placeholder scan on added Go lines.
    diff_out = _run_git(
        repo_root,
        ["diff", "--no-color", "--unified=0", f"{base_sha}..{head_sha}", "--", "*.go"],
    )
    current_file: str | None = None
    current_line = 0
    hunk_re = re.compile(r"^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@")
    for raw in diff_out.splitlines():
        if raw.startswith("+++ "):
            target = raw[4:].strip()
            if target == "/dev/null":
                current_file = None
            else:
                current_file = target[2:] if target.startswith("b/") else target
            continue
        hm = hunk_re.match(raw)
        if hm:
            current_line = int(hm.group(1))
            continue
        if current_file is None:
            continue
        if raw.startswith("+") and not raw.startswith("+++"):
            code_line = raw[1:]
            for kind, pat in PLACEHOLDER_PATTERNS:
                if pat.search(code_line):
                    findings.append(
                        f"PLACEHOLDER {current_file}:{current_line} ({kind}): {code_line.strip()}"
                    )
                    break
            current_line += 1

    # 3. Required symbol presence check at head_sha.
    required_symbols = _collect_required_symbols(order)
    if required_symbols:
        targets = order.get("targets") or {}
        candidate_files: list[str] = []
        for gf in (targets.get("owned_go_files") or []):
            if isinstance(gf, str) and gf.endswith(".go") and "*" not in gf:
                candidate_files.append(gf)
        for gf in touched_files:
            if gf.endswith(".go") and not gf.endswith("_test.go") and gf not in candidate_files:
                candidate_files.append(gf)

        file_cache: dict[str, str] = {}

        def get_clean_source(path: str) -> str:
            if path not in file_cache:
                proc = subprocess.run(
                    ["git", "-C", str(repo_root), "show", f"{head_sha}:{path}"],
                    text=True,
                    capture_output=True,
                    check=False,
                )
                file_cache[path] = (
                    _strip_go_comments_for_symbol_scan(proc.stdout) if proc.returncode == 0 else ""
                )
            return file_cache[path]

        for spec in required_symbols:
            if ":" in spec:
                file_hint, sym_name = spec.split(":", 1)
                search_files = [file_hint]
            else:
                sym_name = spec
                search_files = candidate_files
            pat = _symbol_regex(sym_name)
            found = any(pat.search(get_clean_source(f)) for f in search_files)
            if not found:
                findings.append(f"MISSING_SYMBOL {spec}")

    return findings


def parse_args(argv: list[str]) -> argparse.Namespace:
    ap = argparse.ArgumentParser(
        description="Verify a git range stays within a work order's scope, has no placeholders, and defines required symbols."
    )
    ap.add_argument(
        "--work-order",
        required=True,
        help="Path to the YAML work order file.",
    )
    ap.add_argument(
        "--range",
        dest="rev_range",
        required=True,
        help="Git commit range <base>..<head> to inspect.",
    )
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
            raise ScopeCheckError(f"repo directory does not exist: {repo_root}")
        order = load_work_order(Path(ns.work_order).expanduser())
        findings = check_scope(repo_root, order, ns.rev_range)
    except ScopeCheckError as exc:
        print(f"scope_check: error: {exc}", file=sys.stderr)
        return 2

    if findings:
        for line in findings:
            print(line)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
