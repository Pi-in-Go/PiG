# SPDX-License-Identifier: MIT
"""The Buffon lane's two scripts. Run: python3 -B -m unittest discover -s automation/perf/buffon"""
import argparse
import os
import pathlib
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(pathlib.Path(__file__).parent))
import prepare_arms  # noqa: E402
import summary  # noqa: E402

PIG_TIP = """name = "pig-tip"
label = "PiG 0.9.0"
version = "0.9.0+1.7.0"
notes = "old"
caveat = "old"
previous = "pig-0.4.1"
[source]
repo_env = "BUFFON_SOURCE_REPO_PIG_TIP"
commit = "aaaa"
tree = "bbbb"
build = ["go", "build", "-ldflags", "-s -w -X old=1", "-o", "{out}"]
[runtime]
node = "24.22.2"
[version_check]
contains = "1.7.0"
"""

PIG_TS_NODE = """name = "pig-ts-node"
label = "PiG, ten TypeScript extensions, Node, packed cell"
notes = "old"

[derive]
base = "pig-tip"

[extensions]
default = false
processes = 1
host = "node"

[prepare]
script = "prepare.py"
"""


def row(
    arm,
    metric="cpu_ms",
    median="100",
    ratio="",
    verdict="",
    scenario="overhead/rpc-ext10",
    api="openai-completions",
    n="12",
    floor="",
    label="PROVISIONAL",
    ci_low=None,
    ci_high=None,
):
    low = ci_low if ci_low is not None else (str(float(ratio) - 0.05) if ratio else "")
    high = ci_high if ci_high is not None else (str(float(ratio) + 0.05) if ratio else "")
    return {
        "scenario": scenario,
        "api": api,
        "metric": metric,
        "arm": arm,
        "n": n,
        "median": median,
        "ratio_to_reference": ratio,
        "ci_low": low,
        "ci_high": high,
        "floor": floor,
        "verdict": verdict,
        "label": label,
    }


def _git(repo, *args):
    env = {
        **os.environ,
        "GIT_AUTHOR_NAME": "Test",
        "GIT_AUTHOR_EMAIL": "test@example.com",
        "GIT_COMMITTER_NAME": "Test",
        "GIT_COMMITTER_EMAIL": "test@example.com",
        "GIT_AUTHOR_DATE": "2026-01-01T00:00:00Z",
        "GIT_COMMITTER_DATE": "2026-01-01T00:00:00Z",
    }
    return subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True, text=True, env=env).stdout.strip()


def _make_repo(root):
    repo = root / "repo"
    repo.mkdir()
    _git(repo, "init", "-b", "main")
    (repo / ".upstream").mkdir()
    (repo / ".upstream" / "pin").write_text("package_version=1.10.0\n")
    _git(repo, "add", ".upstream/pin")
    _git(repo, "commit", "-m", "base")
    base_sha = _git(repo, "rev-parse", "HEAD")
    _git(repo, "update-ref", "refs/remotes/origin/main", base_sha)

    (repo / "change.txt").write_text("candidate\n")
    _git(repo, "add", "change.txt")
    _git(repo, "commit", "-m", "candidate")
    cand_sha = _git(repo, "rev-parse", "HEAD")

    # Local branch `main` and a tag `main` both point at cand_sha, while origin/main points at base_sha.
    _git(repo, "tag", "main", cand_sha)
    _git(repo, "tag", "v0.9.5", base_sha)

    # Create a dangling commit not reachable from any ref.
    tree = _git(repo, "rev-parse", f"{base_sha}^{{tree}}")
    dangling_sha = _git(repo, "commit-tree", tree, "-m", "dangling")
    return repo, base_sha, cand_sha, dangling_sha


