#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Compute an impact-driven GitHub Actions CI plan for a PR or event.

Uses `automation/ci/changed-packages.py --json --committed` to select only the
Go packages, OS-specific tests, portmap rows, and subsystem jobs actually
affected by a pull request, while preserving the full matrix for schedule,
workflow_dispatch, release/* branches, ci:full label, or global-impact edits
(go.mod, go.sum, .go-version, workflow-wide changes).
"""
from __future__ import annotations

import argparse
import json
import os
import re
import subprocess
import sys
from collections.abc import Callable
from pathlib import Path

FULL_TRIGGER_FILES = {
    "go.mod",
    "go.sum",
    "go.work",
    "go.work.sum",
    ".go-version",
    ".node-version",
    "Makefile",
    ".github/workflows/ci.yml",
    "automation/ci/ci-tiers.txt",
    "automation/ci/ci-plan.sh",
    "automation/ci/impact-plan.py",
}

FULL_TRIGGER_PREFIXES = (
    "automation/make/",
)

WINDOWS_ONLY_RE = re.compile(r"(_windows(_[^/]+)?\.go|\.ps1)$")
MACOS_ONLY_RE = re.compile(r"(_darwin(_[^/]+)?\.(go|s))$")

WINDOWS_PATTERNS = (
    WINDOWS_ONLY_RE,
    re.compile(r"^internal/crossspawn/"),
    re.compile(r"^internal/nativeplatform/"),
    re.compile(r"^internal/shellconfig/"),
    re.compile(r"^cmd/pig/"),
    re.compile(r"^docs/site/public/install\.ps1$"),
    re.compile(r"^automation/ci/install-windows-tools\.ps1$"),
)

MACOS_PATTERNS = (
    MACOS_ONLY_RE,
    re.compile(r"^internal/nativeplatform/"),
    re.compile(r"^cmd/pig/"),
    re.compile(r"^docs/site/public/install\.sh$"),
)

SUBSYSTEM_RULES = {
    "run_durable": ("durable/", "go.mod", ".upstream/pin"),
    "run_conformance": ("coding/extension/", "extensions/", "test/extension-conformance/", "go.mod"),
    "run_chord": ("chord/", "examples/chord-todo/"),
    "run_node_runtime": ("coding/extension/host/subprocess/", "extensions/sdk-ts/"),
    "run_node_loader": ("coding/extension/host/subprocess/runtime-node/", "extensions/sdk-ts/"),
    "run_android": ("cmd/pig/", "internal/codingagent/selfupdate", "automation/release/"),
    "run_toolchains": ("extensions/sdk/", "extensions/sdk-py/", "extensions/sdk-rs/", "extensions/sdk-lisp/", "extensions/sdk-ts/"),
}

# Too slow for one go test process: each gets its full-run rows of ci-tiers.txt.
SHARDED_ROWS = {
    "github.com/Pi-in-Go/PiG/coding/cli": "test-cli-",
    "github.com/Pi-in-Go/PiG/test/extension-conformance": "test-conformance-",
}


def matches_any(path: str, patterns: tuple[re.Pattern[str], ...]) -> bool:
    return any(p.search(path) for p in patterns)


def git_changed_files(root: Path, base: str, head: str) -> list[str]:
    out = subprocess.check_output(
        ["git", "-C", str(root), "diff", "--name-only", f"{base}...{head}"],
        text=True,
    )
    return [line.strip() for line in out.splitlines() if line.strip()]


def run_changed_packages(root: Path, base: str, target: str = "") -> dict:
    script = root / "automation" / "ci" / "changed-packages.py"
    env = os.environ.copy()
    if target:
        # go list only: match the native runner's build constraints, including its test imports and cgo files.
        env.update(GOOS=target, GOARCH={"windows": "amd64", "darwin": "arm64"}[target], CGO_ENABLED="1")
    out = subprocess.check_output(
        [sys.executable, str(script), "--base", base, "--json", "--committed"],
        cwd=str(root),
        env=env,
        text=True,
    )
    return json.loads(out)


def shard_packages(pkgs: list[str], max_per_shard: int = 30) -> list[list[str]]:
    if not pkgs:
        return []
    ordered = sorted(set(pkgs))
    if len(ordered) <= max_per_shard:
        return [ordered]
    return [ordered[i : i + max_per_shard] for i in range(0, len(ordered), max_per_shard)]


def sharded_rows(pkgs: list[str]) -> list[dict]:
    tiers = Path(__file__).with_name("ci-tiers.txt").read_text(encoding="utf-8")
    rows = []
    for pkg in pkgs:
        if prefix := SHARDED_ROWS.get(pkg):
            names = re.findall(rf"^\s*linux\s*\|\s*({prefix}\d+)\s*\|", tiers, re.M)
            if not names:
                raise ValueError(f"ci-tiers.txt has no linux row {prefix}N")
            rows += [{"shard": f"impact-{n}", "packages": pkg, "target": f"ci-{n}"} for n in names]
    return rows


def compute_plan(
    *,
    event: str,
    branch: str,
    changed_files: list[str],
    affected_packages: list[str],
    module_wide: bool = False,
    full_label: bool = False,
    draft: bool = False,
    portmap_requested: bool = True,
    max_per_shard: int = 30,
    max_portmap_per_shard: int = 15,
    native_packages: Callable[[str], list[str]] | None = None,
) -> dict:
    # Full fallback conditions. Draft pull requests stay on the light impact plan
    # and never launch the full matrix even when ci:full, module-wide, or global
    # files are touched (non-PR events ignore draft).
    full_reason = ""
    if event in ("schedule", "workflow_dispatch", "push", "merge_group"):
        full_reason = f"event={event}"
    elif event == "pull_request" and draft:
        full_reason = ""
    elif branch.startswith("release/"):
        full_reason = f"branch={branch}"
    elif full_label:
        full_reason = "full-requested (ci:full, ready_for_review, or os-specific)"
    elif module_wide:
        full_reason = "module-wide change"
    else:
        for f in changed_files:
            if f in FULL_TRIGGER_FILES or any(f.startswith(p) for p in FULL_TRIGGER_PREFIXES):
                full_reason = f"global file={f}"
                break

    if full_reason:
        return {
            "full": True,
            "full_reason": full_reason,
            "linux_pkgs": [],
            "linux_shards": [],
            "sharded_rows": [],
            "windows_pkgs": [],
            "macos_pkgs": [],
            "portmap_changed": True,
            "portmap_shards": [],
            "run_durable": True,
            "run_conformance": True,
            "run_chord": True,
            "run_node_runtime": True,
            "run_node_loader": True,
            "run_android": True,
            "run_toolchains": True,
        }
    linux_pkgs = sorted(set(affected_packages))
    rows = sharded_rows(linux_pkgs)
    plain_pkgs = [p for p in linux_pkgs if p not in {r["packages"] for r in rows}]
    linux_shards = shard_packages(plain_pkgs, max_per_shard=max_per_shard)

    win_triggered = any(
        not MACOS_ONLY_RE.search(f) and matches_any(f, WINDOWS_PATTERNS)
        for f in changed_files
    )
    mac_triggered = any(
        not WINDOWS_ONLY_RE.search(f) and matches_any(f, MACOS_PATTERNS)
        for f in changed_files
    )

    def native(target: str) -> list[str]:
        selected = native_packages(target) if native_packages is not None else affected_packages
        return sorted(set(selected).difference(SHARDED_ROWS))

    windows_pkgs = native("windows") if win_triggered else []
    macos_pkgs = native("darwin") if mac_triggered else []

    portmap_file_edited = any(
        f == "docs/parity/PORT_MAP.md" or f.startswith("test/parity/ledgers/portmap-")
        for f in changed_files
    )
    portmap_changed = portmap_file_edited or (portmap_requested and bool(linux_pkgs))
    portmap_shards = shard_packages(linux_pkgs, max_per_shard=max_portmap_per_shard) if portmap_changed else []

    subsystems: dict[str, bool] = {}
    for key, prefixes in SUBSYSTEM_RULES.items():
        files_for_key = (
            [f for f in changed_files if not (f.startswith("extensions/") and f.endswith(".md"))]
            if key == "run_conformance"
            else changed_files
        )
        hit = any(f.startswith(prefixes) for f in files_for_key) or any(
            any(pkg.startswith(p.rstrip("/")) or f"/{p.rstrip('/')}" in pkg for p in prefixes)
            for pkg in linux_pkgs
        )
        subsystems[key] = hit

    return {
        "full": False,
        "full_reason": "",
        "linux_pkgs": linux_pkgs,
        "linux_shards": linux_shards,
        "sharded_rows": rows,
        "windows_pkgs": windows_pkgs,
        "macos_pkgs": macos_pkgs,
        "portmap_changed": portmap_changed,
        "portmap_shards": portmap_shards,
        **subsystems,
    }


def native_matrix(prefix: str, packages: list[str]) -> list[dict]:
    if not packages:
        return []
    grouped = Path(__file__).with_name("test-grouped.sh").read_text(encoding="utf-8")
    spec = re.search(r"^SHARDED_SPEC=\(\n(.*?)^\)$", grouped, re.M | re.S)
    if not spec:
        raise ValueError("missing SHARDED_SPEC in test-grouped.sh")
    counts = {}
    for row in spec[1].splitlines():
        path, count = row.strip().split(":")
        if not path.startswith("./") or int(count) < 1:
            raise ValueError(f"invalid SHARDED_SPEC row: {row}")
        counts["github.com/Pi-in-Go/PiG/" + path.removeprefix("./")] = int(count)
    # Give long-running packages their own runner. Its pinned test partitions each keep go test's normal timeout.
    rows = [{"packages": p, "shards": counts[p]} for p in packages if p in counts]
    rows.extend({"packages": " ".join(group)} for group in shard_packages([p for p in packages if p not in counts]))
    # CLI and extension conformance already have dedicated SHARDED_ROWS jobs.
    cargo = {
        "github.com/Pi-in-Go/PiG/coding/extension/host/subprocess": "subprocess",
        "github.com/Pi-in-Go/PiG/coding/extension/host/runtimecell": "runtimecell",
        "github.com/Pi-in-Go/PiG/env": "env-oracle",
    }
    for i, row in enumerate(rows, 1):
        row["shard"] = f"impact-{prefix}-{i}"
        row["cargo"] = " ".join(cargo[p] for p in row["packages"].split() if p in cargo)
    return rows


def format_github_output(plan: dict, portmap_packages_file: str = "") -> str:
    linux_matrix = [
        {"shard": f"impact-{i+1}", "packages": " ".join(shard)}
        for i, shard in enumerate(plan["linux_shards"])
    ] + plan["sharded_rows"]
    windows_matrix = native_matrix("win", plan["windows_pkgs"])
    macos_matrix = native_matrix("mac", plan["macos_pkgs"])
    lines = [
        f"full={'true' if plan['full'] else 'false'}",
        f"full-reason={plan['full_reason']}",
        f"linux-impact={json.dumps(linux_matrix, separators=(',', ':'))}",
        f"windows-impact={json.dumps(windows_matrix, separators=(',', ':'))}",
        f"macos-impact={json.dumps(macos_matrix, separators=(',', ':'))}",
        f"portmap-changed={'true' if plan['portmap_changed'] else 'false'}",
        f"portmap-impact={json.dumps([{'shard': f'portmap-impact-{i+1}', 'packages': ' '.join(shard), 'diff_portmap': (i == 0)} for i, shard in enumerate(plan.get('portmap_shards') or ([] if not plan['portmap_changed'] else [[]]))], separators=(',', ':'))}",
        f"portmap-packages-file={portmap_packages_file}",
        f"run-durable={'true' if plan['run_durable'] else 'false'}",
        f"run-conformance={'true' if plan['run_conformance'] else 'false'}",
        f"run-chord={'true' if plan['run_chord'] else 'false'}",
        f"run-node-runtime={'true' if plan['run_node_runtime'] else 'false'}",
        f"run-node-loader={'true' if plan['run_node_loader'] else 'false'}",
        f"run-android={'true' if plan['run_android'] else 'false'}",
        f"run-toolchains={'true' if plan['run_toolchains'] else 'false'}",
    ]
    return "\n".join(lines) + "\n"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path("."))
    parser.add_argument("--base", required=True)
    parser.add_argument("--head", default="HEAD")
    parser.add_argument("--event", required=True)
    parser.add_argument("--branch", default="")
    parser.add_argument("--full-label", action="store_true")
    parser.add_argument("--full-requested", action="store_true")
    parser.add_argument("--draft", action="store_true")
    parser.add_argument("--max-per-shard", type=int, default=30)
    parser.add_argument("--portmap-requested", default="true", help="true|false from classify-changes.sh; defaults to true (fail-closed)")
    parser.add_argument("--portmap-packages-out", default="")
    parser.add_argument("--github-output", action="store_true")
    args = parser.parse_args(argv)

    root = args.root.resolve()
    changed_files = git_changed_files(root, args.base, args.head)
    cp = run_changed_packages(root, args.base)
    affected = cp.get("affected", [])
    module_wide = bool(cp.get("module_wide"))

    plan = compute_plan(
        event=args.event,
        branch=args.branch,
        changed_files=changed_files,
        affected_packages=affected,
        native_packages=lambda target: run_changed_packages(root, args.base, target)["affected"],
        module_wide=module_wide,
        full_label=args.full_label or args.full_requested,
        draft=args.draft,
        portmap_requested=(args.portmap_requested.lower() != "false"),
        max_per_shard=args.max_per_shard,
    )
    if args.portmap_packages_out:
        out_path = Path(args.portmap_packages_out)
        out_path.parent.mkdir(parents=True, exist_ok=True)
        out_path.write_text("\n".join(plan["linux_pkgs"]) + ("\n" if plan["linux_pkgs"] else ""), encoding="utf-8")

    if args.github_output:
        sys.stdout.write(format_github_output(plan, args.portmap_packages_out))
    else:
        json.dump(plan, sys.stdout, indent=2)
        sys.stdout.write("\n")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
