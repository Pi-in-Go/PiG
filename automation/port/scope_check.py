#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Gate: check a worker's git diff against a port-factory work order.

Exits non-zero when:
  1. Any file touched in `base..head` (including both sides of renames/copies)
     is outside the work order's owned files (owned_go_files, owned_test_files,
     changelog_path, ledger_rows_path), or matches any forbidden_paths entry.
  2. Any owned file at `head` is turned into a symlink (mode 120000) or
     gitlink/submodule (mode 160000).
  3. Any added Go line in `base..head` introduces a placeholder:
       - panic(...) whose argument text contains todo, fixme, unimplemented,
         or not implemented (case-insensitive, including identifiers like
         errTODO / ErrNotImplemented, hyphenated/underscored forms, and
         multiline / nested-paren calls)
       - any added comment (// ... or /* ... */) containing TODO, FIXME, or XXX
         (case-insensitive, including joined tokens like TODOlater)
       - any added errors.New / fmt.Errorf containing "not implemented" /
         "not-implemented" / "notimplemented" / "unimplemented"
         (case-insensitive, with full balanced-paren parsing)
       - any added t.Skip / b.Skip (including Skipf, SkipNow) outside *_test.go
  4. Any symbol listed in `targets.required_symbols` or top-level
     `required_symbols` (unioned) is absent from top-level declarations of
     the owned Go files at `head` (ignoring `//go:build ignore` files).

Fails closed on empty ranges, non-ancestor bases, orders owning nothing,
overly broad ownership globs, duplicate JSON keys, wrong-type array entries,
or missing/malformed JSON. Prints one line per finding.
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

# Placeholder patterns (no leading/trailing \b blindness for identifiers/joined tokens).
_PANIC_KEYWORD_RE = re.compile(
    r"(?:todo|fixme|unimplemented|not[\s_-]*(?:yet[\s_-]*)?implemented)",
    re.IGNORECASE,
)
_COMMENT_PLACEHOLDER_RE = re.compile(
    r"(?:todo|fixme|xxx)",
    re.IGNORECASE,
)
_ERR_NOT_IMPL_KEYWORD_RE = re.compile(
    r"(?:unimplemented|not[\s_-]*(?:yet[\s_-]*)?implemented)",
    re.IGNORECASE,
)
_ERR_CALL_RE = re.compile(r"\b(?:errors\.New|fmt\.Errorf)\s*\(")
_PANIC_CALL_RE = re.compile(r"\bpanic\s*\(")
_SKIP_CALL_RE = re.compile(r"\b[tb]\.Skip(?:f|Now)?\s*\(")
_HUNK_RE = re.compile(r"^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@")

_GIT_DIFF_SAFE_FLAGS = ("--no-ext-diff", "--no-textconv", "--text")


class ScopeCheckError(RuntimeError):
    """Raised when inputs or git state are missing or invalid."""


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
        raise ScopeCheckError(f"git {' '.join(args)} failed: {msg}")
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
    trailing_slash = raw.endswith("/")
    norm = posixpath.normpath(raw)
    if norm == ".":
        return ""
    while norm.startswith("./"):
        norm = norm[2:]
    if trailing_slash and not norm.endswith("/"):
        norm += "/"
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
    norm_file = _normalize_rel_path(file_path).rstrip("/")
    norm_rule = _normalize_rel_path(rule)
    if not norm_file or not norm_rule:
        return False
    if norm_rule.endswith("/"):
        return norm_file.startswith(norm_rule)
    if any(ch in norm_rule for ch in "*?["):
        return _glob_to_regex(norm_rule).match(norm_file) is not None
    return norm_file == norm_rule


def _reject_duplicate_json_keys(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    obj: dict[str, Any] = {}
    for key, val in pairs:
        if key in obj:
            raise ScopeCheckError(f"duplicate JSON key in work order: {key!r}")
        obj[key] = val
    return obj


def _validate_owned_pattern(pattern: str, field_name: str) -> str:
    """Reject overly broad ownership patterns like `**`, `*`, `*.go`, `../...`, or `/`."""
    raw = pattern.strip()
    if not raw:
        raise ScopeCheckError(f"{field_name} contains empty path")
    if raw.startswith("/"):
        raise ScopeCheckError(f"{field_name} must be repo-relative, got: {raw!r}")
    norm = _normalize_rel_path(raw)
    if not norm or norm == ".." or norm.startswith("../") or "/../" in norm:
        raise ScopeCheckError(f"{field_name} escapes repository root: {raw!r}")
    if "**" in norm:
        raise ScopeCheckError(f"{field_name} rejects recursive '**' glob: {raw!r}")
    stripped = norm.rstrip("/")
    # Reject bare wildcards with no fixed directory prefix (e.g. `*`, `*.go`, `?`, `*.md`).
    if "/" not in stripped and any(ch in stripped for ch in "*?["):
        raise ScopeCheckError(f"{field_name} rejects overly broad root wildcard: {raw!r}")
    # Reject directory-wide catch-alls like `dir/*` or `dir/` as owned files.
    if norm.endswith("/") or stripped.endswith("/*"):
        raise ScopeCheckError(f"{field_name} rejects overly broad directory wildcard: {raw!r}")
    return norm


def load_work_order(path: Path) -> dict[str, Any]:
    if not path.is_file():
        raise ScopeCheckError(f"work order file not found: {path}")
    try:
        raw_text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as exc:
        raise ScopeCheckError(f"failed to read work order JSON {path}: {exc}") from exc
    try:
        data = json.loads(raw_text, object_pairs_hook=_reject_duplicate_json_keys)
    except json.JSONDecodeError as exc:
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


def _union_string_lists(order: dict[str, Any], key: str) -> list[str]:
    """Union `targets.<key>` and top-level `<key>` so neither can silently shadow the other."""
    targets = order.get("targets") or {}
    from_targets = _validate_string_list(targets.get(key), f"targets.{key}")
    from_top = _validate_string_list(order.get(key), key)
    out: list[str] = []
    seen: set[str] = set()
    for item in [*from_targets, *from_top]:
        if item not in seen:
            seen.add(item)
            out.append(item)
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

    raw_owned_go = _union_string_lists(order, "owned_go_files")
    raw_owned_test = _union_string_lists(order, "owned_test_files")
    if not raw_owned_go and not raw_owned_test:
        raise ScopeCheckError(
            "work order owns nothing: owned_go_files and owned_test_files are both empty"
        )

    owned_go = [_validate_owned_pattern(p, "owned_go_files") for p in raw_owned_go]
    owned_test = [_validate_owned_pattern(p, "owned_test_files") for p in raw_owned_test]

    allowed: list[str] = [*owned_go, *owned_test]
    for key in ("changelog_path", "ledger_rows_path"):
        v = constraints.get(key)
        if v is not None:
            if not isinstance(v, str) or not v.strip():
                raise ScopeCheckError(
                    f"constraints.{key} must be a non-empty string, got {type(v).__name__}: {v!r}"
                )
            allowed.append(_validate_owned_pattern(v, f"constraints.{key}"))

    forbidden = _union_string_lists(order, "forbidden_paths")
    return allowed, forbidden, owned_go


def _parse_required_symbols_list(raw: Any, field_name: str) -> list[str]:
    if raw is None:
        return []
    if not isinstance(raw, list):
        raise ScopeCheckError(f"{field_name} must be a list")
    out: list[str] = []
    for idx, item in enumerate(raw):
        if isinstance(item, str) and item.strip():
            out.append(item.strip())
        elif isinstance(item, dict):
            name = item.get("name")
            if not isinstance(name, str) or not name.strip():
                raise ScopeCheckError(
                    f"{field_name}[{idx}].name must be a non-empty string, got {name!r}"
                )
            file_hint = item.get("file", "")
            if file_hint is None:
                file_hint = ""
            if not isinstance(file_hint, str):
                raise ScopeCheckError(
                    f"{field_name}[{idx}].file must be a string, got {type(file_hint).__name__}"
                )
            fh = file_hint.strip()
            out.append(f"{fh}:{name.strip()}" if fh else name.strip())
        else:
            raise ScopeCheckError(
                f"{field_name}[{idx}] must be a non-empty string or object, "
                f"got {type(item).__name__}: {item!r}"
            )
    return out


def _collect_required_symbols(order: dict[str, Any]) -> list[str]:
    """Union `targets.required_symbols` and top-level `required_symbols`."""
    targets = order.get("targets") or {}
    from_targets = _parse_required_symbols_list(targets.get("required_symbols"), "targets.required_symbols")
    from_top = _parse_required_symbols_list(order.get("required_symbols"), "required_symbols")
    out: list[str] = []
    seen: set[str] = set()
    for sym in [*from_targets, *from_top]:
        if sym not in seen:
            seen.add(sym)
            out.append(sym)
    return out


def _has_build_ignore_tag(src: str) -> bool:
    """Return True if a Go source file has a `//go:build ignore` or `// +build ignore` constraint
    before the `package` declaration."""
    for raw in src.splitlines():
        s = raw.strip()
        if not s:
            continue
        if s.startswith("package ") or s.startswith("package\t"):
            return False
        if s.startswith("//go:build "):
            expr = s[len("//go:build "):].strip()
            if expr == "ignore":
                return True
        if s.startswith("// +build "):
            tags = s[len("// +build "):].strip().split()
            if "ignore" in tags:
                return True
    return False


def _strip_go_comments_and_strings(src: str) -> str:
    """Replace Go comments and string/rune literals with spaces, preserving exact length and newlines.

    Properly lexes raw backtick strings, double-quoted strings, rune literals,
    line comments, and block comments in a single pass so `/*` inside a string
    literal or a declaration inside a raw string is handled accurately, and every
    character offset matches `src` 1-to-1.
    """
    out: list[str] = []
    i = 0
    n = len(src)
    while i < n:
        ch = src[i]
        # Line comment
        if ch == "/" and i + 1 < n and src[i + 1] == "/":
            start = i
            i += 2
            while i < n and src[i] != "\n":
                i += 1
            out.append(" " * (i - start))
            continue
        # Block comment
        if ch == "/" and i + 1 < n and src[i + 1] == "*":
            start = i
            i += 2
            while i + 1 < n and not (src[i] == "*" and src[i + 1] == "/"):
                i += 1
            i = min(i + 2, n)
            out.append("".join("\n" if c == "\n" else " " for c in src[start:i]))
            continue
        # Raw backtick string
        if ch == "`":
            start = i
            i += 1
            while i < n and src[i] != "`":
                i += 1
            if i < n:
                i += 1
            out.append("".join("\n" if c == "\n" else " " for c in src[start:i]))
            continue
        # Double-quoted string
        if ch == '"':
            start = i
            i += 1
            while i < n and src[i] != '"':
                if src[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                i += 1
            if i < n:
                i += 1
            out.append("".join("\n" if c == "\n" else " " for c in src[start:i]))
            continue
        # Rune literal
        if ch == "'":
            start = i
            i += 1
            while i < n and src[i] != "'":
                if src[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                i += 1
            if i < n:
                i += 1
            out.append("".join("\n" if c == "\n" else " " for c in src[start:i]))
            continue
        out.append(ch)
        i += 1
    return "".join(out)


def _tokenize_go_clean(clean_src: str) -> list[tuple[str, str]]:
    """Tokenize comment/string-stripped Go source into `(kind, value)` tokens.

    Kinds: `IDENT`, `NL`, `SYM` (punctuation/operators).
    """
    tokens: list[tuple[str, str]] = []
    i = 0
    n = len(clean_src)
    while i < n:
        ch = clean_src[i]
        if ch == "\n":
            tokens.append(("NL", "\n"))
            i += 1
        elif ch in " \t\r\f\v":
            i += 1
        elif ch.isalpha() or ch == "_":
            j = i + 1
            while j < n and (clean_src[j].isalnum() or clean_src[j] == "_"):
                j += 1
            tokens.append(("IDENT", clean_src[i:j]))
            i = j
        else:
            tokens.append(("SYM", ch))
            i += 1
    return tokens


def _extract_top_level_go_symbols(raw_src: str) -> tuple[set[str], set[tuple[str, str]]]:
    """Extract top-level Go declarations from `raw_src`.

    Returns `(top_level_names, methods)` where:
      - `top_level_names` contains ONLY package-level (brace-depth 0) declarations:
          * `func Name(...)` (non-method functions ONLY — receiver methods excluded!)
          * `type Name ...` and grouped `type ( Name ... )`
          * `var Name ...` and grouped `var ( Name ... )` (ignoring struct literal keys at brace depth > 0)
          * `const Name ...` and grouped `const ( Name ... )`
      - `methods` contains `(ReceiverType, MethodName)` pairs from top-level
        `func (r *Recv) Method(...)` or `func (Recv) Method(...)`.

    Returns `(set(), set())` for files with `//go:build ignore` or `// +build ignore`.
    """
    if not raw_src or _has_build_ignore_tag(raw_src):
        return set(), set()

    clean_src = _strip_go_comments_and_strings(raw_src)
    tokens = _tokenize_go_clean(clean_src)
    n = len(tokens)
    top_names: set[str] = set()
    methods: set[tuple[str, str]] = set()

    def skip_balanced(idx: int, open_ch: str, close_ch: str) -> int:
        depth = 1
        idx += 1
        while idx < n and depth > 0:
            if tokens[idx][0] == "SYM":
                if tokens[idx][1] == open_ch:
                    depth += 1
                elif tokens[idx][1] == close_ch:
                    depth -= 1
            idx += 1
        return idx

    def skip_nl(idx: int) -> int:
        while idx < n and tokens[idx][0] == "NL":
            idx += 1
        return idx

    def parse_spec_list(idx: int, kw: str) -> int:
        """Parse inside `var (...)`, `const (...)`, or `type (...)` at top level.

        `idx` points right after `(`. Returns index after matching `)`.
        Tracks nested `()`, `{}`, `[]` so struct literal keys (`NewClient: 1`)
        or composite literals inside `var (...)` are NEVER mistaken for declared names.
        """
        paren_depth = 1
        brace_depth = 0
        bracket_depth = 0
        at_spec_start = True

        while idx < n and paren_depth > 0:
            kind, val = tokens[idx]
            if kind == "SYM":
                if val == "(":
                    paren_depth += 1
                    at_spec_start = False
                elif val == ")":
                    paren_depth -= 1
                    if paren_depth == 0:
                        return idx + 1
                elif val == "{":
                    brace_depth += 1
                    at_spec_start = False
                elif val == "}":
                    if brace_depth > 0:
                        brace_depth -= 1
                elif val == "[":
                    bracket_depth += 1
                    at_spec_start = False
                elif val == "]":
                    if bracket_depth > 0:
                        bracket_depth -= 1
                elif val == ";" and paren_depth == 1 and brace_depth == 0 and bracket_depth == 0:
                    at_spec_start = True
                else:
                    at_spec_start = False
                idx += 1
                continue

            if kind == "NL":
                if paren_depth == 1 and brace_depth == 0 and bracket_depth == 0:
                    at_spec_start = True
                idx += 1
                continue

            # kind == "IDENT"
            if at_spec_start and paren_depth == 1 and brace_depth == 0 and bracket_depth == 0:
                if kw == "type":
                    if val != "_":
                        top_names.add(val)
                    at_spec_start = False
                    idx += 1
                    continue
                # var / const: may be comma-separated `A, B = ...`
                if val != "_":
                    top_names.add(val)
                idx += 1
                while idx < n and tokens[idx] == ("SYM", ","):
                    idx += 1
                    idx = skip_nl(idx)
                    if idx < n and tokens[idx][0] == "IDENT":
                        if tokens[idx][1] != "_":
                            top_names.add(tokens[idx][1])
                        idx += 1
                at_spec_start = False
                continue

            at_spec_start = False
            idx += 1
        return idx

    i = 0
    brace_depth = 0
    while i < n:
        kind, val = tokens[i]
        if kind == "SYM":
            if val == "{":
                brace_depth += 1
            elif val == "}":
                if brace_depth > 0:
                    brace_depth -= 1
            i += 1
            continue

        if brace_depth != 0 or kind != "IDENT":
            i += 1
            continue

        if val == "func":
            j = skip_nl(i + 1)
            if j < n and tokens[j] == ("SYM", "("):
                # Receiver method: func (r *T[K]) Method(...) or func (*T) Method(...)
                recv_start = j + 1
                recv_end_after = skip_balanced(j, "(", ")")
                recv_tokens = tokens[recv_start : recv_end_after - 1]
                # Extract receiver type identifier: skip optional param name, `*`, and type params `[...]`
                recv_type: str | None = None
                # Filter out newlines
                rt = [t for t in recv_tokens if t[0] != "NL"]
                # Find the type name (last IDENT before `[` or end, ignoring `*`).
                # Forms: `r *T`, `r T`, `*T`, `T`, `r *T[K, V]`, `*T[K]`
                k = 0
                if len(rt) >= 2 and rt[0][0] == "IDENT" and rt[1] != ("SYM", "["):
                    # First token is receiver variable name; type follows.
                    k = 1
                while k < len(rt) and rt[k] == ("SYM", "*"):
                    k += 1
                if k < len(rt) and rt[k][0] == "IDENT":
                    recv_type = rt[k][1]
                m_idx = skip_nl(recv_end_after)
                if recv_type and m_idx < n and tokens[m_idx][0] == "IDENT":
                    methods.add((recv_type, tokens[m_idx][1]))
                i = m_idx + 1 if m_idx < n else recv_end_after
                continue
            if j < n and tokens[j][0] == "IDENT":
                if tokens[j][1] != "_":
                    top_names.add(tokens[j][1])
                i = j + 1
                continue
            i += 1
            continue

        if val == "type":
            j = skip_nl(i + 1)
            if j < n and tokens[j] == ("SYM", "("):
                i = parse_spec_list(j + 1, "type")
                continue
            if j < n and tokens[j][0] == "IDENT":
                if tokens[j][1] != "_":
                    top_names.add(tokens[j][1])
                i = j + 1
                continue
            i += 1
            continue

        if val in ("var", "const"):
            j = skip_nl(i + 1)
            if j < n and tokens[j] == ("SYM", "("):
                i = parse_spec_list(j + 1, val)
                continue
            if j < n and tokens[j][0] == "IDENT":
                if tokens[j][1] != "_":
                    top_names.add(tokens[j][1])
                j += 1
                while j < n and tokens[j] == ("SYM", ","):
                    j += 1
                    j = skip_nl(j)
                    if j < n and tokens[j][0] == "IDENT":
                        if tokens[j][1] != "_":
                            top_names.add(tokens[j][1])
                        j += 1
                i = j
                continue
            i += 1
            continue

        i += 1

    return top_names, methods


def _symbol_present(symbols: tuple[set[str], set[tuple[str, str]]], symbol_name: str) -> bool:
    """Return True if `symbol_name` (or `Receiver.Method`) is declared at top level."""
    top_names, methods = symbols
    if "." in symbol_name:
        recv, method = symbol_name.split(".", 1)
        return (recv, method) in methods
    return symbol_name in top_names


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


def _parse_raw_modes_z(output: str) -> dict[str, str]:
    """Parse `git diff --raw -z` output into `{dest_path: new_mode}` (e.g. '100644', '120000', '160000', '000000')."""
    tokens = output.split("\0")
    modes: dict[str, str] = {}
    i = 0
    n = len(tokens)
    while i < n:
        header = tokens[i]
        if not header:
            i += 1
            continue
        # Format: `:<old_mode> <new_mode> <old_sha> <new_sha> <status>`
        if not header.startswith(":"):
            i += 1
            continue
        parts = header[1:].split()
        if len(parts) < 5:
            i += 1
            continue
        new_mode = parts[1]
        status = parts[4]
        i += 1
        if status.startswith(("R", "C")):
            if i + 1 < n:
                modes[tokens[i + 1]] = new_mode
                i += 2
        else:
            if i < n:
                modes[tokens[i]] = new_mode
                i += 1
    return modes


def _parse_unified_diff_added_lines(diff_text: str) -> dict[str, set[int]]:
    """Parse unified diff strictly by hunk line counts into `{file_path: {added_line_numbers_1based}}`.

    Tracking remaining old/new counts per hunk guarantees that added source lines
    like `++ /dev/null` or `diff --git ...` inside raw strings are never mistaken
    for diff headers.
    """
    added_by_file: dict[str, set[int]] = {}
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
            else:
                i += 1
                continue

        hm = _HUNK_RE.match(line)
        if hm:
            old_rem = int(hm.group(2)) if hm.group(2) is not None else 1
            new_line = int(hm.group(3))
            new_rem = int(hm.group(4)) if hm.group(4) is not None else 1
            i += 1
            while i < n and (old_rem > 0 or new_rem > 0):
                hline = lines[i]
                if hline.startswith("\\"):
                    i += 1
                    continue
                if hline.startswith("+"):
                    if current_file is not None:
                        added_by_file.setdefault(current_file, set()).add(new_line)
                    new_line += 1
                    new_rem -= 1
                elif hline.startswith("-"):
                    old_rem -= 1
                else:
                    old_rem -= 1
                    new_line += 1
                    new_rem -= 1
                i += 1
            continue

        i += 1

    return added_by_file


def _find_balanced_call_end(code: str, open_paren_after: int) -> int:
    """Given `open_paren_after` (index immediately after `(`), return index after matching `)`.

    Respects Go raw strings, double-quoted strings, and rune literals.
    """
    depth = 1
    j = open_paren_after
    n = len(code)
    in_str: str | None = None
    while j < n and depth > 0:
        c = code[j]
        if in_str is not None:
            if in_str == "`":
                if c == "`":
                    in_str = None
            else:
                if c == "\\" and j + 1 < n:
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
    return j


def _scan_go_file_for_added_placeholders(
    file_path: str,
    full_source: str,
    added_lines: set[int],
) -> list[str]:
    """Lex the FULL Go file at head and report placeholder findings intersecting `added_lines`.

    Lexing the whole file prevents diff-hunk boundary tricks (e.g., an unchanged line
    inside a raw string or spanning a multiline `panic(` ... `"TODO")` call).
    """
    if not full_source or not added_lines:
        return []

    findings: list[str] = []
    is_test_file = file_path.endswith("_test.go")

    raw_lines = full_source.splitlines()
    # Compute 1-based line start character offsets in `full_source` (preserving \r\n or \n).
    line_starts: list[int] = [0]
    for idx, ch in enumerate(full_source):
        if ch == "\n":
            line_starts.append(idx + 1)

    def offset_to_line_num(offset: int) -> int:
        lo, hi = 0, len(line_starts) - 1
        while lo < hi:
            mid = (lo + hi + 1) // 2
            if line_starts[mid] <= offset:
                lo = mid
            else:
                hi = mid - 1
        return lo + 1  # 1-based

    def span_added_line(start_off: int, end_off: int) -> int | None:
        """Return the first added 1-based line number intersecting `[start_off, end_off)`, or None."""
        start_ln = offset_to_line_num(start_off)
        end_ln = offset_to_line_num(max(start_off, end_off - 1))
        for ln in range(start_ln, end_ln + 1):
            if ln in added_lines:
                return ln
        return None

    reported: set[tuple[int, str]] = set()

    def report_span(start_off: int, end_off: int, kind: str) -> None:
        ln = span_added_line(start_off, end_off)
        if ln is None:
            return
        key = (ln, kind)
        if key not in reported:
            reported.add(key)
            txt = raw_lines[ln - 1].strip() if 1 <= ln <= len(raw_lines) else ""
            findings.append(f"PLACEHOLDER {file_path}:{ln} ({kind}): {txt}")

    # 1. Lex the full file into code (comments blanked out, preserving newlines and offsets)
    #    while checking comments for TODO/FIXME/XXX.
    i = 0
    n = len(full_source)
    code_chars: list[str] = []
    while i < n:
        ch = full_source[i]
        # Line comment
        if ch == "/" and i + 1 < n and full_source[i + 1] == "/":
            start = i
            i += 2
            while i < n and full_source[i] != "\n":
                i += 1
            comment_text = full_source[start:i]
            if _COMMENT_PLACEHOLDER_RE.search(comment_text):
                report_span(start, i, "todo-comment")
            code_chars.append(" " * (i - start))
            continue
        # Block comment
        if ch == "/" and i + 1 < n and full_source[i + 1] == "*":
            start = i
            i += 2
            while i + 1 < n and not (full_source[i] == "*" and full_source[i + 1] == "/"):
                i += 1
            i = min(i + 2, n)
            comment_text = full_source[start:i]
            # Check each line of a block comment individually so adding a TODO line
            # inside an existing block comment reports on that exact added line.
            if _COMMENT_PLACEHOLDER_RE.search(comment_text):
                for cm in _COMMENT_PLACEHOLDER_RE.finditer(comment_text):
                    report_span(start + cm.start(), start + cm.end(), "todo-comment")
            code_chars.append("".join("\n" if c == "\n" else " " for c in comment_text))
            continue
        # Raw backtick string: preserve content so panic(`TODO`) is visible,
        # but never mistake comment-like text inside it for real comments.
        if ch == "`":
            start = i
            i += 1
            while i < n and full_source[i] != "`":
                i += 1
            if i < n:
                i += 1
            code_chars.append(full_source[start:i])
            continue
        # Double-quoted string
        if ch == '"':
            start = i
            i += 1
            while i < n and full_source[i] != '"':
                if full_source[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                i += 1
            if i < n:
                i += 1
            code_chars.append(full_source[start:i])
            continue
        # Rune literal
        if ch == "'":
            start = i
            i += 1
            while i < n and full_source[i] != "'":
                if full_source[i] == "\\" and i + 1 < n:
                    i += 2
                    continue
                i += 1
            if i < n:
                i += 1
            code_chars.append(full_source[start:i])
            continue
        code_chars.append(ch)
        i += 1

    code_no_comments = "".join(code_chars)

    # Also build a string-masked view (strings replaced with spaces, preserving length)
    # so we only match real `panic(`, `errors.New(`, `fmt.Errorf(`, `t.Skip(` call sites
    # in code (never inside string literals), while reading their arguments from `code_no_comments`.
    code_only_mask = _strip_go_comments_and_strings(code_no_comments)

    # 2. Scan for panic(...) calls with balanced parens.
    panic_spans: list[tuple[int, int]] = []
    for pm in _PANIC_CALL_RE.finditer(code_only_mask):
        end_idx = _find_balanced_call_end(code_no_comments, pm.end())
        arg_text = code_no_comments[pm.end() : max(pm.end(), end_idx - 1)]
        if _PANIC_KEYWORD_RE.search(arg_text):
            report_span(pm.start(), end_idx, "placeholder-panic")
            panic_spans.append((pm.start(), end_idx))

    # 3. Scan for errors.New(...) / fmt.Errorf(...) with balanced parens.
    for em in _ERR_CALL_RE.finditer(code_only_mask):
        if any(s <= em.start() < e for s, e in panic_spans):
            continue
        end_idx = _find_balanced_call_end(code_no_comments, em.end())
        arg_text = code_no_comments[em.end() : max(em.end(), end_idx - 1)]
        if _ERR_NOT_IMPL_KEYWORD_RE.search(arg_text):
            report_span(em.start(), end_idx, "not-implemented-error")

    # 4. Scan for t.Skip / b.Skip outside *_test.go.
    if not is_test_file:
        for sm in _SKIP_CALL_RE.finditer(code_only_mask):
            report_span(sm.start(), sm.end(), "skip-outside-test")

    return findings


def check_scope(repo_root: Path, order: dict[str, Any], rev_range: str) -> list[str]:
    """Run all scope, mode, placeholder, and required-symbol checks. Returns list of finding lines."""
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

    # 1. File ownership, forbidden path, and special-mode (symlink / gitlink) checks.
    ns_out = _run_git(
        repo_root,
        ["diff", *_GIT_DIFF_SAFE_FLAGS, "--name-status", "-z", "-M", f"{base_sha}..{head_sha}"],
    )
    entries = _parse_name_status_z(ns_out)
    if not entries:
        raise ScopeCheckError(f"empty diff between {base_sha[:12]} and {head_sha[:12]}")

    raw_out = _run_git(
        repo_root,
        ["diff", *_GIT_DIFF_SAFE_FLAGS, "--raw", "-z", "-M", f"{base_sha}..{head_sha}"],
    )
    dest_modes = _parse_raw_modes_z(raw_out)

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
            continue
        new_mode = dest_modes.get(path)
        if new_mode == "120000":
            findings.append(f"FORBIDDEN_MODE {path} (symlink 120000)")
        elif new_mode == "160000":
            findings.append(f"FORBIDDEN_MODE {path} (gitlink 160000)")

    # Helper to load full file source at head_sha (cached).
    raw_source_cache: dict[str, str] = {}

    def get_head_source(path: str) -> str:
        if path not in raw_source_cache:
            proc = subprocess.run(
                ["git", "-c", "core.quotePath=false", "-C", str(repo_root), "show", f"{head_sha}:{path}"],
                text=True,
                encoding="utf-8",
                errors="replace",
                capture_output=True,
                env=_git_env(),
                check=False,
            )
            raw_source_cache[path] = proc.stdout if proc.returncode == 0 else ""
        return raw_source_cache[path]

    # 2. Placeholder scan: lex the FULL head Go file and map findings to added lines.
    diff_out = _run_git(
        repo_root,
        ["diff", *_GIT_DIFF_SAFE_FLAGS, "--no-color", "--unified=0", f"{base_sha}..{head_sha}", "--", "*.go"],
    )
    added_by_file = _parse_unified_diff_added_lines(diff_out)
    for file_path, added_lines in added_by_file.items():
        if dest_modes.get(file_path) in ("120000", "160000"):
            continue
        full_src = get_head_source(file_path)
        findings.extend(_scan_go_file_for_added_placeholders(file_path, full_src, added_lines))

    # 3. Required symbol presence check at head_sha (top-level declarations only).
    required_symbols = _collect_required_symbols(order)
    if required_symbols:
        candidate_files: list[str] = []
        for gf in owned_go_files:
            if gf.endswith(".go") and not any(ch in gf for ch in "*?["):
                candidate_files.append(gf)
        for gf in head_existing_paths:
            if gf.endswith(".go") and not gf.endswith("_test.go") and gf not in candidate_files:
                candidate_files.append(gf)

        symbol_cache: dict[str, tuple[set[str], set[tuple[str, str]]]] = {}

        def get_file_symbols(path: str) -> tuple[set[str], set[tuple[str, str]]]:
            if path not in symbol_cache:
                if dest_modes.get(path) in ("120000", "160000"):
                    symbol_cache[path] = (set(), set())
                else:
                    symbol_cache[path] = _extract_top_level_go_symbols(get_head_source(path))
            return symbol_cache[path]

        for spec in required_symbols:
            if ":" in spec:
                file_hint, sym_name = spec.split(":", 1)
                search_files = [file_hint]
            else:
                sym_name = spec
                search_files = candidate_files
            found = any(_symbol_present(get_file_symbols(f), sym_name) for f in search_files)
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
