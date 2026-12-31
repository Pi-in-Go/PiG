#!/usr/bin/env python3
"""Deterministic regressions for the readiness barrier of the modal-shutdown probe and the disconnect probes."""
import contextlib
import importlib.util
from pathlib import Path
import signal
import tempfile
import unittest
from unittest import mock

SPEC = importlib.util.spec_from_file_location("session_wire", Path(__file__).with_name("session-wire.py"))
WIRE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(WIRE)


class ModalReadinessTest(unittest.TestCase):
    def test_banner_does_not_release_the_command_ready_barrier(self):
        states = []
        state = None

        class Process:
            status = None

            def poll(self):
                return self.status

            def send_signal(self, value):
                self.status = 0
                state["signal"] = value

            def wait(self):
                return self.status

        def setup(root, _url):
            nonlocal state
            state = {"root": root, "reads": 0, "writes": [], "signal": None}
            states.append(state)
            return root, {}, []

        @contextlib.contextmanager
        def child(command, **_kwargs):
            state["command"] = command
            yield Process()

        def read(_fd, _size):
            state["reads"] += 1
            if state["reads"] == 1:
                return b"wire-model"
            if state["reads"] == 2:
                # The model footer is already visible, but command startup has not settled until this independent completion acknowledgement.
                (state["root"] / "ready").write_text("ready")
                return b"startup work completed"
            return b"Model catalogs refreshed."

        def write(_fd, data):
            self.assertTrue((state["root"] / "ready").exists(),
                            "modal command submitted before startup completion acknowledgement")
            state["writes"].append(data)
            return len(data)

        with tempfile.TemporaryDirectory() as directory, contextlib.ExitStack() as stack:
            replacements = {
                "setup": setup,
                "child": child,
                "pty.openpty": lambda: (101, 102),
                "fcntl.ioctl": lambda *_args: None,
                "os.close": lambda _fd: None,
                "select.select": lambda *_args: ([101], [], []),
                "os.read": read,
                "os.write": write,
                "emit": lambda _value: None,
            }
            for name, replacement in replacements.items():
                stack.enter_context(mock.patch.object(WIRE, name, replacement) if "." not in name
                                    else mock.patch("session_wire." + name, replacement))
            WIRE.modal_shutdown_probe(["pig-fixture"], Path(directory))
        self.assertEqual([s["signal"] for s in states], [signal.SIGHUP, signal.SIGTERM])
        for observed in states:
            self.assertEqual(observed["writes"], [b"/scoped-models\r"])
            self.assertEqual(observed["command"][-1], "/wire-ready")
            self.assertEqual(observed["reads"], 3)


class TerminalDisconnectBusyTest(unittest.TestCase):
    def test_hangup_arrives_while_the_session_is_still_writing(self):
        """An idle Pi exits 0 at EOF without writing; only a write after the hangup exits 129 (10-terminal-disconnect-exit)."""
        seen = {}

        class Process:
            def poll(self):
                return 129 if seen.get("closed") else None

            def wait(self):
                return 129

        def setup(root, _url):
            return root, {}, []

        @contextlib.contextmanager
        def child(command, **kwargs):
            seen["env"] = kwargs["env"]
            seen["extension"] = Path(command[command.index("-e") + 1]).read_text()
            yield Process()

        def close(_fd):
            seen["closed"] = True

        with tempfile.TemporaryDirectory() as directory, contextlib.ExitStack() as stack:
            replacements = {
                "setup": setup,
                "child": child,
                "wait_command_ready": lambda *_args: bytearray(),
                "pty.openpty": lambda: (101, 102),
                "fcntl.ioctl": lambda *_args: None,
                "os.close": close,
                "emit": lambda _value: None,
            }
            for name, replacement in replacements.items():
                stack.enter_context(mock.patch.object(WIRE, name, replacement) if "." not in name
                                    else mock.patch("session_wire." + name, replacement))
            WIRE.terminal_probe(["pig-fixture"], Path(directory), "disconnect")
        self.assertEqual(seen["env"]["WIRE_BUSY"], "1")
        self.assertIn("setInterval", seen["extension"])
        self.assertIn("ctx.ui.setStatus", seen["extension"])
        self.assertIn('on("session_shutdown", () => clearInterval(ticker))', seen["extension"])

    def test_repo_disconnect_hangs_up_an_idle_session_in_a_git_repository(self):
        seen = {"git": []}

        class Process:
            def poll(self):
                return 0 if seen.get("closed") else None

            def wait(self):
                return 0

        @contextlib.contextmanager
        def child(command, **kwargs):
            seen["env"] = kwargs["env"]
            seen["controlling_tty"] = "preexec_fn" in kwargs
            yield Process()

        def git(command, **kwargs):
            seen["git"].append((command, kwargs["cwd"]))

        def close(_fd):
            seen["closed"] = True

        with tempfile.TemporaryDirectory() as directory, contextlib.ExitStack() as stack:
            replacements = {
                "setup": lambda root, _url: (root, {}, []),
                "child": child,
                "wait_command_ready": lambda *_args: bytearray(),
                "wait_terminal_quiet": lambda *_args: bytearray(),
                "pty.openpty": lambda: (101, 102),
                "fcntl.ioctl": lambda *_args: None,
                "os.close": close,
                "emit": lambda value: seen.setdefault("emitted", []).append(value),
            }
            for name, replacement in replacements.items():
                stack.enter_context(mock.patch.object(WIRE, name, replacement) if "." not in name
                                    else mock.patch("session_wire." + name, replacement))
            stack.enter_context(mock.patch("session_wire.subprocess.run", git))
            WIRE.terminal_probe(["pig-fixture"], Path(directory), "disconnect-repo")
        self.assertEqual(seen["git"], [(["git", "init", "-q"], Path(directory))])
        self.assertNotIn("WIRE_BUSY", seen["env"])
        self.assertTrue(seen["controlling_tty"])
        self.assertEqual(seen["emitted"], [{"case": "disconnect-repo", "returncode": 0}])

    def test_modal_probe_fixture_stays_idle(self):
        env = {}
        with tempfile.TemporaryDirectory() as directory:
            WIRE.command_ready_fixture(Path(directory), env)
        self.assertNotIn("WIRE_BUSY", env)


