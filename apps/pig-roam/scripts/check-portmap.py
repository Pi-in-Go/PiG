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
UNPROVEN_BASELINE_PATH = os.path.join(REPO_ROOT, "docs", "parity", "portmap-unproven-baseline.txt")
INVENTORY_DIR = os.path.join(REPO_ROOT, "docs", "parity", "inventory")
PROOF_DIR = os.path.join(REPO_ROOT, "proof")

UPSTREAM_URL = "https://github.com/earendil-works/pi"
UPSTREAM_COMMIT = "23b38e60d3506a7fefc2b31db65e680f4d7a8350"
UPSTREAM_VERSION = "1.10.0"
MIN_ROWS = 1193

P4_ROW_RE = re.compile(
    r"^\|\s*`(apps/p4/[^`]+)`\s*\|\s*([^|]+?)\s*\|\s*(✅|🟡|⬜|n/a)\s*\|$"
)
# Match declarations, not mentions, commented-out code or examples embedded
# in strings. Go raw strings do not use JS template literal escaping.
COMMENTS_AND_QUOTES = r"""//[^\n]*|/\*.*?\*/|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'"""
GO_LITERALS = re.compile(COMMENTS_AND_QUOTES + r"|`[^`]*`", re.S)
JS_LITERALS = re.compile(COMMENTS_AND_QUOTES + r"|`(?:\\.|[^`\\])*`", re.S)
GO_DECL_RE = re.compile(
    r"^(?:func\s+(?:\([^)]+\)\s*)?(\w+)\s*(?:\[[^\]]+\])?\s*\(|(?:type|const|var)\s+(\w+)\b)",
    re.M,
)
GO_TEST_RE = re.compile(
    r"^func\s+(Test[A-Z0-9_]\w*)\s*\(\s*(?:\w+\s*)?\*\s*testing\s*\.\s*T\s*,?\s*\)\s*\{",
    re.M,
)
JS_DECL_RE = re.compile(
    r"^[ \t]*(?:export\s+)?(?:async\s+)?(function|class|const|let|var)\s+([\w$]+)",
    re.M,
)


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


