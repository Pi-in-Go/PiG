# SPDX-License-Identifier: MIT
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().parent / "fetch-diff-range.sh"


class FetchDiffRangeTests(unittest.TestCase):
    def test_missing_sha_fails_closed(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            res = subprocess.run(
                ["bash", str(SCRIPT), "pull_request", "", "deadbeef"],
                cwd=td,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(res.returncode, 0)
            self.assertIn("missing base", res.stderr)

    def test_unreachable_base_fails_closed_after_unshallow(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = Path(td)
            origin = root / "origin"
            work = root / "work"
            origin.mkdir()
            subprocess.run(["git", "init", "-q", "-b", "main"], cwd=origin, check=True)
            subprocess.run(["git", "config", "user.email", "t@example.com"], cwd=origin, check=True)
            subprocess.run(["git", "config", "user.name", "t"], cwd=origin, check=True)
            (origin / "a.txt").write_text("a\n", encoding="utf-8")
            subprocess.run(["git", "add", "a.txt"], cwd=origin, check=True)
            subprocess.run(["git", "commit", "-q", "-m", "init"], cwd=origin, check=True)
            head = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=origin, text=True).strip()

            subprocess.run(["git", "clone", "-q", "--depth=1", f"file://{origin}", str(work)], check=True)
            bogus_base = "0123456789abcdef0123456789abcdef01234567"
            res = subprocess.run(
                ["bash", str(SCRIPT), "pull_request", bogus_base, head],
                cwd=work,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(res.returncode, 0)


if __name__ == "__main__":
    unittest.main()