class TerminalDisconnectIdleQuietTest(unittest.TestCase):
    def test_late_terminal_output_resets_idle_period_before_repo_disconnect(self):
        for case in ("disconnect-repo", "disconnect-repo-shutdown"):
            with self.subTest(case=case):
                clock = [0.0]
                seen = {"reads": 0, "closed_at": None, "emitted": []}
                late_output_at = 0.40

                class Process:
                    def poll(self):
                        return 0 if seen["closed_at"] is not None else None

                    def wait(self):
                        return 0

                @contextlib.contextmanager
                def child(_command, **_kwargs):
                    yield Process()

                def fake_select(_rlist, _wlist, _xlist, timeout):
                    if seen["reads"] == 0 and clock[0] + timeout >= late_output_at:
                        clock[0] = late_output_at
                        return ([101], [], [])
                    clock[0] = round(clock[0] + timeout, 9)
                    return ([], [], [])

                def fake_read(_fd, _size):
                    seen["reads"] += 1
                    return b"late startup render"

                with tempfile.TemporaryDirectory() as directory, contextlib.ExitStack() as stack:
                    root = Path(directory)

                    def close(fd):
                        if fd == 101 and seen["closed_at"] is None:
                            seen["closed_at"] = clock[0]
                            if case == "disconnect-repo-shutdown":
                                (root / "shutdown").write_text("quit\nsettled\n")

                    replacements = {
                        "setup": lambda r, _url: (r, {}, []),
                        "child": child,
                        "wait_command_ready": lambda *_args: bytearray(),
                        "pty.openpty": lambda: (101, 102),
                        "fcntl.ioctl": lambda *_args: None,
                        "select.select": fake_select,
                        "os.read": fake_read,
                        "os.close": close,
                        "time.monotonic": lambda: clock[0],
                        "emit": seen["emitted"].append,
                    }
                    for name, replacement in replacements.items():
                        stack.enter_context(mock.patch.object(WIRE, name, replacement) if "." not in name
                                            else mock.patch("session_wire." + name, replacement))
                    stack.enter_context(mock.patch("session_wire.subprocess.run", lambda *_a, **_kw: None))
                    WIRE.terminal_probe(["pig-fixture"], root, case)

                self.assertEqual(seen["reads"], 1)
                self.assertIsNotNone(seen["closed_at"])
                self.assertGreaterEqual(seen["closed_at"], late_output_at + 0.5)
                expected = {"case": case, "returncode": 0}
                if case == "disconnect-repo-shutdown":
                    expected["shutdown"] = ["quit", "settled"]
                self.assertEqual(seen["emitted"], [expected])

    def test_ongoing_terminal_output_bounds_quiet_drain(self):
        clock = [0.0]

        class Process:
            def poll(self):
                return None

        def fake_select(_rlist, _wlist, _xlist, timeout):
            clock[0] = round(clock[0] + timeout, 9)
            return ([101], [], [])

        with contextlib.ExitStack() as stack:
            stack.enter_context(mock.patch("session_wire.time.monotonic", lambda: clock[0]))
            stack.enter_context(mock.patch("session_wire.select.select", fake_select))
            stack.enter_context(mock.patch("session_wire.os.read", lambda _fd, _size: b"render\n"))
            with self.assertRaisesRegex(AssertionError, "terminal did not become quiet"):
                WIRE.wait_terminal_quiet(101, Process(), quiet_seconds=0.5, timeout=2.0)

        self.assertGreaterEqual(clock[0], 2.0)
        self.assertLess(clock[0], 2.1)

    def test_child_exit_aborts_quiet_drain(self):
        clock = [0.0]
        polls = [0]

        class Process:
            def poll(self):
                polls[0] += 1
                return 129 if polls[0] >= 3 else None

        def fake_select(_rlist, _wlist, _xlist, timeout):
            clock[0] = round(clock[0] + timeout, 9)
            return ([], [], [])

        with contextlib.ExitStack() as stack:
            stack.enter_context(mock.patch("session_wire.time.monotonic", lambda: clock[0]))
            stack.enter_context(mock.patch("session_wire.select.select", fake_select))
            with self.assertRaisesRegex(AssertionError, "terminal exited before becoming quiet"):
                WIRE.wait_terminal_quiet(101, Process(), quiet_seconds=0.5, timeout=10.0)

        self.assertLess(clock[0], 0.5)


if __name__ == "__main__":
    import sys
    sys.modules["session_wire"] = WIRE
    unittest.main()
