#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Print the job summary of a Buffon run: one short table per workload from the summary.csv that `buffon report` wrote.

The verdicts are Buffon's own, against the last PiG release and the run's noise floor. Nothing here passes or fails a build.
"""
import csv
import pathlib
import sys

RELEASE, MAIN, PI = "pig-release-ts", "pig-main-ts", "pi-node"
METRICS = (
    ("cpu_ms", "CPU time, whole run (ms)"),
    ("ready_cpu_ms", "CPU time until ready (ms)"),
    ("turn_cpu_ms", "CPU time per turn (ms)"),
    ("instructions", "Instructions (millions)"),
    ("peak_mem_mib", "Peak memory (MiB)"),
)
VERDICTS = {"win": "better", "loss": "**worse**"}


def number(metric, row):
    if row is None or not row["median"]:
        return "n/a"
    value = float(row["median"])
    return f"{value / 1e6:,.0f}" if metric == "instructions" else f"{value:,.1f}"


def change(row):
    if row is None or not row["ratio_to_reference"]:
        return "n/a"
    ratio, low, high = (100 * (float(row[key]) - 1) for key in ("ratio_to_reference", "ci_low", "ci_high"))
    return f"{ratio:+.1f}% ({low:+.1f}% to {high:+.1f}%)"


def render(rows, release):
    cells = {(row["scenario"], row["metric"], row["arm"]): row for row in rows}
    lines = [
        "# Buffon: ten TypeScript extensions",
        "",
        f"Provisional: a shared CI runner, so use it to spot a change, not to quote. PiG main is compared with PiG {release}. Pi is the version Buffon pins.",
    ]
    measured = 0
    for scenario in sorted({row["scenario"] for row in rows}):
        table = []
        for metric, title in METRICS:
            main = cells.get((scenario, metric, MAIN))
            if main is None:
                continue
            measured += 1
            medians = [number(metric, cells.get((scenario, metric, arm))) for arm in (RELEASE, MAIN, PI)]
            table.append(f"| {title} | {' | '.join(medians)} | {change(main)} | {VERDICTS.get(main['verdict'], main['verdict'] or 'n/a')} |")
        lines += ["", f"## {scenario}", "", f"| | PiG {release} | PiG main | Pi | main against {release} (95% CI) | Buffon's verdict |", "|---|---:|---:|---:|---:|---|", *table]
    if not measured:
        raise SystemExit(f"no {MAIN} measurement in the Buffon summary")
    return "\n".join(lines) + "\n"


if __name__ == "__main__":
    with (pathlib.Path(sys.argv[1]) / "summary.csv").open(newline="") as source:
        print(render(list(csv.DictReader(source)), sys.argv[2]), end="")
