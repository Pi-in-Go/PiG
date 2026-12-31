# SPDX-License-Identifier: MIT
import importlib.util
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent / "impact-toolchains.py"
SPEC = importlib.util.spec_from_file_location("impact_toolchains", SCRIPT)
MOD = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(MOD)


class ImpactToolchainsTests(unittest.TestCase):
    def test_unknown_package_fails_closed(self) -> None:
        req = MOD.compute_requirements(Path("."), ["does/not/exist"], "example.com/mod", [])
        self.assertEqual(req, {"rust": True, "sbcl": True, "oracle": True, "native": True, "tui-node": True})

    def test_wildcard_fails_closed(self) -> None:
        req = MOD.compute_requirements(Path("."), ["./..."], "example.com/mod", [])
        self.assertEqual(req, {"rust": True, "sbcl": True, "oracle": True, "native": True, "tui-node": True})

    def test_transitive_shared_test_helper_propagates(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            helper_dir = root / "internal" / "helper"
            helper_dir.mkdir(parents=True)
            (helper_dir / "helper.go").write_text("package helper\nconst x = \"PIG_SBCL\"\n", encoding="utf-8")

            pkg_dir = root / "pkg" / "leaf"
            pkg_dir.mkdir(parents=True)
            (pkg_dir / "leaf.go").write_text("package leaf\n", encoding="utf-8")
            (pkg_dir / "leaf_test.go").write_text("package leaf\n", encoding="utf-8")

            pkgs = [
                {
                    "ImportPath": "example.com/mod/internal/helper",
                    "Dir": str(helper_dir),
                    "GoFiles": ["helper.go"],
                    "Imports": [],
                },
                {
                    "ImportPath": "example.com/mod/pkg/leaf",
                    "Dir": str(pkg_dir),
                    "GoFiles": ["leaf.go"],
                    "TestGoFiles": ["leaf_test.go"],
                    "Imports": [],
                    "TestImports": ["example.com/mod/internal/helper"],
                },
            ]
            req = MOD.compute_requirements(root, ["./pkg/leaf"], "example.com/mod", pkgs)
            self.assertEqual(req, {"rust": False, "sbcl": True, "oracle": False, "native": False, "tui-node": False})

    def test_real_repo_spot_checks(self) -> None:
        repo = Path(__file__).resolve().parents[2]
        mod_path, pkgs = MOD.load_go_packages(repo)
        self.assertEqual(
            MOD.compute_requirements(repo, ["./automation/ci/divsplit"], mod_path, pkgs),
            {"rust": False, "sbcl": False, "oracle": False, "native": False, "tui-node": False},
        )
        for pkg in ("./coding/cli", "./test/extension-conformance"):
            self.assertEqual(MOD.compute_requirements(repo, [pkg], mod_path, pkgs), {
                "rust": True, "sbcl": True, "oracle": True, "native": True, "tui-node": False,
            })
        mixed = MOD.compute_requirements(repo, ["./chord/nextnode/tui", "./coding/cli"], mod_path, pkgs)
        self.assertTrue(mixed["tui-node"])
        self.assertTrue(mixed["oracle"])
        self.assertTrue(MOD.compute_requirements(repo, ["./chord/nextnode/tui"], mod_path, pkgs)["tui-node"])
        nat = MOD.compute_requirements(repo, ["./internal/nativeplatform"], mod_path, pkgs)
        self.assertTrue(nat["native"])
        tui = MOD.compute_requirements(repo, ["./tui"], mod_path, pkgs)
        self.assertTrue(tui["oracle"])


    def test_skip_guard_catches_missing_toolchain_skips(self) -> None:
        guard_path = Path(__file__).resolve().parent / "check-toolchain-skips.py"
        gspec = importlib.util.spec_from_file_location("check_toolchain_skips", guard_path)
        gmod = importlib.util.module_from_spec(gspec)
        assert gspec.loader is not None
        gspec.loader.exec_module(gmod)

        lines = [
            r'{"Action":"output","Package":"p","Test":"TestA","Output":"    a_test.go:10: cargo not found: exec: \"cargo\": executable file not found\n"}',
            '{"Action":"skip","Package":"p","Test":"TestA"}',
            r'{"Action":"output","Package":"p","Test":"TestB","Output":"    b_test.go:12: sbcl is required to build a Lisp cell\n"}',
            '{"Action":"skip","Package":"p","Test":"TestB"}',
            r'{"Action":"output","Package":"p","Test":"TestC","Output":"    c_test.go:15: the Pi oracle is not installed (make parity-deps)\n"}',
            '{"Action":"skip","Package":"p","Test":"TestC"}',
            r'{"Action":"output","Package":"p","Test":"TestD","Output":"    d_test.go:18: ripgrep unavailable\n"}',
            '{"Action":"skip","Package":"p","Test":"TestD"}',
            r'{"Action":"output","Package":"p","Test":"TestE","Output":"    e_test.go:20: Windows only\n"}',
            '{"Action":"skip","Package":"p","Test":"TestE"}',
        ]
        skips, _ = gmod.scan_stream(lines)
        self.assertEqual([t for _, t, _ in skips], ["TestA", "TestB", "TestC", "TestD"])

    def test_reverse_every_repo_missing_toolchain_skip_matches_guard(self) -> None:
        import re

        guard_path = Path(__file__).resolve().parent / "check-toolchain-skips.py"
        gspec = importlib.util.spec_from_file_location("check_toolchain_skips", guard_path)
        gmod = importlib.util.module_from_spec(gspec)
        assert gspec.loader is not None
        gspec.loader.exec_module(gmod)

        repo = Path(__file__).resolve().parents[2]
        skip_lit = re.compile(r't\.Skipf?\(\s*"([^"]+)"')
        missing_phrase = re.compile(
            r'(?i)(not found|not installed|unavailable|not available|is required|not on PATH|no node|no tmux|no Pi oracle)'
        )
        tool_word = re.compile(
            r'(?i)\b(cargo|rustc|rustup|sbcl|node|Pi oracle|tmux|xvfb|xclip|xsel|ripgrep|\brg\b|\bfd\b|fdfind|libxcb|python3)\b'
        )
        non_tool_skip = re.compile(r'(?i)(shell script|Windows|short mode|stripTypeScriptTypes|ICU|gitleaks|tar|sleep|go tool|/proc/self/fd)')

        checked = 0
        missed: list[str] = []
        for path in sorted(repo.rglob("*_test.go")):
            rel = path.relative_to(repo).as_posix()
            if rel.startswith(("third_party/", ".upstream/", "vendor/")):
                continue
            text = path.read_text(encoding="utf-8", errors="ignore")
            for m in skip_lit.finditer(text):
                msg = m.group(1)
                if not (tool_word.search(msg) and missing_phrase.search(msg)):
                    continue
                if non_tool_skip.search(msg):
                    continue
                checked += 1
                if not gmod.MISSING_TOOLCHAIN_RE.search(msg):
                    missed.append(f"{rel}: {msg!r}")

        self.assertGreater(checked, 20, "expected to audit >20 repo missing-toolchain t.Skip sites")
        self.assertEqual(missed, [], "check-toolchain-skips.py missed repo t.Skip literal(s)")

if __name__ == "__main__":
    unittest.main()
