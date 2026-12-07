#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Fail closed if any `go test -json` event skipped a test due to a missing gated toolchain.

Reads `go test -json` output from stdin or a file, echoes human-readable test
output (or pass/fail lines), and exits non-zero if any skipped test logged a
missing-toolchain skip reason (cargo/rustc/rustup, sbcl, node/npm/oracle/parity-deps,
tmux/xvfb/xclip/xsel/xcb/ripgrep/fd/python3).
"""
from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

MISSING_TOOLCHAIN_RE = re.compile(
    r"(?i)("
    r"\b(cargo|rustc|rustup|sbcl|tmux|xvfb|xclip|xsel|ripgrep|\brg\b|\bfd\b|fdfind|pkg-config|libxcb|python3)\b.*"
    r"(not found|not installed|unavailable|not available|is required|not on PATH|missing)"
    r"|"
    r"(no|missing)\s+(node|cargo|rustc|sbcl|tmux|xvfb|xclip|ripgrep|fd|python3|Pi oracle)\b"
    r"|"
    r"\bnode\b.*(not found|not installed|unavailable|not available|is required|not on PATH)"
    r"|"
    r"Pi oracle is not installed"
    r")"
)


def scan_stream(lines) -> tuple[list[tuple[str, str, str]], bool]:
    """Return (toolchain_skips, had_fail). Each skip is (pkg, test, reason)."""
    outputs: dict[tuple[str, str], list[str]] = {}
    skips: list[tuple[str, str, str]] = []
    had_fail = False
    for raw in lines:
        raw = raw.strip()
        if not raw or not raw.startswith("{"):
            continue
        try:
            ev = json.loads(raw)
        except json.JSONDecodeError:
            continue
        action = ev.get("Action", "")
        pkg = ev.get("Package", "")
        test = ev.get("Test", "")
        if action == "output" and test:
            outputs.setdefault((pkg, test), []).append(ev.get("Output", ""))
        elif action == "fail":
            had_fail = True
        elif action == "skip" and test:
            text = "".join(outputs.get((pkg, test), []))
            m = MISSING_TOOLCHAIN_RE.search(text)
            if m:
                reason = " ".join(text.strip().splitlines())
                skips.append((pkg, test, reason[:240]))
    return skips, had_fail



def scan_plain(lines) -> list[tuple[str, str, str]]:
    """Scan plain-text go test output for skipped tests naming a missing toolchain."""
    skips: list[tuple[str, str, str]] = []
    cur_test = ""
    buf: list[str] = []
    for raw in lines:
        line = raw.rstrip("\n")
        if line.startswith("=== RUN   "):
            cur_test = line[len("=== RUN   "):].strip()
            buf = []
        elif line.startswith("--- SKIP: "):
            name = line[len("--- SKIP: "):].split(" ", 1)[0].strip()
            text = " ".join(buf)
            if MISSING_TOOLCHAIN_RE.search(text):
                skips.append(("", name or cur_test, text[:240]))
            buf = []
        else:
            if MISSING_TOOLCHAIN_RE.search(line):
                buf.append(line.strip())
    return skips

def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--plain", action="store_true", help="scan plain go test output instead of -json")
    parser.add_argument("log_file", type=Path)
    args = parser.parse_args(argv)
    with args.log_file.open(encoding="utf-8", errors="replace") as fh:
        if args.plain:
            skips = scan_plain(fh)
        else:
            skips, _ = scan_stream(fh)
    if skips:
        print("::error::linux-impact detected test(s) skipped for a missing gated toolchain:", file=sys.stderr)
        for pkg, test, reason in skips:
            print(f"  {pkg} :: {test}: {reason}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
