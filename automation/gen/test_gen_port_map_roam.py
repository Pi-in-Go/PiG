#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
"""Unit tests for automation/gen/gen-port-map-roam.py."""
from __future__ import annotations

import importlib.util
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest

SCRIPT = pathlib.Path(__file__).with_name("gen-port-map-roam.py")
spec = importlib.util.spec_from_file_location("gen_port_map_roam", SCRIPT)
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
    roam_repo = main_repo / "apps" / "pig-roam"
    upstream_root = main_repo / ".upstream" / "current"
    pin_file = main_repo / ".upstream" / "pin"

    main_repo.mkdir(parents=True)
    roam_repo.mkdir(parents=True)

    run_git(roam_repo, "init", "-q")
    run_git(roam_repo, "config", "user.name", "Fixture")
    run_git(roam_repo, "config", "user.email", "fixture@example.invalid")

    inv_dir = roam_repo / "docs" / "parity" / "inventory"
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
        p = roam_repo / rel_go
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text("package x\n", encoding="utf-8")
    (roam_repo / "README.md").write_text("roam\n", encoding="utf-8")
    run_git(roam_repo, "add", "-A")
    run_git(roam_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "init roam")
    roam_sha = run_git(roam_repo, "rev-parse", "HEAD")

    if mismatch_submodule_head:
        (roam_repo / "EXTRA.md").write_text("ahead\n", encoding="utf-8")
        run_git(roam_repo, "add", "EXTRA.md")
        run_git(roam_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "ahead")

    run_git(main_repo, "init", "-q")
    run_git(main_repo, "config", "user.name", "Fixture")
    run_git(main_repo, "config", "user.email", "fixture@example.invalid")
    (main_repo / "README.md").write_text("main\n", encoding="utf-8")
    run_git(main_repo, "add", "README.md")
    run_git(main_repo, "update-index", "--add", "--cacheinfo", f"160000,{roam_sha},apps/pig-roam")
    run_git(main_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "init main")

    for rel_up in upstream_files:
        p = upstream_root / rel_up
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text("export const x = 1\n", encoding="utf-8")
    pin_file.parent.mkdir(parents=True, exist_ok=True)
    pin_file.write_text(
        "ref=0123456789abcdef0123456789abcdef01234567\n"
        "commit=0123456789abcdef0123456789abcdef01234567\n"
        "package_version=1.12.0\n"
        "version=1.12.0+01234567\n",
        encoding="utf-8",
    )

    return main_repo, upstream_root, roam_repo, pin_file


