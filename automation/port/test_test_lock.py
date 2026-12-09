# SPDX-License-Identifier: MIT
"""Unit tests for automation/port/test_lock.py."""
from __future__ import annotations

import io
import json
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
        ["git", "-c", "core.quotePath=false", "-C", str(repo), *args],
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
                "internal/testenv/want.go": "package testenv\n\nconst Want = 1\n",
                "test/parity/scenarios/case1.json": "{\"s\":1}\n",
                "durable/oracle/turn.json": "{\"t\":1}\n",
                "shared/expected.json": "{\"e\":1}\n",
                "agent/naïve_test.go": "package agent\n",
                "testdata/café.json": "{\"c\":1}\n",
            },
            "red commit",
        )

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def _run_cli(
        self,
        red: str,
        head: str,
        repo: Path | None = None,
        order: Path | None = None,
    ) -> tuple[int, str, str]:
        out = io.StringIO()
        err = io.StringIO()
        args = [red, head, "--repo", str(repo or self.repo)]
        if order is not None:
            args.extend(["--order", str(order)])
        with redirect_stdout(out), redirect_stderr(err):
            rc = test_lock.main(args)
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

    # Finding 3: empty range (red == head) and non-ancestor red must fail closed.
    def test_regression_f03_empty_range_fails_closed(self) -> None:
        rc, _, err = self._run_cli(self.red, self.red)
        self.assertEqual(rc, 2)
        self.assertIn("empty range", err)

    def test_regression_f03_non_ancestor_red_fails_closed(self) -> None:
        _git(self.repo, "checkout", "-b", "branch-a")
        head_a = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc Foo() int { return 1 }\n"},
            "a",
        )
        _git(self.repo, "checkout", "main")
        _git(self.repo, "checkout", "-b", "branch-b")
        head_b = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc Foo() int { return 2 }\n"},
            "b",
        )
        rc, _, err = self._run_cli(head_a, head_b)
        self.assertEqual(rc, 2)
        self.assertIn("not an ancestor", err)

    # Finding 5: non-ASCII paths (UTF-8) must not be bypassed by git C-quoting.
    def test_regression_f05_non_ascii_locked_paths(self) -> None:
        green = _write_and_commit(
            self.repo,
            {
                "agent/naïve_test.go": "package agent\n// changed\n",
                "testdata/café.json": "{\"c\":2}\n",
            },
            "touch non-ascii test files",
        )
        rc, out, _ = self._run_cli(self.red, green)
        self.assertEqual(rc, 1, msg=out)
        self.assertEqual(
            out.strip().splitlines(),
            ["agent/naïve_test.go", "testdata/café.json"],
        )

    # Finding 9: internal/testenv/, test/, */oracle/, and order locked_paths must be locked.
    def test_regression_f09_testenv_test_oracle_and_order_locked_paths(self) -> None:
        order_path = self.root / "order.json"
        order_path.write_text(
            json.dumps({"targets": {"locked_paths": ["shared/expected.json"]}}),
            encoding="utf-8",
        )
        green = _write_and_commit(
            self.repo,
            {
                "internal/testenv/want.go": "package testenv\n\nconst Want = 2\n",
                "test/parity/scenarios/case1.json": "{\"s\":2}\n",
                "durable/oracle/turn.json": "{\"t\":2}\n",
                "shared/expected.json": "{\"e\":2}\n",
            },
            "mutate oracle, testenv, parity scenario, and order-locked file",
        )
        rc, out, _ = self._run_cli(self.red, green, order=order_path)
        self.assertEqual(rc, 1, msg=out)
        self.assertEqual(
            out.strip().splitlines(),
            [
                "durable/oracle/turn.json",
                "internal/testenv/want.go",
                "shared/expected.json",
                "test/parity/scenarios/case1.json",
            ],
        )

    def test_fail_rename_locked_file_out_of_test_suffix(self) -> None:
        _git(self.repo, "mv", "pkg/foo/foo_test.go", "pkg/foo/foo_renamed.go")
        _git(self.repo, "commit", "-m", "rename test file away")
        green = _git(self.repo, "rev-parse", "HEAD")
        rc, out, _ = self._run_cli(self.red, green)
        self.assertEqual(rc, 1, msg=out)
        self.assertEqual(out.strip().splitlines(), ["pkg/foo/foo_test.go -> pkg/foo/foo_renamed.go"])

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

    # --- Round-2 review regression tests (B5, C2, C3) ---

    def test_regression_b5_locked_paths_normalization_and_union(self) -> None:
        # Directory entries without trailing slash, with `//`, and with `/./` must all match.
        order_path = self.root / "order_b5_norm.json"
        order_path.write_text(
            json.dumps({
                "targets": {
                    "locked_paths": ["shared", "expected/./sub//", "shared//expected.json"],
                }
            }),
            encoding="utf-8",
        )
        green = _write_and_commit(
            self.repo,
            {
                "shared/expected.json": "{\"e\":2}\n",
                "expected/sub/want.json": "{\"w\":2}\n",
            },
            "edit normalized locked paths",
        )
        rc, out, _ = self._run_cli(self.red, green, order=order_path)
        self.assertEqual(rc, 1, msg=out)
        self.assertEqual(
            out.strip().splitlines(),
            ["expected/sub/want.json", "shared/expected.json"],
        )

        # Empty targets.locked_paths must NOT shadow non-empty top-level locked_paths.
        order_union = self.root / "order_b5_union.json"
        order_union.write_text(
            json.dumps({
                "locked_paths": ["shared/"],
                "targets": {"locked_paths": []},
            }),
            encoding="utf-8",
        )
        rc2, out2, _ = self._run_cli(self.red, green, order=order_union)
        self.assertEqual(rc2, 1, msg=out2)
        self.assertEqual(out2.strip().splitlines(), ["shared/expected.json"])

    def test_regression_c2_ignores_replace_refs_and_ext_diff(self) -> None:
        green = _write_and_commit(
            self.repo,
            {"pkg/foo/foo_test.go": "package foo\n// weakened\n"},
            "weaken test",
        )
        _git(self.repo, "config", "diff.external", "/bin/true")
        _git(self.repo, "replace", self.red, green)
        rc, out, _ = self._run_cli(self.red, green)
        self.assertEqual(rc, 1, msg=out)
        self.assertEqual(out.strip().splitlines(), ["pkg/foo/foo_test.go"])

    def test_regression_c3_rejects_duplicate_json_keys(self) -> None:
        green = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\nfunc Foo() int { return 99 }\n"},
            "clean change",
        )
        dup_order = self.root / "dup_order.json"
        dup_order.write_text(
            '{"locked_paths": ["shared/"], "locked_paths": []}',
            encoding="utf-8",
        )
        rc, _, err = self._run_cli(self.red, green, order=dup_order)
        self.assertEqual(rc, 2, msg=err)
        self.assertIn("duplicate JSON key", err)


if __name__ == "__main__":
    unittest.main()