# Explicit implementation and regression references, keyed by the exact ledger
# path. Browser helpers cite both the binding and the tested server boundary;
# browser behavior itself is exercised by the Chromium job.
PROOFS = {
    "apps/p4/plugins/files/attachments.ts": (
        ("internal/files/attachments.go", "AttachTarget"),
        ("internal/files/attachments.go", "AttachedName"),
        ("internal/files/expansion_folders_uploads_test.go", "TestAttachmentsAndTransfersAndUploads"),
    ),
    "apps/p4/plugins/files/folders.ts": (
        ("internal/files/folders.go", "NewFoldersStore"),
        ("internal/files/expansion_folders_uploads_test.go", "TestStartTransferAndFoldersAndUploadManager"),
    ),
    "apps/p4/plugins/files/uploads.ts": (
        ("internal/files/uploads.go", "NewUploadManager"),
        ("internal/files/expansion_folders_uploads_test.go", "TestStartTransferAndFoldersAndUploadManager"),
    ),
    "apps/p4/plugins/files/viewer-load.ts": (
        ("internal/files/viewer_load.go", "NewViewerLoad"),
        ("internal/files/viewer_load_test.go", "TestViewerLoadSwitchAndRelease"),
        ("internal/files/viewer_load_test.go", "TestViewerLoadFailuresAndParentCancellation"),
    ),
    "apps/p4/plugins/providers/model-list.ts": (
        ("internal/p4providers/model_list.go", "RankedModels"),
        ("internal/runtime/web_entry.go", "piggyWebAPITS"),
        ("internal/p4providers/model_list_offer_test.go", "TestModelList"),
        ("internal/runtime/plugins_p4_test.go", "TestSlice2WebEntryAndRuntimeHelpers"),
    ),
    "apps/p4/plugins/runner/local-runner.ts": (
        ("internal/runner/local_runner.go", "LocalRunner"),
        ("internal/runner/runner_test.go", "TestLocalRunnerCrashRecovery"),
    ),
    "apps/p4/plugins/runner/worker-process.ts": (
        ("internal/runner/worker_process.go", "WorkerProcess"),
        ("internal/runner/runner_test.go", "TestLocalRunnerCrashRecovery"),
    ),
    "apps/p4/plugins/shell-env/env-watch.ts": (
        ("internal/shellenv/env_watch.go", "EnvWatch"),
        ("internal/shellenv/env_watch.go", "WatchFolderOS"),
        ("internal/shellenv/shellenv_test.go", "TestEnvWatchBehavior"),
        ("internal/shellenv/shellenv_test.go", "TestWatchFolderOS"),
        ("internal/shellenv/env_watch_lifecycle_test.go", "TestEnvWatchCloseTellsNothingOfAReadUnderWay"),
        ("internal/shellenv/env_watch_lifecycle_test.go", "TestEnvWatchKeepsFollowingAfterALaterReadFails"),
        ("internal/shellenv/env_watch_model_test.go", "TestEnvWatchModel"),
    ),
    "apps/p4/plugins/ssh/store.ts": (
        ("internal/ssh/store.go", "OpenFileStore"),
        ("internal/ssh/store.go", "MigrateHost"),
        ("internal/ssh/store_test.go", "TestStoreV1MigrationToV2"),
    ),
    "apps/p4/plugins/terminals/machine-terminals.ts": (
        ("internal/terminals/machine_terminals.go", "NewMachineListing"),
        ("internal/terminals/host_test.go", "TestMachineTerminals"),
    ),
    "apps/p4/plugins/terminals/running.ts": (
        ("internal/terminals/running.go", "NewRunningTerminal"),
        ("internal/terminals/viewer_test.go", "TestRunningTerminal"),
    ),
    "apps/p4/plugins/terminals/terminal-session.ts": (
        ("internal/terminals/terminal_session.go", "NewTerminalSession"),
        ("internal/terminals/terminal_session_test.go", "TestTerminalSessionSnapshotFitAndInput"),
        ("internal/terminals/terminal_session_test.go", "TestTerminalSessionReconnectAndFinalSnapshot"),
    ),
    "apps/p4/plugins/terminals/tools.ts": (
        ("internal/terminals/tools.go", "BuildWorkerTools"),
        ("internal/terminals/host_test.go", "TestTerminalToolsObjectAndWorker"),
    ),
    "apps/p4/plugins/terminals/contract.web.ts": (
        ("internal/server/static/terminal-pane.js", "TerminalsPane"),
        ("internal/server/server.go", "handleClassicJS"),
        ("internal/server/server_test.go", "TestFallbackIndexSecurityHeaders"),
    ),
    "apps/p4/plugins/terminals/keyboard-input.ts": (
        ("internal/server/static/terminal-input.js", "typedChange"),
        ("internal/server/terminal_cells.go", "encodeEdit"),
        ("internal/server/terminal_cells_test.go", "TestTerminalCellEdits"),
    ),
    "apps/p4/plugins/terminals/list-width.ts": (
        ("internal/server/static/terminal-pane.js", "bindListWidth"),
        ("internal/server/terminal_cells.go", "resizeBoth"),
        ("internal/server/terminal_cells_test.go", "TestTerminalCellStream"),
    ),
    "apps/p4/plugins/terminals/pane-controls.ts": (
        ("internal/server/static/terminal-pane.js", "bindPane"),
        ("internal/server/terminal.go", "handleTerminalSubroute"),
        ("internal/server/terminal_test.go", "TestTerminalPTYLifecycle"),
    ),
    "apps/p4/plugins/terminals/pointer-input.ts": (
        ("internal/server/static/terminal-input.js", "function mouse"),
        ("internal/terminals/terminal_mouse.go", "EncodeMouse"),
        ("internal/terminals/terminal_mouse_test.go", "TestGhosttyMouseReports"),
    ),
    "apps/p4/plugins/terminals/row-drawing.ts": (
        ("internal/server/static/terminal-screen.js", "drawRow"),
        ("internal/server/terminal_cells.go", "cellFrame"),
        ("internal/server/terminal_cells_test.go", "TestTerminalCellStream"),
    ),
    "apps/p4/plugins/terminals/screen.ts": (
        ("internal/server/static/terminal-screen.js", "class Screen"),
        ("internal/server/terminal_cells.go", "cellFrame"),
        ("internal/server/terminal_cells_test.go", "TestTerminalCellStream"),
    ),
    "apps/p4/plugins/terminals/selection-hold.ts": (
        ("internal/server/static/terminal-input.js", "function selected"),
        ("internal/server/terminal_cells.go", "cellInput"),
        ("internal/server/terminal_cells_test.go", "TestTerminalCellStream"),
    ),
    "apps/p4/plugins/terminals/session-location.ts": (
        ("internal/server/static/terminal-pane.js", "sessionWhere"),
        ("internal/server/terminal.go", "resolveTerminalCWD"),
        ("internal/server/terminal_test.go", "TestTerminalPTYLifecycle"),
    ),
    "apps/p4/plugins/transcript/quote-text.ts": (
        ("internal/transcript/quote_text.go", "PlainText"),
        ("internal/runtime/plugins_p4.go", "p4TranscriptWebTS"),
        ("internal/transcript/quote_text_test.go", "TestPlainTextLinearTimeCases"),
        ("internal/runtime/plugins_p4_test.go", "TestSeedCoreP4Plugins"),
    ),
}


def declarations(path: str) -> set[str]:
    full = os.path.join(REPO_ROOT, path)
    if not os.path.isfile(full):
        return set()
    with open(full, encoding="utf-8") as fh:
        source = fh.read()
    if path.endswith(".go"):
        source = GO_LITERALS.sub(" ", source)
        if path.endswith("_test.go"):
            return set(GO_TEST_RE.findall(source))
        return {fn or name for fn, name in GO_DECL_RE.findall(source)}
    if path.endswith(".js"):
        bindings = JS_DECL_RE.findall(JS_LITERALS.sub(" ", source))
        return {token for kind, name in bindings for token in (name, f"{kind} {name}")}
    return set()


