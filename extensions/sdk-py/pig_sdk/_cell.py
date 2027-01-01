"""One physical transport per packed runner, including while it is parked."""
from __future__ import annotations

import re
import socket
import struct
import threading
from collections import deque
from typing import Any

import pig_sdk as sdk

# pig:cell-mux-v1
# pig additive (D20): a member owns a logical stream, not the physical socket.
_BROADCAST = 1 << 30
_EOF = 3 << 30
_MASK = _BROADCAST - 1
_MAX_MEMBER_BACKLOG_FRAMES = 4096
_MAX_MEMBER_BACKLOG_BYTES = 16 << 20
_cells: dict[str, _Cell] = {}
_registry = threading.Lock()


def dial(path: str) -> Member:
    match = re.fullmatch(r"pig-cell:([0-9]{1,10}):([0-9]{1,10}):(.+)", path, re.DOTALL)
    if not match:
        raise OSError("invalid packed cell address")
    stream, group, address = int(match[1]), int(match[2]), match[3]
    if not 0 < stream <= _MASK or not 0 < group <= _MASK:
        raise OSError("invalid packed cell address")
    with _registry:
        cell = _cells.get(address)
        if cell is None:
            cell = _cells[address] = _Cell(address)
            threading.Thread(target=cell.serve, name="pig-cell-reader", daemon=True).start()
        if not cell.claim(stream):
            raise OSError(f"packed cell route {stream} already admitted or retired")
        member = cell.members[stream] = Member(cell, stream, group)
        return member


class Member:
    def __init__(self, cell: _Cell, stream: int, group: int):
        self.cell, self.stream, self.group = cell, stream, group
        self.revision = 0
        self.extension: sdk.Extension | None = None
        self.condition = threading.Condition()
        self.inbox: deque[dict] = deque()
        self._inbox_sizes: deque[int] = deque()
        self._inbox_bytes = 0
        self.closed = False
        self.serving = False  # its consumer is in the serve loop, past the ready handshake
        self.failure = ""
        self.delivered = 0
        self.applied = 0
        self.borrowed = 0

    def enqueue(self, env: dict, size: int = 0) -> bool:
        with self.condition:
            if self.closed:
                return True
            if len(self.inbox) >= _MAX_MEMBER_BACKLOG_FRAMES or self._inbox_bytes + size > _MAX_MEMBER_BACKLOG_BYTES:
                return False
            self.inbox.append(env)
            self._inbox_sizes.append(size)
            self._inbox_bytes += size
            self.condition.notify_all()
            return True

    def receive(self) -> dict:
        with self.condition:
            # The single consumer has finished the previous frame, including any
            # notification, ready processing or request-start reservation.
            self.applied = self.delivered
            self.condition.notify_all()
            self.condition.wait_for(lambda: self.closed or self.inbox)
            if not self.inbox:
                raise EOFError(self.failure)
            self.delivered += 1
            self._inbox_bytes -= self._inbox_sizes.popleft()
            self.condition.notify_all()
            return self.inbox.popleft()

    def peer(self, stream: int) -> Member | None:
        with _registry:
            member = self.cell.members.get(stream)
            if self.cell.members.get(self.stream) is self and member is not None and member.group == self.group:
                return member
        return None

    def wake(self) -> None:
        with self.condition:
            self.condition.notify_all()

    def start_serving(self) -> None:
        with self.condition:
            self.serving = True
            self.condition.notify_all()

    def heartbeat(self) -> None:
        # The physical reader answered the ping, so an idle consumer has no
        # frame to return with, and only it writes what finalizers queued.
        with self.condition:
            if self.serving and not self.closed and not self.inbox and not self.extension._finalizer_frames.empty():
                self.inbox.append({"type": "flush"})
                self._inbox_sizes.append(0)
                self.condition.notify_all()

    def borrow(self, cancelled: sdk.ProviderSignal) -> sdk.Extension | None:
        # Wait only for frames already queued, never for a future message or
        # for the physical reader. The member's own consumer remains free to
        # deliver the result of a call made by the borrowed callback.
        with self.condition:
            through = self.delivered + len(self.inbox)
            unsubscribe = None
            try:
                while True:
                    ext = self.extension
                    if ext is None or self.closed or cancelled.is_set() or ext._shutdown.is_set():
                        return None
                    if self.applied >= through:
                        if not ext._tools_live:
                            return None
                        if ext._loaded.is_set():
                            break
                    if unsubscribe is None:
                        unsubscribe = cancelled.subscribe(self.wake)
                        continue
                    self.condition.wait()
            finally:
                if unsubscribe is not None:
                    unsubscribe()
            self.borrowed += 1
            return self.extension

    def release(self) -> None:
        with self.condition:
            self.borrowed -= 1
            self.condition.notify_all()

    def drain(self, timeout: float) -> None:
        with self.condition:
            self.condition.notify_all()
            if not self.condition.wait_for(lambda: not self.borrowed, timeout):
                raise RuntimeError("extension handlers did not stop before the shutdown deadline")

    def send(self, data: bytes, *, reply: bool = False) -> None:
        self.cell.write(self, data, reply)

    def finish(self, failure: str = "", *, discard: bool = False) -> None:
        with self.condition:
            self.failure = failure
            self.closed = True
            self.extension = None
            if discard:
                self.inbox.clear()
                self._inbox_sizes.clear()
                self._inbox_bytes = 0
            self.condition.notify_all()

    def close(self, remote: bool = False, failure: str = "") -> None:
        with _registry:
            if self.cell.members.pop(self.stream, None) is None:
                return
            if not any(m.group == self.group for m in self.cell.members.values()):
                for i, (group, ref, _) in enumerate(self.cell.event_args):
                    if group == self.group:
                        self.cell.event_args[i] = (group, ref, None)
        self.finish(failure, discard=not remote)
        if not remote:
            try:
                self.cell.write(self, None)
            except OSError:
                pass