class GenPortMapRoamTests(unittest.TestCase):
    def test_overlay_overrides_feature_row_even_when_lower(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=["internal/real/ok.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "ported", "piglet": "internal/real/ok.go:1"},
                ],
                overlays={
                    "port-later.jsonl": [
                        {"id": "f1", "status": "open"},
                    ],
                },
            )
            rendered = gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("| `apps/roam/src/a.ts` | `apps/pig-roam/internal/real/ok.go` | ⬜ |", rendered)

    def test_multiple_overlays_lowest_status_wins(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts", "apps/roam/src/b.ts"],
                go_files=["internal/real/a.go", "internal/real/b.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "missing"},
                    {"id": "f2", "upstream": "apps/roam/src/b.ts:1", "status": "missing"},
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
            rendered = gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("| `apps/roam/src/a.ts` | `apps/pig-roam/internal/real/a.go` | 🟡 |", rendered)
            self.assertIn("| `apps/roam/src/b.ts` | `apps/pig-roam/internal/real/b.go` | ⬜ |", rendered)

    def test_ported_unverified_never_silently_promotes_to_ported(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts", "apps/roam/src/b.ts"],
                go_files=["internal/real/a.go", "internal/real/b.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "ported-unverified", "piglet": "internal/real/a.go:1"},
                    {"id": "f2", "upstream": "apps/roam/src/b.ts:1", "status": "ported", "piglet": "internal/real/b.go:1"},
                    {"id": "f3", "upstream": "apps/p4/src/b.ts:1", "status": "ported-unverified", "piglet": "internal/real/b.go:5"},
                ],
            )
            rendered = gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("| `apps/roam/src/a.ts` | `apps/pig-roam/internal/real/a.go` | 🟡 |", rendered)
            self.assertIn("| `apps/roam/src/b.ts` | `apps/pig-roam/internal/real/b.go` | 🟡 |", rendered)
            self.assertNotIn("| `apps/roam/src/a.ts` | `apps/pig-roam/internal/real/a.go` | ✅ |", rendered)
            self.assertNotIn("| `apps/roam/src/b.ts` | `apps/pig-roam/internal/real/b.go` | ✅ |", rendered)

    def test_drifted_line_past_eof_downgrades_ported_to_partial(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/moved.ts"],
                go_files=["internal/real/moved.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/moved.ts:50", "status": "ported", "piglet": "internal/real/moved.go:1"},
                ],
            )
            rendered = gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("| `apps/roam/src/moved.ts` | `apps/pig-roam/internal/real/moved.go` | 🟡 |", rendered)
            self.assertNotIn("| `apps/roam/src/moved.ts` | `apps/pig-roam/internal/real/moved.go` | ✅ |", rendered)
            self.assertIn("1 rows across 1 files", rendered)

    def test_historical_p4_inventory_maps_only_when_roam_file_exists_and_distinguishes_unassessed_vs_not_started(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts", "apps/roam/src/uncited.ts", "apps/roam/src/not_started.ts"],
                go_files=["internal/real/a.go", "internal/real/gone.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "ported", "piglet": "internal/real/a.go:1"},
                    {"id": "f2", "upstream": "apps/p4/src/gone.ts:1", "status": "ported", "piglet": "internal/real/gone.go:1"},
                    {"id": "f3", "upstream": "apps/roam/src/not_started.ts:1", "status": "missing"},
                ],
            )
            rendered = gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("| `apps/roam/src/a.ts` | `apps/pig-roam/internal/real/a.go` | ✅ |", rendered)
            self.assertIn("| `apps/roam/src/uncited.ts` | (unassessed; no inventory row cites this file) | ⬜ |", rendered)
            self.assertIn("| `apps/roam/src/not_started.ts` | (inventory-reported not started) | ⬜ |", rendered)
            self.assertIn("inventory-derived code mapping only — **not** behavioral parity proof", rendered)
            self.assertIn("(1 unassessed, 1 inventory-reported not started)", rendered)
            self.assertNotIn("gone.ts", rendered)
            self.assertIn("1 rows across 1 files", rendered)
            self.assertIn("1 files matched via historical `apps/p4/` inventory citations", rendered)

    def test_unknown_status_in_feature_or_overlay_fails(self):
        for where, feature_status, overlay_status in (
            ("feature", "verified", None),
            ("overlay", "ported", "reverted"),
        ):
            with self.subTest(where=where), tempfile.TemporaryDirectory() as tmp:
                overlays = {"port-x.jsonl": [{"id": "f1", "status": overlay_status}]} if overlay_status else None
                main_repo, upstream, roam, pin = make_fixture(
                    pathlib.Path(tmp),
                    upstream_files=["apps/roam/src/a.ts"],
                    go_files=[],
                    feature_rows=[{"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": feature_status}],
                    overlays=overlays,
                )
                with self.assertRaises(SystemExit) as ctx:
                    gen.generate(upstream, roam, pin, repo_root=main_repo)
                self.assertIn("unknown status", str(ctx.exception))

    def test_missing_go_target_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "ported", "piglet": "internal/nope/missing.go:7"},
                ],
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("internal/nope/missing.go", str(ctx.exception))

    def test_pig_host_repo_reference_is_validated_and_accepted(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts", "apps/roam/src/b.ts", "apps/roam/src/c.ts"],
                go_files=[],
                feature_rows=[
                    {
                        "id": "f1",
                        "upstream": "apps/roam/src/a.ts:1",
                        "status": "host",
                        "piglet": "github.com/MichaelKinsy/PiG/chord/nextnode/app/worker.go:1",
                    },
                    {
                        "id": "f2",
                        "upstream": "apps/roam/src/b.ts:1",
                        "status": "host",
                        "piglet": "github.com/MichaelKinsy/PiG/ai",
                    },
                    {
                        "id": "f3",
                        "upstream": "apps/roam/src/c.ts:1",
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
            rendered = gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("| `apps/roam/src/a.ts` | (not applicable / host-provided) | n/a |", rendered)
            self.assertIn("| `apps/roam/src/b.ts` | (not applicable / host-provided) | n/a |", rendered)
            self.assertIn("| `apps/roam/src/c.ts` | (not applicable / host-provided) | n/a |", rendered)

    def test_go_target_escaping_roam_app_via_dotdot_or_symlink_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {
                        "id": "f1",
                        "upstream": "apps/roam/src/a.ts:1",
                        "status": "ported",
                        "piglet": "internal/../../coding/agent.go",
                    },
                ],
            )
            (main_repo / "coding").mkdir(parents=True)
            (main_repo / "coding" / "agent.go").write_text("package coding\n", encoding="utf-8")
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("escapes root", str(ctx.exception))

        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {
                        "id": "f1",
                        "upstream": "apps/roam/src/a.ts:1",
                        "status": "ported",
                        "piglet": "internal/link/escape.go",
                    },
                ],
            )
            (main_repo / "outside.go").write_text("package outside\n", encoding="utf-8")
            (roam / "internal" / "link").mkdir(parents=True)
            (roam / "internal" / "link" / "escape.go").symlink_to(main_repo / "outside.go")
            run_git(roam, "add", "internal/link/escape.go")
            run_git(roam, "-c", "commit.gpgsign=false", "commit", "-qm", "add escaping symlink")
            new_sha = run_git(roam, "rev-parse", "HEAD")
            run_git(main_repo, "update-index", "--cacheinfo", f"160000,{new_sha},apps/pig-roam")
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, roam, pin, repo_root=main_repo)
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
                main_repo, upstream, roam, pin = make_fixture(
                    pathlib.Path(tmp),
                    upstream_files=["apps/roam/src/a.ts"],
                    go_files=[],
                    feature_rows=[
                        {
                            "id": "f1",
                            "upstream": "apps/roam/src/a.ts:1",
                            "status": "partial",
                            "piglet": bad_val,
                        },
                    ],
                )
                with self.assertRaises(SystemExit) as ctx:
                    gen.generate(upstream, roam, pin, repo_root=main_repo)
                self.assertIn("matched no Roam Go target or PiG host reference", str(ctx.exception))

    def test_ported_row_with_zero_go_targets_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "ported"},
                ],
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("derives status ✅ with no Go target cited", str(ctx.exception))

    def test_dirty_roam_submodule_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=["internal/real/ok.go"],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "ported", "piglet": "internal/real/ok.go:1"},
                ],
            )
            (roam / "untracked.go").write_text("package x\n", encoding="utf-8")
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("uncommitted or untracked changes", str(ctx.exception))

    def test_zero_feature_rows_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=[],
                feature_rows=[],
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("zero feature rows", str(ctx.exception))

    def test_gitlink_head_mismatch_fails(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=[],
                feature_rows=[{"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "missing"}],
                mismatch_submodule_head=True,
            )
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("does not match gitlink", str(ctx.exception))

    def test_absent_files_count_and_plugins_recorded_without_false_post_pin_claim(self):
        with tempfile.TemporaryDirectory() as tmp:
            main_repo, upstream, roam, pin = make_fixture(
                pathlib.Path(tmp),
                upstream_files=["apps/roam/src/a.ts"],
                go_files=[],
                feature_rows=[
                    {"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "missing"},
                    {"id": "f2", "upstream": "apps/p4/plugins/admin/foo.ts:1", "status": "missing"},
                    {"id": "f3", "upstream": "apps/p4/plugins/admin/foo.ts:10", "status": "missing"},
                ],
            )
            rendered = gen.generate(upstream, roam, pin, repo_root=main_repo)
            self.assertIn("2 inventory rows cite 1 files absent from `.upstream/current/apps/roam` at `1.12.0+01234567`", rendered)
            self.assertIn("including absent plugin directories `admin`", rendered)
            self.assertNotIn("post-", rendered)
            self.assertIn("2 rows across 1 files", rendered)

    def test_derives_upstream_from_pin_and_rejects_stale_symlink(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            main_repo = root / "main"
            roam_dir = main_repo / "apps" / "pig-roam"
            inv_dir = roam_dir / "docs" / "parity" / "inventory"
            inv_dir.mkdir(parents=True)
            (inv_dir / "base.jsonl").write_text(
                json.dumps({"id": "f1", "upstream": "apps/roam/src/a.ts:1", "status": "ported", "piglet": "cmd/pig-roam/main.go:1"}) + "\n",
                encoding="utf-8",
            )
            go_target = roam_dir / "cmd" / "pig-roam" / "main.go"
            go_target.parent.mkdir(parents=True)
            go_target.write_text("package main\n", encoding="utf-8")

            pinned_dir = main_repo / ".upstream" / "v1.12.0+01234567"
            p = pinned_dir / "apps" / "roam" / "src" / "a.ts"
            p.parent.mkdir(parents=True)
            p.write_text("export const x = 1\n", encoding="utf-8")

            stale_dir = main_repo / ".upstream" / "v1.10.0"
            (stale_dir / "apps" / "roam" / "src").mkdir(parents=True)
            (stale_dir / "apps" / "roam" / "src" / "a.ts").write_text("export const x = 1\n", encoding="utf-8")

            current_link = main_repo / ".upstream" / "current"
            current_link.symlink_to("v1.10.0")

            pin_file = main_repo / ".upstream" / "pin"
            pin_file.write_text(
                "ref=0123456789abcdef0123456789abcdef01234567\n"
                "commit=0123456789abcdef0123456789abcdef01234567\n"
                "package_version=1.12.0\n"
                "version=1.12.0+01234567\n",
                encoding="utf-8",
            )

            run_git(main_repo, "init", "-q")
            run_git(main_repo, "config", "user.name", "Fixture")
            run_git(main_repo, "config", "user.email", "fixture@example.invalid")
            run_git(main_repo, "add", "apps")
            run_git(main_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "init in-tree")

            # Passing None derives .upstream/v1.12.0+01234567 from .upstream/pin
            rendered = gen.generate(None, roam_dir, pin_file, repo_root=main_repo)
            self.assertIn("- **PiG upstream pin:** `1.12.0+01234567` (`0123456789abcdef0123456789abcdef01234567`)", rendered)
            self.assertIn("| `apps/roam/src/a.ts` | `apps/pig-roam/cmd/pig-roam/main.go` | ✅ |", rendered)

            # Passing stale .upstream/current symlink fails
            with self.assertRaises(SystemExit) as ctx:
                gen.generate(current_link, roam_dir, pin_file, repo_root=main_repo)
            self.assertIn("does not match", str(ctx.exception))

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
                json.dumps({"id": "f1", "upstream": "apps/p4/src/a.ts:1", "status": "ported", "piglet": "cmd/pig-roam/main.go:1"}) + "\n",
                encoding="utf-8",
            )
            go_target = roam_dir / "cmd" / "pig-roam" / "main.go"
            go_target.parent.mkdir(parents=True)
            go_target.write_text("package main\n", encoding="utf-8")

            p = upstream_root / "apps" / "roam" / "src" / "a.ts"
            p.parent.mkdir(parents=True)
            p.write_text("export const x = 1\n", encoding="utf-8")
            pin_file.parent.mkdir(parents=True, exist_ok=True)
            pin_file.write_text(
                "ref=23b38e60d3506a7fefc2b31db65e680f4d7a8350\n"
                "commit=23b38e60d3506a7fefc2b31db65e680f4d7a8350\n"
                "package_version=1.12.0\n"
                "version=1.12.0+23b38e60\n",
                encoding="utf-8",
            )

            run_git(main_repo, "init", "-q")
            run_git(main_repo, "config", "user.name", "Fixture")
            run_git(main_repo, "config", "user.email", "fixture@example.invalid")
            run_git(main_repo, "add", "-A")
            run_git(main_repo, "-c", "commit.gpgsign=false", "commit", "-qm", "init in-tree")

            rendered = gen.generate(upstream_root, roam_dir, pin_file, repo_root=main_repo)
            self.assertIn("# PORT_MAP_ROAM", rendered)
            self.assertIn("- **PiG Roam app path:** `apps/pig-roam/` (in-tree)", rendered)
            self.assertIn("| `apps/roam/src/a.ts` | `apps/pig-roam/cmd/pig-roam/main.go` | ✅ |", rendered)
            self.assertIn("| upstream | pig-roam | status |", rendered)


if __name__ == "__main__":
    unittest.main()
