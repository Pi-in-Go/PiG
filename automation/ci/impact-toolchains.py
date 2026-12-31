#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Derive fail-closed external toolchain requirements for a set of Go test packages.

Inspects the repository's real Go package graph (`go list -json ./...`) and scans
every Go source file in each target package's transitive test closure (Imports +
TestImports + XTestImports, recursively through Imports, so shared test helpers
are always accounted for).

Fail-closed rule: if `go list` fails, any target package is unknown, or any
source file cannot be read, every toolchain defaults to required (`true`).
"""
from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
from pathlib import Path

TOOLCHAIN_PATTERNS: dict[str, re.Pattern[str]] = {
    "tui-node": re.compile(r"\bCHORD_(?:REQUIRE_)?TUI_NODE\b"),
    "rust": re.compile(r"\b(cargo|rustc|rustup|PIG_SDK_RS_ROOT|sdk-rs|SharedCargoTargetDir)\b"),
    "sbcl": re.compile(r"\b(sbcl|PIG_SBCL|SBCL_HOME|sdk-lisp|SBCLExecutable)\b"),
    "oracle": re.compile(
        r"(internal/pioracle|PIG_REQUIRE_PI_ORACLE|\.upstream/current|"
        r"durable/interop|interface-extractor|runtime-node|extensions/sdk-ts|"
        r"\bnpm\b|\bnpx\b|node_modules)"
    ),
    "native": re.compile(
        r"\b(tmux|xvfb|Xvfb|xclip|xsel|wl-copy|wl-paste|libxcb|xcb|fdfind|ripgrep)\b|"
        r"internal/nativeplatform"
    ),
}

# Pure path-helper files whose presence in `internal/testenv` or `internal/toolchain`
# is imported broadly by unrelated packages; actual callers are caught by matching
# `SharedCargoTargetDir` / `SBCLExecutable` in the calling package or helper.
HELPER_EXCEPTIONS: dict[str, set[tuple[str, str]]] = {
    "rust": {("internal/testenv", "cargotarget.go")},
    "sbcl": {("internal/toolchain", "sbcl.go")},
}


def all_true() -> dict[str, bool]:
    return {k: True for k in TOOLCHAIN_PATTERNS}


def load_go_packages(root: Path) -> tuple[str, list[dict]]:
    env = dict(os.environ, GOWORK="off")
    mod_path = subprocess.check_output(
        ["go", "list", "-m"],
        cwd=str(root),
        env=env,
        text=True,
    ).splitlines()[0].strip()
    raw = subprocess.check_output(
        ["go", "list", "-json", "./..."],
        cwd=str(root),
        text=True,
    )
    dec = json.JSONDecoder()
    pkgs: list[dict] = []
    idx = 0
    n = len(raw)
    while idx < n:
        while idx < n and raw[idx].isspace():
            idx += 1
        if idx >= n:
            break
        obj, idx = dec.raw_decode(raw, idx)
        pkgs.append(obj)
    return mod_path, pkgs


def normalize_pkg(spec: str, mod_path: str) -> str:
    s = spec.strip()
    if s in (".", "./"):
        return mod_path
    if s.startswith("./"):
        return f"{mod_path}/{s[2:].rstrip('/')}"
    if s == mod_path or s.startswith(mod_path + "/"):
        return s.rstrip("/")
    return f"{mod_path}/{s.rstrip('/')}"


def compute_requirements(root: Path, target_specs: list[str], mod_path: str, pkgs: list[dict]) -> dict[str, bool]:
    if not target_specs:
        return all_true()

    pkg_by_path = {p["ImportPath"]: p for p in pkgs}
    targets: list[str] = []
    for spec in target_specs:
        if "..." in spec:
            return all_true()
        ip = normalize_pkg(spec, mod_path)
        if ip not in pkg_by_path:
            # Fail closed on any unknown package.
            return all_true()
        targets.append(ip)

    # Collect the union of transitive test closures for all target packages.
    # For each target, include its own test files + all packages reachable via
    # Imports, TestImports, XTestImports (following Imports transitively).
    closure: set[str] = set()
    stack: list[str] = []
    for t in targets:
        closure.add(t)
        p = pkg_by_path[t]
        stack.extend(p.get("Imports", []))
        stack.extend(p.get("TestImports", []))
        stack.extend(p.get("XTestImports", []))
    while stack:
        cur = stack.pop()
        if cur in closure:
            continue
        closure.add(cur)
        if cur in pkg_by_path:
            stack.extend(pkg_by_path[cur].get("Imports", []))

    target_set = set(targets)
    req = {k: False for k in TOOLCHAIN_PATTERNS}

    for ip in closure:
        p = pkg_by_path.get(ip)
        if p is None:
            continue
        rel_pkg = ip.removeprefix(mod_path + "/") if ip != mod_path else "."
        d = Path(p["Dir"])
        files = list(p.get("GoFiles", []))
        if ip in target_set:
            files.extend(p.get("TestGoFiles", []))
            files.extend(p.get("XTestGoFiles", []))
        for fname in files:
            fp = d / fname
            try:
                text = fp.read_text(encoding="utf-8", errors="ignore")
            except OSError:
                return all_true()
            for tool, rx in TOOLCHAIN_PATTERNS.items():
                if req[tool]:
                    continue
                if (rel_pkg, fname) in HELPER_EXCEPTIONS.get(tool, set()):
                    continue
                if rx.search(text):
                    req[tool] = True
            if all(req.values()):
                return req
    return req


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path("."))
    parser.add_argument("--github-output", action="store_true")
    parser.add_argument("packages", nargs="*")
    args = parser.parse_args(argv)

    root = args.root.resolve()
    try:
        mod_path, pkgs = load_go_packages(root)
        req = compute_requirements(root, args.packages, mod_path, pkgs)
    except Exception as exc:  # fail closed on any inspection error
        print(f"impact-toolchains: fail-closed ({exc})", file=sys.stderr)
        req = all_true()

    if args.github_output:
        for k in TOOLCHAIN_PATTERNS:
            print(f"need-{k}={'true' if req[k] else 'false'}")
    else:
        json.dump(req, sys.stdout, indent=2, sort_keys=True)
        sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
