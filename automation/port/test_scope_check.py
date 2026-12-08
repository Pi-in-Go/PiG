# SPDX-License-Identifier: MIT
"""Unit tests for automation/port/scope_check.py."""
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
import scope_check  # noqa: E402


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
                "automation/ci/portlint/baseline.toml": "# baseline\n",
                "internal/nodefs/access_unix.go": "package nodefs\n",
            },
            "base",
        )
        self.order_path = self.root / "order.json"
        self._write_order({
            "work_order_id": "TEST-1",
            "targets": {
                "owned_go_files": ["pkg/foo/foo.go"],
                "owned_test_files": ["pkg/foo/foo_test.go"],
                "forbidden_paths": [
                    "docs/parity/PORT_MAP.md",
                    "test/parity/upstream-sync/",
                    "automation/ci/portlint/baseline.toml",
                ],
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
        self.order_path.write_text(json.dumps(data, indent=2), encoding="utf-8")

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

    # Finding 1: rename from forbidden / out-of-scope path onto allowed path must fail.
    def test_regression_f01_rename_forbidden_and_unowned_onto_allowed(self) -> None:
        (self.repo / "changelog.d").mkdir(parents=True, exist_ok=True)
        (self.repo / "handoffs" / "next" / "rows").mkdir(parents=True, exist_ok=True)
        _git(self.repo, "mv", "automation/ci/portlint/baseline.toml", "changelog.d/test-1.md")
        _git(self.repo, "mv", "pkg/other/other.go", "handoffs/next/rows/test-1.md")
        _git(self.repo, "commit", "-m", "sneaky rename deletion")
        head = _git(self.repo, "rev-parse", "HEAD")

        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        self.assertIn("FORBIDDEN_PATH automation/ci/portlint/baseline.toml", out)
        self.assertIn("OUT_OF_SCOPE pkg/other/other.go", out)

    # Finding 2 (+ nit on /* inside strings): required_symbols must not match struct field
    # prefixes or declarations inside raw backtick strings, and /* inside string must not break scan.
    def test_regression_f02_required_symbol_boundaries_and_raw_strings(self) -> None:
        self._write_order({
            "work_order_id": "TEST-2",
            "targets": {
                "owned_go_files": ["pkg/foo/foo.go"],
                "owned_test_files": [],
                "forbidden_paths": [],
                "required_symbols": ["NewClient"],
            },
        })
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    "type Config struct {\n"
                    "    NewClientTimeout int\n"
                    "}\n\n"
                    "const fake = `\nfunc NewClient() {}\n`\n"
                ),
            },
            "struct field prefix and raw string decoy",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        self.assertIn("MISSING_SYMBOL NewClient", out)

    def test_regression_f02_real_grouped_const_and_glob_string_comment_nit(self) -> None:
        self._write_order({
            "work_order_id": "TEST-2B",
            "targets": {
                "owned_go_files": ["pkg/foo/foo.go"],
                "owned_test_files": [],
                "forbidden_paths": [],
                "required_symbols": ["MyConst", "RealFunc"],
            },
        })
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    'var a = "dir/*"\n'
                    "const (\n"
                    "    MyConst = 1\n"
                    ")\n"
                    "func RealFunc() {}\n"
                    'var b = "*/x"\n'
                ),
            },
            "valid grouped const between glob strings",
        )
        rc, out, err = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 0, msg=f"out={out} err={err}")

    # Finding 3: empty range, empty targets, empty owned lists, wrong-type arrays must fail closed.
    def test_regression_f03_empty_range_fails_closed(self) -> None:
        rc, _, err = self._run_cli(f"{self.base}..{self.base}")
        self.assertEqual(rc, 2)
        self.assertIn("empty git range", err)

    def test_regression_f03_empty_targets_fails_closed(self) -> None:
        head = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc Existing() int { return 2 }\n"},
            "edit",
        )
        self._write_order({"work_order_id": "EMPTY", "targets": {}})
        rc, _, err = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 2)
        self.assertIn("non-empty 'targets'", err)

    def test_regression_f03_empty_owned_with_changelog_only_fails_closed(self) -> None:
        head = _write_and_commit(
            self.repo,
            {"changelog.d/test-1.md": "### Added\n- nothing\n"},
            "changelog only",
        )
        self._write_order({
            "work_order_id": "EMPTY-OWNED",
            "targets": {"owned_go_files": [], "owned_test_files": [], "forbidden_paths": []},
            "constraints": {"changelog_path": "changelog.d/test-1.md"},
        })
        rc, _, err = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 2)
        self.assertIn("owns nothing", err)

    def test_regression_f03_wrong_type_array_entries_fail_closed(self) -> None:
        head = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc Existing() int { return 2 }\n"},
            "edit",
        )
        self._write_order({
            "work_order_id": "BAD-TYPES",
            "targets": {
                "owned_go_files": [1, None],
                "owned_test_files": [],
                "required_symbols": [3],
            },
        })
        rc, _, err = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 2)
        self.assertIn("must be a non-empty string", err)

    # Finding 4: all 12 placeholder variants + raw string containing `++ /dev/null`.
    def test_regression_f04_all_placeholder_variants_and_hunk_spoof(self) -> None:
        self._write_order({
            "work_order_id": "TEST-4",
            "targets": {
                "owned_go_files": ["pkg/foo/foo.go"],
                "owned_test_files": [],
                "forbidden_paths": [],
                "required_symbols": [],
            },
        })
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    'import ("errors"; "fmt")\n\n'
                    "const spoof = `\n"
                    "++ /dev/null\n"
                    "diff --git a/x b/x\n"
                    "`\n\n"
                    "func Variants(t interface{ Skip(...any) }) error {\n"
                    '    panic(fmt.Sprintf("TODO %d", 1))\n'
                    '    panic(errors.New("not implemented"))\n'
                    '    panic("not yet implemented")\n'
                    '    panic("unimplemented")\n'
                    '    panic("V6: not implemented")\n'
                    "    panic(\n"
                    '        "TODO")\n'
                    "    // todo: later\n"
                    "    /* XXX stub */\n"
                    '    _ = errors.New("not implemented")\n'
                    '    t.Skip("later")\n'
                    '    panic("todo")\n'
                    "    return nil // TODO\n"
                    "}\n"
                ),
            },
            "all placeholder variants after spoof",
        )
        rc, out, err = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=f"out={out} err={err}")
        lines = out.strip().splitlines()
        self.assertEqual(len(lines), 12, msg=out)
        self.assertEqual(sum("placeholder-panic" in l for l in lines), 7, msg=out)
        self.assertEqual(sum("todo-comment" in l for l in lines), 3, msg=out)
        self.assertEqual(sum("not-implemented-error" in l for l in lines), 1, msg=out)
        self.assertEqual(sum("skip-outside-test" in l for l in lines), 1, msg=out)

    # Finding 8: glob `*` must NOT cross `/`.
    def test_regression_f08_glob_star_does_not_cross_slash(self) -> None:
        self._write_order({
            "work_order_id": "TEST-8",
            "targets": {
                "owned_go_files": ["internal/nodefs/access_*.go"],
                "owned_test_files": [],
                "forbidden_paths": [],
                "required_symbols": [],
            },
        })
        head = _write_and_commit(
            self.repo,
            {"internal/nodefs/access_x/deep/evil.go": "package deep\n"},
            "nested under glob prefix",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        self.assertIn("OUT_OF_SCOPE internal/nodefs/access_x/deep/evil.go", out)

    # Finding 15: JSON work order, no PyYAML dependency.
    def test_regression_f15_no_yaml_import(self) -> None:
        src = (PORT_DIR / "scope_check.py").read_text(encoding="utf-8")
        self.assertNotIn("import yaml", src)

    # Finding 17: leading dot in directory name `.agent/a.go` must NOT match `agent/a.go`.
    def test_regression_f17_leading_dot_path_not_stripped(self) -> None:
        self._write_order({
            "work_order_id": "TEST-17",
            "targets": {
                "owned_go_files": ["agent/a.go"],
                "owned_test_files": [],
                "forbidden_paths": [],
                "required_symbols": [],
            },
        })
        head = _write_and_commit(
            self.repo,
            {".agent/a.go": "package agent\n"},
            "dotfile directory",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        self.assertIn("OUT_OF_SCOPE .agent/a.go", out)

    # Finding 18: non-ancestor base (diverged main) must fail closed.
    def test_regression_f18_non_ancestor_base_fails_closed(self) -> None:
        _git(self.repo, "checkout", "-b", "work")
        work_head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\ntype Manager struct{}\n"
                    "func (m *Manager) Reload() error { return nil }\n"
                    "func NewFeature() int { return 1 }\n"
                ),
            },
            "work commit",
        )
        _git(self.repo, "checkout", "main")
        moved_main = _write_and_commit(
            self.repo,
            {"docs/parity/PORT_MAP.md": "# main moved on\n"},
            "main moved",
        )
        rc, _, err = self._run_cli(f"{moved_main}..{work_head}")
        self.assertEqual(rc, 2)
        self.assertIn("not an ancestor", err)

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
            order_path=self.root / "missing.json",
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

    def test_fail_closed_malformed_json(self) -> None:
        bad = self.root / "bad.json"
        bad.write_text("{not valid json", encoding="utf-8")
        rc, _, err = self._run_cli(f"{self.base}..{self.base}", order_path=bad)
        self.assertEqual(rc, 2)
        self.assertIn("failed to parse work order JSON", err)


if __name__ == "__main__":
    unittest.main()
