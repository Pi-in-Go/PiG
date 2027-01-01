# SPDX-License-Identifier: MIT
"""Unit tests for automation/ci/ci-plan.sh, ci-tiers.txt, and light PR safety guards."""
import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
CI_PLAN = ROOT / "automation" / "ci" / "ci-plan.sh"
CI_TIERS = ROOT / "automation" / "ci" / "ci-tiers.txt"
CLASSIFY = ROOT / "automation" / "ci" / "classify-changes.sh"
TEST_GROUPED = ROOT / "automation" / "ci" / "test-grouped.sh"
WIN_STRESS = ROOT / "automation" / "ci" / "windows-concurrency-stress.sh"


def run_plan(event: str, mode: str = "", requested: str = "", table: Path | None = None) -> dict:
    cmd = ["bash", str(CI_PLAN), event, mode, requested]
    if table is not None:
        cmd.append(str(table))
    out = subprocess.check_output(cmd, cwd=ROOT, text=True)
    result: dict = {"run": {}}
    for line in out.strip().splitlines():
        key, _, value = line.partition("=")
        if key in ("full", "full-required"):
            result[key] = value == "true"
        elif key.startswith("run-"):
            result["run"][key.removeprefix("run-")] = value == "true"
        else:
            result[key] = json.loads(value)
    return result


