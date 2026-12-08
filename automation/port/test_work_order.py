# SPDX-License-Identifier: MIT
"""Unit tests for automation/port/work_order.py."""
from __future__ import annotations

import io
import os
import shutil
import json
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path

import yaml

PORT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(PORT_DIR))
import work_order  # noqa: E402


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

    def _with_stub_go_if_missing(self):
        """If `go` is absent on PATH, put a minimal stub `go list` on PATH for this test."""
        if shutil.which("go") is not None:
            return None
        bin_dir = self.root / "stub-bin"
        bin_dir.mkdir(exist_ok=True)
        stub = bin_dir / "go"
        stub.write_text(
            "#!/usr/bin/env sh\n"
            "cat <<'JSON'\n"
            '{"ImportPath":"example.com/pig/pkg/foo","Imports":[],"TestImports":[],"XTestImports":[]}\n'
            '{"ImportPath":"example.com/pig/pkg/caller","Imports":["example.com/pig/pkg/foo"],"TestImports":[],"XTestImports":[]}\n'
            "JSON\n",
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

        test_files = order["upstream"]["changed_test_files"]
        self.assertEqual(len(test_files), 1)
        self.assertEqual(test_files[0]["path"], "packages/coding-agent/test/foo.test.ts")
        self.assertTrue(test_files[0]["upstream_hash"].startswith("sha256:"))
        self.assertEqual(test_files[0]["mapped_go_tests"], ["pkg/foo/foo_test.go"])

        targets = order["targets"]
        self.assertEqual(targets["owned_go_files"], ["pkg/foo/foo.go"])
        self.assertEqual(targets["owned_test_files"], ["pkg/foo/foo_test.go"])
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

        cmds = order["commands"]
        self.assertIn("./pkg/foo", cmds["red_test_cmd"])
        self.assertTrue(any("-race" in c and "./pkg/foo" in c for c in cmds["green_test_cmds"]))
        self.assertTrue(any("./pkg/caller" in c for c in cmds["green_test_cmds"]))
        self.assertTrue(any("interface-go" in c for c in cmds["gate_cmds"]))
        self.assertTrue(any("port-lint" in c for c in cmds["gate_cmds"]))

        # Round-trip YAML serialization check.
        rendered = work_order.render_yaml(order)
        parsed = yaml.safe_load(rendered)
        self.assertEqual(parsed["work_order_id"], "ERNDL-9001")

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
        parsed = yaml.safe_load(buf_out.getvalue())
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
        # Keep git reachable (usually /usr/bin) while removing any directory containing `go`.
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

if __name__ == "__main__":
    unittest.main()
