#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Unit tests for automation/gen/gen-port-map-p4.py."""
from __future__ import annotations

import importlib.util
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("gen-port-map-p4.py")
spec = importlib.util.spec_from_file_location("gen_port_map_p4", SCRIPT)
gen = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = gen
spec.loader.exec_module(gen)


def fixture_env() -> dict[str, str]:
    env = {k: v for k, v in os.environ.items() if not k.startswith("GIT_")}
    env["GIT_CONFIG_GLOBAL"] = os.devnull
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    return env


def run_git(repo: pathlib.Path, *args: str) -> str:
    proc = subprocess.run(
        ["git", "-C", str(repo), *args],
        env=fixture_env(),
        check=True,
        capture_output=True,
        text=True,
    )
    return proc.stdout.strip()


def make_fixture(
    root: pathlib.Path,
    *,
    upstream_files: list[str],
    go_files: list[str],
    feature_rows: list[dict[str, object]],
    overlays: dict[str, list[dict[str, object]]] | None = None,
    mismatch_submodule_head: bool = False,
) -> tuple[pathlib.Path, pathlib.Path, pathlib.Path, pathlib.Path]:
    main_repo = root / "main"
    piggy_repo = main_repo / "apps" / "piggy"
    upstream_root = main_repo / ".upstream" / "current"
    pin_file = main_repo / ".upstream" / "pin"

    main_repo.mkdir(parents=True)
    piggy_repo.mkdir(parents=True)

    run_git(piggy_repo, "init", "-q")
    run_git(piggy_repo, "config", "user.name", "Fixture")
    run_git(piggy_repo, "config", "user.email", "fixture@example.invalid")

    inv_dir = piggy_repo / "docs" / "parity" / "inventory"
    inv_dir.mkdir(parents=True)
    if feature_rows:
        (inv_dir / "base.jsonl").write_text(
            "".join(json.dumps(r) + "\n" for r in feature_rows),
            encoding="utf-8",
        )
    for name, rows in (overlays or {}).items():
        (inv_dir / name).write_text(
            "".join(json.dumps(r) + "\n" for r in rows),
            encoding="utf-8",
        )
    for rel_go in go_files:
        p = piggy_repo / rel_go
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text("package x\n", encoding="utf-8")
    (piggy_repo / "README.md").write_text("piggy\n", encoding="utf-8")
    run_git(piggy_repo, "add", "-A")
    run_git(piggy_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "init piggy")
    piggy_sha = run_git(piggy_repo, "rev-parse", "HEAD")

    if mismatch_submodule_head:
        (piggy_repo / "EXTRA.md").write_text("ahead\n", encoding="utf-8")
        run_git(piggy_repo, "add", "EXTRA.md")
        run_git(piggy_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "ahead")

    run_git(main_repo, "init", "-q")
    run_git(main_repo, "config", "user.name", "Fixture")
    run_git(main_repo, "config", "user.email", "fixture@example.invalid")
    (main_repo / "README.md").write_text("main\n", encoding="utf-8")
    run_git(main_repo, "add", "README.md")
    run_git(main_repo, "update-index", "--add", "--cacheinfo", f"160000,{piggy_sha},apps/piggy")
    run_git(main_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "init main")

    for rel_up in upstream_files:
        p = upstream_root / rel_up
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text("export const x = 1\n", encoding="utf-8")
    pin_file.parent.mkdir(parents=True, exist_ok=True)
    pin_file.write_text("ref=v1.8.0\ncommit=0123456789abcdef0123456789abcdef01234567\n", encoding="utf-8")

    return main_repo, upstream_root, piggy_repo, pin_file


