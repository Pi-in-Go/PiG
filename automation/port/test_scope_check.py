# SPDX-License-Identifier: MIT
"""Unit tests for automation/port/scope_check.py."""
from __future__ import annotations

import io
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

import yaml

PORT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(PORT_DIR))
import scope_check  # noqa: E402


def _git(repo: Path, *args: str) -> str:
    proc = subprocess.run(
        ["git", "-C", str(repo), *args],
        text=True,
        capture_output=True,
        check=True,
    )
    return proc.stdout.strip()


def _init_git_repo(path: Path) -> None:
    path.mkdir(parents=True, exist_ok=True)
    _git(path, "init", "-b", "main")
    _git(path, "config", "user.name", "Test User")
    _git(path, "config", "user.email", "test@example.com")
    _git(path, "config", "commit.gpgsign", "false")


def _write_and_commit(repo: Path, files: dict[str, str], msg: str) -> str:
    for rel, content in files.items():
        target = repo / rel
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(content, encoding="utf-8")
    _git(repo, "add", "-A")
    _git(repo, "commit", "-m", msg)
    return _git(repo, "rev-parse", "HEAD")


class ScopeCheckTests(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        self.repo = self.root / "repo"
        _init_git_repo(self.repo)
        self.base = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": "package foo\n\nfunc Existing() int { return 1 }\n",
                "pkg/foo/foo_test.go": "package foo\n",
                "pkg/other/other.go": "package other\n\nfunc Other() {}\n",
                "docs/parity/PORT_MAP.md": "# map\n",
            },
            "base",
        )
        self.order_path = self.root / "order.yaml"
        self._write_order({
            "work_order_id": "TEST-1",
            "targets": {
                "owned_go_files": ["pkg/foo/foo.go"],
                "owned_test_files": ["pkg/foo/foo_test.go"],
                "forbidden_paths": ["docs/parity/PORT_MAP.md", "test/parity/upstream-sync/"],
                "required_symbols": ["NewFeature", "Manager.Reload"],
            },
            "constraints": {
                "changelog_path": "changelog.d/test-1.md",
                "ledger_rows_path": "handoffs/next/rows/test-1.md",
            },
        })

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def _write_order(self, data: dict) -> None:
        self.order_path.write_text(yaml.safe_dump(data), encoding="utf-8")

    def _run_cli(self, rev_range: str, order_path: Path | None = None, repo: Path | None = None) -> tuple[int, str, str]:
        out = io.StringIO()
        err = io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            rc = scope_check.main([
                "--work-order",
                str(order_path or self.order_path),
                "--range",
                rev_range,
                "--repo",
                str(repo or self.repo),
            ])
        return rc, out.getvalue(), err.getvalue()

    def test_pass_in_scope_clean_with_required_symbols(self) -> None:
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    "type Manager struct{}\n\n"
                    "func (m *Manager) Reload() error { return nil }\n\n"
                    "func NewFeature() int { return 42 }\n"
                ),
                "changelog.d/test-1.md": "### Added\n- NewFeature\n",
            },
            "implement feature",
        )
        rc, out, err = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 0, msg=f"out={out} err={err}")
        self.assertEqual(out.strip(), "")

    def test_fail_out_of_scope_file(self) -> None:
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\ntype Manager struct{}\n"
                    "func (m *Manager) Reload() error { return nil }\n"
                    "func NewFeature() int { return 1 }\n"
                ),
                "pkg/other/other.go": "package other\n\nfunc Other() { _ = 1 }\n",
            },
            "touch out of scope",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1)
        self.assertIn("OUT_OF_SCOPE pkg/other/other.go", out)

    def test_fail_forbidden_path(self) -> None:
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\ntype Manager struct{}\n"
                    "func (m *Manager) Reload() error { return nil }\n"
                    "func NewFeature() int { return 1 }\n"
                ),
                "docs/parity/PORT_MAP.md": "# modified\n",
            },
            "touch forbidden ledger",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1)
        self.assertIn("FORBIDDEN_PATH docs/parity/PORT_MAP.md", out)

    def test_fail_placeholders_panic_and_todo_and_fixme(self) -> None:
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    "type Manager struct{}\n"
                    "func (m *Manager) Reload() error { panic(\"not implemented\") }\n"
                    "func NewFeature() int {\n"
                    "    // TODO wire this up\n"
                    "    // FIXME remove stub\n"
                    "    panic(\"TODO\")\n"
                    "}\n"
                ),
            },
            "add placeholders",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1)
        lines = out.strip().splitlines()
        self.assertEqual(len(lines), 4, msg=out)
        self.assertTrue(any("placeholder-panic" in l for l in lines))
        self.assertTrue(any("todo-comment" in l and "TODO" in l for l in lines))
        self.assertTrue(any("todo-comment" in l and "FIXME" in l for l in lines))

    def test_fail_missing_required_symbol_even_if_commented(self) -> None:
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    "// func NewFeature() int { return 1 }\n"
                    "type Manager struct{}\n"
                    "func (m *Manager) Reload() error { return nil }\n"
                ),
            },
            "commented out symbol",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1)
        self.assertIn("MISSING_SYMBOL NewFeature", out)
        self.assertNotIn("Manager.Reload", out)

    def test_fail_closed_missing_work_order(self) -> None:
        rc, _, err = self._run_cli(
            f"{self.base}..{self.base}",
            order_path=self.root / "missing.yaml",
        )
        self.assertEqual(rc, 2)
        self.assertIn("work order file not found", err)

    def test_fail_closed_bad_range(self) -> None:
        rc, _, err = self._run_cli("not-a-range")
        self.assertEqual(rc, 2)
        self.assertIn("git range must be <base>..<head>", err)

    def test_fail_closed_bad_commit_sha(self) -> None:
        rc, _, err = self._run_cli(f"{self.base}..deadbeefdeadbeef")
        self.assertEqual(rc, 2)
        self.assertIn("error:", err)

    def test_fail_closed_malformed_yaml(self) -> None:
        bad = self.root / "bad.yaml"
        bad.write_text("::::\n  - [\n", encoding="utf-8")
        rc, _, err = self._run_cli(f"{self.base}..{self.base}", order_path=bad)
        self.assertEqual(rc, 2)
        self.assertIn("failed to parse work order YAML", err)


if __name__ == "__main__":
    unittest.main()
