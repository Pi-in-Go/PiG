# SPDX-License-Identifier: MIT
"""Unit tests for automation/port/test_lock.py."""
from __future__ import annotations

import io
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

PORT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(PORT_DIR))
import test_lock  # noqa: E402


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


class TestLockTests(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        self.repo = self.root / "repo"
        _init_git_repo(self.repo)
        self.red = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": "package foo\n\nfunc Foo() int { return 0 }\n",
                "pkg/foo/foo_test.go": "package foo\n\nimport \"testing\"\n\nfunc TestFoo(t *testing.T) {}\n",
                "pkg/foo/testdata/case1.json": "{\"a\":1}\n",
                "pkg/foo/fixtures/sample.txt": "hello\n",
                "pkg/foo/expected.golden": "ok\n",
            },
            "red commit",
        )

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def _run_cli(self, red: str, head: str, repo: Path | None = None) -> tuple[int, str, str]:
        out = io.StringIO()
        err = io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            rc = test_lock.main([red, head, "--repo", str(repo or self.repo)])
        return rc, out.getvalue(), err.getvalue()

    def test_pass_only_production_code_changed(self) -> None:
        green = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc Foo() int { return 42 }\n"},
            "green implementation",
        )
        rc, out, err = self._run_cli(self.red, green)
        self.assertEqual(rc, 0, msg=f"out={out} err={err}")
        self.assertEqual(out.strip(), "")

    def test_fail_test_go_modified(self) -> None:
        green = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": "package foo\n\nfunc Foo() int { return 42 }\n",
                "pkg/foo/foo_test.go": "package foo\n\nimport \"testing\"\n\nfunc TestFoo(t *testing.T) { t.Skip() }\n",
            },
            "weakened test",
        )
        rc, out, _ = self._run_cli(self.red, green)
        self.assertEqual(rc, 1)
        self.assertEqual(out.strip().splitlines(), ["pkg/foo/foo_test.go"])

    def test_fail_testdata_modified(self) -> None:
        green = _write_and_commit(
            self.repo,
            {"pkg/foo/testdata/case1.json": "{\"a\":2}\n"},
            "edited testdata",
        )
        rc, out, _ = self._run_cli(self.red, green)
        self.assertEqual(rc, 1)
        self.assertEqual(out.strip().splitlines(), ["pkg/foo/testdata/case1.json"])

    def test_fail_fixtures_and_golden_modified(self) -> None:
        green = _write_and_commit(
            self.repo,
            {
                "pkg/foo/fixtures/sample.txt": "mutated\n",
                "pkg/foo/expected.golden": "mutated\n",
            },
            "edited fixtures",
        )
        rc, out, _ = self._run_cli(self.red, green)
        self.assertEqual(rc, 1)
        self.assertEqual(
            out.strip().splitlines(),
            ["pkg/foo/expected.golden", "pkg/foo/fixtures/sample.txt"],
        )

    def test_fail_new_test_file_added_after_red(self) -> None:
        green = _write_and_commit(
            self.repo,
            {"pkg/foo/extra_test.go": "package foo\n"},
            "added test file after red",
        )
        rc, out, _ = self._run_cli(self.red, green)
        self.assertEqual(rc, 1)
        self.assertEqual(out.strip().splitlines(), ["pkg/foo/extra_test.go"])

    def test_fail_closed_bad_red_commit(self) -> None:
        rc, _, err = self._run_cli("deadbeefdeadbeef", self.red)
        self.assertEqual(rc, 2)
        self.assertIn("error:", err)

    def test_fail_closed_bad_head_commit(self) -> None:
        rc, _, err = self._run_cli(self.red, "deadbeefdeadbeef")
        self.assertEqual(rc, 2)
        self.assertIn("error:", err)

    def test_fail_closed_missing_repo_dir(self) -> None:
        rc, _, err = self._run_cli(self.red, self.red, repo=self.root / "no-such-repo")
        self.assertEqual(rc, 2)
        self.assertIn("repo directory does not exist", err)


if __name__ == "__main__":
    unittest.main()