class GenPortMapP4Tests(unittest.TestCase):
    def test_overlay_overrides_feature_row_even_when_lower(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=["internal/real/ok.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "ported", "piglet": "internal/real/ok.go:1"},
                ],
                overlays={
                    "port-later.jsonl": [
                        {"id": "f1", "status": "open"},
                    ],
                },
            )
            rendered = gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("| `apps/p4/src/a.ts` | `apps/piggy/internal/real/ok.go` | ⬜ |", rendered)

    def test_multiple_overlays_lowest_status_wins(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts", "apps/p4/src/b.ts"],
                go_files=["internal/real/a.go", "internal/real/b.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "missing"},
                    {"id": "f2", "upstream": "apps/p4/src/b.ts:1", "status": "missing"},
                ],
                overlays={
                    "port-one.jsonl": [
                        {"id": "f1", "status": "ported", "piglet": "internal/real/a.go:1"},
                        {"id": "f2", "status": "ported", "piglet": "internal/real/b.go:1"},
                    ],
                    "port-two.jsonl": [
                        {"id": "f1", "status": "partial"},
                        {"id": "f2", "status": "open"},
                    ],
                },
            )
            rendered = gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("| `apps/p4/src/a.ts` | `apps/piggy/internal/real/a.go` | 🟡 |", rendered)
            self.assertIn("| `apps/p4/src/b.ts` | `apps/piggy/internal/real/b.go` | ⬜ |", rendered)

    def test_unknown_status_in_feature_or_overlay_fails(self):
        for where, feature_status, overlay_status in (
            ("feature", "verified", None),
            ("overlay", "ported", "reverted"),
        ):
            with self.subTest(where=where), tempfile.TemporaryDirectory() as tmp:
                overlays = {"port-x.jsonl": [{"id": "f1", "status": overlay_status}]} if overlay_status else None
                main_repo, upstream, piggy, pin = make_fixture(
                    pathlib.Path(tmp),
                    upstream_files=["apps/p4/src/a.ts"],
                    go_files=[],
                    feature_rows=[{"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": feature_status}],
                    overlays=overlays,
                )
                with self.assertRaises(SystemExit) as ctx:
                    gen.generate(upstream, piggy, pin, repo_root=main_repo)
                self.assertIn("unknown status", str(ctx.exception))

    def test_missing_go_target_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "ported", "piglet": "internal/nope/missing.go:7"},
                ],
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("internal/nope/missing.go", str(ctx.exception))

    def test_pig_host_repo_reference_is_validated_and_accepted(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts", "apps/p4/src/b.ts", "apps/p4/src/c.ts"],
                go_files=[],
                feature_rows=[
                    {
                        "id": "f1",
                        "upstream": "apps/p4/src/a.ts:1",
                        "status": "host",
                        "piglet": "github.com/MichaelKinsy/PiG/chord/nextnode/app/worker.go:1",
                    },
                    {
                        "id": "f2",
                        "upstream": "apps/p4/src/b.ts:1",
                        "status": "host",
                        "piglet": "github.com/MichaelKinsy/PiG/ai",
                    },
                    {
                        "id": "f3",
                        "upstream": "apps/p4/src/c.ts:1",
                        "status": "host",
                        "piglet": "github.com/Pi-in-Go/PiG/coding/piglet/secrets.go:1",
                    },
                ],
            )
            (main_repo / "chord" / "nextnode" / "app").mkdir(parents=True)
            (main_repo / "chord" / "nextnode" / "app" / "worker.go").write_text("package app\n", encoding="utf-8")
            (main_repo / "ai").mkdir()
            (main_repo / "coding" / "piglet").mkdir(parents=True)
            (main_repo / "coding" / "piglet" / "secrets.go").write_text("package piglet\n", encoding="utf-8")
            rendered = gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("| `apps/p4/src/a.ts` | (not applicable / host-provided) | n/a |", rendered)
            self.assertIn("| `apps/p4/src/b.ts` | (not applicable / host-provided) | n/a |", rendered)
            self.assertIn("| `apps/p4/src/c.ts` | (not applicable / host-provided) | n/a |", rendered)

    def test_go_target_escaping_piggy_via_dotdot_or_symlink_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {
                        "id": "f1",
                        "upstream": "apps/p4/src/a.ts:1",
                        "status": "ported",
                        "piglet": "internal/../../coding/agent.go",
                    },
                ],
            )
            (main_repo / "coding").mkdir(parents=True)
            (main_repo / "coding" / "agent.go").write_text("package coding\n", encoding="utf-8")
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("escapes root", str(ctx.exception))

        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {
                        "id": "f1",
                        "upstream": "apps/p4/src/a.ts:1",
                        "status": "ported",
                        "piglet": "internal/link/escape.go",
                    },
                ],
            )
            (main_repo / "outside.go").write_text("package outside\n", encoding="utf-8")
            (piggy / "internal" / "link").mkdir(parents=True)
            (piggy / "internal" / "link" / "escape.go").symlink_to(main_repo / "outside.go")
            run_git(piggy, "add", "internal/link/escape.go")
            run_git(piggy, "-c", "commit.gpgsign=false", "commit", "-qm", "add escaping symlink")
            new_sha = run_git(piggy, "rev-parse", "HEAD")
            run_git(main_repo, "update-index", "--cacheinfo", f"160000,{new_sha},apps/piggy")
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("resolves outside", str(ctx.exception))

    def test_unmatched_non_empty_piglet_fails(self):
        for bad_val in (
            "/etc/x.go:3",
            "../coding/agent.go:3",
            "coding/agent.go",
            "web/nope.go",
            "github.com/example/other/internal/real/ok.go:1",
        ):
            with self.subTest(piglet=bad_val), tempfile.TemporaryDirectory() as tmp:
                main_repo, upstream, piggy, pin = make_fixture(
                    pathlib.Path(tmp),
                    upstream_files=["apps/p4/src/a.ts"],
                    go_files=[],
                    feature_rows=[
                        {
                            "id": "f1",
                            "upstream": "apps/p4/src/a.ts:1",
                            "status": "partial",
                            "piglet": bad_val,
                        },
                    ],
                )
                with self.assertRaises(SystemExit) as ctx:
                    gen.generate(upstream, piggy, pin, repo_root=main_repo)
                self.assertIn("matched no piggy Go target or PiG host reference", str(ctx.exception))

    def test_ported_row_with_zero_go_targets_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "ported"},
                ],
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("derives status ✅ with no Go target cited", str(ctx.exception))

    def test_dirty_piggy_submodule_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=["internal/real/ok.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "ported", "piglet": "internal/real/ok.go:1"},
                ],
            )
            (piggy / "untracked.go").write_text("package x\n", encoding="utf-8")
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("uncommitted or untracked changes", str(ctx.exception))
    def test_zero_feature_rows_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=[],
                feature_rows=[],
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("zero feature rows", str(ctx.exception))

    def test_gitlink_head_mismatch_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=[],
                feature_rows=[{"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "missing"}],
                mismatch_submodule_head=True,
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("does not match gitlink", str(ctx.exception))

    def test_absent_files_count_and_plugins_recorded_in_header(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, piggy, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/p4/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "missing"},
                    {"id": "f2", "upstream": "apps/p4/plugins/future/foo.ts:1", "status": "missing"},
                    {"id": "f3", "upstream": "apps/p4/plugins/future/foo.ts:10", "status": "missing"},
                ],
            )
            rendered = gen.generate(upstream, piggy, pin, repo_root=main_repo)
            self.assertIn("2 inventory rows cite 1 `apps/p4` files absent", rendered)
            self.assertIn("`future`", rendered)
            self.assertIn("2 rows across 1 files", rendered)

    def test_in_tree_app_without_gitlink_generates_deterministic_map(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            main_repo = root / "main"
            roam_dir = main_repo / "apps" / "pig-roam"
            upstream_root = main_repo / ".upstream" / "current"
            pin_file = main_repo / ".upstream" / "pin"

            inv_dir = roam_dir / "docs" / "parity" / "inventory"
            inv_dir.mkdir(parents=True)
            (inv_dir / "base.jsonl").write_text(
                json.dumps({"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "ported", "piglet": "cmd/piggy/main.go:1"}) + "\n",
                encoding="utf-8",
            )
            go_target = roam_dir / "cmd" / "pig-roam" / "main.go"
            go_target.parent.mkdir(parents=True)
            go_target.write_text("package main\n", encoding="utf-8")

            p = upstream_root / "apps" / "p4" / "src" / "a.ts"
            p.parent.mkdir(parents=True)
            p.write_text("export const x = 1\n", encoding="utf-8")
            pin_file.parent.mkdir(parents=True, exist_ok=True)
            pin_file.write_text("ref=v1.10.0\ncommit=23b38e60d3506a7fefc2b31db65e680f4d7a8350\n", encoding="utf-8")

            run_git(main_repo, "init", "-q")
            run_git(main_repo, "config", "user.name", "Fixture")
            run_git(main_repo, "config", "user.email", "fixture@example.invalid")
            run_git(main_repo, "add", "-A")
            run_git(main_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "init in-tree")

            rendered = gen.generate(upstream_root, roam_dir, pin_file, repo_root=main_repo)
            self.assertIn("- **PiG Roam app path:** `apps/pig-roam/` (in-tree)", rendered)
            self.assertIn("| `apps/p4/src/a.ts` | `apps/pig-roam/cmd/pig-roam/main.go` | ✅ |", rendered)
            self.assertIn("| upstream | pig-roam | status |", rendered)


if __name__ == "__main__":
    unittest.main()
