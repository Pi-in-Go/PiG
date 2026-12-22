#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Validate docs/parity/PORT_MAP.md, inventory hygiene, and CSP inline-style rules,
and deterministically generate proof/inventory.json, proof/portmap.json, and proof/STATUS.jsonl.
"""

from __future__ import annotations

import argparse
import glob
import json
import os
import re
import sys

REPO_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
PORT_MAP_PATH = os.path.join(REPO_ROOT, "docs", "parity", "PORT_MAP.md")
BASELINE_PATH = os.path.join(REPO_ROOT, "docs", "parity", "ported-baseline.txt")
INVENTORY_DIR = os.path.join(REPO_ROOT, "docs", "parity", "inventory")
PROOF_DIR = os.path.join(REPO_ROOT, "proof")

UPSTREAM_URL = "https://github.com/earendil-works/pi"
UPSTREAM_COMMIT = "23b38e60d3506a7fefc2b31db65e680f4d7a8350"
UPSTREAM_VERSION = "1.10.0"

P4_ROW_RE = re.compile(
    r"^\|\s*`(apps/p4/[^`]+)`\s*\|\s*([^|]+?)\s*\|\s*(✅|🟡|⬜|n/a)\s*\|$"
)
GO_DECL_RE = re.compile(
    r"^(?:func\s+(?:\([^)]+\)\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*(?:\[[^\]]+\])?\s*\(|type\s+([A-Za-z_][A-Za-z0-9_]*)\b|const\s+([A-Za-z_][A-Za-z0-9_]*)\b|var\s+([A-Za-z_][A-Za-z0-9_]*)\b)",
    re.M,
)
GO_TEST_RE = re.compile(r"^func\s+(Test[A-Za-z0-9_]+)\s*\(", re.M)


def check_inline_styles() -> list[str]:
    internal_dir = os.path.join(REPO_ROOT, "internal")
    offenders: list[str] = []
    for root, dirs, files in os.walk(internal_dir):
        dirs[:] = sorted(d for d in dirs if d not in {"node_modules", ".git"})
        for name in sorted(files):
            path = os.path.join(root, name)
            with open(path, "r", encoding="utf-8", errors="replace") as fh:
                if 'style=' in fh.read():
                    offenders.append(os.path.relpath(path, REPO_ROOT).replace(os.sep, "/"))
    return offenders


def check_inventory_jsonl() -> list[str]:
    errors: list[str] = []
    seen_ids: dict[str, str] = {}
    for path in sorted(glob.glob(os.path.join(INVENTORY_DIR, "*.jsonl"))):
        base = os.path.basename(path)
        if base.startswith("port-Piggy"):
            errors.append(f"stale overlay file must not exist: docs/parity/inventory/{base}")
            continue
        with open(path, "r", encoding="utf-8") as fh:
            for lineno, line in enumerate(fh, 1):
                line = line.strip()
                if not line:
                    continue
                row = json.loads(line)
                rid = row.get("id", "")
                if rid in seen_ids:
                    errors.append(f"duplicate inventory id {rid!r} in {base}:{lineno} (first in {seen_ids[rid]})")
                else:
                    seen_ids[rid] = f"{base}:{lineno}"
                if row.get("status") == "ported" and not row.get("piglet"):
                    errors.append(f"ported row {rid!r} in {base}:{lineno} has empty piglet field")
    return errors


# Legacy path aliases for renamed cmd/ directories referenced by the frozen
# docs/parity/PORT_MAP.md ledger.
TARGET_PATH_ALIASES: tuple[tuple[str, str], ...] = (
    ("cmd/piggy-desktop/", "cmd/pig-roam-desktop/"),
    ("cmd/piggy/", "cmd/pig-roam/"),
)


def parse_target_paths(raw_target: str) -> tuple[list[str], list[str]]:
    targets: list[str] = []
    errors: list[str] = []
    for token in re.findall(r"`([^`]+)`", raw_target):
        if ":" in token:
            errors.append(f"mutable line number not allowed in PORT_MAP target: {token}")
            continue
        if token.startswith("/") or ".." in token.split("/"):
            errors.append(f"target escapes repository root: {token}")
            continue
        resolved = token
        full = os.path.normpath(os.path.join(REPO_ROOT, resolved))
        if not os.path.isfile(full):
            for old_prefix, new_prefix in TARGET_PATH_ALIASES:
                if token.startswith(old_prefix):
                    candidate = new_prefix + token.removeprefix(old_prefix)
                    cand_full = os.path.normpath(os.path.join(REPO_ROOT, candidate))
                    if cand_full.startswith(REPO_ROOT + os.sep) and os.path.isfile(cand_full):
                        resolved = candidate
                        full = cand_full
                        break
        if not full.startswith(REPO_ROOT + os.sep) or not os.path.isfile(full):
            errors.append(f"missing target file: {token}")
            continue
        targets.append(resolved)
    return targets, errors


GO_GROUPED_DECL_RE = re.compile(
    r"^(?:const|var)\s*\((.*?)\n\)",
    re.M | re.S,
)
GO_GROUPED_IDENT_RE = re.compile(r"^\s+([A-Za-z_][A-Za-z0-9_]*)\b", re.M)


def first_go_symbol(rel_path: str) -> str | None:
    full = os.path.join(REPO_ROOT, rel_path)
    with open(full, "r", encoding="utf-8") as fh:
        src = fh.read()
    for m in GO_DECL_RE.finditer(src):
        sym = m.group(1) or m.group(2) or m.group(3) or m.group(4)
        if sym and sym != "init":
            return sym
    for gm in GO_GROUPED_DECL_RE.finditer(src):
        for im in GO_GROUPED_IDENT_RE.finditer(gm.group(1)):
            sym = im.group(1)
            if sym and sym != "_":
                return sym
    return None


def find_package_tests(pkg_dir: str, cache: dict[str, list[tuple[str, str]]]) -> list[tuple[str, str]]:
    if pkg_dir in cache:
        return cache[pkg_dir]
    tests: list[tuple[str, str]] = []
    full_dir = os.path.join(REPO_ROOT, pkg_dir)
    for tf in sorted(glob.glob(os.path.join(full_dir, "*_test.go"))):
        rel_tf = os.path.relpath(tf, REPO_ROOT).replace(os.sep, "/")
        with open(tf, "r", encoding="utf-8") as fh:
            for m in GO_TEST_RE.finditer(fh.read()):
                tests.append((rel_tf, m.group(1)))
    cache[pkg_dir] = tests
    return tests


# Several upstream helpers share a browser module. Cite the implementation
# token and its corresponding server boundary rather than an arbitrary test
# in the server package. Browser behavior is exercised by the Chromium job.
TERMINAL_PROOFS = {
    "contract.web.ts": ("TerminalsPane", "handleClassicJS", "TestFallbackIndexSecurityHeaders"),
    "keyboard-input.ts": ("typedChange", "encodeEdit", "TestTerminalCellEdits"),
    "list-width.ts": ("bindListWidth", "resizeBoth", "TestTerminalCellStream"),
    "pane-controls.ts": ("bindPane", "handleTerminalSubroute", "TestTerminalPTYLifecycle"),
    "pointer-input.ts": ("function mouse", "EncodeMouse", "TestGhosttyMouseReports"),
    "row-drawing.ts": ("drawRow", "cellFrame", "TestTerminalCellStream"),
    "screen.ts": ("class Screen", "cellFrame", "TestTerminalCellStream"),
    "selection-hold.ts": ("function selected", "cellInput", "TestTerminalCellStream"),
    "session-location.ts": ("sessionWhere", "resolveTerminalCWD", "TestTerminalPTYLifecycle"),
}


# Prefer the implementation and regression that exercise each behavior over
# the first declaration and first alphabetic test in the package.
BEHAVIOR_PROOFS = {
    "plugins/providers/model-list.ts": {
        "model_list.go": ("RankedModels", "TestModelList"),
        "web_entry.go": ("piggyWebAPITS", "TestSlice2WebEntryAndRuntimeHelpers"),
    },
    "plugins/runner/local-runner.ts": {
        "local_runner.go": ("LocalRunner", "TestLocalRunnerCrashRecovery"),
    },
    "plugins/runner/worker-process.ts": {
        "worker_process.go": ("WorkerProcess", "TestLocalRunnerCrashRecovery"),
    },
    "plugins/transcript/quote-text.ts": {
        "quote_text.go": ("PlainText", "TestPlainTextLinearTimeCases"),
        "plugins_p4.go": ("p4TranscriptWebTS", "TestSeedCoreP4Plugins"),
    },
}


def category_of(upstream_path: str) -> str:
    parts = upstream_path.split("/")
    if len(parts) >= 4 and parts[2] == "plugins":
        return f"plugins/{parts[3]}"
    if len(parts) >= 4 and parts[2] == "src" and parts[3] in {"api", "things", "web"}:
        return f"src/{parts[3]}"
    if len(parts) >= 3:
        return parts[2]
    return "root"


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--verify-only", action="store_true", help="Validate without rewriting proof/ artifacts")
    args = ap.parse_args()

    errors: list[str] = []

    offenders = check_inline_styles()
    if offenders:
        errors.append(f'forbidden inline style=" found in: {", ".join(offenders)}')

    errors.extend(check_inventory_jsonl())

    if not os.path.isfile(PORT_MAP_PATH):
        errors.append("missing docs/parity/PORT_MAP.md")
    if not os.path.isfile(BASELINE_PATH):
        errors.append("missing docs/parity/ported-baseline.txt")
    if errors:
        for e in errors:
            print(f"ERROR: {e}", file=sys.stderr)
        return 1

    with open(BASELINE_PATH, "r", encoding="utf-8") as fh:
        baseline = int(fh.read().strip())

    seen_upstream: set[str] = set()
    rows: list[tuple[str, list[str], str]] = []
    ported_count = 0

    with open(PORT_MAP_PATH, "r", encoding="utf-8") as fh:
        for lineno, line in enumerate(fh, 1):
            m = P4_ROW_RE.match(line.rstrip("\n"))
            if not m:
                continue
            upstream, raw_target, status = m.group(1), m.group(2), m.group(3)
            if upstream in seen_upstream:
                errors.append(f"duplicate PORT_MAP row at line {lineno}: {upstream}")
                continue
            seen_upstream.add(upstream)
            targets, t_errs = parse_target_paths(raw_target)
            for e in t_errs:
                errors.append(f"PORT_MAP.md:{lineno} ({upstream}): {e}")
            if status == "✅":
                if not targets:
                    errors.append(f"PORT_MAP.md:{lineno} ({upstream}): ✅ row has no existing target file")
                ported_count += 1
            rows.append((upstream, targets, status))

    if len(rows) < 1193:
        errors.append(f"PORT_MAP.md has only {len(rows)} rows (expected at least 1193 v1.10.0 apps/p4 files)")

    if ported_count < baseline:
        errors.append(f"ported count {ported_count} regressed below baseline {baseline} (docs/parity/ported-baseline.txt)")

    if errors:
        for e in errors:
            print(f"ERROR: {e}", file=sys.stderr)
        return 1

    if not args.verify_only:
        os.makedirs(PROOF_DIR, exist_ok=True)
        test_cache: dict[str, list[tuple[str, str]]] = {}

        inv_items = []
        pm_entries = []
        status_lines = []

        for upstream, targets, status in rows:
            cat = category_of(upstream)
            name = os.path.basename(upstream)
            inv_items.append({
                "id": upstream,
                "category": cat,
                "name": name,
                "upstreamRef": upstream,
            })

            if status == "✅":
                code_refs = []
                unit_tests = []
                seen_tests = set()
                terminal = TERMINAL_PROOFS.get(name) if cat == "plugins/terminals" else None
                behavior = BEHAVIOR_PROOFS.get(upstream.removeprefix("apps/p4/"), {})
                for t in targets:
                    if t.endswith(".go"):
                        proof = behavior.get(os.path.basename(t))
                        if terminal:
                            proof = terminal[1:]
                        if proof:
                            sym, test_name = proof
                        else:
                            sym, test_name = first_go_symbol(t), None
                        if sym:
                            code_refs.append({"file": t, "symbol": sym})
                        for tf, tfn in find_package_tests(os.path.dirname(t), test_cache):
                            if test_name and tfn != test_name:
                                continue
                            if (tf, tfn) not in seen_tests:
                                seen_tests.add((tf, tfn))
                                unit_tests.append({"file": tf, "symbol": tfn})
                                break
                    else:
                        code_refs.append({"file": t, "symbol": terminal[0] if terminal else os.path.splitext(name)[0]})
                if not code_refs:
                    errors.append(f"could not resolve Go symbol for PORTED row {upstream}: {targets}")
                if not unit_tests:
                    errors.append(f"could not resolve unit test for PORTED row {upstream}: {targets}")
                pm_entries.append({
                    "id": upstream,
                    "status": "PORTED",
                    "code": code_refs,
                    "unitTests": unit_tests,
                })
                status_lines.append({
                    "id": upstream,
                    "status": "ported",
                    "piglet": ", ".join(targets),
                })
            elif status == "🟡":
                pm_entries.append({
                    "id": upstream,
                    "status": "GAP",
                    "why": f"Partially ported in {', '.join(targets) if targets else 'PiG Roam'}; see docs/parity/inventory/ for remaining scope.",
                })
                status_lines.append({
                    "id": upstream,
                    "status": "partial",
                    "piglet": ", ".join(targets) if targets else None,
                })
            elif status == "⬜":
                pm_entries.append({
                    "id": upstream,
                    "status": "GAP",
                    "why": "Not yet ported from upstream apps/p4.",
                })
                status_lines.append({
                    "id": upstream,
                    "status": "missing",
                    "piglet": ", ".join(targets) if targets else None,
                })
            elif status == "n/a":
                if upstream == "apps/p4/src/route-recovery.ts":
                    pm_entries.append({
                        "id": upstream,
                        "status": "HOST",
                        "hostRef": "github.com/Pi-in-Go/PiG/chord/nextnode/app",
                    })
                    status_lines.append({
                        "id": upstream,
                        "status": "host",
                        "piglet": None,
                    })
                else:
                    pm_entries.append({
                        "id": upstream,
                        "status": "DESIGNED_OUT",
                        "why": "Intentional divergence documented in docs/parity/DIVERGENCES.md.",
                    })
                    status_lines.append({
                        "id": upstream,
                        "status": "designed-out",
                        "piglet": None,
                    })

        if errors:
            for e in errors:
                print(f"ERROR: {e}", file=sys.stderr)
            return 1

        inv_doc = {
            "schemaVersion": 1,
            "upstream": {
                "name": "earendil-works/pi (apps/p4)",
                "version": UPSTREAM_VERSION,
                "repoUrl": UPSTREAM_URL,
                "commit": UPSTREAM_COMMIT,
            },
            "items": inv_items,
        }
        pm_doc = {
            "schemaVersion": 1,
            "agent": "pig-roam",
            "inventoryFile": "inventory.json",
            "statusFile": "STATUS.jsonl",
            "entries": pm_entries,
        }

        with open(os.path.join(PROOF_DIR, "inventory.json"), "w", encoding="utf-8") as fh:
            json.dump(inv_doc, fh, indent=2, ensure_ascii=False)
            fh.write("\n")
        with open(os.path.join(PROOF_DIR, "portmap.json"), "w", encoding="utf-8") as fh:
            json.dump(pm_doc, fh, indent=2, ensure_ascii=False)
            fh.write("\n")
        with open(os.path.join(PROOF_DIR, "STATUS.jsonl"), "w", encoding="utf-8") as fh:
            for item in status_lines:
                fh.write(json.dumps(item, ensure_ascii=False) + "\n")

    print(
        f"portmap-check PASS: {len(rows)} rows "
        f"(ported={ported_count} >= baseline={baseline}), 0 duplicates, 0 inline styles"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