class PrepareArms(unittest.TestCase):
    def test_a_build_manifest_names_the_commit_and_keeps_nothing_of_the_old_build(self):
        text = prepare_arms.build_manifest(PIG_TIP, "pig-main", "c" * 40, "d" * 40, "1.10.0")
        for want in (f'commit = "{"c" * 40}"', f'tree = "{"d" * 40}"', 'contains = "1.10.0"', '"-ldflags", "-s -w"', 'repo_env = "BUFFON_SOURCE_REPO_PIG"', 'node = "24.22.2"'):
            self.assertIn(want, text)
        for old in ("aaaa", "bbbb", "1.7.0", "0.9.0", "old", "previous"):
            self.assertNotIn(old, text)

    def test_candidate_base_manifest_uses_simple_short_sha_labels(self):
        base_text = prepare_arms.build_manifest(PIG_TIP, "pig-reference", "a" * 40, "b" * 40, "1.10.0", comparison="candidate")
        cand_text = prepare_arms.build_manifest(PIG_TIP, "pig-candidate", "e" * 40, "f" * 40, "1.10.0", comparison="candidate")
        self.assertIn('label = "PiG reference (aaaaaaaaaa)"', base_text)
        self.assertIn('version = "aaaaaaaaaa+1.10.0"', base_text)
        self.assertIn("candidate comparison", base_text)
        self.assertNotIn("release", base_text.lower())
        self.assertIn('label = "PiG candidate (eeeeeeeeee)"', cand_text)
        self.assertIn('version = "eeeeeeeeee+1.10.0"', cand_text)

    def test_extensions_manifest_preserves_pinned_node_topology(self):
        text = prepare_arms.extensions_manifest(PIG_TS_NODE, "pig-reference-ts", "pig-reference")
        self.assertIn('name = "pig-reference-ts"', text)
        self.assertIn('base = "pig-reference"', text)
        self.assertIn('label = "PiG reference, ten TypeScript extensions"', text)
        self.assertIn("processes = 1", text)
        self.assertIn('host = "node"', text)

    def test_validate_ref_rejects_flags_expressions_and_injection(self):
        for valid in ("main", "HEAD", "v0.9.5", "perf/buffon-pig-candidate", "a" * 40, "refs/heads/main"):
            self.assertEqual(prepare_arms.validate_ref(valid), valid)
        for bad in ("", " ", "--all", "-n", "HEAD~1", "main^", "main..HEAD", "main@{0}", "main:file", "main\nfoo", "a//b", "foo.lock", "foo/", "foo."):
            with self.assertRaises(SystemExit, msg=f"expected rejection for {bad!r}"):
                prepare_arms.validate_ref(bad)

    def test_resolve_commit_prefers_origin_main_and_requires_reachable_commit(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo, base_sha, cand_sha, dangling_sha = _make_repo(pathlib.Path(tmp))
            self.assertEqual(prepare_arms.resolve_commit(repo, "main"), base_sha)
            self.assertEqual(prepare_arms.resolve_commit(repo, "refs/remotes/origin/main"), base_sha)
            self.assertEqual(prepare_arms.resolve_commit(repo, "v0.9.5"), base_sha)
            self.assertEqual(prepare_arms.resolve_commit(repo, "HEAD"), cand_sha)
            self.assertEqual(prepare_arms.resolve_commit(repo, cand_sha), cand_sha)
            with self.assertRaises(SystemExit):
                prepare_arms.resolve_commit(repo, dangling_sha)
            with self.assertRaises(SystemExit):
                prepare_arms.resolve_commit(repo, "missing-ref")

    def test_candidate_mode_rejects_same_base_and_candidate_commit(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            repo, base_sha, _, _ = _make_repo(root)
            buffon = root / "buffon"
            (buffon / "arms" / "pig-tip").mkdir(parents=True)
            (buffon / "arms" / "pig-ts-node").mkdir(parents=True)
            (buffon / "arms" / "pig-tip" / "arm.toml").write_text(PIG_TIP)
            (buffon / "arms" / "pig-ts-node" / "arm.toml").write_text(PIG_TS_NODE)
            argv = sys.argv
            try:
                sys.argv = ["prepare_arms.py", "--buffon", str(buffon), "--repo", str(repo), "--base", "main", "--candidate", base_sha]
                with self.assertRaises(SystemExit):
                    prepare_arms.main()
            finally:
                sys.argv = argv

    def test_select_builds_enforces_exclusive_pairs(self):
        ns = lambda **kw: argparse.Namespace(**{"main": None, "release": None, "base": None, "candidate": None, **kw})
        self.assertEqual(prepare_arms.select_builds(ns(main="HEAD", release="v0.9.5"))[0], "nightly")
        mode, ((base, ref), (candidate, head)) = prepare_arms.select_builds(ns(base="main", candidate="HEAD"))
        self.assertEqual((mode, ref, head), ("candidate", "main", "HEAD"))
        self.assertNotEqual(base, candidate)
        self.assertEqual(len(base.encode()), len(candidate.encode()), "arm-specific working paths change provider request sizes")
        for bad in (ns(), ns(main="HEAD"), ns(base="main"), ns(main="HEAD", release="v0.9.5", base="main", candidate="HEAD")):
            with self.assertRaises(SystemExit):
                prepare_arms.select_builds(bad)

    def test_a_changed_buffon_manifest_stops_the_lane(self):
        for broken in (PIG_TIP.replace('commit = "aaaa"\n', ""), PIG_TIP.replace('"-ldflags", ', "")):
            with self.assertRaises(SystemExit):
                prepare_arms.build_manifest(broken, "pig-main", "c" * 40, "d" * 40, "1.10.0")


class Summary(unittest.TestCase):
    def test_a_regression_is_marked_and_shown_beside_pi(self):
        text = summary.render(
            [
                row("pig-release-ts", metric="cpu_ms", median="100"),
                row("pig-main-ts", metric="cpu_ms", median="125", ratio="1.25", verdict="loss"),
                row("pi-node", metric="cpu_ms", median="80"),
            ],
            "v0.9.5",
        )
        self.assertIn("# Buffon: ten TypeScript extensions — PROVISIONAL", text)
        self.assertIn("## overhead/rpc-ext10 (openai-completions)", text)
        self.assertIn("| CPU time, whole run (ms) | 12 | 100.0 | 125.0 | 80.0 | +25.0% (+20.0% to +30.0%) | **worse** |", text)

    def test_a_difference_inside_the_noise_keeps_buffons_words_and_aa_floor(self):
        text = summary.render(
            [
                row("pig-release-ts", median="100"),
                row("pig-main-ts", median="99", ratio="0.99", floor="0.0392207", verdict="no measurable difference"),
            ],
            "v0.9.5",
        )
        self.assertIn("| CPU time, whole run (ms) | 12/12/n/a | 100.0 | 99.0 | n/a | -1.0% (-6.0% to +4.0%) | 4.0% | no measurable difference |", text)

    def test_multi_api_rows_are_grouped_separately_and_never_collapsed(self):
        text = summary.render(
            [
                row("pig-release-ts", api="openai-completions", median="100"),
                row("pig-main-ts", api="openai-completions", median="110", ratio="1.10", verdict="loss"),
                row("pig-release-ts", api="anthropic-messages", median="200"),
                row("pig-main-ts", api="anthropic-messages", median="180", ratio="0.90", verdict="win"),
            ],
            "v0.9.5",
        )
        self.assertIn("## overhead/rpc-ext10 (anthropic-messages)", text)
        self.assertIn("## overhead/rpc-ext10 (openai-completions)", text)
        self.assertIn("| 200.0 | 180.0 | n/a | -10.0% (-15.0% to -5.0%) | better |", text)
        self.assertIn("| 100.0 | 110.0 | n/a | +10.0% (+5.0% to +15.0%) | **worse** |", text)

    def test_candidate_only_mode_omits_comparator_and_reports_wall_turn_cpu_and_memory(self):
        rows = [
            row("pig-reference-ts", scenario="overhead/print-ext10", metric="wall_ms", median="420", n="12"),
            row("pig-candidate-ts", scenario="overhead/print-ext10", metric="wall_ms", median="400", ratio="0.952", verdict="win", n="12"),
            row("pig-reference-ts", scenario="overhead/rpc-ext10", metric="turn_wall_ms", median="15.5", n="12"),
            row("pig-candidate-ts", scenario="overhead/rpc-ext10", metric="turn_wall_ms", median="14.0", ratio="0.903", verdict="win", n="10"),
            row("pig-reference-ts", scenario="overhead/rpc-ext10", metric="peak_mem_mib", median="95.0", n="12"),
            row("pig-candidate-ts", scenario="overhead/rpc-ext10", metric="peak_mem_mib", median="94.5", ratio="0.995", verdict="no measurable difference", n="12"),
        ]
        text = summary.render(
            rows,
            reference_arm="pig-reference-ts",
            candidate_arm="pig-candidate-ts",
            comparator_arm=None,
            reference_label="PiG base (aaaaaaaaaa)",
            candidate_label="PiG candidate (bbbbbbbbbb)",
        )
        self.assertNotIn("| Pi |", text)
        self.assertNotIn("Pi is the version", text)
        self.assertIn("PiG candidate (bbbbbbbbbb) is compared with PiG base (aaaaaaaaaa).", text)
        self.assertIn("| Wall time, whole run (ms) | 12 | 420.0 | 400.0 | -4.8% (-9.8% to +0.2%) | better |", text)
        self.assertIn("| Wall time per turn (ms) | 12/10 | 15.5 | 14.0 | -9.7% (-14.7% to -4.7%) | better |", text)
        self.assertIn("| Peak memory (MiB) | 12 | 95.0 | 94.5 | -0.5% (-5.5% to +4.5%) | no measurable difference |", text)

    def test_missing_reference_or_ratio_never_fabricates_ratio(self):
        text = summary.render(
            [
                row("pig-candidate-ts", metric="cpu_ms", median="125", ratio="", verdict="too few rounds", n="2"),
            ],
            reference_arm="pig-reference-ts",
            candidate_arm="pig-candidate-ts",
            comparator_arm=None,
            reference_label="PiG base (aaaaaaaaaa)",
            candidate_label="PiG candidate (bbbbbbbbbb)",
        )
        self.assertIn("| CPU time, whole run (ms) | n/a/2 | n/a | 125.0 | n/a | too few rounds |", text)

        with self.assertRaises(SystemExit):
            summary.render(
                [row("pig-candidate-ts", metric="cpu_ms", median="125", ratio="1.25", verdict="loss")],
                reference_arm="pig-reference-ts",
                candidate_arm="pig-candidate-ts",
                comparator_arm=None,
            )

    def test_noisy_and_provisional_labels_are_preserved(self):
        meta = {
            "provisional": True,
            "reference": "pig-reference-ts",
            "reasons": ["run 1: shared CI runner"],
            "health": {"summary": "Noisy: calibration CV 9.1% exceeded gate 5.0%"},
        }
        text = summary.render(
            [
                row("pig-reference-ts", median="100", label="PROVISIONAL"),
                row("pig-candidate-ts", median="105", ratio="1.05", verdict="inconclusive", label="PROVISIONAL"),
            ],
            reference_arm="pig-reference-ts",
            candidate_arm="pig-candidate-ts",
            comparator_arm=None,
            report_meta=meta,
        )
        self.assertIn("— PROVISIONAL", text)
        self.assertIn("Run health: Noisy: calibration CV 9.1% exceeded gate 5.0%.", text)
        self.assertIn("Provisional reasons: run 1: shared CI runner.", text)

        quiet_text = summary.render(
            [
                row("pig-reference-ts", median="100", label="quiet-dedicated"),
                row("pig-candidate-ts", median="100", ratio="1.0", verdict="no measurable difference", label="quiet-dedicated"),
            ],
            reference_arm="pig-reference-ts",
            candidate_arm="pig-candidate-ts",
            comparator_arm=None,
            report_meta={"provisional": False, "reference": "pig-reference-ts"},
        )
        self.assertNotIn("PROVISIONAL", quiet_text)

    def test_failed_runs_and_invalid_values_are_rejected(self):
        # No candidate measurement at all
        with self.assertRaises(SystemExit):
            summary.render([row("pig-release-ts")], "v0.9.5")
        # Candidate failed one of two workloads
        with self.assertRaises(SystemExit):
            summary.render(
                [
                    row("pig-release-ts", scenario="overhead/rpc-ext10"),
                    row("pig-main-ts", scenario="overhead/rpc-ext10", median="100", ratio="1.0", verdict="no measurable difference"),
                    row("pig-release-ts", scenario="overhead/print-ext10"),
                ],
                "v0.9.5",
            )
        # Duplicate (scenario, api, metric, arm)
        with self.assertRaises(SystemExit):
            summary.render(
                [
                    row("pig-release-ts"),
                    row("pig-main-ts", median="100", ratio="1.0", verdict="no measurable difference"),
                    row("pig-main-ts", median="101", ratio="1.01", verdict="no measurable difference"),
                ],
                "v0.9.5",
            )
        # Non-finite, negative, inverted CI, incomplete CI, non-positive n
        for bad_row in (
            row("pig-main-ts", median="nan"),
            row("pig-main-ts", median="-5"),
            row("pig-main-ts", median="100", ratio="1.1", ci_low="1.2", ci_high="1.0"),
            row("pig-main-ts", median="100", ratio="1.1", ci_low="", ci_high=""),
            row("pig-main-ts", median="100", n="0"),
        ):
            with self.assertRaises(SystemExit):
                summary.render([row("pig-release-ts"), bad_row], "v0.9.5")
        # Mismatched report.json reference
        with self.assertRaises(SystemExit):
            summary.render(
                [row("pig-release-ts"), row("pig-main-ts", median="100", ratio="1.0", verdict="no measurable difference")],
                "v0.9.5",
                report_meta={"reference": "pi-node"},
            )


if __name__ == "__main__":
    unittest.main()
