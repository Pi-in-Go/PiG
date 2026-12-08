#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Gate: check a worker's git diff against a port-factory work order.

Exits non-zero when:
  1. Any file touched in `base..head` (including both sides of renames/copies)
     is outside the work order's owned files (owned_go_files, owned_test_files,
     changelog_path, ledger_rows_path), or matches any forbidden_paths entry.
  2. Any added Go line in `base..head` introduces a placeholder:
       - panic(...) whose argument text contains todo, fixme, unimplemented,
         or not implemented (case-insensitive, including multiline / wrapped)
       - any added comment (// ... or /* ... */) containing TODO, FIXME, or XXX
         (case-insensitive)
       - any added errors.New / fmt.Errorf containing "not implemented"
         (case-insensitive)
       - any added t.Skip / b.Skip (including Skipf, SkipNow) outside *_test.go
  3. Any symbol listed in `targets.required_symbols` (or top-level
     `required_symbols`) is absent from the owned Go files at `head`.

Fails closed on empty ranges, non-ancestor bases, orders owning nothing,
wrong-type array entries, or missing/malformed JSON. Prints one line per finding.
"""
from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
from pathlib import Path
from typing import Any

_PANIC_KEYWORD_RE = re.compile(
    r"\b(?:todo|fixme|unimplemented|not\s+(?:yet\s+)?implemented)\b",
    re.IGNORECASE,
)
_COMMENT_PLACEHOLDER_RE = re.compile(r"\b(?:todo|fixme|xxx)\b", re.IGNORECASE)
_ERR_NOT_IMPL_RE = re.compile(
    r"\b(?:errors\.New|fmt\.Errorf)\s*\([^)]*not\s+(?:yet\s+)?implemented",
    re.IGNORECASE | re.DOTALL,
)
_SKIP_CALL_RE = re.compile(r"\b[tb]\.Skip(?:f|Now)?\s*\(")
_HUNK_RE = re.compile(r"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@")


class ScopeCheckError(RuntimeError):
    """Raised when inputs or git state are missing or invalid."""


def _run_git(repo_root: Path, args: list[str]) -> str:
    proc = subprocess.run(
        ["git", "-c", "core.quotePath=false", "-C", str(repo_root), *args],
        text=True,
        capture_output=True,
        check=False,
    )
    if proc.returncode != 0:
        msg = proc.stderr.strip() or proc.stdout.strip() or f"exit status {proc.returncode}"
        raise ScopeCheckError(f"git {' '.join(args)} failed: {msg}")
    return proc.stdout


def _is_ancestor(repo_root: Path, ancestor: str, descendant: str) -> bool:
    proc = subprocess.run(
        ["git", "-C", str(repo_root), "merge-base", "--is-ancestor", ancestor, descendant],
        text=True,
        capture_output=True,
        check=False,
    )
    return proc.returncode == 0


def _normalize_rel_path(path: str) -> str:
    norm = path.strip()
    while norm.startswith("./"):
        norm = norm[2:]
    return norm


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


def _matches_path_rule(file_path: str, rule: str) -> bool:
    norm_file = _normalize_rel_path(file_path)
    norm_rule = _normalize_rel_path(rule)
    if not norm_file or not norm_rule:
        return False
    if norm_rule.endswith("/"):
        return norm_file.startswith(norm_rule)
    if any(ch in norm_rule for ch in "*?["):
        return _glob_to_regex(norm_rule).match(norm_file) is not None
    return norm_file == norm_rule


def load_work_order(path: Path) -> dict[str, Any]:
    if not path.is_file():
        raise ScopeCheckError(f"work order file not found: {path}")
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise ScopeCheckError(f"failed to parse work order JSON {path}: {exc}") from exc
    if not isinstance(data, dict):
        raise ScopeCheckError(f"work order JSON must be an object: {path}")
    targets = data.get("targets")
    if not isinstance(targets, dict) or not targets:
        raise ScopeCheckError(f"work order JSON missing non-empty 'targets' object: {path}")
    return data


def _validate_string_list(value: Any, field_name: str) -> list[str]:
    if value is None:
        return []
    if not isinstance(value, list):
        raise ScopeCheckError(f"{field_name} must be a list")
    out: list[str] = []
    for idx, item in enumerate(value):
        if not isinstance(item, str) or not item.strip():
            raise ScopeCheckError(
                f"{field_name}[{idx}] must be a non-empty string, got {type(item).__name__}: {item!r}"
            )
        out.append(item.strip())
    return out


def _collect_allowed_and_forbidden(order: dict[str, Any]) -> tuple[list[str], list[str], list[str]]:
    """Return (allowed_paths, forbidden_paths, owned_go_files)."""
    targets = order.get("targets")
    if not isinstance(targets, dict) or not targets:
        raise ScopeCheckError("work order targets must be a non-empty object")
    constraints = order.get("constraints")
    if constraints is None:
        constraints = {}
    if not isinstance(constraints, dict):
        raise ScopeCheckError("work order constraints must be an object")

    owned_go = _validate_string_list(targets.get("owned_go_files"), "targets.owned_go_files")
    owned_test = _validate_string_list(targets.get("owned_test_files"), "targets.owned_test_files")
    if not owned_go and not owned_test:
        raise ScopeCheckError(
            "work order owns nothing: targets.owned_go_files and targets.owned_test_files are both empty"
        )

    allowed: list[str] = [*owned_go, *owned_test]
    for key in ("changelog_path", "ledger_rows_path"):
        v = constraints.get(key)
        if v is not None:
            if not isinstance(v, str) or not v.strip():
                raise ScopeCheckError(
                    f"constraints.{key} must be a non-empty string, got {type(v).__name__}: {v!r}"
                )
            allowed.append(v.strip())

    forbidden = _validate_string_list(targets.get("forbidden_paths"), "targets.forbidden_paths")
    return allowed, forbidden, owned_go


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
    for idx, item in enumerate(raw):
        if isinstance(item, str) and item.strip():
            out.append(item.strip())
        elif isinstance(item, dict):
            name = item.get("name")
            if not isinstance(name, str) or not name.strip():
                raise ScopeCheckError(
                    f"required_symbols[{idx}].name must be a non-empty string, got {name!r}"
                )
            file_hint = item.get("file", "")
            if file_hint is None:
                file_hint = ""
            if not isinstance(file_hint, str):
                raise ScopeCheckError(
                    f"required_symbols[{idx}].file must be a string, got {type(file_hint).__name__}"
                )
            fh = file_hint.strip()
            out.append(f"{fh}:{name.strip()}" if fh else name.strip())
        else:
            raise ScopeCheckError(
                f"required_symbols[{idx}] must be a non-empty string or object, "
                f"got {type(item).__name__}: {item!r}"
            )
    return out


def _strip_go_comments_and_strings(src: str) -> str:
    """Replace Go comments and string/rune literals with spaces, preserving newlines.

    Properly lexes raw backtick strings, double-quoted strings, rune literals,
    line comments, and block comments in a single pass so `/*` inside a string
    literal or a declaration inside a raw string is handled accurately.
    """
    out: list[str] = []
    i = 0
    n = len(src)
    while i < n:
        ch = src[i]
        # Line comment
        if ch == "/" and i + 1 < n and src[i + 1] == "/":
            i += 2
            while i < n and src[i] != "\n":
                i += 1
            out.append(" ")
            continue
        # Block comment
        if ch == "/" and i + 1 < n and src[i + 1] == "*":
            i += 2
            while i + 1 < n and not (src[i] == "*" and src[i + 1] == "/"):
                if src[i] == "\n":
                    out.append("\n")
                i += 1
            i = min(i + 2, n)
            out.append(" ")
            continue
        # Raw backtick string
        if ch == "`":
            i += 1
            out.append(" ")
            while i < n and src[i] != "`":
                if src[i] == "\n":
                    out.append("\n")
                i += 1
            if i < n:
                i += 1
            continue
        # Double-quoted string
        if ch == '"':
            i += 1
            out.append(" ")
            while i < n and src[i] != '"':
                if src[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                if src[i] == "\n":
                    out.append("\n")
                i += 1
            if i < n:
                i += 1
            continue
        # Rune literal
        if ch == "'":
            i += 1
            out.append(" ")
            while i < n and src[i] != "'":
                if src[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                if src[i] == "\n":
                    out.append("\n")
                i += 1
            if i < n:
                i += 1
            continue
        out.append(ch)
        i += 1
    return "".join(out)


def _find_grouped_const_var_symbols(clean_src: str) -> set[str]:
    """Extract identifier names declared inside top-level `const (...)` / `var (...)` blocks."""
    names: set[str] = set()
    block_re = re.compile(r"^(?:const|var)\s*\(", re.MULTILINE)
    ident_re = re.compile(r"^\s*([A-Za-z_][A-Za-z0-9_]*(?:\s*,\s*[A-Za-z_][A-Za-z0-9_]*)*)")
    for m in block_re.finditer(clean_src):
        pos = m.end()
        depth = 1
        start = pos
        n = len(clean_src)
        while pos < n and depth > 0:
            c = clean_src[pos]
            if c == "(":
                depth += 1
            elif c == ")":
                depth -= 1
            pos += 1
        body = clean_src[start : pos - 1]
        for line in body.splitlines():
            stripped = line.strip()
            if not stripped:
                continue
            im = ident_re.match(stripped)
            if im:
                for ident in im.group(1).split(","):
                    names.add(ident.strip())
    return names


def _symbol_present(clean_src: str, symbol_name: str) -> bool:
    """Return True if `symbol_name` (or `Receiver.Method`) is declared in `clean_src`."""
    if "." in symbol_name:
        recv, method = symbol_name.split(".", 1)
        recv_esc = re.escape(recv)
        method_esc = re.escape(method)
        pat = re.compile(
            rf"^\s*func\s*\(\s*[A-Za-z_][A-Za-z0-9_]*\s+\*?{recv_esc}(?:\[[^\]]+\])?\s*\)\s*{method_esc}\b"
            rf"|^\s*func\s*\(\s*\*?{recv_esc}(?:\[[^\]]+\])?\s*\)\s*{method_esc}\b",
            re.MULTILINE,
        )
        return pat.search(clean_src) is not None

    esc = re.escape(symbol_name)
    pat = re.compile(
        rf"^\s*(?:func(?:\s*\([^)]*\))?\s+{esc}\b"
        rf"|type\s+{esc}\b"
        rf"|(?:var|const)\s+{esc}\b"
        rf")",
        re.MULTILINE,
    )
    if pat.search(clean_src) is not None:
        return True
    return symbol_name in _find_grouped_const_var_symbols(clean_src)


def _parse_name_status_z(output: str) -> list[tuple[str, str, str | None]]:
    """Parse `git diff --name-status -z` output into [(status_code, path1, path2_or_None)]."""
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


def _parse_unified_diff_added_hunks(diff_text: str) -> dict[str, list[list[tuple[int, str]]]]:
    """Parse unified diff strictly by hunk line counts.

    Returns `{file_path: [hunk_added_lines, ...]}` where each hunk is a list of
    `(line_number, added_line_text)` pairs. Tracking remaining old/new counts per
    hunk guarantees that added source lines like `++ /dev/null` or `diff --git ...`
    inside raw strings are never mistaken for diff headers.
    """
    files: dict[str, list[list[tuple[int, str]]]] = {}
    lines = diff_text.splitlines()
    i = 0
    n = len(lines)
    current_file: str | None = None
    in_header = False

    while i < n:
        line = lines[i]
        if line.startswith("diff --git "):
            current_file = None
            in_header = True
            i += 1
            continue

        if in_header:
            if line.startswith("+++ "):
                target = line[4:].strip()
                if target == "/dev/null":
                    current_file = None
                else:
                    current_file = target[2:] if target.startswith("b/") else target
                i += 1
                continue
            hm = _HUNK_RE.match(line)
            if hm:
                in_header = False
                # Fall through to hunk processing below.
            else:
                i += 1
                continue

        hm = _HUNK_RE.match(line)
        if hm:
            old_rem = int(hm.group(2)) if hm.group(2) is not None else 1
            new_line = int(hm.group(3))
            new_rem = int(hm.group(4)) if hm.group(4) is not None else 1
            i += 1
            hunk_added: list[tuple[int, str]] = []
            while i < n and (old_rem > 0 or new_rem > 0):
                hline = lines[i]
                if hline.startswith("\\"):
                    # "\ No newline at end of file" does not consume old/new counts.
                    i += 1
                    continue
                if hline.startswith("+"):
                    hunk_added.append((new_line, hline[1:]))
                    new_line += 1
                    new_rem -= 1
                elif hline.startswith("-"):
                    old_rem -= 1
                elif hline.startswith(" "):
                    old_rem -= 1
                    new_line += 1
                    new_rem -= 1
                else:
                    # Unexpected line (e.g. empty context line if trailing space stripped)
                    old_rem -= 1
                    new_line += 1
                    new_rem -= 1
                i += 1
            if current_file is not None and hunk_added:
                files.setdefault(current_file, []).append(hunk_added)
            continue

        i += 1

    return files


def _scan_added_go_hunk(file_path: str, hunk_lines: list[tuple[int, str]]) -> list[str]:
    """Scan added lines from a single Go diff hunk for placeholders."""
    findings: list[str] = []
    if not hunk_lines:
        return findings

    is_test_file = file_path.endswith("_test.go")

    # Join the hunk's added lines with newlines while tracking line-number mapping.
    line_nums = [ln for ln, _ in hunk_lines]
    raw_lines = [txt for _, txt in hunk_lines]
    joined = "\n".join(raw_lines)

    # Compute byte/char offsets for each line start in `joined`.
    line_starts: list[int] = []
    pos = 0
    for txt in raw_lines:
        line_starts.append(pos)
        pos += len(txt) + 1

    def offset_to_line(offset: int) -> tuple[int, str]:
        lo, hi = 0, len(line_starts) - 1
        while lo < hi:
            mid = (lo + hi + 1) // 2
            if line_starts[mid] <= offset:
                lo = mid
            else:
                hi = mid - 1
        return line_nums[lo], raw_lines[lo]

    reported: set[tuple[int, str]] = set()

    def report(offset: int, kind: str) -> None:
        ln, txt = offset_to_line(offset)
        key = (ln, kind)
        if key not in reported:
            reported.add(key)
            findings.append(f"PLACEHOLDER {file_path}:{ln} ({kind}): {txt.strip()}")

    # 1. Lex comments vs code in the added hunk so we accurately catch comments
    #    (// ... and /* ... */) and don't confuse comments with string contents.
    i = 0
    n = len(joined)
    code_chars: list[str] = []
    while i < n:
        ch = joined[i]
        # Line comment
        if ch == "/" and i + 1 < n and joined[i + 1] == "/":
            start = i
            i += 2
            while i < n and joined[i] != "\n":
                i += 1
            comment_text = joined[start:i]
            if _COMMENT_PLACEHOLDER_RE.search(comment_text):
                report(start, "todo-comment")
            code_chars.append(" " * (i - start))
            continue
        # Block comment
        if ch == "/" and i + 1 < n and joined[i + 1] == "*":
            start = i
            i += 2
            while i + 1 < n and not (joined[i] == "*" and joined[i + 1] == "/"):
                i += 1
            i = min(i + 2, n)
            comment_text = joined[start:i]
            if _COMMENT_PLACEHOLDER_RE.search(comment_text):
                report(start, "todo-comment")
            code_chars.append("".join("\n" if c == "\n" else " " for c in comment_text))
            continue
        # Raw string literal: keep content intact so panic(`TODO`) is visible,
        # but skip comment-like sequences inside it.
        if ch == "`":
            start = i
            i += 1
            while i < n and joined[i] != "`":
                i += 1
            if i < n:
                i += 1
            code_chars.append(joined[start:i])
            continue
        # Double-quoted string literal
        if ch == '"':
            start = i
            i += 1
            while i < n and joined[i] != '"':
                if joined[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                i += 1
            if i < n:
                i += 1
            code_chars.append(joined[start:i])
            continue
        # Rune literal
        if ch == "'":
            start = i
            i += 1
            while i < n and joined[i] != "'":
                if joined[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                i += 1
            if i < n:
                i += 1
            code_chars.append(joined[start:i])
            continue
        code_chars.append(ch)
        i += 1

    code_no_comments = "".join(code_chars)

    # 2. Scan for panic(...) calls with balanced parens, flagging placeholder text
    #    anywhere inside the panic argument (including multiline / fmt.Sprintf / errors.New).
    panic_spans: list[tuple[int, int]] = []
    for pm in re.finditer(r"\bpanic\s*\(", code_no_comments):
        arg_start = pm.end()
        depth = 1
        j = arg_start
        in_str: str | None = None
        while j < len(code_no_comments) and depth > 0:
            c = code_no_comments[j]
            if in_str is not None:
                if in_str == "`":
                    if c == "`":
                        in_str = None
                else:
                    if c == "\\" and j + 1 < len(code_no_comments):
                        j += 2
                        continue
                    if c == in_str:
                        in_str = None
            else:
                if c in ('"', "'", "`"):
                    in_str = c
                elif c == "(":
                    depth += 1
                elif c == ")":
                    depth -= 1
            j += 1
        arg_text = code_no_comments[arg_start : j - 1]
        if _PANIC_KEYWORD_RE.search(arg_text):
            report(pm.start(), "placeholder-panic")
            panic_spans.append((pm.start(), j))

    # 3. Scan for errors.New / fmt.Errorf containing "not implemented" (skip spans already reported as panic).
    for em in _ERR_NOT_IMPL_RE.finditer(code_no_comments):
        if any(s <= em.start() < e for s, e in panic_spans):
            continue
        report(em.start(), "not-implemented-error")
    if not is_test_file:
        for sm in _SKIP_CALL_RE.finditer(code_no_comments):
            report(sm.start(), "skip-outside-test")

    return findings


def check_scope(repo_root: Path, order: dict[str, Any], rev_range: str) -> list[str]:
    """Run all scope, placeholder, and required-symbol checks. Returns list of finding lines."""
    if ".." not in rev_range or "..." in rev_range:
        raise ScopeCheckError(f"git range must be <base>..<head>, got: {rev_range!r}")
    base_spec, head_spec = rev_range.split("..", 1)
    if not base_spec or not head_spec:
        raise ScopeCheckError(f"invalid git range: {rev_range!r}")

    base_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{base_spec}^{{commit}}"]).strip()
    head_sha = _run_git(repo_root, ["rev-parse", "--verify", f"{head_spec}^{{commit}}"]).strip()

    if base_sha == head_sha:
        raise ScopeCheckError(f"empty git range: {base_spec} and {head_spec} resolve to the same commit {head_sha}")
    if not _is_ancestor(repo_root, base_sha, head_sha):
        raise ScopeCheckError(
            f"base commit {base_spec} ({base_sha[:12]}) is not an ancestor of head {head_spec} ({head_sha[:12]})"
        )

    allowed, forbidden, owned_go_files = _collect_allowed_and_forbidden(order)
    findings: list[str] = []

    # 1. File ownership & forbidden path checks (checking BOTH sides of renames/copies).
    ns_out = _run_git(repo_root, ["diff", "--name-status", "-z", "-M", f"{base_sha}..{head_sha}"])
    entries = _parse_name_status_z(ns_out)
    if not entries:
        raise ScopeCheckError(f"empty diff between {base_sha[:12]} and {head_sha[:12]}")

    touched_paths: list[str] = []
    seen_touched: set[str] = set()
    head_existing_paths: list[str] = []
    for status, p1, p2 in entries:
        paths_to_check = [p1, p2] if p2 is not None else [p1]
        for p in paths_to_check:
            if p not in seen_touched:
                seen_touched.add(p)
                touched_paths.append(p)
        if not status.startswith("D"):
            dest = p2 if p2 is not None else p1
            if dest not in head_existing_paths:
                head_existing_paths.append(dest)

    for path in touched_paths:
        matched_forbidden = next((r for r in forbidden if _matches_path_rule(path, r)), None)
        if matched_forbidden is not None:
            findings.append(f"FORBIDDEN_PATH {path} (matches {matched_forbidden})")
            continue
        if not any(_matches_path_rule(path, r) for r in allowed):
            findings.append(f"OUT_OF_SCOPE {path}")

    # 2. Placeholder scan on added Go lines, parsed strictly by hunk line counts.
    diff_out = _run_git(
        repo_root,
        ["diff", "--no-color", "--unified=0", f"{base_sha}..{head_sha}", "--", "*.go"],
    )
    added_by_file = _parse_unified_diff_added_hunks(diff_out)
    for file_path, hunks in added_by_file.items():
        for hunk in hunks:
            findings.extend(_scan_added_go_hunk(file_path, hunk))

    # 3. Required symbol presence check at head_sha.
    required_symbols = _collect_required_symbols(order)
    if required_symbols:
        candidate_files: list[str] = []
        for gf in owned_go_files:
            if gf.endswith(".go") and not any(ch in gf for ch in "*?["):
                candidate_files.append(gf)
        for gf in head_existing_paths:
            if gf.endswith(".go") and not gf.endswith("_test.go") and gf not in candidate_files:
                candidate_files.append(gf)

        file_cache: dict[str, str] = {}

        def get_clean_source(path: str) -> str:
            if path not in file_cache:
                proc = subprocess.run(
                    ["git", "-c", "core.quotePath=false", "-C", str(repo_root), "show", f"{head_sha}:{path}"],
                    text=True,
                    capture_output=True,
                    check=False,
                )
                file_cache[path] = (
                    _strip_go_comments_and_strings(proc.stdout) if proc.returncode == 0 else ""
                )
            return file_cache[path]

        for spec in required_symbols:
            if ":" in spec:
                file_hint, sym_name = spec.split(":", 1)
                search_files = [file_hint]
            else:
                sym_name = spec
                search_files = candidate_files
            found = any(_symbol_present(get_clean_source(f), sym_name) for f in search_files)
            if not found:
                findings.append(f"MISSING_SYMBOL {spec}")

    return findings


def parse_args(argv: list[str]) -> argparse.Namespace:
    ap = argparse.ArgumentParser(
        description="Verify a git range stays within a JSON work order's scope, has no placeholders, and defines required symbols."
    )
    ap.add_argument(
        "--work-order",
        required=True,
        help="Path to the JSON work order file.",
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
