#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Generate docs/parity/PORT_MAP_ROAM.md from .upstream/current/apps/roam and apps/pig-roam/docs/parity/inventory/*.jsonl.

One row per non-test .ts/.tsx source file in .upstream/current/apps/roam at the pinned Pi version.
Go targets and status are derived deterministically from PiG Roam feature inventory rows (*.jsonl)
merged with their port overlays (port-*.jsonl). Historical `apps/p4/` upstream citations in the
inventory are matched to `apps/roam/` on the input side only when the corresponding file exists in
the pinned `apps/roam` tree; absent files are omitted from the tables.

Status derivation rule:
- Known raw statuses are validated strictly (unknown statuses are a hard error):
  - ported: `ported`, `done`, `closed`
  - partial: `partial`, `ported-unverified`
  - n/a: `host`, `not-applicable`
  - missing: `missing`, `open`
- Per inventory row (`id`):
  - An overlay (`port-*.jsonl`) is later than the feature row and overrides it.
  - When multiple overlays for one `id` disagree, the lowest status wins
    (`missing`/`open` < `not-applicable` < `host` < `partial` < `ported-unverified` < `ported`/`done`/`closed`).
- Per upstream `apps/roam` file:
  - Uncited (no inventory row cites the file) -> `⬜`.
  - All citing rows are `n/a` -> `n/a`.
  - Every citing row is `ported` or `n/a` (with at least one `ported`) -> `✅`.
  - Otherwise, if any citing row is `ported` or `partial` -> `🟡`.
  - Otherwise -> `⬜`.
- Every extracted Go target path must stay inside the Roam app root (no `..` components, no symlink escape) and exist;
  missing or escaping targets are a hard error.
- A non-empty `piglet`/`piggy` field must match at least one Roam app Go file OR be an explicit PiG host-repo reference
  (`github.com/(?:Pi-in-Go|MichaelKinsy)/PiG/<path>`) whose path exists in the enclosing PiG repo. Any other unmatched value is a
  hard error.
- A file whose derived status is `✅` must cite at least one Go file; `✅` with zero Go targets is a hard error.
  A row with `🟡` and no Go target is formatted as `(partial; no Go file cited)`, never `(not started)`.
