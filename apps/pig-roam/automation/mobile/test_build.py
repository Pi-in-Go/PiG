# SPDX-License-Identifier: MIT
"""Unit tests for the mobile build entrypoint's shared MyGo toolchain pin."""

import importlib.util
import json
from pathlib import Path
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest import mock


MOBILE_DIR = Path(__file__).resolve().parent
ROAM_ROOT = MOBILE_DIR.parents[1]
DESKTOP_GO_MOD = ROAM_ROOT / "cmd/pig-roam-desktop/go.mod"


def _load_module(name: str, path: Path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class MobileBuildEntrypointTest(unittest.TestCase):
    def setUp(self):
        self.mobile = _load_module("pig_roam_mobile_build", MOBILE_DIR / "build.py")

    def _make_app_dir(self, root: Path, go_mod_content: str | None) -> Path:
        app = root / "desktop"
        app.mkdir()
        (app / "mygo.json").write_text(
            json.dumps(
                {
                    "name": "PiG Roam",
                    "identifier": "dev.piingo.pigroam",
                    "icon": "icon.png",
                    "android": {"abis": ["arm64", "amd64"]},
                }
            ),
            encoding="utf-8",
        )
        if go_mod_content is not None:
            (app / "go.mod").write_text(go_mod_content, encoding="utf-8")
        return app

    def test_android_apk_debug_invokes_shared_pin(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            app = self._make_app_dir(
                root,
                "module example.com/desktop\nrequire github.com/egoist/mygo v1.0.0-beta.42\n",
            )
            dist = root / "dist"
            dist.mkdir()
            seen_cmds = []

            def fake_run(cmd, **kwargs):
                seen_cmds.append(list(cmd))
                out_dir = Path(cmd[cmd.index("-o") + 1])
                apk = out_dir / "android/pig-roam-0.3.0.apk"
                apk.parent.mkdir(parents=True, exist_ok=True)
                apk.write_bytes(b"apk-bytes")
                return subprocess.CompletedProcess(cmd, 0)

            env = {
                "MOBILE_VERSION": "0.3.0",
                "MOBILE_BUILD": "1",
                "DIST_DIR": str(dist),
            }
            with mock.patch.object(self.mobile, "APP", app), mock.patch.object(
                sys, "argv", ["build.py", "android-apk-debug"]
            ), mock.patch.dict(self.mobile.os.environ, env, clear=False), mock.patch.object(
                self.mobile, "subprocess", SimpleNamespace(run=fake_run)
            ):
                self.mobile.main()

            self.assertEqual(len(seen_cmds), 1)
            self.assertEqual(
                seen_cmds[0][:5],
                [
                    "go",
                    "run",
                    "github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.42",
                    "build",
                    "-platform",
                ],
            )
            self.assertEqual(seen_cmds[0][5], "android")
            self.assertTrue((dist / "android-debug/pig-roam.apk").is_file())

    def test_ios_sim_invokes_shared_pin_from_repo_go_mod(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            app = self._make_app_dir(root, DESKTOP_GO_MOD.read_text(encoding="utf-8"))
            dist = root / "dist"
            dist.mkdir()
            go_cmds = []

            def fake_run(cmd, **kwargs):
                cmd_list = list(cmd)
                if cmd_list[0] == "go":
                    go_cmds.append(cmd_list)
                return subprocess.CompletedProcess(cmd_list, 0)

            env = {
                "MOBILE_VERSION": "0.3.0",
                "MOBILE_BUILD": "1",
                "DIST_DIR": str(dist),
            }
            with mock.patch.object(self.mobile, "APP", app), mock.patch.object(
                sys, "argv", ["build.py", "ios-sim"]
            ), mock.patch.dict(self.mobile.os.environ, env, clear=False), mock.patch.object(
                self.mobile.shutil, "which", return_value="/usr/bin/xcrun"
            ), mock.patch.object(
                self.mobile, "subprocess", SimpleNamespace(run=fake_run)
            ):
                self.mobile.main()

            self.assertEqual(len(go_cmds), 1)
            self.assertEqual(
                go_cmds[0][:6],
                [
                    "go",
                    "run",
                    "github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.17",
                    "build",
                    "-platform",
                    "ios/simulator",
                ],
            )

    def test_main_fails_closed_before_go_run_on_bad_pin(self):
        cases = [
            ("missing-go-mod", None),
            (
                "replace-directive",
                "module example.com/desktop\n"
                "require github.com/egoist/mygo v1.0.0-beta.17\n"
                "replace github.com/egoist/mygo => ../mygo\n",
            ),
            (
                "tab-delimited-replace",
                "module example.com/desktop\n"
                "require github.com/egoist/mygo v1.0.0-beta.17\n"
                "replace\tgithub.com/egoist/mygo => ../mygo\n",
            ),
            (
                "unexpected-version",
                "module example.com/desktop\nrequire github.com/egoist/mygo latest\n",
            ),
        ]
        for label, go_mod_content in cases:
            with self.subTest(label=label), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                app = self._make_app_dir(root, go_mod_content)
                dist = root / "dist"
                dist.mkdir()
                env = {
                    "MOBILE_VERSION": "0.3.0",
                    "MOBILE_BUILD": "1",
                    "DIST_DIR": str(dist),
                }
                run_mock = mock.Mock()
                with mock.patch.object(self.mobile, "APP", app), mock.patch.object(
                    sys, "argv", ["build.py", "android-apk-debug"]
                ), mock.patch.dict(
                    self.mobile.os.environ, env, clear=False
                ), mock.patch.object(
                    self.mobile, "subprocess", SimpleNamespace(run=run_mock)
                ):
                    with self.assertRaises(SystemExit):
                        self.mobile.main()
                    run_mock.assert_not_called()


if __name__ == "__main__":
    unittest.main()
