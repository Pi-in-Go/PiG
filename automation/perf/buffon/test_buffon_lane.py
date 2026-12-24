# SPDX-License-Identifier: MIT
"""The Buffon lane's two scripts. Run: python3 -B -m unittest discover -s automation/perf/buffon"""
import pathlib
import sys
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
[version_check]
contains = "1.7.0"
"""


def row(arm, metric="cpu_ms", median="100", ratio="", verdict="", scenario="overhead/rpc-ext10"):
    low, high = (str(float(ratio) - 0.05), str(float(ratio) + 0.05)) if ratio else ("", "")
    return {"scenario": scenario, "metric": metric, "arm": arm, "median": median, "ratio_to_reference": ratio, "ci_low": low, "ci_high": high, "verdict": verdict}


class PrepareArms(unittest.TestCase):
    def test_a_build_manifest_names_the_commit_and_keeps_nothing_of_the_old_build(self):
        text = prepare_arms.build_manifest(PIG_TIP, "pig-main", "c" * 40, "d" * 40, "1.10.0")
        for want in (f'commit = "{"c" * 40}"', f'tree = "{"d" * 40}"', 'contains = "1.10.0"', '"-ldflags", "-s -w"', 'repo_env = "BUFFON_SOURCE_REPO_PIG"'):
            self.assertIn(want, text)
        for old in ("aaaa", "bbbb", "1.7.0", "0.9.0", "old", "previous"):
            self.assertNotIn(old, text)

    def test_a_changed_buffon_manifest_stops_the_lane(self):
        for broken in (PIG_TIP.replace('commit = "aaaa"\n', ""), PIG_TIP.replace('"-ldflags", ', "")):
            with self.assertRaises(SystemExit):
                prepare_arms.build_manifest(broken, "pig-main", "c" * 40, "d" * 40, "1.10.0")


class Summary(unittest.TestCase):
    def test_a_regression_is_marked_and_shown_beside_pi(self):
        text = summary.render([row("pig-release-ts"), row("pig-main-ts", median="125", ratio="1.25", verdict="loss"), row("pi-node", median="80")], "v0.9.5")
        self.assertIn("| CPU time, whole run (ms) | 100.0 | 125.0 | 80.0 | +25.0% (+20.0% to +30.0%) | **worse** |", text)

    def test_a_difference_inside_the_noise_keeps_buffons_words(self):
        text = summary.render([row("pig-release-ts"), row("pig-main-ts", median="99", ratio="0.99", verdict="no measurable difference")], "v0.9.5")
        self.assertIn("| 100.0 | 99.0 | n/a | -1.0% (-6.0% to +4.0%) | no measurable difference |", text)

    def test_a_run_without_main_is_an_error_not_an_empty_table(self):
        with self.assertRaises(SystemExit):
            summary.render([row("pig-release-ts")], "v0.9.5")


if __name__ == "__main__":
    unittest.main()