class CIPlanTest(unittest.TestCase):
    def test_label_mode_always_sets_full_required(self):
        light = run_plan("pull_request", "label", "false")
        self.assertFalse(light["full"])
        self.assertTrue(light["full-required"])

        labeled = run_plan("pull_request", "label", "true")
        self.assertTrue(labeled["full"])
        self.assertTrue(labeled["full-required"])

        # Non-PR events always run full and do not require a PR label.
        for event in ("merge_group", "schedule", "workflow_dispatch", "push"):
            plan = run_plan(event, "label", "")
            self.assertTrue(plan["full"], event)
            self.assertFalse(plan["full-required"], event)

    def test_portmap_shards_are_queue_only_in_light_pr_plan(self):
        light = run_plan("pull_request", "label", "false")
        full = run_plan("merge_group", "", "")
        light_shards = [entry["shard"] for entry in light["linux"]]
        full_portmap = [entry["shard"] for entry in full["linux"] if entry["shard"].startswith("portmap-")]
        self.assertEqual(full_portmap, [f"portmap-{i}" for i in range(1, 13)])
        for shard in full_portmap:
            self.assertNotIn(shard, light_shards, f"{shard} must stay in queue tier, not pr")

    def test_light_pr_plan_includes_required_fast_rows(self):
        light = run_plan("pull_request", "label", "false")
        targets = {entry["shard"]: entry["target"] for entry in light["linux"]}
        self.assertEqual(targets.get("test-fast"), "ci-test-changed")
        self.assertEqual(targets.get("build"), "ci-build-pr")
        self.assertEqual(targets.get("checks"), "ci-checks-pr")
        self.assertEqual(targets.get("contracts"), "ci-contracts")
        self.assertEqual(light["windows"], [])
        self.assertEqual(light["macos"], [])

    def test_portmap_inputs_select_parity_but_only_native_edits_promote_the_platform_plan(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp)
            git_base = [
                "git",
                "-c", "user.name=t",
                "-c", "user.email=t@example.invalid",
                "-c", "commit.gpgsign=false",
                "-c", f"core.hooksPath={os.devnull}",
            ]

            def git(*args: str) -> str:
                return subprocess.check_output([*git_base, *args], cwd=repo, text=True).strip()

            def commit_file(rel: str, content: str) -> str:
                target = repo / rel
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(content, encoding="utf-8")
                git("add", "-A")
                git("commit", "-q", "-m", rel)
                return git("rev-parse", "HEAD")

            git("init", "-q")
            base = commit_file("README.md", "base\n")
            neutral = commit_file("coding/plain.go", "package coding\n")
            portmap_doc = commit_file("docs/parity/PORT_MAP.md", "| a | b |\n")
            portmap_tool = commit_file("test/parity/cmd/portmapcheck/main.go", "package main\n")
            windows = commit_file("durable/env/node/open_windows.go", "package node\n")

            def classify(frm: str, to: str) -> dict[str, str]:
                out = subprocess.check_output(["bash", str(CLASSIFY), "pull_request", frm, to], cwd=repo, text=True)
                return dict(line.split("=", 1) for line in out.strip().splitlines())

            self.assertEqual(classify(base, neutral)["os-specific"], "false")
            for start, end in ((neutral, portmap_doc), (portmap_doc, portmap_tool)):
                flags = classify(start, end)
                self.assertEqual(flags["portmap"], "true")
                self.assertEqual(flags["os-specific"], "false")
            for start in (neutral, portmap_tool):
                native = classify(start, windows)
                self.assertEqual(native["os-specific"], "true")
                self.assertTrue(run_plan("pull_request", "label", native["os-specific"])["full"])

    def test_pig_roam_only_changes_skip_core_product_and_go_plan(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp)
            git_base = [
                "git",
                "-c", "user.name=t",
                "-c", "user.email=t@example.invalid",
                "-c", "commit.gpgsign=false",
                "-c", f"core.hooksPath={os.devnull}",
            ]

            def git(*args: str) -> str:
                return subprocess.check_output([*git_base, *args], cwd=repo, text=True).strip()

            def commit_file(rel: str, content: str) -> str:
                target = repo / rel
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(content, encoding="utf-8")
                git("add", "-A")
                git("commit", "-q", "-m", rel)
                return git("rev-parse", "HEAD")

            git("init", "-q")
            base = commit_file("README.md", "base\n")
            roam_go = commit_file("apps/pig-roam/internal/x.go", "package x\n")
            roam_wf = commit_file(".github/workflows/pig-roam-ci.yml", "name: PiG Roam CI\n")

            for to_sha in (roam_go, roam_wf):
                out = subprocess.check_output(["bash", str(CLASSIFY), "pull_request", base, to_sha], cwd=repo, text=True)
                cls = dict(line.split("=", 1) for line in out.strip().splitlines())
                self.assertEqual(cls["product"], "false")
                self.assertEqual(cls["go-changed"], "false")
                self.assertEqual(cls["portmap"], "false")
                self.assertEqual(cls["os-specific"], "false")

    def test_test_grouped_declares_tree_wide_guard_packages(self):
        text = TEST_GROUPED.read_text(encoding="utf-8")
        for pkg in ("./internal/testenv", "./test/ci-images", "./test/docs-drift"):
            self.assertIn(pkg, text, f"test-grouped.sh must include guard package {pkg}")
        self.assertIn("GUARD_PKGS", text)

    def test_windows_concurrency_stress_dry_run(self):
        out = subprocess.check_output(["bash", str(WIN_STRESS), "--dry-run"], cwd=ROOT, text=True)
        for pkg in (
            "./internal/atomicfile",
            "./internal/pilock",
            "./ai",
            "./internal/childwait",
            "./internal/chord/winpipe",
            "./coding/extension/host/subprocess",
            "./coding/cli",
        ):
            self.assertIn(pkg, out)


    def test_portmap_path_gating_fails_closed(self):
        env_false = {**os.environ, "PORTMAP_REQUESTED": "false"}
        out = subprocess.check_output(
            ["bash", str(CI_PLAN), "pull_request", "", ""],
            cwd=ROOT,
            env=env_false,
            text=True,
        )
        linux = json.loads(dict(line.split("=", 1) for line in out.strip().splitlines())["linux"])
        self.assertEqual([e["shard"] for e in linux if e["shard"].startswith("portmap-")], [])

        for event in ("merge_group", "schedule", "workflow_dispatch", "push"):
            out = subprocess.check_output(
                ["bash", str(CI_PLAN), event, "", ""],
                cwd=ROOT,
                env=env_false,
                text=True,
            )
            linux = json.loads(dict(line.split("=", 1) for line in out.strip().splitlines())["linux"])
            self.assertEqual(
                [e["shard"] for e in linux if e["shard"].startswith("portmap-")],
                [f"portmap-{i}" for i in range(1, 13)],
                event,
            )

        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp)
            git_base = [
                "git",
                "-c", "user.name=t",
                "-c", "user.email=t@example.invalid",
                "-c", "commit.gpgsign=false",
                "-c", f"core.hooksPath={os.devnull}",
            ]

            def git(*args: str) -> str:
                return subprocess.check_output([*git_base, *args], cwd=repo, text=True).strip()

            def commit_file(rel: str, content: str) -> str:
                target = repo / rel
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(content, encoding="utf-8")
                git("add", "-A")
                git("commit", "-q", "-m", rel)
                return git("rev-parse", "HEAD")

            git("init", "-q")
            base = commit_file("README.md", "base\n")
            ordinary = commit_file(
                "coding/plain.go",
                "package coding\nfunc TestKeep() {}\n",
            )
            sdk_rs = commit_file("extensions/sdk-rs/src/lib.rs", "pub fn ok() {}\n")
            unknown = commit_file("brand_new_surface/file.txt", "hello\n")
            marker = commit_file("coding/plain_test.go", "package coding\n// pi: packages/ai/src/x.ts\n")

            # Remove func TestKeep from coding/plain.go -> must set portmap=true
            removed_test = commit_file("coding/plain.go", "package coding\n")

            # Remove unnamed func Example() while keeping file -> must set portmap=true
            added_ex = commit_file("coding/example_test.go", "package coding\nfunc Example() {}\n")
            removed_ex = commit_file("coding/example_test.go", "package coding\n")

            # Delete coding/plain.go -> must set portmap=true
            (repo / "coding/plain.go").unlink()
            git("add", "-A")
            git("commit", "-q", "-m", "delete coding/plain.go")
            deleted_go = git("rev-parse", "HEAD")

            # Delete extensions/sdk-rs/src/lib.rs -> must set portmap=true
            (repo / "extensions/sdk-rs/src/lib.rs").unlink()
            git("add", "-A")
            git("commit", "-q", "-m", "delete sdk-rs")
            deleted_rs = git("rev-parse", "HEAD")

            def classify(frm: str, to: str) -> dict[str, str]:
                out = subprocess.check_output(["bash", str(CLASSIFY), "pull_request", frm, to], cwd=repo, text=True)
                return dict(line.split("=", 1) for line in out.strip().splitlines())

            self.assertEqual(classify(base, ordinary)["portmap"], "false")
            self.assertEqual(classify(ordinary, sdk_rs)["portmap"], "false")
            self.assertEqual(classify(sdk_rs, unknown)["portmap"], "true")
            self.assertEqual(classify(unknown, marker)["portmap"], "true")
            self.assertEqual(classify(marker, removed_test)["portmap"], "true")
            self.assertEqual(classify(added_ex, removed_ex)["portmap"], "true")
            self.assertEqual(classify(removed_ex, deleted_go)["portmap"], "true")
            self.assertEqual(classify(deleted_go, deleted_rs)["portmap"], "true")



    def test_pr_omits_portmap_1_to_12_and_path_gates_conformance_and_durable(self):
        # Even on a non-release pull_request full run (ci:full), portmap-1..12 are omitted
        # (PRs run fast static portmapcheck in bookkeeping + gremlins --diff); release/**
        # (PR_SWEEP_FULL=true) and non-PR events keep portmap-1..12 unconditionally.
        env_base = os.environ.copy()

        def run_with_env(extra: dict[str, str], *args: str) -> dict:
            env = {**env_base, **extra}
            out = subprocess.check_output(["bash", str(CI_PLAN), *args], cwd=ROOT, env=env, text=True)
            res: dict = {"run": {}}
            for line in out.strip().splitlines():
                k, _, v = line.partition("=")
                if k in ("full", "full-required"):
                    res[k] = v == "true"
                elif k.startswith("run-"):
                    res["run"][k.removeprefix("run-")] = v == "true"
                else:
                    res[k] = json.loads(v)
            return res

        pr_full = run_with_env(
            {"PORTMAP_REQUESTED": "true", "CONFORMANCE_REQUESTED": "false", "DURABLE_REQUESTED": "false"},
            "pull_request",
            "label",
            "true",
        )
        self.assertTrue(pr_full["full"])
        pr_shards = [e["shard"] for e in pr_full["linux"]]
        self.assertFalse(any(sh.startswith("portmap-") for sh in pr_shards), pr_shards)
        self.assertFalse(any(sh.startswith("test-conformance-") for sh in pr_shards), pr_shards)
        self.assertFalse(pr_full["run"]["durable-cf-host"])
        self.assertFalse(pr_full["run"]["durable-contract"])

        pr_touched = run_with_env(
            {"CONFORMANCE_REQUESTED": "true", "DURABLE_REQUESTED": "true"},
            "pull_request",
            "label",
            "true",
        )
        touched_shards = [e["shard"] for e in pr_touched["linux"]]
        self.assertFalse(any(sh.startswith("portmap-") for sh in touched_shards))
        self.assertEqual(
            [sh for sh in touched_shards if sh.startswith("test-conformance-")],
            ["test-conformance-1", "test-conformance-2", "test-conformance-3", "test-conformance-4"],
        )
        self.assertTrue(pr_touched["run"]["durable-cf-host"])
        self.assertTrue(pr_touched["run"]["durable-contract"])

        release_pr = run_with_env(
            {"PR_SWEEP_FULL": "true", "CONFORMANCE_REQUESTED": "false", "DURABLE_REQUESTED": "false"},
            "pull_request",
            "label",
            "true",
        )
        rel_shards = [e["shard"] for e in release_pr["linux"]]
        self.assertEqual(len([sh for sh in rel_shards if sh.startswith("portmap-")]), 12)
        self.assertEqual(len([sh for sh in rel_shards if sh.startswith("test-conformance-")]), 4)
        self.assertTrue(release_pr["run"]["durable-cf-host"])
        self.assertTrue(release_pr["run"]["durable-contract"])

        for ev in ("merge_group", "schedule", "workflow_dispatch"):
            ev_plan = run_with_env({"CONFORMANCE_REQUESTED": "false", "DURABLE_REQUESTED": "false"}, ev, "", "")
            ev_shards = [e["shard"] for e in ev_plan["linux"]]
            self.assertEqual(len([sh for sh in ev_shards if sh.startswith("portmap-")]), 12, ev)
            self.assertEqual(len([sh for sh in ev_shards if sh.startswith("test-conformance-")]), 4, ev)
            self.assertTrue(ev_plan["run"]["durable-cf-host"], ev)
            self.assertTrue(ev_plan["run"]["durable-contract"], ev)


if __name__ == "__main__":
    unittest.main()
