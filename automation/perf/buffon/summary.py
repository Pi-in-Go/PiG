#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Print the job summary of a Buffon run: one short table per workload and API from the summary.csv that `buffon report` wrote.

The verdicts are Buffon's own, against the configured reference arm and the run's A/A noise floor. Nothing here fabricates cross-run ratios or passes/fails a build on performance.
"""
import argparse
import csv
import json
import math
import pathlib

RELEASE, MAIN, PI = "pig-release-ts", "pig-main-ts", "pi-node"
REQUIRED_COLUMNS = ("scenario", "metric", "arm", "median", "ratio_to_reference", "ci_low", "ci_high", "verdict")
METRICS = (
    ("wall_ms", "Wall time, whole run (ms)"),
    ("first_request_ms", "Wall time to first request (ms)"),
    ("ready_ms", "Wall time until ready (ms)"),
    ("extensions_ready_ms", "Wall time until extensions ready (ms)"),
    ("turn_wall_ms", "Wall time per turn (ms)"),
    ("turn_harness_added_ms", "Harness latency per turn (ms)"),
    ("cpu_ms", "CPU time, whole run (ms)"),
    ("ready_cpu_ms", "CPU time until ready (ms)"),
    ("extensions_ready_cpu_ms", "CPU time until extensions ready (ms)"),
    ("turn_cpu_ms", "CPU time per turn (ms)"),
    ("instructions", "Instructions (millions)"),
    ("peak_mem_mib", "Peak memory (MiB)"),
)
VERDICTS = {"win": "better", "loss": "**worse**"}


def _text(row, key):
    value = row.get(key)
    return "" if value is None else str(value).strip()


def _finite_float(raw, field):
    try:
        value = float(raw)
    except ValueError as err:
        raise SystemExit(f"invalid {field} value in Buffon summary: {raw!r}") from err
    if not math.isfinite(value):
        raise SystemExit(f"non-finite {field} value in Buffon summary: {raw!r}")
    return value


def _sample_count(row):
    if row is None:
        return None
    raw = _text(row, "n")
    if not raw:
        return None
    try:
        count = int(raw)
    except ValueError as err:
        raise SystemExit(f"invalid sample count n in Buffon summary: {raw!r}") from err
    if count <= 0:
        raise SystemExit(f"invalid non-positive sample count n in Buffon summary: {raw!r}")
    return count


def format_samples(rows_by_arm):
    counts = [_sample_count(row) for row in rows_by_arm]
    present = [count for count in counts if count is not None]
    if not present:
        return "n/a"
    if len(set(present)) == 1 and len(present) == len(counts):
        return str(present[0])
    return "/".join("n/a" if count is None else str(count) for count in counts)


def number(metric, row):
    if row is None:
        return "n/a"
    raw = _text(row, "median")
    if not raw:
        return "n/a"
    value = _finite_float(raw, f"{metric} median")
    if value < 0:
        raise SystemExit(f"invalid negative {metric} median in Buffon summary: {raw!r}")
    return f"{value / 1e6:,.0f}" if metric == "instructions" else f"{value:,.1f}"


def change(row):
    if row is None:
        return "n/a"
    raw_ratio = _text(row, "ratio_to_reference")
    raw_low = _text(row, "ci_low")
    raw_high = _text(row, "ci_high")
    if not (raw_ratio or raw_low or raw_high):
        return "n/a"
    if not (raw_ratio and raw_low and raw_high):
        raise SystemExit(f"incomplete ratio/CI in Buffon summary for {row.get('scenario')}/{row.get('metric')}/{row.get('arm')}")
    ratio = _finite_float(raw_ratio, "ratio_to_reference")
    low = _finite_float(raw_low, "ci_low")
    high = _finite_float(raw_high, "ci_high")
    if ratio <= 0 or low <= 0 or high <= 0 or low > high:
        raise SystemExit(f"invalid ratio/CI in Buffon summary: ratio={raw_ratio!r}, ci=[{raw_low!r}, {raw_high!r}]")
    return f"{100 * (ratio - 1):+.1f}% ({100 * (low - 1):+.1f}% to {100 * (high - 1):+.1f}%)"


def floor_text(row):
    if row is None:
        return "n/a"
    raw = _text(row, "floor")
    if not raw:
        return "n/a"
    value = _finite_float(raw, "floor")
    if value < 0:
        raise SystemExit(f"invalid negative A/A floor in Buffon summary: {raw!r}")
    return f"{100 * math.expm1(value):.1f}%"


def _provisional_status(rows, report_meta):
    labels = {_text(row, "label") for row in rows if _text(row, "label")}
    reasons = list((report_meta or {}).get("reasons") or [])
    if (report_meta and report_meta.get("provisional")) or labels != {"quiet-dedicated"}:
        return True, reasons
    return False, []


def _validate_rows(rows):
    if not rows:
        raise SystemExit("empty Buffon summary")
    missing = [col for col in REQUIRED_COLUMNS if col not in rows[0]]
    if missing:
        raise SystemExit(f"Buffon summary is missing required columns: {', '.join(missing)}")


def render(
    rows,
    release="",
    *,
    reference_arm=RELEASE,
    candidate_arm=MAIN,
    comparator_arm=PI,
    reference_label=None,
    candidate_label=None,
    comparator_label="Pi",
    report_meta=None,
):
    _validate_rows(rows)
    if report_meta is not None:
        report_ref = report_meta.get("reference")
        if report_ref and report_ref != reference_arm:
            raise SystemExit(f"Buffon report reference {report_ref!r} does not match expected {reference_arm!r}")

    ref_label = reference_label or (f"PiG {release}" if release else reference_arm)
    cand_label = candidate_label or ("PiG main" if candidate_arm == MAIN else candidate_arm)

    cells = {}
    groups = set()
    for row in rows:
        scenario = _text(row, "scenario")
        api = _text(row, "api")
        metric = _text(row, "metric")
        arm = _text(row, "arm")
        if not (scenario and metric and arm):
            raise SystemExit(f"Buffon summary row is missing scenario, metric, or arm: {row!r}")
        key = (scenario, api, metric, arm)
        if key in cells:
            raise SystemExit(f"duplicate Buffon summary row for {key!r}")
        cells[key] = row
        groups.add((scenario, api))

    is_provisional, reasons = _provisional_status(rows, report_meta)
    heading = "# Buffon: ten TypeScript extensions — PROVISIONAL" if is_provisional else "# Buffon: ten TypeScript extensions"
    intro_parts = [
        "PROVISIONAL: not quiet dedicated hardware, so use this to spot a change, not to quote or compare across runs."
        if is_provisional
        else "Quiet dedicated hardware by Buffon's own detection.",
        f"{cand_label} is compared with {ref_label}.",
    ]
    if comparator_arm:
        intro_parts.append(f"{comparator_label} is the version Buffon pins.")
    lines = [heading, "", " ".join(intro_parts)]

    if report_meta is not None:
        health = report_meta.get("health") or {}
        health_summary = health.get("summary")
        if health_summary:
            lines += ["", f"Run health: {health_summary}."]
        if reasons:
            lines += ["", "Provisional reasons: " + "; ".join(str(r) for r in reasons) + "."]

    arms = [reference_arm, candidate_arm] + ([comparator_arm] if comparator_arm else [])
    arm_headers = [ref_label, cand_label] + ([comparator_label] if comparator_arm else [])
    has_floor = any(_text(row, "floor") for row in rows)

    measured = 0
    missing_groups = []
    for scenario, api in sorted(groups):
        table = []
        for metric, title in METRICS:
            cand = cells.get((scenario, api, metric, candidate_arm))
            if cand is None:
                continue
            cand_median = number(metric, cand)
            if cand_median == "n/a":
                continue
            measured += 1
            ref = cells.get((scenario, api, metric, reference_arm))
            row_arms = [cells.get((scenario, api, metric, arm)) for arm in arms]
            medians = [number(metric, item) for item in row_arms]
            verdict_raw = _text(cand, "verdict")
            verdict = VERDICTS.get(verdict_raw, verdict_raw or "n/a")
            ratio_str = change(cand)
            if ratio_str != "n/a" and (ref is None or medians[0] == "n/a"):
                raise SystemExit(f"ratio_to_reference present without {reference_arm} median for {scenario}/{api}/{metric}")
            cols = [title, format_samples(row_arms), *medians, ratio_str]
            if has_floor:
                cols.append(floor_text(cand))
            cols.append(verdict)
            table.append("| " + " | ".join(cols) + " |")
        if not table:
            missing_groups.append(f"{scenario} ({api})" if api else scenario)
            continue
        section_title = f"## {scenario} ({api})" if api else f"## {scenario}"
        header_cols = ["", "n", *arm_headers, f"{cand_label} against {ref_label} (95% CI)"]
        align_cols = ["---", "---:", *("---:" for _ in arm_headers), "---:"]
        if has_floor:
            header_cols.append("A/A floor")
            align_cols.append("---:")
        header_cols.append("Buffon's verdict")
        align_cols.append("---")
        lines += [
            "",
            section_title,
            "",
            "| " + " | ".join(header_cols) + " |",
            "|" + "|".join(align_cols) + "|",
            *table,
        ]
    if not measured:
        raise SystemExit(f"no {candidate_arm} measurement in the Buffon summary")
    if missing_groups:
        raise SystemExit(f"no {candidate_arm} measurement for workload(s): {', '.join(missing_groups)}")
    return "\n".join(lines) + "\n"


def _load_report_meta(results_dir):
    report_path = results_dir / "report.json"
    if not report_path.exists():
        return None
    try:
        return json.loads(report_path.read_text())
    except (OSError, json.JSONDecodeError) as err:
        raise SystemExit(f"invalid report.json in {results_dir}: {err}") from err


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("results_dir", type=pathlib.Path, help="Buffon report directory containing summary.csv")
    parser.add_argument("release", nargs="?", default="", help="release tag label (nightly mode)")
    parser.add_argument("--reference-arm", default=RELEASE)
    parser.add_argument("--candidate-arm", default=MAIN)
    parser.add_argument("--reference-label", default=None)
    parser.add_argument("--candidate-label", default=None)
    parser.add_argument("--no-comparator", action="store_true", help="omit the third comparator arm column")
    args = parser.parse_args(argv)

    comparator_arm = None if args.no_comparator else (PI if args.candidate_arm == MAIN else None)
    with (args.results_dir / "summary.csv").open(newline="") as source:
        rows = list(csv.DictReader(source))
    print(
        render(
            rows,
            args.release,
            reference_arm=args.reference_arm,
            candidate_arm=args.candidate_arm,
            comparator_arm=comparator_arm,
            reference_label=args.reference_label,
            candidate_label=args.candidate_label,
            report_meta=_load_report_meta(args.results_dir),
        ),
        end="",
    )


if __name__ == "__main__":
    main()
