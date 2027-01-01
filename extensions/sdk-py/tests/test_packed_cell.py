"""The packed runner's physical frames, including member-local shutdown and re-admission."""
import json
import socket
import struct
import tempfile
import threading

import pytest

import pig_sdk
from pig_sdk import host_helpers

pytestmark = pytest.mark.skipif(not hasattr(socket, "AF_UNIX"), reason="needs AF_UNIX sockets")
BROADCAST, PING, EOF = 1 << 30, 2 << 30, 3 << 30


class Host:
    def __init__(self, path, listener):
        self.listener, self.path = listener, path
        self.wire = None
        self.workers = []

    def address(self, stream, group=1):
        return f"pig-cell:{stream}:{group}:{self.path}"

    def start(self, fn, *args):
        worker = threading.Thread(target=fn, args=args, daemon=True)
        self.workers.append(worker)
        worker.start()
        return worker

    def admit(self, stream, ext, group=1, mode=""):
        worker = self.start(ext.run_with_socket, self.address(stream, group))
        register = self.read(stream, "register")["register"]
        assert register["name"] == ext._name
        self.send(stream, type="ready", ready={"mode": mode, "state": {"settings": {"generation": group}}})
        return worker

    def send(self, stream, **frame):
        body = json.dumps(frame).encode() if frame else b""
        self.wire.sendall(struct.pack(">II", len(body) + 4, stream) + body)

    def read(self, stream, kind=None):
        if self.wire is None:
            self.wire, _ = self.listener.accept()
            self.wire.settimeout(3)
            self.listener.close()  # No member, even after parking, gets another physical dial.

        def exact(n):
            buf = bytearray()
            while len(buf) < n:
                chunk = self.wire.recv(n - len(buf))
                assert chunk, "physical EOF"
                buf.extend(chunk)
            return buf

        size, route = struct.unpack(">II", exact(8))
        assert stream == route
        if kind is None:
            assert size == 4
            return
        frame = json.loads(exact(size - 4))
        assert frame["type"] == kind, frame
        return frame

    def state(self, stream, req_id, state, reason=None):
        expected = {"request_id": req_id, "state": state}
        if reason:
            expected["reason"] = reason
        assert self.read(stream, "request_state")["request_state"] == expected

    def event(self, tail, event="input", **fields):
        self.send(1, type="request", id="r", request={"method": "event", "event": event, "handler_id": 1, "segment": tail, **fields})
        self.state(1, "r", "started")

    def reply(self):
        self.state(1, "r", "completed")
        response = self.read(1, "response")
        assert response["id"] == "r"
        return response["response"]


@pytest.fixture
def host():
    with tempfile.TemporaryDirectory() as root, socket.socket(socket.AF_UNIX) as listener:
        path = root + "/cell:socket"
        listener.bind(path)
        listener.settimeout(3)
        listener.listen()
        h = Host(path, listener)
        try:
            yield h
        finally:
            if h.wire:
                h.wire.close()
            for worker in h.workers:
                worker.join(3)
                assert not worker.is_alive()


def test_factory_dial_registration_retirement_and_parked_readmission(host, monkeypatch):
    monkeypatch.setenv("PIG_EXT_SOCKET", host.address(2))
    parsed = []
    worker = host.start(lambda: parsed.append(pig_sdk.parse_date("1 Jan 1970")))
    call = host.read(2, "call")
    assert call["call"]["method"] == "date.parse"
    host.send(PING | 2, type="ping", ping={"nonce": "before"})
    assert host.read(2, "pong")["pong"] == {"nonce": "before"}
    host.send(2, type="call_result", id=call["id"], call_result={"result": {"ms": 317}})
    worker.join(3)
    assert parsed == [317]
    host.send(PING | 2, type="ping", ping={"nonce": "during factory"})
    assert host.read(2, "pong")["pong"] == {"nonce": "during factory"}
    host_helpers.report_load_failure(host.address(1))
    host.read(EOF | 1)
    member = host.admit(2, pig_sdk.Extension("adopted"))
    host.send(2, type="shutdown")
    host.read(EOF | 2)
    member.join(3)
    assert not member.is_alive()
    host.send(EOF | 3)
    host.admit(4, pig_sdk.Extension("reloaded"), 4)
    host.send(2, type="ping", ping={"nonce": "late"})
    host.send(4, type="ping", ping={"nonce": "current"})
    assert host.read(4, "pong")["pong"] == {"nonce": "current"}
    with pytest.raises(OSError, match="retired"):
        host_helpers.report_load_failure(host.address(3, 3))