"""
from __future__ import annotations

import argparse
import collections
import json
import pathlib
import re
import subprocess
import sys

GO_FILE_RE = re.compile(r"(?<![A-Za-z0-9_./-])(?:internal|cmd|pkg|skins)/[A-Za-z0-9_./-]+\.go")
PIG_HOST_REF_RE = re.compile(r"(?<![A-Za-z0-9_./-])github\.com/(?:Pi-in-Go|MichaelKinsy)/PiG/([A-Za-z0-9_./-]+)(?::\d+(?:-\d+)?)?")

STATUS_RANK = {
    "ported": 5,
    "done": 5,
    "closed": 5,
    "ported-unverified": 4,
    "partial": 3,
    "host": 2,
    "not-applicable": 1,
    "missing": 0,
    "open": 0,
}


def should_ignore_source(rel: str) -> bool:
    parts = pathlib.PurePosixPath(rel).parts
    name = pathlib.PurePosixPath(rel).name
    if name.endswith((".test.ts", ".spec.ts", ".test.tsx", ".spec.tsx")):
        return True
    if any(part in {"test", "tests", "__tests__"} for part in parts):
        return True
    return False


def discover_roam_sources(upstream_root: pathlib.Path) -> list[str]:
    base = upstream_root / "apps" / "roam"
    if not base.is_dir():
        raise SystemExit(f"gen-port-map-roam: upstream apps/roam not found: {base}")
    out: list[str] = []
    for path in base.rglob("*"):
        if not path.is_file():
            continue
        if path.suffix not in {".ts", ".tsx"} and not path.name.endswith(".d.ts"):
            continue
        rel = "apps/roam/" + path.relative_to(base).as_posix()
        if should_ignore_source(rel):
            continue
        out.append(rel)
    return sorted(out)


def validate_status(raw: str, context: str) -> str:
    if raw not in STATUS_RANK:
        raise SystemExit(f"gen-port-map-roam: unknown status {raw!r} in {context}")
    return raw


def normalize_status(raw: str, context: str = "") -> str:
    validate_status(raw, context or "<unknown>")
    if raw in {"ported", "done", "closed"}:
        return "ported"
    if raw in {"partial", "ported-unverified"}:
        return "partial"
    if raw in {"host", "not-applicable"}:
        return "na"
    return "missing"


def extract_go_files(value: object) -> list[str]:
    if not value:
        return []
    return sorted(set(GO_FILE_RE.findall(str(value))))


def extract_pig_host_refs(value: object) -> list[str]:
    if not value:
        return []
    return sorted(set(PIG_HOST_REF_RE.findall(str(value))))


def validate_contained_target(root: pathlib.Path, rel_target: str, *, require_file: bool = True, label: str | None = None) -> str | None:
    """Validate rel_target stays within root (no .. components, no symlink escape) and exists.

    Returns None when valid, or an error description when invalid.
    """
    pure = pathlib.PurePosixPath(rel_target)
    if pure.is_absolute() or ".." in pure.parts:
        return f"target path {rel_target!r} escapes root via '..' or absolute path"
    root_resolved = root.resolve()
    candidate = root / pure
    try:
        resolved = candidate.resolve()
    except OSError as exc:
        return f"cannot resolve target {rel_target!r}: {exc}"
    try:
        resolved.relative_to(root_resolved)
    except ValueError:
        prefix = label or root.name
        return f"target path {rel_target!r} resolves outside {prefix}/"
    if require_file:
        if not candidate.is_file():
            prefix = label or root.name
            return f"missing Go target {prefix}/{rel_target}"
    elif not candidate.exists():
        return f"missing PiG host target {rel_target}"
    return None


def read_roam_app_commit(roam_app_root: pathlib.Path, repo_root: pathlib.Path | None = None) -> tuple[str, pathlib.Path, str]:
    app_resolved = roam_app_root.resolve()
    if repo_root is None:
        top = subprocess.run(
            ["git", "-C", str(app_resolved.parent), "rev-parse", "--show-toplevel"],
            capture_output=True,
            text=True,
        )
        if top.returncode != 0:
            raise SystemExit(f"gen-port-map-roam: failed to locate enclosing git repo for {roam_app_root}: {top.stderr.strip()}")
        repo_root = pathlib.Path(top.stdout.strip()).resolve()
    else:
        repo_root = repo_root.resolve()

    try:
        rel_app = app_resolved.relative_to(repo_root).as_posix()
    except ValueError as exc:
        raise SystemExit(f"gen-port-map-roam: roam app path {roam_app_root} is not inside repo {repo_root}") from exc

    ls_files = subprocess.run(
        ["git", "-C", str(repo_root), "ls-files", "-s", "--", rel_app],
        capture_output=True,
        text=True,
    )
    if ls_files.returncode != 0:
        raise SystemExit(f"gen-port-map-roam: failed to read gitlink for {rel_app}: {ls_files.stderr.strip()}")
    gitlink_sha = ""
    for line in ls_files.stdout.splitlines():
        meta, _, path = line.partition("\t")
        parts = meta.split()
        if len(parts) >= 2 and parts[0] == "160000" and path == rel_app:
            gitlink_sha = parts[1]
            break
    if not gitlink_sha:
        if (app_resolved / "docs" / "parity" / "inventory").is_dir():
            return "in-tree", repo_root, rel_app
        raise SystemExit(f"gen-port-map-roam: no mode-160000 gitlink entry for {rel_app} in {repo_root}")

    sub_top = subprocess.run(
        ["git", "-C", str(app_resolved), "rev-parse", "--show-toplevel"],
        capture_output=True,
        text=True,
    )
    if sub_top.returncode != 0 or pathlib.Path(sub_top.stdout.strip()).resolve() != app_resolved:
        raise SystemExit(f"gen-port-map-roam: {roam_app_root} is not an initialized git checkout (expected submodule at {gitlink_sha})")

    head = subprocess.run(
        ["git", "-C", str(app_resolved), "rev-parse", "HEAD"],
        capture_output=True,
        text=True,
    )
    if head.returncode != 0:
        raise SystemExit(f"gen-port-map-roam: failed to read HEAD commit of {roam_app_root}: {head.stderr.strip()}")
    head_sha = head.stdout.strip()
    if head_sha != gitlink_sha:
        raise SystemExit(
            f"gen-port-map-roam: {rel_app} submodule HEAD ({head_sha}) does not match gitlink ({gitlink_sha}); "
            "sync the submodule or update the gitlink before regenerating"
        )
    dirty = subprocess.run(
        ["git", "-C", str(app_resolved), "status", "--porcelain"],
        capture_output=True,
        text=True,
    )
    if dirty.returncode != 0:
        raise SystemExit(f"gen-port-map-roam: failed to check dirty status of {roam_app_root}: {dirty.stderr.strip()}")
    if dirty.stdout.strip():
        sample = ", ".join(line.strip() for line in dirty.stdout.splitlines()[:5])
        raise SystemExit(
            f"gen-port-map-roam: {rel_app} submodule has uncommitted or untracked changes ({sample}); "
            f"clean or commit {rel_app}/ before regenerating"
        )
    return gitlink_sha, repo_root, rel_app


def read_pin_metadata(pin_file: pathlib.Path) -> dict[str, str]:
    if not pin_file.is_file():
        raise SystemExit(f"gen-port-map-roam: upstream pin file not found: {pin_file}")
    meta: dict[str, str] = {}
    for line in pin_file.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        key, val = line.split("=", 1)
        meta[key.strip()] = val.strip()
    if not meta.get("commit") or not (meta.get("version") or meta.get("ref")):
        raise SystemExit(f"gen-port-map-roam: {pin_file} must define commit and version (or ref)")
    return meta


def resolve_upstream_root(upstream_arg: str | None, pin_file: pathlib.Path, pin: dict[str, str]) -> pathlib.Path:
    pin_version = pin.get("version")
    if upstream_arg is None:
        if pin_version:
            pinned_dir = pin_file.parent / f"v{pin_version}"
            if pinned_dir.is_dir():
                return pinned_dir
        return pin_file.parent / "current"
    upstream_root = pathlib.Path(upstream_arg)
    if pin_version and upstream_root.is_symlink():
        resolved_name = upstream_root.resolve().name
        expected_name = f"v{pin_version}"
        if resolved_name != expected_name:
            raise SystemExit(
                f"gen-port-map-roam: {upstream_root} resolves to {resolved_name}, "
                f"which does not match {pin_file} version {expected_name}"
            )
    return upstream_root


def section_for(rel: str) -> str:
    parts = pathlib.PurePosixPath(rel).parts
    if len(parts) >= 4 and parts[2] == "plugins":
        return f"apps/roam/plugins/{parts[3]}/"
    if len(parts) >= 3:
        return f"apps/roam/{parts[2]}/"
    return "apps/roam/"


def parse_cited_line(line_spec: str) -> int | None:
    """Parse the highest line number from an upstream `:line` or `:start-end` suffix."""
    if not line_spec:
        return None
    if line_spec.isdigit():
        return int(line_spec)
    m = re.fullmatch(r"(\d+)-(\d+)", line_spec)
    if m:
        return max(int(m.group(1)), int(m.group(2)))
    return None


def map_inventory_upstream(raw_upstream: str) -> tuple[str, bool, int | None] | None:
    """Map an inventory upstream reference to an apps/roam path.

    Returns (mapped_roam_path, is_historical_p4, cited_line) or None for non-Roam rows (e.g. native shells).
    """
    raw_rel, _, line_spec = raw_upstream.partition(":")
    cited_line = parse_cited_line(line_spec)
    if raw_rel.startswith("apps/roam/"):
        return raw_rel, False, cited_line
    if raw_rel.startswith("apps/p4/"):
        return "apps/roam/" + raw_rel.removeprefix("apps/p4/"), True, cited_line
    return None


def load_inventory(
    inventory_dir: pathlib.Path,
    roam_app_root: pathlib.Path,
    repo_root: pathlib.Path | None = None,
    rel_app: str = "apps/pig-roam",
) -> tuple[dict[str, list[tuple[str, str, list[str], bool, int | None]]], int, int]:
    if not inventory_dir.is_dir():
        raise SystemExit(
            f"gen-port-map-roam: PiG Roam inventory directory not found: {inventory_dir}"
        )

    ports_by_id: dict[str, list[tuple[str, dict[str, object]]]] = collections.defaultdict(list)
    for path in sorted(inventory_dir.glob("port-*.jsonl")):
        for line_no, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            line = line.strip()
            if not line:
                continue
            obj = json.loads(line)
            ctx = f"{path.name}:{line_no} (id={obj.get('id')!r})"
            validate_status(str(obj.get("status") or ""), ctx)
            ports_by_id[str(obj["id"])].append((ctx, obj))

    by_file: dict[str, list[tuple[str, str, list[str], bool, int | None]]] = collections.defaultdict(list)
    total_feature_rows = 0
    total_port_rows = sum(len(v) for v in ports_by_id.values())
    missing_targets: list[str] = []

    for path in sorted(inventory_dir.glob("*.jsonl")):
        if path.name.startswith("port-"):
            continue
        for line_no, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            line = line.strip()
            if not line:
                continue
            obj = json.loads(line)
            total_feature_rows += 1
            fid = str(obj["id"])
            ctx = f"{path.name}:{line_no} (id={fid!r})"
            raw_feature_status = str(obj.get("status") or "")
            validate_status(raw_feature_status, ctx)

            upstream = str(obj.get("upstream") or "")
            if not upstream:
                continue
            mapped = map_inventory_upstream(upstream)
            if mapped is None:
                continue
            rel, is_historical, cited_line = mapped

            overlays = ports_by_id.get(fid, [])
            if overlays:
                effective_status = min(
                    (str(ov.get("status") or "") for _, ov in overlays),
                    key=lambda st: STATUS_RANK[st],
                )
            else:
                effective_status = raw_feature_status

            targets: set[str] = set()
            field_entries: list[tuple[str, object]] = [(ctx, obj.get("piglet") if obj.get("piglet") is not None else obj.get("piggy"))]
            for ov_ctx, overlay in overlays:
                field_entries.append((ov_ctx, overlay.get("piglet") if overlay.get("piglet") is not None else overlay.get("piggy")))
            for entry_ctx, raw_val in field_entries:
                if raw_val is None or not str(raw_val).strip():
                    continue
                matched_go = extract_go_files(raw_val)
                if matched_go:
                    targets.update(matched_go)
                    continue
                host_refs = extract_pig_host_refs(raw_val)
                if host_refs:
                    if repo_root is not None:
                        for href in host_refs:
                            err = validate_contained_target(repo_root, href, require_file=False)
                            if err:
                                missing_targets.append(f"{entry_ctx}: {err}")
                    continue
                missing_targets.append(f"{entry_ctx}: non-empty piglet field {raw_val!r} matched no Roam Go target or PiG host reference")

            for target in sorted(targets):
                err = validate_contained_target(roam_app_root, target, require_file=True, label=rel_app)
                if err:
                    missing_targets.append(f"{ctx}: {err}")

            by_file[rel].append((fid, normalize_status(effective_status, ctx), sorted(targets), is_historical, cited_line))

    if total_feature_rows == 0:
        raise SystemExit(f"gen-port-map-roam: zero feature rows loaded from {inventory_dir}")
    if missing_targets:
        details = "\n  ".join(missing_targets[:20])
        more = f"\n  ... and {len(missing_targets) - 20} more" if len(missing_targets) > 20 else ""
        raise SystemExit(f"gen-port-map-roam: inventory cites non-existent Go target(s):\n  {details}{more}")

    return by_file, total_feature_rows, total_port_rows


def generate(
    upstream_root: pathlib.Path | None,
    roam_app_root: pathlib.Path,
    pin_file: pathlib.Path,
    repo_root: pathlib.Path | None = None,
) -> str:
    pin = read_pin_metadata(pin_file)
    pin_display = pin.get("version") or pin["ref"]
    pin_commit = pin["commit"]
    resolved_upstream = resolve_upstream_root(
        str(upstream_root) if upstream_root is not None else None,
        pin_file,
        pin,
    )

    upstream_files = discover_roam_sources(resolved_upstream)
    upstream_set = set(upstream_files)
    app_commit, resolved_repo_root, rel_app = read_roam_app_commit(roam_app_root, repo_root=repo_root)

    inventory_dir = roam_app_root / "docs" / "parity" / "inventory"
    by_file, total_feature_rows, total_port_rows = load_inventory(
        inventory_dir,
        roam_app_root,
        repo_root=resolved_repo_root,
        rel_app=rel_app,
    )

    absent_files = sorted(rel for rel in by_file if rel not in upstream_set)
    absent_row_count = sum(len(by_file[rel]) for rel in absent_files)
    absent_plugins = sorted(
        {
            pathlib.PurePosixPath(rel).parts[3]
            for rel in absent_files
            if len(pathlib.PurePosixPath(rel).parts) >= 4 and pathlib.PurePosixPath(rel).parts[2] == "plugins"
        }
        - {
            pathlib.PurePosixPath(rel).parts[3]
            for rel in upstream_files
            if len(pathlib.PurePosixPath(rel).parts) >= 4 and pathlib.PurePosixPath(rel).parts[2] == "plugins"
        }
    )

    rows_by_section: dict[str, list[tuple[str, str, str]]] = collections.defaultdict(list)
    counts: collections.Counter[str] = collections.Counter()
    cited_count = 0
    uncited_count = 0
    not_started_count = 0
    historical_matched_files = 0
    drifted_files_count = 0
    drifted_rows_count = 0

    for rel in upstream_files:
        entries = by_file.get(rel, [])
        if not entries:
            status = "⬜"
            go_cell = "(unassessed; no inventory row cites this file)"
            uncited_count += 1
        else:
            cited_count += 1
            if any(is_hist for _, _, _, is_hist, _ in entries):
                historical_matched_files += 1
            file_line_count = len((resolved_upstream / rel).read_text(encoding="utf-8", errors="replace").splitlines())
            effective_statuses: set[str] = set()
            file_had_drift = False
            for _, st, _, _, cited_line in entries:
                if cited_line is not None and cited_line > file_line_count:
                    drifted_rows_count += 1
                    file_had_drift = True
                    # A citation past EOF means the upstream source moved or was refactored;
                    # never let a drifted citation earn ✅.
                    effective_statuses.add("partial" if st == "ported" else st)
                else:
                    effective_statuses.add(st)
            if file_had_drift:
                drifted_files_count += 1
            targets = sorted({f"{rel_app}/{t}" for _, _, ts, _, _ in entries for t in ts})
            if effective_statuses == {"na"}:
                status = "n/a"
            elif effective_statuses <= {"ported", "na"}:
                status = "✅"
            elif "ported" in effective_statuses or "partial" in effective_statuses:
                status = "🟡"
            else:
                status = "⬜"
                not_started_count += 1
            if targets:
                go_cell = ", ".join(f"`{t}`" for t in targets)
            elif status == "n/a":
                go_cell = "(not applicable / host-provided)"
            elif status == "🟡":
                go_cell = "(partial; no Go file cited)"
            elif status == "✅":
                raise SystemExit(
                    f"gen-port-map-roam: {rel} derives status ✅ with no Go target cited; "
                    f"every ported row must cite at least one verified {rel_app}/ Go file"
                )
            else:
                go_cell = "(inventory-reported not started)"
        counts[status] += 1
        rows_by_section[section_for(rel)].append((rel, go_cell, status))

    plugin_note = ""
    if absent_plugins:
        formatted_plugins = ", ".join(f"`{p}`" for p in absent_plugins)
        plugin_note = f", including absent plugin directories {formatted_plugins}"

    historical_note = ""
    if historical_matched_files:
        historical_note = (
            f"; {historical_matched_files} files matched via historical `apps/p4/` inventory citations "
            f"where the corresponding `apps/roam/` file exists at `{pin_display}`"
        )

    if app_commit == "in-tree":
        intro_line = f"Upstream `apps/roam` to `{rel_app}/` (in-tree PiG Roam app) file map."
        pin_line = f"- **PiG Roam app path:** `{rel_app}/` (in-tree)"
        inv_line = (
            f"- **PiG Roam inventory:** tracked in-tree under `{rel_app}/docs/parity/inventory/` "
            f"({absent_row_count} inventory rows cite {len(absent_files)} files absent from "
            f"`.upstream/current/apps/roam` at `{pin_display}`{plugin_note}{historical_note}; "
            "only files present at the pin have rows below)."
        )
    else:
        intro_line = f"Upstream `apps/roam` to `{rel_app}/` (PiG Roam submodule) file map."
        pin_line = f"- **PiG Roam submodule pin:** `{app_commit}` (`{rel_app}/`)"
        inv_line = (
            f"- **PiG Roam inventory:** tracked under `{rel_app}/docs/parity/inventory/` at `{app_commit[:10]}` "
            f"({absent_row_count} inventory rows cite {len(absent_files)} files absent from "
            f"`.upstream/current/apps/roam` at `{pin_display}`{plugin_note}{historical_note}; "
            "only files present at the pin have rows below)."
        )

    lines: list[str] = [
        "# PORT_MAP_ROAM",
        "",
        "<!-- Generated by automation/gen/gen-port-map-roam.py. Do not hand-edit. -->",
        "",
        intro_line,
        "",
        f"- **PiG upstream pin:** `{pin_display}` (`{pin_commit}`)",
        pin_line,
        inv_line,
        "- **Generator:** `python3 automation/gen/gen-port-map-roam.py`",
        "",
        "Status (inventory-derived code mapping only — **not** behavioral parity proof):",
        "- `✅` inventory-reported ported: every citing inventory row reports `ported`/`done`/`closed` (or `n/a`), cites at least one verified existing Go target, and has an in-range upstream line citation. Reports inventory status only; does **not** prove behavioral parity.",
        "- `🟡` inventory-reported partial or drifted: at least one citing inventory row is `partial`, `ported-unverified`, or cites a line past EOF in the pinned `apps/roam/` file (source moved/refactored; downgraded from `✅`).",
        "- `⬜` unassessed or not started: see `pig-roam` column — `(unassessed; no inventory row cites this file)` means no inventory assessment exists yet, whereas `(inventory-reported not started)` means an inventory row reports `missing`/`open`.",
        "- `n/a` inventory-reported not applicable / host-provided.",
        "",
        "**Status derivation rule:** Each inventory row (`*.jsonl`) starts with its feature status; any port overlay "
        "(`port-*.jsonl`) for that `id` is later and overrides the feature row. When multiple overlays for one `id` "
        "disagree, the lowest status wins (`missing`/`open` < `not-applicable` < `host` < `partial` < "
        "`ported-unverified` < `ported`/`done`/`closed`). After normalizing (`ported`/`done`/`closed` → ported, "
        "`partial`/`ported-unverified` → partial, `host`/`not-applicable` → `n/a`, `missing`/`open` → missing), "
        "any `ported` citation whose upstream line number exceeds the pinned file's line count is downgraded to "
        "`partial` (drifted source). Each upstream file's status is then: all `n/a` → `n/a`; every citing row ported "
        "or `n/a` → `✅`; any citing row ported or partial → `🟡`; otherwise `⬜` (inventory-reported not started); "
        "uncited → `⬜` (unassessed).",
        "",
        "## Summary",
        "",
        f"- **Upstream `apps/roam` non-test source files at `{pin_display}`:** {len(upstream_files)}",
        f"- **Cited by PiG Roam inventory ({total_feature_rows} feature rows, {total_port_rows} port overlay rows):** {cited_count}",
        f"- **Cited files with out-of-range upstream line citations (source moved/refactored; downgraded from `✅` to `🟡`):** {drifted_rows_count} rows across {drifted_files_count} files",
        f"- **Inventory rows citing files absent at `{pin_display}`:** {absent_row_count} rows across {len(absent_files)} files (omitted from tables below)",
        f"- **Unassessed (no inventory row cites the file, marked `⬜`):** {uncited_count}",
        f"- **Inventory-reported not started (`missing`/`open`, marked `⬜`):** {not_started_count}",
        f"- **Status breakdown (inventory-derived, not behavioral proof):** `✅` {counts['✅']} · `🟡` {counts['🟡']} · `⬜` {counts['⬜']} ({uncited_count} unassessed, {not_started_count} inventory-reported not started) · `n/a` {counts['n/a']}",
        "",
    ]

    for section in sorted(rows_by_section):
        lines.append(f"## `{section}`")
        lines.append("")
        lines.append("| upstream | pig-roam | status |")
        lines.append("|---|---|---|")
        for rel, go_cell, status in rows_by_section[section]:
            lines.append(f"| `{rel}` | {go_cell} | {status} |")
        lines.append("")

    return "\n".join(lines)


def main() -> int:
    parser = argparse.ArgumentParser(description="Generate docs/parity/PORT_MAP_ROAM.md from PiG Roam inventory.")
    parser.add_argument("--upstream", default=None, help="pinned upstream mirror root (default: derived from --pin)")
    parser.add_argument("--roam-app", default="apps/pig-roam", help="in-tree PiG Roam root (default: apps/pig-roam)")
    parser.add_argument("--pin", default=".upstream/pin", help="upstream pin file")
    parser.add_argument("--out", default="docs/parity/PORT_MAP_ROAM.md", help="output markdown path")
    parser.add_argument("--check", action="store_true", help="exit non-zero if --out differs from generated output")
    args = parser.parse_args()

    rendered = generate(
        pathlib.Path(args.upstream) if args.upstream is not None else None,
        pathlib.Path(args.roam_app),
        pathlib.Path(args.pin),
    )
    out_path = pathlib.Path(args.out)

    if args.check:
        if not out_path.is_file():
            print(f"gen-port-map-roam: missing {out_path}; run python3 automation/gen/gen-port-map-roam.py", file=sys.stderr)
            return 1
        existing = out_path.read_text(encoding="utf-8")
        if existing != rendered:
            print(f"gen-port-map-roam: {out_path} is out of date; run python3 automation/gen/gen-port-map-roam.py", file=sys.stderr)
            return 1
        print(f"gen-port-map-roam: {out_path} is up to date")
        return 0

    out_path.write_text(rendered, encoding="utf-8")
    print(f"gen-port-map-roam: wrote {out_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