class _Cell:
    def __init__(self, address: str):
        self.address = address
        self.wire = sdk._connect_socket(address)
        self.wire.settimeout(5)
        self.writer = threading.Lock()
        self.members: dict[int, Member] = {}
        self.through = 0
        self.ahead: set[int] = set()
        # Host-reserved physical slots. Keep the generation after release so
        # that a delayed request cannot resurrect a retired session's data.
        self.event_args: list[tuple[int, int, Any]] = [(0, 0, None)] * 8

    def store_event_args(self, member: Member, ref: int, value: Any) -> None:
        i = (member.group ^ ref) % 8
        with _registry:
            if self.members.get(member.stream) is member and ref > self.event_args[i][1]:
                self.event_args[i] = (member.group, ref, value)

    def load_event_args(self, group: int, ref: int, drop: bool) -> Any:
        i = (group ^ ref) % 8
        with _registry:
            owner, generation, value = self.event_args[i]
            if owner != group or generation != ref or value is None:
                raise RuntimeError(f"missing event args_ref {ref}")
            if drop:
                self.event_args[i] = (group, ref, None)
            return value

    def release_event_args(self, group: int, ref: int) -> None:
        i = (group ^ ref) % 8
        with _registry:
            owner, generation, _ = self.event_args[i]
            if ref > generation or (ref == generation and owner == group):
                self.event_args[i] = (group, ref, None)

    def claim(self, stream: int) -> bool:
        # Out-of-order dials and EOF before admission both consume a route.
        # Keep only gaps, not a tombstone per retired generation.
        if stream <= self.through or stream in self.ahead:
            return False
        self.ahead.add(stream)
        while self.through + 1 in self.ahead:
            self.through += 1
            self.ahead.remove(self.through)
        return True

    def write(self, member: Member, data: bytes | None, reply: bool = False) -> None:
        with self.writer:
            route = member.stream
            if data is None:
                route |= _EOF
                data = b""
            elif member.closed:
                # An EOF ends the host's wait. Drain the worker locally, but
                # never send its final progress or reply on a retired route.
                if reply:
                    return
                raise OSError("packed cell stream closed")
            header = struct.pack(">II", len(data) + 4, route)
            try:
                if len(data) <= 65536:
                    self.wire.sendall(header + data)
                else:
                    self.wire.sendall(header)
                    view = memoryview(data)
                    while view:
                        sent = self.wire.send(view)
                        if not sent:
                            raise OSError("packed cell socket closed")
                        view = view[sent:]
            except OSError:
                # A partial frame cannot be recovered on a shared stream.
                self.wire.shutdown(socket.SHUT_RDWR)
                raise

    def serve(self) -> None:
        failure = ""
        try:
            while True:
                self.read_frame()
        except (EOFError, OSError, ValueError) as exc:
            failure = str(exc)
        finally:
            self.wire.close()
            with _registry:
                del _cells[self.address]
                members, self.members = self.members, {}
                self.event_args = [(0, 0, None)] * 8
            for member in members.values():
                member.finish(failure)

    def read_frame(self) -> None:
        header = sdk._read_exact(self.wire, 8, idle=True)
        if not header:
            raise EOFError
        size, route = struct.unpack(">II", header)
        stream, kind = route & _MASK, route & _EOF
        if not stream or not 4 <= size <= sdk.MAX_FRAME_SIZE + 4 or (size == 4) != (kind == _EOF):
            raise ValueError(f"invalid cell frame size {size} route {route}")
        if kind != _BROADCAST:
            with _registry:
                member = self.members.get(stream)
                if member is None and kind == _EOF:
                    self.claim(stream)
            if kind == _EOF:
                if member is not None:
                    member.close(remote=True)
                return
            if member is None:
                # Cancellation can cross a late reply. Drain without allocating its body.
                left = size - 4
                while left:
                    chunk = self.wire.recv(min(left, 65536))
                    if not chunk:
                        raise EOFError
                    left -= len(chunk)
                return
        body = sdk._read_exact(self.wire, size - 4)
        if not body:
            raise EOFError
        try:
            env = sdk._decode_frame(body)
            if not isinstance(env, dict):
                raise ValueError("expected a packed cell envelope")
            if kind == _BROADCAST:
                self.publish(stream, env, len(body))
            elif env.get("type") == "ping":
                # A helper can have finished while its factory is still running.
                # The physical reader owns heartbeats even between consumers.
                ping = env.get("ping") or {}
                if not isinstance(ping, dict):
                    raise ValueError("invalid cell ping")
                member.send(sdk._encode_frame({"type": "pong", "pong": {"nonce": ping.get("nonce", "")}}), reply=True)
                member.heartbeat()
            else:
                if not member.enqueue(env, len(body)):
                    member.close(failure="packed cell member backlog overflow")
        except (ValueError, TypeError, KeyError) as exc:
            # Keep the rejection cause for a member still registering or awaiting a host call. Framing remains intact for other groups.
            failure = str(exc)
            if kind == _BROADCAST:
                with _registry:
                    rejected = [m for m in self.members.values() if m.group == stream]
                for target in rejected:
                    target.close(failure=failure)
            else:
                member.close(failure=failure)

    def publish(self, group: int, env: dict[str, Any], wire_size: int = 0) -> None:
        notify = env["notify"]
        args = notify["args"]
        revision, recipients = args["state_revision"], args["members"]
        state, pages = args.get("state"), args.get("pages") or []
        if (env["type"] != "notify" or notify["method"] != "state_update" or type(revision) is not int or revision <= 0
                or not isinstance(recipients, list) or not isinstance(pages, list) or (state is not None and not isinstance(state, dict))):
            raise ValueError("invalid cell state publication")
        uses = [0] * len(pages)
        for recipient in recipients:
            page = recipient.get("page", 0) if isinstance(recipient, dict) else None
            if type(page) is not int or type(recipient["stream"]) is not int:
                raise ValueError("invalid cell state recipient")
            if not 0 <= page <= len(pages) or (page and not isinstance(pages[page - 1], dict)):
                raise ValueError("invalid cell state page")
            if page:
                uses[page - 1] += 1
        per_member = wire_size // max(1, len(recipients))
        for recipient in recipients:
            with _registry:
                member = self.members.get(recipient["stream"])
            if member is None or member.extension is None or member.group != group or member.revision >= revision:
                continue
            member.revision = revision
            # UI state is read-only. SessionMirror hands out mutable entries,
            # so each subscriber needs its own page. get_flag queries the host.
            update = {"state": state}
            if page := recipient.get("page"):
                uses[page - 1] -= 1
                session = pages[page - 1]
                if uses[page - 1]:
                    session = sdk._clone_stream_value(session)
                if state is None:
                    update["page"] = session
                else:
                    update["state"] = {**state, "session": session}
            if not member.enqueue({"type": "notify", "notify": {"method": "state_update", "args": update}}, per_member):
                member.close(failure="packed cell member backlog overflow")