def check_proofs(ported: dict[str, list[str]]) -> list[str]:
    errors = []
    with open(UNPROVEN_BASELINE_PATH, encoding="utf-8") as fh:
        lines = fh.read().splitlines()
    baseline = set(lines)
    for i in range(1, len(lines)):
        if lines[i] <= lines[i - 1]:
            errors.append(f"portmap-unproven-baseline.txt:{i + 1}: duplicate or unsorted path: {lines[i]}")
    unproven = ported.keys() - PROOFS.keys()
    for path in sorted(unproven - baseline):
        errors.append(f"new unproven port: {path}; supply explicit implementation and test evidence")
    for path in sorted(baseline - unproven):
        errors.append(f"stale portmap-unproven-baseline.txt entry: {path}")

    symbols: dict[str, set[str]] = {}
    for upstream, refs in PROOFS.items():
        if upstream not in ported:
            errors.append(f"stale proof for non-ported or missing row: {upstream}")
            continue
        code = {path for path, _ in refs if not path.endswith("_test.go")}
        targets = set(ported[upstream])
        if code != targets:
            errors.append(f"{upstream}: proof and PORT_MAP targets differ: {sorted(code ^ targets)}")
            continue
        packages = {os.path.dirname(path) for path in code if path.endswith(".go")}
        tested = {os.path.dirname(path) for path, _ in refs if path.endswith("_test.go")}
        if not tested or tested != packages:
            errors.append(f"{upstream}: require explicit unit test evidence for each Go package")
            continue
        for path, symbol in refs:
            if path not in symbols:
                symbols[path] = declarations(path)
            if symbol not in symbols[path]:
                kind = "unit test" if path.endswith("_test.go") else "symbol"
                errors.append(f"{upstream}: missing {kind} declaration {symbol!r} in {path}")
    return errors


def category_of(upstream_path: str) -> str:
    parts = upstream_path.split("/")
    if len(parts) >= 4 and parts[2] == "plugins":
        return f"plugins/{parts[3]}"
    if len(parts) >= 4 and parts[2] == "src" and parts[3] in {"api", "things", "web"}:
        return f"src/{parts[3]}"
    if len(parts) >= 3:
        return parts[2]
    return "root"


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--verify-only", action="store_true", help="Validate without rewriting proof/ artifacts")
    args = ap.parse_args(argv)

    errors: list[str] = []

    offenders = check_inline_styles()
    if offenders:
        errors.append(f'forbidden inline style=" found in: {", ".join(offenders)}')

    errors.extend(check_inventory_jsonl())

    if not os.path.isfile(PORT_MAP_PATH):
        errors.append("missing docs/parity/PORT_MAP.md")
    if not os.path.isfile(BASELINE_PATH):
        errors.append("missing docs/parity/ported-baseline.txt")
    if not os.path.isfile(UNPROVEN_BASELINE_PATH):
        errors.append("missing docs/parity/portmap-unproven-baseline.txt")
    if errors:
        for e in errors:
            print(f"ERROR: {e}", file=sys.stderr)
        return 1

    with open(BASELINE_PATH, "r", encoding="utf-8") as fh:
        baseline = int(fh.read().strip())

    seen_upstream: set[str] = set()
    rows: list[tuple[str, list[str], str]] = []
    ported: dict[str, list[str]] = {}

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
                ported[upstream] = targets
            rows.append((upstream, targets, status))

    if len(rows) < MIN_ROWS:
        errors.append(f"PORT_MAP.md has only {len(rows)} rows (expected at least {MIN_ROWS} v{UPSTREAM_VERSION} apps/p4 files)")

    if len(ported) < baseline:
        errors.append(f"ported count {len(ported)} regressed below baseline {baseline} (docs/parity/ported-baseline.txt)")

    errors.extend(check_proofs(ported))

    if errors:
        for e in errors:
            print(f"ERROR: {e}", file=sys.stderr)
        return 1

    if not args.verify_only:
        os.makedirs(PROOF_DIR, exist_ok=True)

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

            if upstream in PROOFS:
                code_refs = []
                unit_tests = []
                for path, symbol in PROOFS[upstream]:
                    refs = unit_tests if path.endswith("_test.go") else code_refs
                    refs.append({"file": path, "symbol": symbol})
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
            elif status in {"✅", "🟡"}:
                if status == "✅":
                    why = "Marked ported in PORT_MAP.md but lacks explicit implementation and unit test evidence."
                else:
                    why = f"Partially ported in {', '.join(targets) if targets else 'PiG Roam'}; see docs/parity/inventory/ for remaining scope."
                pm_entries.append({
                    "id": upstream,
                    "status": "GAP",
                    "why": why,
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
        f"(ledger ported={len(ported)} >= baseline={baseline}, proven={len(PROOFS)}, "
        f"unproven={len(ported) - len(PROOFS)}), 0 duplicates, 0 inline styles"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
