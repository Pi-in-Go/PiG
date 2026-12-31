# SPDX-License-Identifier: MIT
"""Unit tests for the shared MyGo toolchain pin and release build entrypoint."""

import importlib.util
from pathlib import Path
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest import mock


RELEASE_DIR = Path(__file__).resolve().parent
ROAM_ROOT = RELEASE_DIR.parents[1]
DESKTOP_DIR = ROAM_ROOT / "cmd/pig-roam-desktop"
DESKTOP_GO_MOD = DESKTOP_DIR / "go.mod"
NOTICES_PATH = ROAM_ROOT / "THIRD_PARTY_NOTICES.md"

if str(RELEASE_DIR) not in sys.path:
    sys.path.insert(0, str(RELEASE_DIR))

import mygo_pin  # noqa: E402


def _load_release_build():
    spec = importlib.util.spec_from_file_location(
        "pig_roam_release_build", RELEASE_DIR / "build.py"
    )
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class MygoPinTest(unittest.TestCase):
    def _write_go_mod(self, content: str) -> Path:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        path = Path(tmp.name) / "go.mod"
        path.write_text(content, encoding="utf-8")
        return path

    def test_resolves_repo_desktop_go_mod(self):
        version = mygo_pin.read_mygo_version(DESKTOP_GO_MOD)
        self.assertEqual(version, "v1.0.0-beta.17")
        self.assertEqual(
            mygo_pin.resolve_mygo_cli(DESKTOP_GO_MOD),
            "github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.17",
        )

    def test_third_party_notices_matches_desktop_go_mod(self):
        version = mygo_pin.read_mygo_version(DESKTOP_GO_MOD)
        notices = NOTICES_PATH.read_text(encoding="utf-8")
        self.assertIn(f"https://github.com/egoist/mygo/tree/{version}", notices)
        self.assertNotIn("https://github.com/egoist/mygo/tree/v1.0.0-beta.13", notices)

    def test_single_line_and_block_requires(self):
        cases = [
            (
                "single-line",
                "module example.com/app\nrequire github.com/egoist/mygo v1.2.3-rc.1\n",
                "v1.2.3-rc.1",
            ),
            (
                "block-with-comments-and-other-directives",
                (
                    "module example.com/app\n"
                    "require (\n"
                    "\t// github.com/egoist/mygo v0.0.1\n"
                    "\tgithub.com/Pi-in-Go/PiG/apps/pig-roam v0.0.0\n"
                    '\t"github.com/egoist/mygo" "v1.0.0-beta.17" // direct pin\n'
                    ")\n"
                    "exclude (\n"
                    "\tgithub.com/egoist/mygo v1.0.0-beta.13\n"
                    ")\n"
                    "replace github.com/Pi-in-Go/PiG/apps/pig-roam => ../..\n"
                ),
                "v1.0.0-beta.17",
            ),
        ]
        for label, content, expected in cases:
            with self.subTest(label=label):
                path = self._write_go_mod(content)
                self.assertEqual(mygo_pin.read_mygo_version(path), expected)

    def test_missing_go_mod_fails(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        missing = Path(tmp.name) / "go.mod"
        with self.assertRaises(SystemExit) as ctx:
            mygo_pin.resolve_mygo_cli(missing)
        self.assertIn("Could not read desktop go.mod", str(ctx.exception))

    def test_missing_require_fails(self):
        cases = [
            ("empty", "module example.com/app\ngo 1.27.3\n"),
            (
                "commented-out",
                "module example.com/app\nrequire (\n\t// github.com/egoist/mygo v1.0.0-beta.17\n)\n",
            ),
            (
                "different-module-prefix",
                "module example.com/app\nrequire github.com/egoist/mygo-fork v1.0.0-beta.17\n",
            ),
        ]
        for label, content in cases:
            with self.subTest(label=label):
                path = self._write_go_mod(content)
                with self.assertRaises(SystemExit) as ctx:
                    mygo_pin.read_mygo_version(path)
                self.assertIn("Missing require", str(ctx.exception))

    def test_indirect_require_fails(self):
        path = self._write_go_mod(
            "module example.com/app\nrequire (\n\tgithub.com/egoist/mygo v1.0.0-beta.17 // indirect\n)\n"
        )
        with self.assertRaises(SystemExit) as ctx:
            mygo_pin.read_mygo_version(path)
        self.assertIn("indirect", str(ctx.exception))

    def test_duplicate_require_fails(self):
        path = self._write_go_mod(
            "module example.com/app\n"
            "require github.com/egoist/mygo v1.0.0-beta.13\n"
            "require github.com/egoist/mygo v1.0.0-beta.17\n"
        )
        with self.assertRaises(SystemExit) as ctx:
            mygo_pin.read_mygo_version(path)
        self.assertIn("single require", str(ctx.exception))

    def test_replace_directive_fails(self):
        cases = [
            (
                "single-line",
                "module example.com/app\n"
                "require github.com/egoist/mygo v1.0.0-beta.17\n"
                "replace github.com/egoist/mygo => ../mygo\n",
            ),
            (
                "tab-delimited",
                "module example.com/app\n"
                "require github.com/egoist/mygo v1.0.0-beta.17\n"
                "replace\tgithub.com/egoist/mygo => ../mygo\n",
            ),
            (
                "compact-arrow",
                "module example.com/app\n"
                "require github.com/egoist/mygo v1.0.0-beta.17\n"
                "replace github.com/egoist/mygo=>../mygo\n",
            ),
            (
                "block",
                "module example.com/app\n"
                "require github.com/egoist/mygo v1.0.0-beta.17\n"
                "replace (\n\tgithub.com/egoist/mygo v1.0.0-beta.17 => ../mygo\n)\n",
            ),
        ]
        for label, content in cases:
            with self.subTest(label=label):
                path = self._write_go_mod(content)
                with self.assertRaises(SystemExit) as ctx:
                    mygo_pin.read_mygo_version(path)
                self.assertIn("replace", str(ctx.exception))

    def test_unexpected_version_pins_fail(self):
        cases = [
            ("latest", "require github.com/egoist/mygo latest\n"),
            ("branch", "require github.com/egoist/mygo main\n"),
            ("placeholder", "require github.com/egoist/mygo v0.0.0\n"),
            ("missing-v-prefix", "require github.com/egoist/mygo 1.0.0-beta.17\n"),
            ("missing-version", "require github.com/egoist/mygo\n"),
            ("extra-token", "require github.com/egoist/mygo v1.0.0-beta.17 extra\n"),
            ("unclosed-block", "require (\n\tgithub.com/egoist/mygo v1.0.0-beta.17\n"),
        ]
        for label, directive in cases:
            with self.subTest(label=label):
                path = self._write_go_mod("module example.com/app\n" + directive)
                with self.assertRaises(SystemExit):
                    mygo_pin.read_mygo_version(path)


class ReleaseBuildEntrypointTest(unittest.TestCase):
    def setUp(self):
        self.build = _load_release_build()

    def test_package_invokes_shared_pin_for_repo_desktop(self):
        run_mock = mock.Mock()
        with mock.patch.object(self.build, "DESKTOP", DESKTOP_DIR), mock.patch.object(
            self.build, "subprocess", SimpleNamespace(run=run_mock)
        ), mock.patch.dict(
            self.build.os.environ, {"GOOS": "linux", "GOARCH": "amd64"}, clear=False
        ):
            built = self.build.package(
                "linux", "amd64", "0.3.0", "-X s.Version=0.3.0", "/tmp/out"
            )

        self.assertEqual(built, Path("/tmp/out/linux-amd64"))
        run_mock.assert_called_once()
        cmd = run_mock.call_args.args[0]
        self.assertEqual(
            cmd,
            [
                "go",
                "run",
                "github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.17",
                "build",
                "-platform",
                "linux/amd64",
                "-version",
                "0.3.0",
                "-o",
                "/tmp/out",
            ],
        )
        kwargs = run_mock.call_args.kwargs
        self.assertEqual(kwargs["cwd"], DESKTOP_DIR)
        self.assertTrue(kwargs["check"])
        self.assertEqual(kwargs["env"]["MYGO_LDFLAGS"], "-X s.Version=0.3.0")
        self.assertNotIn("GOOS", kwargs["env"])
        self.assertNotIn("GOARCH", kwargs["env"])

    def test_linux_app_uses_resolved_pin_and_stages_outputs(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            desktop = root / "desktop"
            stage = root / "stage"
            desktop.mkdir()
            stage.mkdir()
            (desktop / "go.mod").write_text(
                "module example.com/desktop\nrequire github.com/egoist/mygo v1.0.0-beta.99\n",
                encoding="utf-8",
            )
            seen_cmds = []

            def fake_run(cmd, **kwargs):
                seen_cmds.append(cmd)
                out_dir = Path(cmd[cmd.index("-o") + 1]) / "linux-amd64"
                out_dir.mkdir(parents=True, exist_ok=True)
                for name in ("pig-roam", "pig-roam.desktop", "pig-roam-512x512.png"):
                    (out_dir / name).write_bytes(b"ok")

            with mock.patch.object(self.build, "DESKTOP", desktop), mock.patch.object(
                self.build, "STAGE", stage
            ), mock.patch.object(
                self.build, "subprocess", SimpleNamespace(run=fake_run)
            ):
                self.build.linux_app("amd64", "0.3.0", "-X s.Version=0.3.0")

            self.assertEqual(len(seen_cmds), 1)
            self.assertEqual(
                seen_cmds[0][:3],
                ["go", "run", "github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.99"],
            )
            for staged in ("pig-roam", "pig-roam.desktop", "pig-roam.png"):
                self.assertTrue((stage / staged).is_file(), f"missing {staged}")

    def test_package_fails_closed_on_missing_or_invalid_go_mod(self):
        with tempfile.TemporaryDirectory() as tmp:
            desktop = Path(tmp)
            run_mock = mock.Mock()
            with mock.patch.object(self.build, "DESKTOP", desktop), mock.patch.object(
                self.build, "subprocess", SimpleNamespace(run=run_mock)
            ):
                with self.assertRaises(SystemExit):
                    self.build.package("linux", "amd64", "0.3.0", "", "/tmp/out")
                run_mock.assert_not_called()

            (desktop / "go.mod").write_text(
                "module example.com/desktop\nrequire github.com/egoist/mygo latest\n",
                encoding="utf-8",
            )
            run_mock = mock.Mock()
            with mock.patch.object(self.build, "DESKTOP", desktop), mock.patch.object(
                self.build, "subprocess", SimpleNamespace(run=run_mock)
            ):
                with self.assertRaises(SystemExit):
                    self.build.package("linux", "amd64", "0.3.0", "", "/tmp/out")
                run_mock.assert_not_called()


if __name__ == "__main__":
    unittest.main()