def test_shared_publications_private_log_pages_and_stream_deltas(host):
    observed = []

    def record(ctx, event):
        entries = ctx.get_entries()
        settings = ctx.get_settings()
        assert ctx.session_name == "from page"
        observed.append((ctx.request_id, settings["generation"], entries[-1]["id"], event["message"]["text"]))
        settings["generation"] = -1
        entries[-1]["id"] = "private"
        event["message"]["text"] = "private"
        if ctx.request_id == "s1:r:1" and len(entries) == 2:
            event["published"] = "after append"
            raise ValueError("edited")

    for stream in (1, 2, 3):
        ext = pig_sdk.Extension(str(stream))
        ext._session_mirror.subscribed = True
        ext.on_event("message_update", record)
        ext.on_event("input", lambda ctx, data: ctx.get_settings())
        host.admit(stream, ext, group=3 if stream == 3 else 1)

    def publish(revision, members, **fields):
        host.send(BROADCAST | 1, type="notify", notify={"method": "state_update", "args": {"state_revision": revision, "members": members, **fields}})

    both = [{"stream": 1, "page": 1}, {"stream": 2, "page": 1}, {"stream": 3, "page": 1}]
    publish(2, both, state={"settings": {"generation": 25}}, pages=[{"sessionName": "from page", "entryCount": 1, "entriesAppended": [{"id": "a"}]}])
    publish(1, [{"stream": 2}], state={"settings": {"generation": -2}})
    tail = [[2, 1], [3, 1]]
    host.event(tail, "message_update", stream={"seq": 1}, args={"message": {"text": "a"}})
    assert host.reply() == {"result": {"taken": 2}, "error": None}
    host.send(3, type="request", id="other", request={"method": "event", "event": "input", "handler_id": 2})
    host.state(3, "other", "started")
    host.state(3, "other", "completed")
    assert host.read(3, "response")["response"]["result"] == {"generation": 3}
    publish(3, [{"stream": 1, "page": 2}, {"stream": 2, "page": 1}], pages=[
        {"entryCount": 2, "entriesAppended": [{"id": "b"}]}, {"entryCount": 2, "entriesAppended": [{"id": "c"}]},
    ])
    host.event([[2, 1], [1, 1]], "message_update", stream={"seq": 2, "base": 1, "ops": [{"op": "append", "path": ["message", "text"], "value": "b"}]})
    host.state(2, "s1:r:1", "started", "segment")
    host.state(2, "s1:r:1", "completed", "segment")
    assert host.reply() == {"result": {"taken": 2, "result": {"_pigEventEdits": [{"member": "published", "value": "after append"}]}}, "error": {"message": "edited"}}
    assert observed == [("r", 25, "a", "a"), ("s1:r:1", 25, "a", "a"), ("r", 25, "c", "ab"), ("s1:r:1", 25, "b", "ab")]
    host.event(tail, "message_update", stream={"seq": 3, "base": 99})
    reply = host.reply()
    assert reply["result"] == {"taken": 1} and "payload 99" in reply["error"]["message"]


def test_input_transforms_fold_clear_and_preserve_prefix_on_error(host):
    calls = []
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event("input", lambda ctx, data: {"action": "transform", "text": "first", "images": [{"data": "x", "mimeType": "png", "extra": 1}]})

    def clear(ctx, data):
        calls.append(data)
        return {"action": "transform", "text": "second", "images": []}

    def change(ctx, data):
        calls.append(data)
        return {"action": "transform", "text": "third"}

    def fail(ctx, data):
        raise ValueError(data["text"])

    b.on_event("input", clear)
    b.on_event("input", change)
    b.on_event("input", fail)
    b.on_event("input", lambda ctx, data: {"action": "handled"})
    host.admit(1, a)
    host.admit(2, b)
    args = {"type": "input", "text": "original", "source": "interactive"}
    tail = [[2, 1], [2, 2], [2, 3], [2, 4]]
    host.event(tail, args=args)
    host.state(2, "s1:r:3", "started", "segment")
    host.state(2, "s1:r:3", "completed", "segment")
    assert host.reply() == {"result": {"taken": 4, "prefix": {"action": "transform", "text": "third", "images": []}}, "error": {"message": "third"}}
    assert calls == [{**args, "text": "first", "images": [{"type": "image", "data": "x", "mimeType": "png"}]}, {**args, "text": "second"}]
    host.event([[2, 4], [2, 3]], args=args)
    assert host.reply() == {"result": {"taken": 2, "result": {"action": "handled"}}, "error": None}


@pytest.mark.parametrize("cancel", [False, True])
def test_tail_call_promotion_progress_and_lead_cancellation(host, cancel):
    contexts, reasons = [], []
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event("input", lambda ctx, data: contexts.append(ctx))

    def effect(ctx, data):
        contexts.append(ctx)
        try:
            return {"action": "transform", "text": ctx.call_host("read")}
        finally:
            reasons.append(ctx.cancellation_reason())

    b.on_event("input", effect)
    host.admit(1, a)
    host.admit(2, b)
    host.event([[2, 1], [1, 1]], args={"text": "original"})
    host.state(2, "s1:r:1", "started", "segment")
    host.state(2, "s1:r:1", "blocked", "host_call")
    call = host.read(2, "call")
    assert call["call"]["parent_request_id"] == "s1:r:1"
    if cancel:
        host.send(1, type="cancel", cancel={"request_id": "r", "reason": "abort tail"})
    else:
        host.send(2, type="call_result", id=call["id"], call_result={"result": "from host"})
    host.state(2, "s1:r:1", "progress")
    host.state(2, "s1:r:1", "completed", "segment")
    reply = host.reply()
    assert len(contexts) == 2 and not contexts[0].is_cancelled() and contexts[0].cancellation_reason() is None
    if cancel:
        assert reasons == ["abort tail"] and contexts[1].is_cancelled()
        assert reply["result"] == {"taken": 2} and "cancelled" in reply["error"]["message"]
        with pytest.raises(RuntimeError, match="cancelled"):
            contexts[1].call_host("late")
    else:
        assert reply == {"result": {"taken": 2, "result": {"action": "transform", "text": "from host"}}, "error": None}
        late = host.start(contexts[1].call_host, "late")
        call = host.read(2, "call")
        assert call["call"]["timer"] and "parent_request_id" not in call["call"]
        host.send(2, type="call_result", id=call["id"], call_result={"result": True})
        late.join(3)
        assert not late.is_alive()


