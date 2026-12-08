# SPDX-License-Identifier: MIT
"""Unit tests for automation/port/work_order.py."""
from __future__ import annotations

import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

PORT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(PORT_DIR))
import work_order  # noqa: E402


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


class WorkOrderTests(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.root = Path(self._tmp.name)
        self.pig = self.root / "pig"
        self.upstream = self.root / "upstream"
        _init_git_repo(self.pig)
        _init_git_repo(self.upstream)

        # Minimal Go module with two packages (pkg/foo and pkg/caller importing pkg/foo).
        _write_and_commit(
            self.pig,
            {
                "go.mod": "module example.com/pig\n\ngo 1.24\n",
                "docs/parity/PORT_MAP.md": (
                    "# PORT_MAP\n\n"
                    "| Upstream | PiG | Status |\n"
                    "|---|---|---|\n"
                    "| `packages/coding-agent/src/core/foo.ts` | `pkg/foo/foo.go` | ✅ |\n"
                    "| `packages/coding-agent/src/core/bar.ts` | `pkg/foo/bar.go` | 🟡 |\n"
                    "| `packages/coding-agent/src/core/old-name.ts` | `pkg/foo/old.go` | ✅ |\n"
                    "| `packages/coding-agent/src/core/prose.ts` | `pkg/foo/a.go + a_json.go (cases in a_upstream_test.go and ghost.go)` | ✅ |\n"
                    "| `packages/coding-agent/src/core/opts.ts` | `pkg/foo/opts.go` | ✅ |\n"
                ),
                "test/parity/upstreampackages/packages.json": json.dumps(
                    {"packages": [{"key": "coding-agent", "root": "packages/coding-agent"}]}
                ),
                "test/parity/interfaces/test-mapping-v1.8.0.json": json.dumps(
                    {
                        "upstreamVersion": "1.8.0",
                        "entries": [
                            {
                                "path": "packages/coding-agent/test/foo.test.ts",
                                "disposition": "ported",
                                "evidence": ["pkg/foo/old_test.go#TestOld"],
                            }
                        ],
                    }
                ),
                "test/parity/interfaces/test-mapping-v1.10.0.json": json.dumps(
                    {
                        "upstreamVersion": "1.10.0",
                        "entries": [
                            {
                                "path": "packages/coding-agent/test/foo.test.ts",
                                "disposition": "ported",
                                "evidence": ["pkg/foo/foo_test.go#TestFoo"],
                            }
                        ],
                    }
                ),
                "automation/ci/portlint/baseline.toml": (
                    '[[hit]]\ncheck = "asyncorder"\nfile = "pkg/foo/foo.go"\n'
                ),
                "automation/ci/os-specific-paths.txt": "*_windows.go\n",
                "pkg/foo/foo.go": "package foo\n\n// Ports packages/coding-agent/src/core/foo.ts\nfunc Foo() int { return 1 }\n",
                "pkg/foo/bar.go": "package foo\n\nfunc Bar() int { return 2 }\n",
                "pkg/foo/old.go": "package foo\n\nfunc Old() int { return 3 }\n",
                "pkg/foo/a.go": "package foo\n\nfunc A() int { return 4 }\n",
                "pkg/foo/a_json.go": "package foo\n\nfunc AJSON() int { return 5 }\n",
                "pkg/foo/a_upstream_test.go": "package foo\n",
                "pkg/foo/opts.go": "package foo\n\nfunc Opts() {}\n",
                "pkg/foo/foo_test.go": "package foo\n\nimport \"testing\"\n\nfunc TestFoo(t *testing.T) {}\n",
                "pkg/caller/caller.go": "package caller\n\nimport \"example.com/pig/pkg/foo\"\n\nfunc Call() int { return foo.Foo() }\n",
            },
            "initial pig repo",
        )

        # Upstream base commit.
        self.up_base = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/foo.ts": "export function foo(): number { return 1; }\n",
                "packages/coding-agent/src/core/bar.ts": "export function bar(): number { return 2; }\n",
                "packages/coding-agent/src/core/old-name.ts": "export function oldName(): number { return 3; }\n",
                "packages/coding-agent/src/core/prose.ts": "export function prose(): number { return 4; }\n",
                "packages/coding-agent/src/core/opts.ts": (
                    "export interface Opts {\n"
                    "  a: string;\n"
                    "}\n"
                    "export function gone(): void {}\n"
                ),
                "packages/coding-agent/test/foo.test.ts": "test('foo', () => expect(1).toBe(1));\n",
            },
            "initial upstream",
        )

        # Commit 1: async + export change in foo.ts, plus a temporary edit in bar.ts.
        self.up_c1 = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/foo.ts": (
                    "export async function foo(signal?: AbortSignal): Promise<number> {\n"
                    "  return await Promise.resolve(2);\n"
                    "}\n"
                ),
                "packages/coding-agent/src/core/bar.ts": "export function bar(): number { return 99; }\n",
                "packages/coding-agent/test/foo.test.ts": (
                    "test('foo', async () => expect(await foo()).toBe(2));\n"
                ),
            },
            "feat(coding-agent): make foo async (ERNDL-9001)",
        )

        # Commit 2: reverts bar.ts back to original so net diff of c1+c2 does NOT include bar.ts.
        self.up_c2 = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/bar.ts": "export function bar(): number { return 2; }\n",
            },
            "fix(coding-agent): review round 1 revert bar (ERNDL-9001)",
        )

    def _with_stub_go_if_missing(self, extra_json: str = "") -> str | None:
        """If `go` is absent on PATH, put a minimal stub `go list` on PATH for this test."""
        if shutil.which("go") is not None and not extra_json:
            return None
        bin_dir = self.root / "stub-bin"
        bin_dir.mkdir(exist_ok=True)
        stub = bin_dir / "go"
        body = (
            '{"ImportPath":"example.com/pig/pkg/foo","Imports":[],"TestImports":[],"XTestImports":[]}\n'
            '{"ImportPath":"example.com/pig/pkg/caller","Imports":["example.com/pig/pkg/foo"],"TestImports":[],"XTestImports":[]}\n'
            + extra_json
        )
        stub.write_text(
            f"#!/usr/bin/env sh\ncat <<'JSON'\n{body}JSON\n",
            encoding="utf-8",
        )
        stub.chmod(0o755)
        old_path = os.environ.get("PATH", "")
        os.environ["PATH"] = f"{bin_dir}:{old_path}"
        return old_path

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def test_net_diff_and_full_order_fields(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        diff_file = self.root / "out" / "net.patch"
        order = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=f"{self.up_base}..{self.up_c2}",
            commits=[],
            diff_out=diff_file,
        )
        self.assertEqual(order["work_order_id"], "ERNDL-9001")
        self.assertEqual(order["upstream"]["commits"], [self.up_c1, self.up_c2])
        self.assertTrue(diff_file.is_file())
        diff_text = diff_file.read_text(encoding="utf-8")
        self.assertIn("foo.ts", diff_text)
        # bar.ts was modified in c1 and reverted in c2 -> must NOT appear in net diff.
        self.assertNotIn("bar.ts", diff_text)

        src_files = order["upstream"]["changed_src_files"]
        self.assertEqual(len(src_files), 1)
        self.assertEqual(src_files[0]["path"], "packages/coding-agent/src/core/foo.ts")
        self.assertEqual(src_files[0]["port_map_status"], "✅")
        self.assertEqual(src_files[0]["go_targets"], ["pkg/foo/foo.go"])
        self.assertTrue(src_files[0]["has_async_changes"])
        self.assertTrue(src_files[0]["is_public_api_change"])

        # Semver sort picks test-mapping-v1.10.0.json over v1.8.0.json.
        test_files = order["upstream"]["changed_test_files"]
        self.assertEqual(len(test_files), 1)
        self.assertEqual(test_files[0]["path"], "packages/coding-agent/test/foo.test.ts")
        self.assertTrue(test_files[0]["upstream_hash"].startswith("sha256:"))
        self.assertEqual(test_files[0]["mapped_go_tests"], ["pkg/foo/foo_test.go"])

        targets = order["targets"]
        self.assertEqual(targets["owned_go_files"], ["pkg/foo/foo.go"])
        self.assertEqual(targets["owned_test_files"], ["pkg/foo/foo_test.go"])
        self.assertEqual(targets["locked_paths"], ["pkg/foo/foo_test.go"])
        self.assertEqual(targets["target_pkgs"], ["./pkg/foo"])
        self.assertEqual(targets["direct_caller_pkgs"], ["./pkg/caller"])
        self.assertIn("docs/parity/PORT_MAP.md", targets["forbidden_paths"])
        self.assertIn(".upstream/pin", targets["forbidden_paths"])

        constraints = order["constraints"]
        self.assertTrue(constraints["has_async_changes"])
        self.assertTrue(constraints["has_public_api_changes"])
        self.assertEqual(len(constraints["baseline_hits_in_scope"]), 1)
        self.assertEqual(constraints["baseline_hits_in_scope"][0]["file"], "pkg/foo/foo.go")
        self.assertEqual(constraints["os_ci_tiers"], ["linux"])

        # Finding 10: must emit `make interface-go-drift`, NOT `make interface-go`.
        cmds = order["commands"]
        self.assertIn("./pkg/foo", cmds["red_test_cmd"])
        self.assertTrue(any("-race" in c and "./pkg/foo" in c for c in cmds["green_test_cmds"]))
        self.assertTrue(any("./pkg/caller" in c for c in cmds["green_test_cmds"]))
        self.assertTrue(any("interface-go-drift" in c for c in cmds["gate_cmds"]))
        self.assertFalse(any(c.endswith("interface-go") for c in cmds["gate_cmds"]))
        self.assertTrue(any("port-lint" in c for c in cmds["gate_cmds"]))

        # Finding 15: JSON serialization round-trip (no PyYAML).
        rendered = work_order.render_json(order)
        parsed = json.loads(rendered)
        self.assertEqual(parsed["work_order_id"], "ERNDL-9001")

    # Finding 5: non-ASCII upstream file path must not be dropped by git C-quoting.
    def test_regression_f05_non_ascii_upstream_path(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        c_utf8 = _write_and_commit(
            self.upstream,
            {"packages/coding-agent/src/core/naïve.ts": "export const x = 1;\n"},
            "feat: add naïve.ts",
        )
        order = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=None,
            commits=[c_utf8],
        )
        paths = [f["path"] for f in order["upstream"]["changed_src_files"]]
        self.assertEqual(paths, ["packages/coding-agent/src/core/naïve.ts"])
        self.assertGreater(order["upstream"]["net_diff_lines"], 0)

    # Finding 6: upstream rename old-name.ts -> new-name.ts preserves Go targets in both modes.
    def test_regression_f06_rename_preserves_go_targets_range_and_commits(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        _git(
            self.upstream,
            "mv",
            "packages/coding-agent/src/core/old-name.ts",
            "packages/coding-agent/src/core/new-name.ts",
        )
        _git(self.upstream, "commit", "-m", "refactor: rename old-name to new-name")
        c_ren = _git(self.upstream, "rev-parse", "HEAD")

        for kwargs in (
            {"rev_range": f"{self.up_c2}..{c_ren}", "commits": []},
            {"rev_range": None, "commits": [c_ren]},
        ):
            order = work_order.build_work_order(
                repo_root=self.pig,
                upstream_repo=self.upstream,
                **kwargs,
            )
            src = order["upstream"]["changed_src_files"]
            self.assertEqual(len(src), 1, msg=kwargs)
            self.assertEqual(src[0]["path"], "packages/coding-agent/src/core/new-name.ts")
            self.assertEqual(src[0]["status"], "renamed")
            self.assertEqual(src[0]["renamed_from"], "packages/coding-agent/src/core/old-name.ts")
            self.assertEqual(src[0]["go_targets"], ["pkg/foo/old.go"])
            self.assertIn("pkg/foo/old.go", order["targets"]["owned_go_files"])

    # Finding 7: interleaved unlisted commit touching the same file must be excluded from net diff
    # and recorded in `upstream.interleaved_commits`.
    def test_regression_f07_interleaved_commit_excluded_and_recorded(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        # Setup clean multi-line file so patches apply cleanly without conflict.
        base_f = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/foo.ts": (
                    "export const line1 = 1;\n"
                    "export const line2 = 2;\n"
                    "export const line3 = 3;\n"
                    "export const line4 = 4;\n"
                    "export const line5 = 5;\n"
                    "export const line6 = 6;\n"
                    "export const line7 = 7;\n"
                    "export const line8 = 8;\n"
                    "export const line9 = 9;\n"
                )
            },
            "setup multi-line foo.ts",
        )
        _ = base_f
        c1 = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/foo.ts": (
                    "export const line1 = 100;\n"
                    "export const line2 = 2;\n"
                    "export const line3 = 3;\n"
                    "export const line4 = 4;\n"
                    "export const line5 = 5;\n"
                    "export const line6 = 6;\n"
                    "export const line7 = 7;\n"
                    "export const line8 = 8;\n"
                    "export const line9 = 9;\n"
                )
            },
            "feat: ticket A part 1 (ERNDL-777)",
        )
        u_interleaved = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/foo.ts": (
                    "export const line1 = 100;\n"
                    "export const line2 = 2;\n"
                    "export const line3 = 3;\n"
                    "export const line4 = 4;\n"
                    "export const UNRELATED_OTHER_TICKET = 5;\n"
                    "export const line6 = 6;\n"
                    "export const line7 = 7;\n"
                    "export const line8 = 8;\n"
                    "export const line9 = 9;\n"
                )
            },
            "chore: unrelated ticket B",
        )
        c2 = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/foo.ts": (
                    "export const line1 = 100;\n"
                    "export const line2 = 2;\n"
                    "export const line3 = 3;\n"
                    "export const line4 = 4;\n"
                    "export const UNRELATED_OTHER_TICKET = 5;\n"
                    "export const line6 = 6;\n"
                    "export const line7 = 7;\n"
                    "export const line8 = 8;\n"
                    "export const line9 = 900;\n"
                )
            },
            "feat: ticket A part 2 (ERNDL-777)",
        )

        diff_out = self.root / "interleaved.patch"
        order = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=None,
            commits=[c2, c1],
            diff_out=diff_out,
        )
        patch = diff_out.read_text(encoding="utf-8")
        self.assertIn("line1 = 100", patch)
        self.assertIn("line9 = 900", patch)
        self.assertNotIn("UNRELATED_OTHER_TICKET", patch)
        inter = order["upstream"]["interleaved_commits"]
        self.assertEqual(len(inter), 1)
        self.assertEqual(inter[0]["sha"], u_interleaved)

    # Finding 8: bare filenames in PORT_MAP prose resolve against row dir or go to unresolved_targets.
    def test_regression_f08_bare_filename_resolved_and_nonexistent_unresolved(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        c_prose = _write_and_commit(
            self.upstream,
            {"packages/coding-agent/src/core/prose.ts": "export function prose(): number { return 40; }\n"},
            "fix: update prose.ts",
        )
        order = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=None,
            commits=[c_prose],
        )
        self.assertEqual(order["targets"]["owned_go_files"], ["pkg/foo/a.go", "pkg/foo/a_json.go"])
        self.assertEqual(order["targets"]["owned_test_files"], ["pkg/foo/a_upstream_test.go"])
        self.assertNotIn("a_json.go", order["targets"]["owned_go_files"])
        self.assertNotIn("ghost.go", order["targets"]["owned_go_files"])
        self.assertNotIn(".", order["targets"]["target_pkgs"])
        self.assertEqual(
            order["targets"]["unresolved_targets"],
            [{"upstream_path": "packages/coding-agent/src/core/prose.ts", "token": "ghost.go"}],
        )

    # Finding 11: field added inside `export interface Opts` and deleted exported file both set pub=True.
    def test_regression_f11_enclosing_export_and_deleted_export_detected(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        # Part A: add field inside `export interface Opts`
        c_field = _write_and_commit(
            self.upstream,
            {
                "packages/coding-agent/src/core/opts.ts": (
                    "export interface Opts {\n"
                    "  a: string;\n"
                    "  b: number;\n"
                    "}\n"
                    "export function gone(): void {}\n"
                ),
            },
            "feat: add b to Opts",
        )
        order_a = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=None,
            commits=[c_field],
        )
        self.assertTrue(order_a["constraints"]["has_public_api_changes"])
        self.assertTrue(any("interface-go-drift" in c for c in order_a["commands"]["gate_cmds"]))

        # Part B: delete file containing `export function gone()`
        _git(self.upstream, "rm", "packages/coding-agent/src/core/opts.ts")
        _git(self.upstream, "commit", "-m", "refactor: delete opts.ts")
        c_del = _git(self.upstream, "rev-parse", "HEAD")
        order_b = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=None,
            commits=[c_del],
        )
        self.assertTrue(order_b["constraints"]["has_public_api_changes"])
        self.assertTrue(order_b["upstream"]["changed_src_files"][0]["is_public_api_change"])

    # Finding 12: without --diff-out, `diff_file` is null (does not lie about unwritten file).
    def test_regression_f12_diff_file_null_without_diff_out(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        order = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=f"{self.up_base}..{self.up_c1}",
            commits=[],
            diff_out=None,
        )
        self.assertIsNone(order["upstream"]["diff_file"])

    # Finding 13: extracted mirror at `.upstream/current` supported via --upstream-base-tree,
    # and clear error message when --range/--commits is run against an extracted mirror.
    def test_regression_f13_extracted_upstream_mirror_tree_diff_and_error(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        mirror_cur = self.pig / ".upstream" / "current"
        (mirror_cur / "packages" / "coding-agent" / "src" / "core").mkdir(parents=True)
        (mirror_cur / "packages" / "coding-agent" / "src" / "core" / "foo.ts").write_text(
            "export async function foo(): Promise<number> { return 2; }\n",
            encoding="utf-8",
        )
        # Running resolve_upstream_repo for git range/commits explains extracted mirror clearly.
        with self.assertRaises(work_order.WorkOrderError) as ctx:
            work_order.resolve_upstream_repo(self.pig, None)
        self.assertIn("extracted upstream mirror", str(ctx.exception))
        self.assertIn("--upstream-repo", str(ctx.exception))

        # Diffing an older extracted tree against default `.upstream/current` succeeds.
        mirror_old = self.root / "mirror-old"
        (mirror_old / "packages" / "coding-agent" / "src" / "core").mkdir(parents=True)
        (mirror_old / "packages" / "coding-agent" / "src" / "core" / "foo.ts").write_text(
            "export function foo(): number { return 1; }\n",
            encoding="utf-8",
        )
        order = work_order.build_work_order(
            repo_root=self.pig,
            upstream_base_tree=mirror_old,
            upstream_head_tree=None,
            group_id="MIRROR-1",
        )
        self.assertEqual(order["work_order_id"], "MIRROR-1")
        self.assertEqual(order["targets"]["owned_go_files"], ["pkg/foo/foo.go"])
        self.assertTrue(order["constraints"]["has_async_changes"])

    # Finding 14: commit touching only out-of-scope files must fail closed.
    def test_regression_f14_out_of_scope_only_commit_fails_closed(self) -> None:
        c_oos = _write_and_commit(
            self.upstream,
            {"website/index.html": "<h1>hi</h1>\n"},
            "docs: website tweak",
        )
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--commits",
                c_oos,
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertEqual(rc, 2)
        self.assertIn("no in-scope upstream changes", buf_err.getvalue())

    # Finding 15: no PyYAML import.
    def test_regression_f15_no_yaml_import(self) -> None:
        src = (PORT_DIR / "work_order.py").read_text(encoding="utf-8")
        self.assertNotIn("import yaml", src)

    # Finding 16: `go list -e` surfaces warnings instead of silently dropping callers.
    def test_regression_f16_go_list_e_preserves_callers_and_reports_warnings(self) -> None:
        broken_pkg = '{"ImportPath":"example.com/pig/pkg/broken","Error":{"Err":"broken build"}}\n'
        old_path = self._with_stub_go_if_missing(extra_json=broken_pkg)
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        order = work_order.build_work_order(
            repo_root=self.pig,
            upstream_repo=self.upstream,
            rev_range=f"{self.up_base}..{self.up_c1}",
            commits=[],
        )
        self.assertEqual(order["targets"]["direct_caller_pkgs"], ["./pkg/caller"])
        self.assertTrue(
            any("pkg/broken" in w for w in order["targets"]["caller_discovery_warnings"]),
            msg=order["targets"]["caller_discovery_warnings"],
        )

    def test_commits_list_mode_and_cli_stdout(self) -> None:
        old_path = self._with_stub_go_if_missing()
        if old_path is not None:
            self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        buf_out = io.StringIO()
        buf_err = io.StringIO()
        with redirect_stdout(buf_out), redirect_stderr(buf_err):
            rc = work_order.main([
                "--commits",
                self.up_c2,
                self.up_c1,  # intentionally reversed to verify oldest-first sorting
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertEqual(rc, 0, msg=buf_err.getvalue())
        parsed = json.loads(buf_out.getvalue())
        self.assertEqual(parsed["upstream"]["commits"], [self.up_c1, self.up_c2])
        self.assertEqual(len(parsed["upstream"]["changed_src_files"]), 1)

    def test_default_upstream_mirror_resolution(self) -> None:
        mirror = self.pig / ".upstream" / "current"
        mirror.parent.mkdir(parents=True, exist_ok=True)
        subprocess.run(
            ["git", "clone", "--quiet", str(self.upstream), str(mirror)],
            check=True,
        )
        resolved = work_order.resolve_upstream_repo(self.pig, None)
        self.assertEqual(resolved, mirror.resolve())

    def test_fails_closed_on_empty_range(self) -> None:
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--range",
                f"{self.up_base}..{self.up_base}",
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertEqual(rc, 2)
        self.assertIn("empty commit range", buf_err.getvalue())

    def test_fails_closed_on_missing_range_and_commits(self) -> None:
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertNotEqual(rc, 0)
        self.assertIn("error:", buf_err.getvalue())

    def test_fails_closed_on_both_range_and_commits(self) -> None:
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--range",
                f"{self.up_base}..{self.up_c1}",
                "--commits",
                self.up_c1,
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertNotEqual(rc, 0)
        self.assertIn("exactly one", buf_err.getvalue())

    def test_fails_closed_on_bad_commit(self) -> None:
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--commits",
                "deadbeefdeadbeef",
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertNotEqual(rc, 0)
        self.assertIn("error:", buf_err.getvalue())

    def test_fails_closed_on_missing_upstream_repo(self) -> None:
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--commits",
                self.up_c1,
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.root / "nonexistent-upstream"),
            ])
        self.assertNotEqual(rc, 0)
        self.assertIn("upstream git repository not found", buf_err.getvalue())

    def test_fails_closed_on_missing_port_map(self) -> None:
        empty_repo = self.root / "no-port-map"
        _init_git_repo(empty_repo)
        _write_and_commit(empty_repo, {"go.mod": "module example.com/x\n"}, "init")
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--commits",
                self.up_c1,
                "--repo",
                str(empty_repo),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertNotEqual(rc, 0)
        self.assertIn("PORT_MAP.md not found", buf_err.getvalue())

    def test_fails_closed_when_go_missing_on_path(self) -> None:
        old_path = os.environ.get("PATH", "")
        filtered = [
            d for d in old_path.split(os.pathsep)
            if d and not (Path(d) / "go").exists()
        ]
        os.environ["PATH"] = os.pathsep.join(filtered)
        self.addCleanup(os.environ.__setitem__, "PATH", old_path)
        buf_err = io.StringIO()
        with redirect_stderr(buf_err):
            rc = work_order.main([
                "--range",
                f"{self.up_base}..{self.up_c2}",
                "--repo",
                str(self.pig),
                "--upstream-repo",
                str(self.upstream),
            ])
        self.assertNotEqual(rc, 0)
        self.assertIn("'go'", buf_err.getvalue())

    # --- Round-2 review regression tests (B6, C3, C4, C5, C7) ---

    def test_regression_b6_bare_filename_single_dir_only_and_bare_globs(self) -> None:
        tracked = {
            "internal/codingagent/tools/shell_config.go",
            "internal/codingagent/tools/bash_group_unix.go",
            "internal/codingagent/tools/bash_group_windows.go",
            "internal/codingagent/tools/find.go",
            "internal/shellconfig/shellconfig.go",
            "internal/shellconfig/find.go",
            "internal/shellconfig/default_unix.go",
            "internal/shellconfig/default_windows.go",
        }
        # Multi-directory row: bare `find.go` and bare globs are ambiguous -> unresolved_targets,
        # NEVER silently owning `internal/codingagent/tools/find.go`.
        res_multi, unres_multi = work_order._validate_and_resolve_go_targets(
            [
                "internal/codingagent/tools/shell_config.go",
                "internal/shellconfig/shellconfig.go",
                "find.go",
                "bash_group_*.go",
            ],
            self.pig,
            tracked,
        )
        self.assertEqual(
            res_multi,
            ["internal/codingagent/tools/shell_config.go", "internal/shellconfig/shellconfig.go"],
        )
        self.assertEqual(unres_multi, ["find.go", "bash_group_*.go"])
        self.assertNotIn("internal/codingagent/tools/find.go", res_multi)

        # Single-directory row: bare filename AND bare glob (`bash_group_*.go`) resolve against that dir.
        res_single, unres_single = work_order._validate_and_resolve_go_targets(
            [
                "internal/codingagent/tools/shell_config.go",
                "find.go",
                "bash_group_*.go",
            ],
            self.pig,
            tracked,
        )
        self.assertEqual(
            res_single,
            [
                "internal/codingagent/tools/shell_config.go",
                "internal/codingagent/tools/find.go",
                "internal/codingagent/tools/bash_group_*.go",
            ],
        )
        self.assertEqual(unres_single, [])

    def test_regression_c3_c4_rejects_broad_globs_untracked_and_outside_repo(self) -> None:
        # Create an untracked file inside repo and a file outside repo root.
        (self.pig / "pkg/foo/untracked.go").write_text("package foo\n", encoding="utf-8")
        outside = self.root / "outside.go"
        outside.write_text("package outside\n", encoding="utf-8")
        tracked = work_order._list_tracked_repo_files(self.pig)

        res, unres = work_order._validate_and_resolve_go_targets(
            [
                "pkg/foo/foo.go",
                "pkg/foo/untracked.go",
                "../outside.go",
                "**/*.go",
                "**",
                "*",
                "*.go",
                "pkg/foo/*",
            ],
            self.pig,
            tracked,
        )
        self.assertEqual(res, ["pkg/foo/foo.go"])
        self.assertEqual(
            unres,
            ["pkg/foo/untracked.go", "../outside.go", "**/*.go", "**", "*", "*.go", "pkg/foo/*"],
        )

    def test_regression_c5_ports_comment_exact_path_match(self) -> None:
        _write_and_commit(
            self.pig,
            {
                "pkg/foo/tsx_only.go": (
                    "package foo\n\n"
                    "// Ports packages/coding-agent/src/core/foo.tsx\n"
                    "func TsxOnly() {}\n"
                ),
            },
            "add tsx ports comment",
        )
        hits = work_order.find_ports_comment_targets(
            self.pig,
            ["packages/coding-agent/src/core/foo.ts"],
        )
        self.assertIn("pkg/foo/foo.go", hits["packages/coding-agent/src/core/foo.ts"])
        self.assertNotIn("pkg/foo/tsx_only.go", hits["packages/coding-agent/src/core/foo.ts"])

    def test_regression_c7_non_utf8_upstream_diff_does_not_crash(self) -> None:
        # Commit a latin-1 (0xe9) byte in an upstream .ts file and test both --range and --commits.
        latin1_path = self.upstream / "packages/coding-agent/src/core/foo.ts"
        latin1_path.write_bytes(b"export function foo(): number { /* caf\xe9 */ return 99; }\n")
        _git(self.upstream, "add", "packages/coding-agent/src/core/foo.ts")
        _git(self.upstream, "commit", "-m", "latin1 byte in ts")
        c_latin1 = _git(self.upstream, "rev-parse", "HEAD")

        diff_r, status_r, _, _ = work_order.compute_net_diff(
            self.upstream,
            commits=[c_latin1],
            base_sha=f"{c_latin1}^",
            head_sha=c_latin1,
            in_scope_dirs=["packages/coding-agent"],
            use_range_diff=True,
        )
        self.assertIn("packages/coding-agent/src/core/foo.ts", status_r)
        self.assertIn("caf\ufffd", diff_r)

        # Also test multi-commit apply path (_build_applied_commit_list_diff) with latin-1 bytes.
        latin1_path.write_bytes(b"export function foo(): number { /* caf\xe9 2 */ return 100; }\n")
        _git(self.upstream, "add", "packages/coding-agent/src/core/foo.ts")
        _git(self.upstream, "commit", "-m", "latin1 byte 2")
        c_latin2 = _git(self.upstream, "rev-parse", "HEAD")

        diff_c, status_c, _, _ = work_order.compute_net_diff(
            self.upstream,
            commits=[c_latin1, c_latin2],
            base_sha=f"{c_latin1}^",
            head_sha=c_latin2,
            in_scope_dirs=["packages/coding-agent"],
            use_range_diff=False,
        )
        self.assertIn("packages/coding-agent/src/core/foo.ts", status_c)
        self.assertIn("caf\ufffd 2", diff_c)


if __name__ == "__main__":
    unittest.main()
