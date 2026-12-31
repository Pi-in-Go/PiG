#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Enforce PiG Roam (pig-roam) product branding across user-facing Go, TS, JS, and HTML strings.

Usage:
    python3 scripts/check-branding.py

Scans:
- Single-line string literals ("...", '...', `...`) AND multiline backtick (`...`)
  blocks across non-test .go, .ts, .js files under cmd/ and internal/ (including
  de, ja, zh, ko, es, fr i18n catalogs, GUI plugins, desktop, CLI, and server strings).
- Raw HTML content (outside <!-- ... --> comments) across .html files under cmd/ and internal/.
- Specific exact root/author display literals (`MsgPi`, `MsgByPi`, `row.From`, root workspace name).

The retired name (OLD_NAME) may not appear in any file, tests, docs and file names included.

Exits 0 cleanly if zero forbidden Pi / Pis / p4 / Pi Roam / pi-roam / ~/.pi/p4 leaks exist.
Exits 1 with exact file:line diagnostics on any violation.
"""

from __future__ import annotations

import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SCAN_DIRS = ("cmd", "internal")
EXTENSIONS = (".go", ".ts", ".js", ".html", ".json")

OLD_NAME = re.compile(rb"piggy", re.IGNORECASE)
PRODUCT_LEAK_RE = re.compile(
    rb"secure[-_]?micro|game[-_]?ade|mainstai|secure[-_]?desk|qhub|smt[-_]workbench|paritai",
    re.IGNORECASE,
)
SKIP_DIRS = {".git", "node_modules", "dist"}

# Match single-line quoted literals ("..." or '...') or inline backticks (`...`).
STRING_LITERAL_RE = re.compile(r'(["`\'])(?:\\.|(?!\1).)*\1')

# Forbidden patterns inside user-facing text / literals.
FORBIDDEN_PATTERNS: list[tuple[str, re.Pattern[str]]] = [
    ("stale ~/.pi/p4 user path", re.compile(r"~/.pi/p4\b")),
    ("upstream 'Pi Roam' display name", re.compile(r"\bPi Roam\b")),
    ("upstream 'pi-roam' name in UI/message", re.compile(r"(?<![/_-])\bpi-roam\b(?![/_-])")),
    ("unrebranded 'p4 on ' message", re.compile(r"(?<![/_-])\bp4 on\s")),
    ("unrebranded 'p4: ' prefix", re.compile(r"(?:^|[\s(>\"'`])p4:\s")),
    (
        "unrebranded 'p4 <action>' command/phrase",
        re.compile(r"\bp4 (server|restart|apply|start|starts|stop|status|command|web:)\b"),
    ),
    ("unrebranded 'p4 web:' prefix", re.compile(r"\bp4 web:")),
    ("unrebranded '<PisRoot>' or 'PisRoot' CLI symbol", re.compile(r"<\s*PisRoot\s*>|\bPis on this\b")),
    (
        "unrebranded 'Pi' pronoun/product phrase",
        re.compile(
            r"\b(?:"
            r"(?:This|this|Your|your|Our|our|Another|that|A|No) Pi|"
            r"(?:for|from|in|on|to|of|with|about|Open|Continue to|too old for|restart|until|List|stay in this|stays in this|removed from this|Back up this|No terminal of this|owner of this|every app on this) Pi|"
            r"Pi (?:starts|restarts|tries|couldn|didn|can't|may|runs|signs|is|has|will|instance|data|name|server|agent|vault|key|command|Settings)|"
            r"Pi['’]s\b|"
            r"(?:Dieses|dieses|Dein|dein|Ein|eines|einer|für|von|zu|mit|auf diesem) Pi|"
            r"Pi (?:startet|versucht|konnte|darf|hat)"
            r")(?![-a-zA-Z0-9_/])"
        ),
    ),
    ("German possessive 'Pis'", re.compile(r"\bPis\b(?![-a-zA-Z0-9_])")),
]

# Explicit inline backwards-compatibility phrases (migration subcommands).
COMPAT_SUBCOMMAND_RE = re.compile(
    r"\beat (?:pi-roam|p4)\b"
)

# Exact standalone display-label literals like `MsgPi: staticMsg("Pi")`.
EXACT_PI_LABEL_RE = re.compile(
    r'(?:MsgPi|MsgByPi|fromPi|row\.From|WorkspaceKindPi\s*,)\s*[:=]?\s*(?:staticMsg\()?\s*"(?:Pi|Pi Roam)"'
)

# Strictly scoped allowlist: ONLY explicit upstream/legacy migration references,
# internal contract prefixes, and documented conformance fixtures.
ALLOWLIST: dict[str, tuple[re.Pattern[str], ...]] = {
    "internal/cli/cli.go": (
        re.compile(r"Import portable state from upstream ~/\.pi/p4"),
        re.compile(r"<pi-roam\|p4\|PATH>"),
    ),
    "internal/cli/eat.go": (
        re.compile(r"~/\.pi/p4"),
        re.compile(r'"pi-roam"|pi-roam\|p4|pi-roam, p4'),
    ),
    "internal/loginimport/messages.go": (re.compile(r"Pi / PiG|existing Pi or PiG"),),
    "internal/runtime/roamgui/auth_providers/messages.ts": (re.compile(r"Pi / PiG|existing Pi or PiG"),),
    "internal/i18n/de/catalog_login_import.go": (re.compile(r"Pi-/PiG-|bestehendes Pi oder PiG"),),
    "internal/i18n/catalogs/de.json": (re.compile(r"Pi-/PiG-|bestehendes Pi oder PiG"),),
    "internal/i18n/catalogs/ja.json": (re.compile(r"Pi / PiG|Pi・PiG"),),
    "internal/i18n/catalogs/zh-Hans.json": (re.compile(r"Pi / PiG|Pi 或 PiG"),),
    "internal/i18n/catalogs/zh-Hant.json": (re.compile(r"Pi / PiG|Pi 或 PiG"),),
    "internal/i18n/catalogs/ko.json": (re.compile(r"Pi / PiG|Pi 또는 PiG"),),
    "internal/i18n/catalogs/es.json": (re.compile(r"Pi / PiG|Pi o PiG"),),
    "internal/i18n/catalogs/fr.json": (re.compile(r"Pi / PiG|Pi ou PiG"),),
    "internal/control/agent_contract.go": (re.compile(r"p4 control:"),),
    "internal/control/contract.go": (re.compile(r"p4 control:"),),
    "internal/control/plugin.go": (re.compile(r"p4 control:"),),
    "internal/hostbridge/conformance.go": (re.compile(r"Pi's page"),),
}

# Route/protocol/namespace prefixes that are internal wire IDs, not user-facing branding.
ALLOWED_PATH_PREFIXES = (
    "/api/",
    "/_p4/",
    "/_pi-roam/",
    "/plugins/@pig-roam/",
    "apps/p4",
    "pi.",
    "p4.",
    "p4__",
)


def is_ignored_file(rel: str) -> bool:
    if rel.endswith(("_test.go", ".test.mjs", ".test.ts", "_e2e.mjs")):
        return True
    parts = rel.split(os.sep)
    if "testdata" in parts or "node_modules" in parts:
        return True
    return False


def is_allowed(rel: str, text: str, line: str) -> bool:
    rules = ALLOWLIST.get(rel.replace(os.sep, "/"))
    if not rules:
        return False
    return any(r.search(text) or r.search(line) for r in rules)


def strip_backtick_toggle(line: str, in_backtick: bool) -> tuple[bool, list[str]]:
    """Extract segments inside unescaped backtick blocks across lines."""
    segments: list[str] = []
    cur: list[str] = []
    i = 0
    n = len(line)
    in_dq = False
    in_sq = False
    while i < n:
        ch = line[i]
        if in_backtick:
            if ch == "\\" and i + 1 < n:
                cur.append(line[i : i + 2])
                i += 2
                continue
            if ch == "`":
                segments.append("".join(cur))
                cur = []
                in_backtick = False
                i += 1
                continue
            cur.append(ch)
            i += 1
        else:
            if ch == "\\" and (in_dq or in_sq) and i + 1 < n:
                i += 2
                continue
            if ch == '"' and not in_sq:
                in_dq = not in_dq
            elif ch == "'" and not in_dq:
                in_sq = not in_sq
            elif ch == "/" and not in_dq and not in_sq and i + 1 < n and line[i + 1] == "/":
                break
            elif ch == "`" and not in_dq and not in_sq:
                in_backtick = True
                cur = []
            i += 1
    if in_backtick and cur:
        segments.append("".join(cur))
    return in_backtick, segments


def scan_text(rel: str, text: str, line: str, lineno: int, violations: list[str]) -> bool:
    if not text:
        return False
    if text.startswith(ALLOWED_PATH_PREFIXES):
        return False
    # Scrub explicitly allowed inline migration subcommands / env fallbacks before matching
    # so adjacent stale leaks on the same line are still caught.
    scrubbed = COMPAT_SUBCOMMAND_RE.sub("", text)
    for label, pat in FORBIDDEN_PATTERNS:
        if pat.search(scrubbed) and not is_allowed(rel, text, line):
            violations.append(f"{rel}:{lineno}: [{label}] {text[:140]!r}")
            return True
    return False


def main() -> int:
    violations: list[str] = []
    scanned = 0

    # Mechanical guard: forbid legacy p4 package directories and *p4* source files under cmd/ and internal/.
    legacy_extensions = (".go", ".ts", ".mjs")
    internal_dir = os.path.join(ROOT, "internal")
    if os.path.isdir(internal_dir):
        for entry in sorted(os.listdir(internal_dir)):
            full = os.path.join(internal_dir, entry)
            if os.path.isdir(full) and entry.startswith("p4"):
                violations.append(f"internal/{entry}: [forbidden legacy p4 package directory]")
    runtime_dir = os.path.join(ROOT, "internal", "runtime")
    if os.path.isdir(runtime_dir):
        for entry in sorted(os.listdir(runtime_dir)):
            full = os.path.join(runtime_dir, entry)
            if os.path.isdir(full) and entry.startswith("p4gui"):
                violations.append(f"internal/runtime/{entry}: [forbidden legacy p4gui directory]")
    for scan_dir in SCAN_DIRS:
        base = os.path.join(ROOT, scan_dir)
        if not os.path.isdir(base):
            continue
        for dirpath, _, filenames in os.walk(base):
            for fn in sorted(filenames):
                if fn.endswith(legacy_extensions) and "p4" in fn:
                    rel = os.path.relpath(os.path.join(dirpath, fn), ROOT)
                    violations.append(f"{rel}: [forbidden legacy p4 filename]")

    for scan_dir in SCAN_DIRS:
        base = os.path.join(ROOT, scan_dir)
        if not os.path.isdir(base):
            continue
        for dirpath, _, filenames in os.walk(base):
            for fn in sorted(filenames):
                if not fn.endswith(EXTENSIONS):
                    continue
                full = os.path.join(dirpath, fn)
                rel = os.path.relpath(full, ROOT)
                if is_ignored_file(rel):
                    continue
                scanned += 1
                is_html = fn.endswith(".html")
                in_backtick = False
                in_block_comment = False

                with open(full, "r", encoding="utf-8", errors="replace") as fh:
                    for lineno, raw_line in enumerate(fh, 1):
                        stripped = raw_line.strip()

                        if is_html:
                            if stripped.startswith("<!--"):
                                continue
                            # Scan visible HTML text & title/attribute strings across whole line
                            text_only = re.sub(r"<[^>]+>", " ", raw_line).strip()
                            if re.fullmatch(r"Pi|P4|p4|Pi Roam", text_only or "") and not is_allowed(
                                rel, text_only, raw_line
                            ):
                                violations.append(
                                    f"{rel}:{lineno}: [standalone HTML forbidden brand text] {stripped[:120]}"
                                )
                                continue
                            scan_text(rel, text_only or raw_line.strip(), raw_line, lineno, violations)
                            continue

                        if not in_backtick:
                            if in_block_comment:
                                if "*/" in stripped:
                                    in_block_comment = False
                                continue
                            if stripped.startswith("/*"):
                                if "*/" not in stripped:
                                    in_block_comment = True
                                continue
                            if stripped.startswith("//"):
                                continue

                        # 1. Exact display-label check (e.g., MsgPi: staticMsg("Pi"))
                        if EXACT_PI_LABEL_RE.search(raw_line) and not is_allowed(rel, raw_line, raw_line):
                            violations.append(f"{rel}:{lineno}: [exact forbidden display label] {stripped[:120]}")
                            continue

                        # 2. Track multiline backtick blocks (Go raw strings & JS/TS template strings)
                        prev_in_backtick = in_backtick
                        in_backtick, bt_segments = strip_backtick_toggle(raw_line, in_backtick)
                        found_bt = False
                        for seg in bt_segments:
                            if scan_text(rel, seg, raw_line, lineno, violations):
                                found_bt = True
                                break
                        if found_bt or prev_in_backtick:
                            continue

                        # 3. Single-line quoted string literals
                        for m in STRING_LITERAL_RE.finditer(raw_line):
                            lit = m.group(0)
                            if scan_text(rel, lit[1:-1], raw_line, lineno, violations):
                                break

    for dirpath, dirnames, filenames in os.walk(ROOT):
        dirnames[:] = sorted(d for d in dirnames if d not in SKIP_DIRS)
        for fn in sorted(filenames):
            full = os.path.join(dirpath, fn)
            rel = os.path.relpath(full, ROOT)
            if rel == os.path.join("scripts", "check-branding.py") or os.path.islink(full):
                continue
            if OLD_NAME.search(fn.encode()):
                violations.append(f"{rel}: [retired name in a file name]")
            if PRODUCT_LEAK_RE.search(fn.encode()):
                violations.append(f"{rel}: [forbidden product/project name in a file name]")
            with open(full, "rb") as fh:
                data = fh.read()
            if b"\0" in data[:8192]:
                continue
            for lineno, raw in enumerate(data.splitlines(), 1):
                if OLD_NAME.search(raw):
                    violations.append(f"{rel}:{lineno}: [retired name] {raw.strip()[:120].decode('utf-8', 'replace')}")
                if PRODUCT_LEAK_RE.search(raw):
                    violations.append(
                        f"{rel}:{lineno}: [forbidden product/project name] {raw.strip()[:120].decode('utf-8', 'replace')}"
                    )

    if violations:
        print(f"branding-check FAIL ({len(violations)} violation(s) across {scanned} files):", file=sys.stderr)
        for v in violations:
            print(f"  {v}", file=sys.stderr)
        return 1

    print(f"branding-check PASS ({scanned} files scanned, 0 Pi/p4/pi-roam branding leaks)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
