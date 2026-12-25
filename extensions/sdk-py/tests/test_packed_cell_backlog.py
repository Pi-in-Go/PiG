"""Packed cell backlog tests: a stalled member never blocks the physical reader or siblings."""

import json
import socket
import struct
import tempfile
import threading
import unittest

from pig_sdk import _cell


BROADCAST, PING, EOF = 1 << 30, 2 << 30, 3 << 30


def _read_exact(sock: socket.socket, n: int) -> bytes:
    buf = bytearray()
    while len(buf) < n:
        chunk = sock.recv(n - len(buf))
        if not chunk:
            raise EOFError("physical EOF")
        buf.extend(chunk)
    return bytes(buf)


def _write_frame(sock: socket.socket, route: int, payload: dict | None = None) -> None:
    body = json.dumps(payload).encode() if payload is not None else b""
    sock.sendall(struct.pack(">II", len(body) + 4, route) + body)


def _read_frame(sock: socket.socket) -> tuple[int, dict | None]:
    size, route = struct.unpack(">II", _read_exact(sock, 8))
    if size == 4:
        return route, None
    return route, json.loads(_read_exact(sock, size - 4))


@unittest.skipUnless(hasattr(socket, "AF_UNIX"), "needs AF_UNIX sockets")
class PackedCellBacklogTests(unittest.TestCase):
    def setUp(self):
        self._dir = tempfile.TemporaryDirectory()
        self.addCleanup(self._dir.cleanup)
        self.path = self._dir.name + "/cell.sock"
        self.listener = socket.socket(socket.AF_UNIX)
        self.listener.settimeout(5)
        self.listener.bind(self.path)
        self.listener.listen()
        self.addCleanup(self.listener.close)
        self.wire = None

    def _dial(self, stream: int, group: int = 1) -> _cell.Member:
        member = _cell.dial(f"pig-cell:{stream}:{group}:{self.path}")
        if self.wire is None:
            self.wire, _ = self.listener.accept()
            self.wire.settimeout(5)
            self.addCleanup(self.wire.close)
        self.addCleanup(member.close)
        return member

    def test_stalled_member_does_not_block_sibling_or_ping(self):
        stalled = self._dial(1, 1)
        sibling = self._dial(2, 1)

        burst = 64  # exceeds the old 32-item wait_for limit
        for i in range(burst):
            _write_frame(self.wire, 1, {"type": "notify", "notify": {"method": "burst", "args": {"i": i}}})

        _write_frame(self.wire, PING | 2, {"type": "ping", "ping": {"nonce": "alive"}})
        route, env = _read_frame(self.wire)
        self.assertEqual(route, 2)
        self.assertEqual(env["pong"], {"nonce": "alive"})

        _write_frame(self.wire, 2, {"type": "notify", "notify": {"method": "sibling", "args": {"ok": True}}})
        sibling_env = sibling.receive()
        self.assertEqual(sibling_env["notify"]["method"], "sibling")

        for i in range(burst):
            env = stalled.receive()
            self.assertEqual(env["notify"]["args"]["i"], i)

    def test_backlog_overflow_closes_only_stalled_member(self):
        stalled = self._dial(1, 1)
        sibling = self._dial(2, 1)

        def flood():
            for i in range(_cell._MAX_MEMBER_BACKLOG_FRAMES + 1):
                try:
                    _write_frame(self.wire, 1, {"type": "notify", "notify": {"method": "flood", "args": {"i": i}}})
                except OSError:
                    break

        writer = threading.Thread(target=flood, daemon=True)
        writer.start()
        writer.join(timeout=5)
        self.assertFalse(writer.is_alive())

        route, body = _read_frame(self.wire)
        self.assertEqual(route, EOF | 1)
        self.assertIsNone(body)
        with self.assertRaises(EOFError):
            stalled.receive()

        _write_frame(self.wire, PING | 2, {"type": "ping", "ping": {"nonce": "healthy"}})
        route, env = _read_frame(self.wire)
        self.assertEqual(route, 2)
        self.assertEqual(env["pong"], {"nonce": "healthy"})

        _write_frame(self.wire, 2, {"type": "notify", "notify": {"method": "after"}})
        self.assertEqual(sibling.receive()["notify"]["method"], "after")


if __name__ == "__main__":
    unittest.main()
