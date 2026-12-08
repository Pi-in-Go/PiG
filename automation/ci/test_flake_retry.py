# SPDX-License-Identifier: MIT
"""Unit tests for bounded per-test flake retry and JSONL ledger."""

import importlib.util
import io
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

CI_DIR = Path(__file__).resolve().parent
REPORT_SCRIPT = CI_DIR / "test-json-report.py"

spec = importlib.util.spec_from_file_location("go_test_retry", CI_DIR / "go-test-retry.py")
gtr = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gtr)


def run_report(events: list[dict], failed_out: Path) -> tuple[int, str, dict]:
    payload = "".join(json.dumps(e) + "\n" for e in events)
    proc = subprocess.run(
        [sys.executable, str(REPORT_SCRIPT), "--failed-out", str(failed_out)],
        input=payload,
        text=True,
        capture_output=True,
        check=False,
    )
    summary = json.loads(failed_out.read_text(encoding="utf-8"))
    return proc.returncode, proc.stdout, summary


class FlakeRetryTests(unittest.TestCase):
    def test_single_retryable_flake_passes_on_retry_and_writes_jsonl(self):
        events = [
            {"Action": "start", "Package": "example/pkg"},
            {"Action": "run", "Package": "example/pkg", "Test": "TestFlaky"},
            {"Action": "output", "Package": "example/pkg", "Test": "TestFlaky", "Output": "transient error\n"},
            {"Action": "fail", "Package": "example/pkg", "Test": "TestFlaky", "Elapsed": 1.25},
            {"Action": "output", "Package": "example/pkg", "Output": "FAIL\texample/pkg\t1.30s\n"},
            {"Action": "fail", "Package": "example/pkg", "Elapsed": 1.3},
        ]
        with tempfile.TemporaryDirectory() as tmp:
            failed_out = Path(tmp) / "failed.json"
            flake_log = Path(tmp) / "build" / "flakes.jsonl"
            rc, _, summary = run_report(events, failed_out)
            self.assertEqual(0, rc)
            self.assertTrue(summary["retryable"])
            self.assertEqual({"example/pkg": ["TestFlaky"]}, summary["packages"])
            self.assertEqual("", summary["non_retryable_reason"])

            invoked = []

            def fake_runner(cmd):
                invoked.append(cmd)
                return 0, 0.42

            out = io.StringIO()
            retry_rc = gtr.retry_failed_tests(
                str(failed_out),
                str(flake_log),
                go_bin="go",
                extra_go_args=["-timeout", "5m"],
                runner=fake_runner,
                out=out,
            )
            self.assertEqual(0, retry_rc, out.getvalue())
            self.assertEqual(
                [["go", "test", "-count=1", "-timeout", "5m", "-run", "^(TestFlaky)$", "example/pkg"]],
                invoked,
            )
            self.assertIn("::warning title=Flaky test retried::example/pkg TestFlaky", out.getvalue())
            lines = flake_log.read_text(encoding="utf-8").strip().splitlines()
            self.assertEqual(1, len(lines))
            rec = json.loads(lines[0])
            self.assertEqual("example/pkg", rec["pkg"])
            self.assertEqual("TestFlaky", rec["test"])
            self.assertTrue(rec["retry_passed"])
            self.assertEqual(1.25, rec["initial_elapsed"])
            self.assertEqual(0.42, rec["retry_elapsed"])

    def test_persistent_failure_stays_red_and_does_not_write_flake_ledger(self):
        events = [
            {"Action": "start", "Package": "example/pkg"},
            {"Action": "run", "Package": "example/pkg", "Test": "TestBroken"},
            {"Action": "output", "Package": "example/pkg", "Test": "TestBroken", "Output": "assert failed\n"},
            {"Action": "fail", "Package": "example/pkg", "Test": "TestBroken", "Elapsed": 0.5},
            {"Action": "fail", "Package": "example/pkg", "Elapsed": 0.55},
        ]
        with tempfile.TemporaryDirectory() as tmp:
            failed_out = Path(tmp) / "failed.json"
            flake_log = Path(tmp) / "flakes.jsonl"
            _, _, summary = run_report(events, failed_out)
            self.assertTrue(summary["retryable"])

            out = io.StringIO()
            retry_rc = gtr.retry_failed_tests(
                str(failed_out),
                str(flake_log),
                runner=lambda cmd: (1, 0.31),
                out=out,
            )
            self.assertEqual(1, retry_rc)
            self.assertFalse(flake_log.exists())
            self.assertNotIn("::warning", out.getvalue())

    def test_more_than_three_failures_not_retried(self):
        events = [{"Action": "start", "Package": "example/pkg"}]
        for i in range(4):
            name = f"TestFail{i}"
            events.extend(
                [
                    {"Action": "run", "Package": "example/pkg", "Test": name},
                    {"Action": "output", "Package": "example/pkg", "Test": name, "Output": "boom\n"},
                    {"Action": "fail", "Package": "example/pkg", "Test": name, "Elapsed": 0.1},
                ]
            )
        events.append({"Action": "fail", "Package": "example/pkg", "Elapsed": 0.5})
        with tempfile.TemporaryDirectory() as tmp:
            failed_out = Path(tmp) / "failed.json"
            _, _, summary = run_report(events, failed_out)
            self.assertFalse(summary["retryable"])
            self.assertIn("too many failed tests", summary["non_retryable_reason"])

            called = []
            rc = gtr.retry_failed_tests(
                str(failed_out),
                str(Path(tmp) / "flakes.jsonl"),
                runner=lambda cmd: (called.append(cmd) or (0, 0.1)),
                out=io.StringIO(),
            )
            self.assertEqual(1, rc)
            self.assertEqual([], called)

    def test_data_race_is_never_retried(self):
        events = [
            {"Action": "start", "Package": "example/pkg"},
            {"Action": "run", "Package": "example/pkg", "Test": "TestRace"},
            {"Action": "output", "Package": "example/pkg", "Test": "TestRace", "Output": "==================\nWARNING: DATA RACE\nWrite at 0x00c00001\n"},
            {"Action": "fail", "Package": "example/pkg", "Test": "TestRace", "Elapsed": 0.2},
            {"Action": "fail", "Package": "example/pkg", "Elapsed": 0.25},
        ]
        with tempfile.TemporaryDirectory() as tmp:
            failed_out = Path(tmp) / "failed.json"
            _, _, summary = run_report(events, failed_out)
            self.assertFalse(summary["retryable"])
            self.assertIn("data race", summary["non_retryable_reason"])

    def test_timeout_or_unfinished_panic_is_never_retried(self):
        events = [
            {"Action": "start", "Package": "example/pkg"},
            {"Action": "run", "Package": "example/pkg", "Test": "TestHang"},
            {"Action": "output", "Package": "example/pkg", "Test": "TestHang", "Output": "panic: test timed out after 3s\n"},
            {"Action": "fail", "Package": "example/pkg", "Elapsed": 3.01},
        ]
        with tempfile.TemporaryDirectory() as tmp:
            failed_out = Path(tmp) / "failed.json"
            _, _, summary = run_report(events, failed_out)
            self.assertFalse(summary["retryable"])
            self.assertTrue(summary["non_retryable_reason"])

    def test_build_failure_is_never_retried(self):
        events = [
            {"Action": "build-output", "ImportPath": "example/pkg", "Output": "example/pkg/a.go:3: undefined: nope\n"},
            {"Action": "build-fail", "ImportPath": "example/pkg"},
            {"Action": "start", "Package": "example/pkg"},
            {"Action": "fail", "Package": "example/pkg", "Elapsed": 0.0},
        ]
        with tempfile.TemporaryDirectory() as tmp:
            failed_out = Path(tmp) / "failed.json"
            _, _, summary = run_report(events, failed_out)
            self.assertFalse(summary["retryable"])
            self.assertIn("build failure", summary["non_retryable_reason"])


if __name__ == "__main__":
    unittest.main()
