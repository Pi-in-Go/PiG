#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Bounded opt-in single-attempt flake retry for `go test`.

Reads the JSON summary written by `test-json-report.py --failed-out`, re-runs
ONLY the exact failed tests once per affected package when retryable, appends
structured JSONL entries to the flake ledger on recovery, and emits GitHub
Actions `::warning` annotations.

Never retries build failures, timeouts, panics, data races, or >3 failed tests.
"""

import argparse
import json
import os
import re
import subprocess
import sys
import time
from datetime import datetime, timezone


def build_run_pattern(test_names: list[str]) -> str:
    escaped = [re.escape(name) for name in test_names]
    return "^(" + "|".join(escaped) + ")$"


def append_jsonl(path: str, records: list[dict]) -> None:
    parent = os.path.dirname(path)
    if parent:
        os.makedirs(parent, exist_ok=True)
    with open(path, "a", encoding="utf-8", newline="\n") as fh:
        for rec in records:
            fh.write(json.dumps(rec, sort_keys=True) + "\n")


def retry_failed_tests(
    failed_json_path: str,
    flake_log_path: str,
    go_bin: str = "go",
    extra_go_args: list[str] | None = None,
    runner=None,
    out=None,
) -> int:
    if out is None:
        out = sys.stdout
    if extra_go_args is None:
        extra_go_args = []
    if runner is None:
        def runner(cmd):
            t0 = time.monotonic()
            proc = subprocess.run(cmd, check=False)
            return proc.returncode, time.monotonic() - t0

    try:
        with open(failed_json_path, "r", encoding="utf-8") as fh:
            summary = json.load(fh)
    except (OSError, ValueError) as err:
        print(f"[flake-retry] cannot read failure summary {failed_json_path}: {err}", file=out, flush=True)
        return 1

    if not summary.get("retryable"):
        reason = summary.get("non_retryable_reason") or "not retryable"
        print(f"[flake-retry] skipping retry: {reason}", file=out, flush=True)
        return 1

    packages = summary.get("packages") or {}
    if not packages:
        print("[flake-retry] skipping retry: no failed packages recorded", file=out, flush=True)
        return 1

    initial_elapsed_map = summary.get("elapsed") or {}
    records: list[dict] = []
    all_passed = True

    for pkg, test_names in packages.items():
        if not test_names:
            continue
        pattern = build_run_pattern(test_names)
        cmd = [go_bin, "test", "-count=1", *extra_go_args, "-run", pattern, pkg]
        print(f"[flake-retry] retrying {pkg} ({', '.join(test_names)})", file=out, flush=True)
        rc, retry_elapsed = runner(cmd)
        passed = rc == 0
        if not passed:
            all_passed = False
        pkg_initial = initial_elapsed_map.get(pkg) or {}
        now_iso = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
        for test_name in test_names:
            records.append(
                {
                    "timestamp": now_iso,
                    "pkg": pkg,
                    "test": test_name,
                    "retry_passed": passed,
                    "initial_elapsed": round(float(pkg_initial.get(test_name, 0.0)), 3),
                    "retry_elapsed": round(float(retry_elapsed), 3),
                }
            )

    if not all_passed:
        print("[flake-retry] retry failed; preserving test failure", file=out, flush=True)
        return 1

    append_jsonl(flake_log_path, records)
    for rec in records:
        print(
            f"::warning title=Flaky test retried::{rec['pkg']} {rec['test']} passed on single retry "
            f"(initial={rec['initial_elapsed']}s, retry={rec['retry_elapsed']}s)",
            file=out,
            flush=True,
        )
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Bounded single-attempt retry for flaky Go tests.")
    parser.add_argument("--failed-json", required=True, help="Path to JSON written by test-json-report.py --failed-out")
    parser.add_argument(
        "--flake-log",
        default=os.environ.get("PIG_TEST_FLAKE_LOG", "build/flakes.jsonl"),
        help="Path to append JSONL flake records (default: $PIG_TEST_FLAKE_LOG or build/flakes.jsonl)",
    )
    parser.add_argument("--go", dest="go_bin", default="go", help="Go binary to invoke")
    parser.add_argument("extra_go_args", nargs=argparse.REMAINDER, help="Extra flags passed to go test (after --)")
    args = parser.parse_args(argv)
    extra = list(args.extra_go_args)
    if extra and extra[0] == "--":
        extra = extra[1:]
    return retry_failed_tests(
        failed_json_path=args.failed_json,
        flake_log_path=args.flake_log,
        go_bin=args.go_bin,
        extra_go_args=extra,
    )


if __name__ == "__main__":
    sys.exit(main())
