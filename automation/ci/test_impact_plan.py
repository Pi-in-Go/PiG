#!/usr/bin/env python3
# SPDX-License-Identifier: MIT
import importlib.util
import json
from pathlib import Path
import re
import unittest
from unittest import mock

SPEC = importlib.util.spec_from_file_location("impact_plan", Path(__file__).with_name("impact-plan.py"))
impact_plan = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(impact_plan)


class ImpactPlanTest(unittest.TestCase):
    def test_small_linux_only_pr_skips_windows_macos_and_unrelated_subsystems(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/ai-tweak",
            changed_files=["ai/models.go"],
            affected_packages=["github.com/Pi-in-Go/PiG/ai", "github.com/Pi-in-Go/PiG/coding"],
        )
        self.assertFalse(plan["full"])
        self.assertEqual(len(plan["linux_shards"]), 1)
        self.assertEqual(plan["windows_pkgs"], [])
        self.assertEqual(plan["macos_pkgs"], [])
        self.assertTrue(plan["portmap_changed"])
        self.assertFalse(plan["run_durable"])
        self.assertFalse(plan["run_chord"])
        self.assertFalse(plan["run_node_runtime"])
        self.assertFalse(plan["run_android"])
        self.assertFalse(plan["run_toolchains"])

    def test_windows_file_triggers_only_windows_os_target(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="fix/win-spawn",
            changed_files=["internal/crossspawn/windows_plan.go"],
            affected_packages=["github.com/Pi-in-Go/PiG/internal/crossspawn"],
        )
        self.assertFalse(plan["full"])
        self.assertEqual(plan["windows_pkgs"], ["github.com/Pi-in-Go/PiG/internal/crossspawn"])
        self.assertEqual(plan["macos_pkgs"], [])

    def test_darwin_file_triggers_only_macos_os_target(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="fix/mac-clip",
            changed_files=["internal/nativeplatform/clipboard_darwin.go"],
            affected_packages=["github.com/Pi-in-Go/PiG/internal/nativeplatform"],
        )
        self.assertFalse(plan["full"])
        self.assertEqual(plan["macos_pkgs"], ["github.com/Pi-in-Go/PiG/internal/nativeplatform"])
        self.assertEqual(plan["windows_pkgs"], [])

    def test_windows_file_in_shared_package_triggers_only_windows_os_target(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="fix/win-clip",
            changed_files=["internal/nativeplatform/clipboard_windows.go"],
            affected_packages=["github.com/Pi-in-Go/PiG/internal/nativeplatform"],
        )
        self.assertFalse(plan["full"])
        self.assertEqual(plan["windows_pkgs"], ["github.com/Pi-in-Go/PiG/internal/nativeplatform"])
        self.assertEqual(plan["macos_pkgs"], [])

    def test_neutral_file_in_shared_os_package_triggers_both_os_targets(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="fix/shared-clip",
            changed_files=["internal/nativeplatform/common.go"],
            affected_packages=["github.com/Pi-in-Go/PiG/internal/nativeplatform"],
        )
        self.assertFalse(plan["full"])
        self.assertEqual(plan["windows_pkgs"], ["github.com/Pi-in-Go/PiG/internal/nativeplatform"])
        self.assertEqual(plan["macos_pkgs"], ["github.com/Pi-in-Go/PiG/internal/nativeplatform"])

    def test_native_impact_partitions_target_packages_not_linux_packages(self):
        mod = "github.com/Pi-in-Go/PiG/"
        host = mod + "coding/extension/host/subprocess"
        common = [mod + f"pkg{i:02d}" for i in range(63)]
        runtimecell = mod + "coding/extension/host/runtimecell"
        native = {os: common + [host, runtimecell, mod + "env", mod + os] for os in ("windows", "darwin")}
        plan = impact_plan.compute_plan(
            event="pull_request", branch="topic", draft=True,
            changed_files=["internal/nativeplatform/shared.go"],
            affected_packages=common + [mod + "bench/sessionscale/cmd/pigprobe"],
            native_packages=native.__getitem__,
        )
        output = dict(line.split("=", 1) for line in impact_plan.format_github_output(plan).splitlines())
        for target, key in (("windows", "windows-impact"), ("darwin", "macos-impact")):
            rows = json.loads(output[key])
            self.assertCountEqual([p for row in rows for p in row["packages"].split()], native[target])
            self.assertEqual(len({row["shard"] for row in rows}), len(rows))
            self.assertTrue(all(len(row["packages"].split()) <= 30 for row in rows))
            host_row, = [row for row in rows if row["packages"] == host]
            self.assertGreater(host_row["shards"], 1)
            for row in rows:
                needed = {host: "subprocess", runtimecell: "runtimecell", mod + "env": "env-oracle"}
                self.assertCountEqual(row["cargo"].split(), [needed[p] for p in row["packages"].split() if p in needed])

    def test_auto_shards_when_exceeding_30_packages(self):
        pkgs = [f"github.com/Pi-in-Go/PiG/pkg{i:02d}" for i in range(65)]
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/wide",
            changed_files=["agent/loop.go"],
            affected_packages=pkgs,
        )
        self.assertEqual([len(s) for s in plan["linux_shards"]], [30, 30, 5])

    def test_sharded_rows_run_every_shard_once(self):
        ci = Path(__file__).parent
        source = (ci.parent / "make/ci.mk").read_text() + (ci / "test-grouped.sh").read_text()
        mod = "github.com/Pi-in-Go/PiG/"
        pkgs = [mod + p for p in ("coding/cli", "test/extension-conformance", "test/extension-conformance/sdkscenarios")]
        plan = impact_plan.compute_plan(event="pull_request", branch="x", changed_files=["cmd/pig/main.go"], affected_packages=pkgs)
        self.assertFalse(plan["full"])
        self.assertEqual(plan["windows_pkgs"] + plan["macos_pkgs"], pkgs[2:] * 2)
        plain, *rows = json.loads(re.search("linux-impact=(.*)", impact_plan.format_github_output(plan))[1])
        self.assertEqual(plain["packages"], pkgs[2])
        ran = {}
        for row in rows:
            name = row["target"].removeprefix("ci-")
            first, last = re.search(rf"^{name}:.*\n\t.* (\d+) (\d+)$", source, re.M).groups()
            ran.setdefault(row["packages"], []).extend(range(int(first), int(last) + 1))
        for pkg, count in zip(pkgs, ("CLI_SHARDS=", "  ./test/extension-conformance:")):
            total = int(re.search(f"^{count}(\\d+)", source, re.M)[1])
            self.assertEqual(ran.pop(pkg), list(range(1, total + 1)))
        # Without its rows a package would go back to one process.
        with mock.patch.object(Path, "read_text", return_value=""):
            self.assertRaises(ValueError, impact_plan.sharded_rows, pkgs)

    def test_full_fallback_triggers(self):
        for kwargs in [
            {"event": "merge_group", "branch": "main", "changed_files": ["ai/models.go"], "affected_packages": ["ai"]},
            {"event": "schedule", "branch": "main", "changed_files": ["ai/models.go"], "affected_packages": ["ai"]},
            {"event": "workflow_dispatch", "branch": "main", "changed_files": ["ai/models.go"], "affected_packages": ["ai"]},
            {"event": "pull_request", "branch": "release/0.9.5", "changed_files": ["ai/models.go"], "affected_packages": ["ai"]},
            {"event": "pull_request", "branch": "feat/x", "changed_files": ["ai/models.go"], "affected_packages": ["ai"], "full_label": True},
            {"event": "pull_request", "branch": "feat/x", "changed_files": ["go.mod"], "affected_packages": ["ai"]},
            {"event": "pull_request", "branch": "feat/x", "changed_files": ["ai/models.go"], "affected_packages": ["ai"], "module_wide": True},
        ]:
            plan = impact_plan.compute_plan(**kwargs)
            self.assertTrue(plan["full"], f"expected full=True for {kwargs}")

    def test_github_output_formatting(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/durable",
            changed_files=["durable/harness/view.go"],
            affected_packages=["github.com/Pi-in-Go/PiG/durable/harness"],
        )
        out = impact_plan.format_github_output(plan, "build/portmap-pkgs.txt")
        kv = dict(line.split("=", 1) for line in out.strip().splitlines())
        self.assertEqual(kv["full"], "false")
        self.assertEqual(kv["run-durable"], "true")
        self.assertEqual(kv["run-chord"], "false")
        self.assertEqual(kv["portmap-changed"], "true")
        self.assertEqual(kv["windows-impact"], "[]")
        self.assertEqual(len(json.loads(kv["linux-impact"])), 1)
    def test_draft_pr_stays_on_light_impact_plan(self):
        # T3: Draft pull requests never launch the full matrix even with ci:full,
        # module-wide, release branch, or global trigger files.
        for kwargs in [
            {"event": "pull_request", "branch": "feat/x", "changed_files": ["ai/models.go"], "affected_packages": ["ai"], "full_label": True, "draft": True},
            {"event": "pull_request", "branch": "feat/x", "changed_files": ["go.mod"], "affected_packages": ["ai"], "draft": True},
            {"event": "pull_request", "branch": "feat/x", "changed_files": ["ai/models.go"], "affected_packages": ["ai"], "module_wide": True, "draft": True},
            {"event": "pull_request", "branch": "release/0.9.5", "changed_files": ["ai/models.go"], "affected_packages": ["ai"], "draft": True},
        ]:
            plan = impact_plan.compute_plan(**kwargs)
            self.assertFalse(plan["full"], f"expected full=False for draft PR {kwargs}")
            self.assertEqual(plan["full_reason"], "")

        # Non-PR events ignore draft and still run full.
        for ev in ("merge_group", "push", "schedule", "workflow_dispatch"):
            plan = impact_plan.compute_plan(
                event=ev,
                branch="main",
                changed_files=["ai/models.go"],
                affected_packages=["ai"],
                draft=True,
            )
            self.assertTrue(plan["full"], f"expected full=True for {ev} even with draft=True")

        # Non-draft PR with ci:full still runs full.
        ready_plan = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/x",
            changed_files=["ai/models.go"],
            affected_packages=["ai"],
            full_label=True,
            draft=False,
        )
        self.assertTrue(ready_plan["full"])

    def test_full_reasons_are_recorded(self):
        cases = [
            ({"event": "schedule", "branch": "main", "changed_files": ["ai/models.go"], "affected_packages": ["ai"]}, "event=schedule"),
            ({"event": "workflow_dispatch", "branch": "main", "changed_files": ["ai/models.go"], "affected_packages": ["ai"]}, "event=workflow_dispatch"),
            ({"event": "pull_request", "branch": "release/0.9.5", "changed_files": ["ai/models.go"], "affected_packages": ["ai"]}, "branch=release/0.9.5"),
            ({"event": "pull_request", "branch": "feat/x", "changed_files": ["ai/models.go"], "affected_packages": ["ai"], "full_label": True}, "full-requested"),
            ({"event": "pull_request", "branch": "feat/x", "changed_files": ["go.mod"], "affected_packages": ["ai"]}, "global file=go.mod"),
            ({"event": "pull_request", "branch": "feat/x", "changed_files": ["ai/models.go"], "affected_packages": ["ai"], "module_wide": True}, "module-wide change"),
        ]
        for kwargs, want_substr in cases:
            plan = impact_plan.compute_plan(**kwargs)
            self.assertTrue(plan["full"])
            self.assertIn(want_substr, plan["full_reason"])


    def test_full_requested_flag_forces_impact_full(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/full",
            changed_files=["ai/models.go"],
            affected_packages=["ai"],
            full_label=True,
        )
        self.assertTrue(plan["full"])
        self.assertIn("full-requested", plan["full_reason"])
        out = impact_plan.format_github_output(plan)
        kv = dict(line.split("=", 1) for line in out.strip().splitlines())
        self.assertEqual(kv["full"], "true")

    def test_portmap_honors_classify_flag_and_shards_above_15(self):
        # Non-portmap Go PR (classify-changes portmap=false): skips portmap-impact
        p_skip = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/ci-only",
            changed_files=["automation/ci/foo.go"],
            affected_packages=["github.com/Pi-in-Go/PiG/automation/ci"],
            portmap_requested=False,
        )
        self.assertFalse(p_skip["portmap_changed"])
        self.assertEqual(p_skip["portmap_shards"], [])

        # Fail-closed default (portmap_requested=True) with 35 packages shards into [15, 15, 5]
        pkgs = [f"github.com/Pi-in-Go/PiG/pkg{i:02d}" for i in range(35)]
        p_shard = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/wide",
            changed_files=["ai/models.go"],
            affected_packages=pkgs,
        )
        self.assertTrue(p_shard["portmap_changed"])
        self.assertEqual([len(s) for s in p_shard["portmap_shards"]], [15, 15, 5])
        # PORT_MAP.md edited with 0 affected Go packages emits 1 shard with empty packages and diff_portmap=True
        p_doc = impact_plan.compute_plan(
            event="pull_request",
            branch="docs/portmap",
            changed_files=["docs/parity/PORT_MAP.md"],
            affected_packages=[],
            portmap_requested=True,
        )
        self.assertTrue(p_doc["portmap_changed"])
        out_doc = dict(line.split("=", 1) for line in impact_plan.format_github_output(p_doc).strip().splitlines())
        shards_doc = json.loads(out_doc["portmap-impact"])
        self.assertEqual(shards_doc, [{"shard": "portmap-impact-1", "packages": "", "diff_portmap": True}])

        # Multi-shard portmap-impact sets diff_portmap=True only on shard 1
        out_multi = dict(line.split("=", 1) for line in impact_plan.format_github_output(p_shard).strip().splitlines())
        shards_multi = json.loads(out_multi["portmap-impact"])
        self.assertEqual([s["diff_portmap"] for s in shards_multi], [True, False, False])




    def test_conformance_and_durable_path_gating(self):
        plain = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/plain",
            changed_files=["tui/style.go"],
            affected_packages=["tui"],
        )
        self.assertFalse(plain["run_conformance"])
        self.assertFalse(plain["run_durable"])

        ext = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/ext",
            changed_files=["coding/extension/host.go"],
            affected_packages=["coding/extension"],
        )
        self.assertTrue(ext["run_conformance"])
        self.assertFalse(ext["run_durable"])

        pin = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/pin",
            changed_files=[".upstream/pin"],
            affected_packages=[],
        )
        self.assertFalse(pin["run_conformance"])
        self.assertTrue(pin["run_durable"])

    def test_automation_images_does_not_trigger_full_matrix(self):
        plan = impact_plan.compute_plan(
            event="pull_request",
            branch="chore/image-bump",
            changed_files=["automation/images/ci-go/Dockerfile"],
            affected_packages=[],
            portmap_requested=False,
        )
        self.assertFalse(plan["full"])
        self.assertEqual(plan["full_reason"], "")

    def test_extensions_markdown_does_not_trigger_conformance(self):
        md_only = impact_plan.compute_plan(
            event="pull_request",
            branch="docs/ext-readme",
            changed_files=["extensions/README.md", "extensions/sdk-ts/README.md"],
            affected_packages=[],
            portmap_requested=False,
        )
        self.assertFalse(md_only["run_conformance"])

        code_edit = impact_plan.compute_plan(
            event="pull_request",
            branch="feat/ext-ts",
            changed_files=["extensions/sdk-ts/index.ts"],
            affected_packages=[],
        )
        self.assertTrue(code_edit["run_conformance"])


if __name__ == "__main__":
    unittest.main()
