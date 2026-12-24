# SPDX-License-Identifier: MIT
"""Exercise the portmap gate against a synthetic ledger and source tree."""

import contextlib
import importlib.util
import io
import json
from pathlib import Path
import tempfile
import unittest


class PortmapGateTest(unittest.TestCase):
    proven = "apps/p4/plugins/example/input.ts"
    unproven = "apps/p4/plugins/example/other.ts"
    ledger = (
        f"| `{proven}` | `internal/input.js`, `internal/input.go` | ✅ |\n"
        f"| `{unproven}` | `internal/other.js`, `internal/other.go` | ✅ |\n"
    )

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.src = self.root / "internal"
        self.src.mkdir()
        spec = importlib.util.spec_from_file_location("portmap", Path(__file__).with_name("check-portmap.py"))
        gate = self.gate = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(gate)
        gate.REPO_ROOT = str(self.root)
        gate.PORT_MAP_PATH = self.root / "PORT_MAP.md"
        gate.BASELINE_PATH = self.root / "ported-baseline.txt"
        gate.UNPROVEN_BASELINE_PATH = self.root / "portmap-unproven-baseline.txt"
        gate.INVENTORY_DIR = self.root / "inventory"
        gate.PROOF_DIR = self.root / "proof"
        gate.MIN_ROWS = 2
        gate.PROOFS = {
            self.proven: (
                ("internal/input.js", "function edit"),
                ("internal/input.go", "Apply"),
                ("internal/input_test.go", "TestApply"),
            ),
        }
        gate.PORT_MAP_PATH.write_text(self.ledger)
        gate.BASELINE_PATH.write_text("2\n")
        gate.UNPROVEN_BASELINE_PATH.write_text(self.unproven + "\n")
        (self.src / "input.js").write_text("export function edit(text) { return text.trim(); }\n")
        (self.src / "input.go").write_text('package app\nfunc Apply(s string) string { return s + "!" }\n')
        (self.src / "input_test.go").write_text(
            'package app\nimport "testing"\nfunc TestApply(t *testing.T) { if Apply("a") != "a!" { t.Fail() } }\n'
        )
        (self.src / "other.js").write_text("export const other = 42;\n")
        (self.src / "other.go").write_text("package app\nconst Unrelated = 42\n")

    def run_gate(self, *args):
        out = io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
            result = self.gate.main(list(args))
        return result, out.getvalue()

    def test_generates_only_explicit_proof(self):
        result, output = self.run_gate()
        self.assertEqual(result, 0, output)
        proof = self.gate.PROOF_DIR
        proven, gap = json.loads((proof / "portmap.json").read_text())["entries"]
        self.assertEqual(proven["status"], "PORTED")
        self.assertEqual(proven["code"], [
            {"file": "internal/input.js", "symbol": "function edit"},
            {"file": "internal/input.go", "symbol": "Apply"},
        ])
        self.assertEqual(proven["unitTests"], [{"file": "internal/input_test.go", "symbol": "TestApply"}])
        self.assertEqual(gap["status"], "GAP")
        self.assertIn("evidence", gap["why"])
        self.assertNotIn("code", gap)
        self.assertNotIn("unitTests", gap)
        statuses = [json.loads(line)["status"] for line in (proof / "STATUS.jsonl").read_text().splitlines()]
        self.assertEqual(statuses, ["ported", "partial"])

    def test_verify_only_checks_missing_test_file_without_writing(self):
        result, output = self.run_gate("--verify-only")
        self.assertEqual(result, 0, output)
        self.assertFalse(self.gate.PROOF_DIR.exists())
        (self.src / "input_test.go").rename(self.src / "different_test.go")
        result, output = self.run_gate("--verify-only")
        self.assertNotEqual(result, 0)
        self.assertIn("internal/input_test.go", output)
        self.assertIn("TestApply", output)

    def test_same_size_debt_swap_fails_both_directions(self):
        self.gate.PORT_MAP_PATH.write_text(self.ledger.replace(self.unproven, "apps/p4/new.ts"))
        result, output = self.run_gate("--verify-only")
        self.assertNotEqual(result, 0)
        self.assertIn("apps/p4/new.ts", output)
        self.assertIn(self.unproven, output)

    def test_duplicate_or_already_proven_baseline_entries_fail(self):
        for path in (self.unproven, self.proven):
            with self.subTest(path=path):
                self.gate.UNPROVEN_BASELINE_PATH.write_text(path + "\n" + self.unproven + "\n")
                result, output = self.run_gate("--verify-only")
                self.assertNotEqual(result, 0)
                self.assertIn(path, output)

    def test_proof_must_match_ledger_targets(self):
        self.gate.PORT_MAP_PATH.write_text(self.ledger.replace("`internal/input.js`, ", ""))
        result, output = self.run_gate("--verify-only")
        self.assertNotEqual(result, 0)
        self.assertIn(self.proven, output)

    def test_broken_declarations_cannot_hide_behind_similar_names_or_literals(self):
        cases = [
            ("input.go", "Apply", "package app\nconst sample = `\nfunc Apply() {}\n`\nfunc ApplyAll() {}\n"),
            ("input.js", "edit", "/*\nfunction edit() {}\n*/\nfunction editMore() {}\n"),
            ("input_test.go", "TestApply", 'package app\nimport "testing"\nfunc TestApply(b *testing.B) {}\n'),
            ("input_test.go", "TestApply", 'package app\nimport "testing"\nfunc TestApplyMore(t *testing.T) {}\n'),
        ]
        for file, symbol, changed in cases:
            path = self.src / file
            original = path.read_text()
            path.write_text(changed)
            for args in (("--verify-only",), ()):
                with self.subTest(file=file, change=changed, args=args):
                    result, output = self.run_gate(*args)
                    self.assertNotEqual(result, 0)
                    self.assertIn(symbol, output)
                    self.assertFalse(self.gate.PROOF_DIR.exists())
            path.write_text(original)


if __name__ == "__main__":
    unittest.main()
