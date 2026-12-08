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

    # --- Round-2 review regression tests (B1-B5, C2, C3, C8) ---

    def test_regression_b1_identifier_and_joined_placeholders(self) -> None:
        self._write_order({
            "work_order_id": "TEST-B1",
            "targets": {"owned_go_files": ["pkg/foo/foo.go"], "required_symbols": []},
        })
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    "var errUnimplemented, ErrNotImplemented, errTODO error\n\n"
                    "func F() error {\n"
                    "\tpanic(errUnimplemented)\n"
                    "\tpanic(ErrNotImplemented)\n"
                    "\tpanic(errTODO)\n"
                    '\tpanic("TODO_later")\n'
                    '\tpanic("todo1")\n'
                    '\tpanic("notimplemented")\n'
                    '\tpanic("not-implemented")\n'
                    "\treturn nil //TODOlater\n"
                    "}\n"
                ),
            },
            "b1 placeholders",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        lines = [ln for ln in out.strip().splitlines() if ln.startswith("PLACEHOLDER ")]
        self.assertEqual(len(lines), 8, msg=out)

    def test_regression_b2_nested_parens_in_errors_new_and_errorf(self) -> None:
        self._write_order({
            "work_order_id": "TEST-B2",
            "targets": {"owned_go_files": ["pkg/foo/foo.go"], "required_symbols": []},
        })
        head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n\n"
                    'import ("errors"; "fmt")\n\n'
                    'func prefix() string { return "p: " }\n'
                    "func F() error {\n"
                    '\t_ = fmt.Errorf("f(): not implemented")\n'
                    '\treturn errors.New(prefix() + "not implemented")\n'
                    "}\n"
                ),
            },
            "b2 nested parens",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        lines = [ln for ln in out.strip().splitlines() if "not-implemented-error" in ln]
        self.assertEqual(len(lines), 2, msg=out)

    def test_regression_b3_full_file_lex_beats_hunk_boundary_tricks(self) -> None:
        self._write_order({
            "work_order_id": "TEST-B3",
            "targets": {"owned_go_files": ["pkg/foo/foo.go"], "required_symbols": []},
        })
        # Trick 1: unchanged line inside raw string + `/*` closing raw string, followed by placeholders.
        base2 = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc Old() {}\n"},
            "b3 base",
        )
        head1 = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": (
                    "package foo\n"
                    "var _ = `\n"
                    "func Old() {}\n"
                    "/*`\n"
                    'func F(t interface{ Skip(...any) }) error {\n'
                    '\tpanic("not implemented")\n'
                    '\treturn errors.New("not implemented")\n'
                    '\tt.Skip("x")\n'
                    "}\n"
                ),
            },
            "b3 raw string trick",
        )
        rc, out, _ = self._run_cli(f"{base2}..{head1}")
        self.assertEqual(rc, 1, msg=out)
        self.assertIn("placeholder-panic", out)
        self.assertIn("not-implemented-error", out)
        self.assertIn("skip-outside-test", out)

        # Trick 2: `panic(` split across an unchanged blank line and `"TODO")`
        base3 = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc G() {\n\n}\n"},
            "b3 split panic base",
        )
        head2 = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": 'package foo\n\nfunc G() {\n\tpanic(\n\n\t\t"TODO")\n}\n'},
            "b3 split panic",
        )
        rc2, out2, _ = self._run_cli(f"{base3}..{head2}")
        self.assertEqual(rc2, 1, msg=out2)
        self.assertIn("placeholder-panic", out2)

    def test_regression_b4_top_level_only_symbols_and_build_ignore(self) -> None:
        self._write_order({
            "work_order_id": "TEST-B4",
            "targets": {
                "owned_go_files": ["pkg/foo/foo.go"],
                "required_symbols": ["NewClient"],
            },
        })
        # Local var, local type, receiver method, and struct literal key in var(...) must ALL fail.
        for label, src in [
            ("local var", "package foo\n\nfunc F() {\n\tvar NewClient int\n\t_ = NewClient\n}\n"),
            ("local type", "package foo\n\nfunc F() {\n\ttype NewClient struct{}\n\t_ = NewClient{}\n}\n"),
            ("receiver method", "package foo\n\ntype junk struct{}\nfunc (j junk) NewClient() {}\n"),
            ("struct literal key", "package foo\n\ntype cfg struct{ NewClient int }\nvar (\n\tc = cfg{\n\t\tNewClient: 1,\n\t}\n)\n"),
            ("build ignore", "//go:build ignore\n\npackage foo\n\nfunc NewClient() {}\n"),
            ("legacy build ignore", "// +build ignore\n\npackage foo\n\nfunc NewClient() {}\n"),
        ]:
            head = _write_and_commit(self.repo, {"pkg/foo/foo.go": src}, f"b4 {label}")
            rc, out, _ = self._run_cli(f"{self.base}..{head}")
            self.assertEqual(rc, 1, msg=f"case={label} out={out}")
            self.assertIn("MISSING_SYMBOL NewClient", out, msg=f"case={label}")

        # Grouped `type ( NewClient struct{} )` at top level MUST pass.
        head_ok = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\ntype (\n\tNewClient struct{}\n)\n"},
            "b4 grouped type",
        )
        rc_ok, out_ok, _ = self._run_cli(f"{self.base}..{head_ok}")
        self.assertEqual(rc_ok, 0, msg=out_ok)

    def test_regression_b5_union_top_level_and_targets_lists(self) -> None:
        # Empty targets.required_symbols must NOT shadow top-level required_symbols.
        self._write_order({
            "work_order_id": "TEST-B5",
            "required_symbols": ["NewClient"],
            "targets": {
                "owned_go_files": ["pkg/foo/foo.go"],
                "required_symbols": [],
            },
        })
        head = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc Other() {}\n"},
            "b5 missing top-level required symbol",
        )
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        self.assertIn("MISSING_SYMBOL NewClient", out)

    def test_regression_c2_ignores_git_attributes_ext_diff_and_replace_refs(self) -> None:
        self._write_order({
            "work_order_id": "TEST-C2",
            "targets": {"owned_go_files": ["pkg/foo/foo.go"], "required_symbols": []},
        })
        head = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": 'package foo\n\nfunc F() { panic("TODO") }\n'},
            "c2 placeholder",
        )
        # Poison .git/info/attributes with `*.go -diff` and diff.external=/bin/true.
        (self.repo / ".git" / "info" / "attributes").write_text("*.go -diff\n", encoding="utf-8")
        _git(self.repo, "config", "diff.external", "/bin/true")
        rc, out, _ = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc, 1, msg=out)
        self.assertIn("PLACEHOLDER pkg/foo/foo.go", out)

        # Poison git replace so base appears to already contain an out-of-scope edit.
        out_of_scope_head = _write_and_commit(
            self.repo,
            {
                "pkg/foo/foo.go": "package foo\n\nfunc F() {}\n",
                "pkg/other/other.go": "package other\n\nfunc Sneaky() {}\n",
            },
            "c2 sneaky out of scope",
        )
        _git(self.repo, "replace", self.base, out_of_scope_head)
        rc2, out2, _ = self._run_cli(f"{self.base}..{out_of_scope_head}")
        self.assertEqual(rc2, 1, msg=out2)
        self.assertIn("OUT_OF_SCOPE pkg/other/other.go", out2)

    def test_regression_c3_rejects_overly_broad_globs_and_duplicate_json_keys(self) -> None:
        head = _write_and_commit(
            self.repo,
            {"pkg/foo/foo.go": "package foo\n\nfunc F() {}\n"},
            "c3 edit",
        )
        for bad_pattern in ("**", "*", "*.go", "pkg/foo/*", "pkg/foo/", "../outside.go"):
            self._write_order({
                "work_order_id": "TEST-C3",
                "targets": {"owned_go_files": [bad_pattern]},
            })
            rc, _, err = self._run_cli(f"{self.base}..{head}")
            self.assertEqual(rc, 2, msg=f"pattern={bad_pattern} err={err}")

        # Overly broad changelog_path.
        self._write_order({
            "work_order_id": "TEST-C3-CL",
            "targets": {"owned_go_files": ["pkg/foo/foo.go"]},
            "constraints": {"changelog_path": "**"},
        })
        rc_cl, _, err_cl = self._run_cli(f"{self.base}..{head}")
        self.assertEqual(rc_cl, 2, msg=err_cl)

        # Duplicate JSON key must fail closed with exit 2.
        dup_path = self.root / "dup.json"
        dup_path.write_text(
            '{"targets": {"owned_go_files": ["pkg/foo/foo.go"]}, "targets": {"owned_go_files": ["pkg/other/other.go"]}}',
            encoding="utf-8",
        )
        rc_dup, _, err_dup = self._run_cli(f"{self.base}..{head}", order_path=dup_path)
        self.assertEqual(rc_dup, 2, msg=err_dup)
        self.assertIn("duplicate JSON key", err_dup)

    def test_regression_c8_rejects_owned_file_turned_into_symlink_or_gitlink(self) -> None:
        self._write_order({
            "work_order_id": "TEST-C8",
            "targets": {"owned_go_files": ["pkg/foo/foo.go"], "required_symbols": []},
        })
        # Replace owned Go file with a symlink (mode 120000).
        target = self.repo / "pkg/foo/foo.go"
        target.unlink()
        target.symlink_to("../other/other.go")
        _git(self.repo, "add", "pkg/foo/foo.go")
        _git(self.repo, "commit", "-m", "turn owned file into symlink")
        head_sym = _git(self.repo, "rev-parse", "HEAD")
        rc_sym, out_sym, _ = self._run_cli(f"{self.base}..{head_sym}")
        self.assertEqual(rc_sym, 1, msg=out_sym)
        self.assertIn("FORBIDDEN_MODE pkg/foo/foo.go (symlink 120000)", out_sym)

        # Replace owned path with a gitlink (mode 160000) via update-index.
        _git(self.repo, "reset", "--hard", self.base)
        _git(self.repo, "rm", "-q", "pkg/foo/foo.go")
        _git(self.repo, "update-index", "--add", "--cacheinfo", f"160000,{self.base},pkg/foo/foo.go")
        _git(self.repo, "commit", "-m", "turn owned file into gitlink")
        head_gl = _git(self.repo, "rev-parse", "HEAD")
        rc_gl, out_gl, _ = self._run_cli(f"{self.base}..{head_gl}")
        self.assertEqual(rc_gl, 1, msg=out_gl)
        self.assertIn("FORBIDDEN_MODE pkg/foo/foo.go (gitlink 160000)", out_gl)


if __name__ == "__main__":
    unittest.main()