def test_rpc_effect_without_blocked_report_and_remote_eof_during_call(host):
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event("input", lambda ctx, data: None)
    b.on_event("input", lambda ctx, data: ctx.call_host("ui.notify", {"message": "hello"}))
    host.admit(1, a)
    worker = host.admit(2, b, mode="rpc")
    host.event([[2, 1], [1, 1]], args={"text": "original"})
    host.state(2, "s1:r:1", "started", "segment")
    assert host.read(2, "call")["call"]["parent_request_id"] == "s1:r:1"
    host.send(EOF | 2)
    reply = host.reply()
    assert reply["result"] == {"taken": 2} and "shut down" in reply["error"]["message"]
    worker.join(3)
    assert not worker.is_alive()
    host.send(1, type="ping", ping={"nonce": "alive"})
    assert host.read(1, "pong")["pong"] == {"nonce": "alive"}


def reject_missing_page(host):
    host.send(BROADCAST | 1, type="notify", notify={"method": "state_update", "args": {"state_revision": 1, "members": [{"stream": 1, "page": 1}]}})
    host.read(EOF | 1)


def test_bad_publication_before_ready_reports_the_registration_failure(host):
    ext = pig_sdk.Extension("still registering")
    errors = []

    def register():
        try:
            ext.run_with_socket(host.address(1))
        except EOFError as exc:
            errors.append(str(exc))

    worker = host.start(register)
    assert host.read(1, "register")["register"]["name"] == "still registering"
    reject_missing_page(host)
    worker.join(3)
    assert errors == ["invalid cell state page"]
    host.admit(2, pig_sdk.Extension("sibling"), group=2)
    host.send(2, type="shutdown")
    host.read(EOF | 2)


def test_bad_publication_is_group_local_and_bad_framing_ends_pending_calls(host):
    bad, live = pig_sdk.Extension("bad page"), pig_sdk.Extension("live")
    worker = host.admit(1, bad)
    host.admit(2, live, group=2)
    # Rejecting a group discards its unread frames, including ready. This case exercises retirement after admission.
    for member in (bad._sock, live._sock):
        with member.condition:
            assert member.condition.wait_for(lambda member=member: member.serving, 3)
    errors = []

    def call(ext):
        try:
            pig_sdk.Context(ext).call_host("read")
        except RuntimeError as exc:
            errors.append(str(exc))

    rejected = host.start(call, bad)
    assert host.read(1, "call")["call"]["method"] == "read"
    reject_missing_page(host)
    worker.join(3)
    rejected.join(3)
    assert not worker.is_alive()
    assert errors == ["extension shut down during host call: invalid cell state page"]
    errors.clear()

    pending = host.start(call, live)
    assert host.read(2, "call")["call"]["method"] == "read"
    host.wire.sendall(struct.pack(">II", pig_sdk.MAX_FRAME_SIZE + 5, 2))
    pending.join(3)
    assert len(errors) == 1 and "invalid cell frame size" in errors[0]


def test_a_heartbeat_writes_the_frames_finalizers_queued_on_an_idle_member(host):
    """The physical reader answers a ping, so the ping has to wake the member that would otherwise have read it."""
    ext = pig_sdk.Extension("idle")
    host.admit(1, ext)
    with ext._sock.condition:
        assert ext._sock.condition.wait_for(lambda: ext._sock.serving and ext._sock.applied >= 1, 3)
    release = {"method": "ui.autocomplete.release", "args": {"id": "p1"}}
    ext._send_from_finalizer({"type": "notify", "notify": release})
    host.send(PING | 1, type="ping", ping={"nonce": "idle"})
    assert host.read(1, "pong")["pong"] == {"nonce": "idle"}
    assert host.read(1, "notify")["notify"] == release


def test_finalizer_frames_queued_before_serving_flush_on_startup(host):
    """Frames queued before start_serving() must flush before entering receive(), even if a heartbeat arrived early."""
    ext = pig_sdk.Extension("early-finalizer")
    release = {"method": "ui.autocomplete.release", "args": {"id": "p0"}}
    ext._send_from_finalizer({"type": "notify", "notify": release})
    host.admit(1, ext)
    assert host.read(1, "notify")["notify"] == release
    with ext._sock.condition:
        assert ext._sock.condition.wait_for(lambda: ext._sock.serving and ext._sock.applied >= 1, 3)
