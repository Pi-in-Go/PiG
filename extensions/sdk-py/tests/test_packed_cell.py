"""The packed runner's physical frames, including member-local shutdown and re-admission."""
import json
import socket
import struct
import tempfile
import threading
import time

import pytest

import pig_sdk
from pig_sdk import _segment, host_helpers

pytestmark = pytest.mark.skipif(not hasattr(socket, "AF_UNIX"), reason="needs AF_UNIX sockets")
_HANDLER_LIMIT = getattr(_segment, "HANDLER_LIMIT", 0)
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


@pytest.fixture(autouse=True)
def _no_handler_limit(monkeypatch):
    """A loaded machine must not end the segments of a test that is not about time."""
    monkeypatch.setattr(_segment, "HANDLER_LIMIT", float("inf"), raising=False)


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


def test_bad_publication_is_group_local_and_bad_framing_ends_pending_calls(host):
    host.admit(1, pig_sdk.Extension("bad page"))
    live = pig_sdk.Extension("live")
    host.admit(2, live, group=2)
    host.send(BROADCAST | 1, type="notify", notify={"method": "state_update", "args": {"state_revision": 1, "members": [{"stream": 1, "page": 1}]}})
    host.read(EOF | 1)
    errors = []

    def call():
        try:
            pig_sdk.Context(live).call_host("read")
        except RuntimeError as exc:
            errors.append(str(exc))

    pending = host.start(call)
    assert host.read(2, "call")["call"]["method"] == "read"
    host.wire.sendall(struct.pack(">II", pig_sdk.MAX_FRAME_SIZE + 5, 2))
    pending.join(3)
    assert len(errors) == 1 and "invalid cell frame size" in errors[0]


def test_a_heartbeat_writes_the_frames_finalizers_queued_on_an_idle_member(host):
    """The physical reader answers a ping, so the ping has to wake the member that would otherwise have read it."""
    ext = pig_sdk.Extension("idle")
    host.admit(1, ext)
    host.send(PING | 1, type="ping", ping={"nonce": "live"})
    assert host.read(1, "pong")["pong"] == {"nonce": "live"}
    release = {"method": "ui.autocomplete.release", "args": {"id": "p1"}}
    ext._send_from_finalizer({"type": "notify", "notify": release})
    host.send(PING | 1, type="ping", ping={"nonce": "idle"})
    assert host.read(1, "pong")["pong"] == {"nonce": "idle"}
    assert host.read(1, "notify")["notify"] == release


def test_signal_only_cancel_reaches_the_running_and_every_later_member(host):
    """Pi awaits every tool_call handler through the run's abort (agent-loop.ts prepareToolCall), which fires the handler's signal, fails no host call and skips no handler."""
    seen, contexts, running = [], [], threading.Event()
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event("tool_call", lambda ctx, data: contexts.append(ctx))

    def observe(ctx):
        seen.append((ctx.is_cancelled(), ctx.cancellation_reason()))

    def call(ctx, data):
        contexts.append(ctx)
        data["input"]["text"] = ctx.call_host("read")
        observe(ctx)

    def wait(ctx, data):
        running.set()
        assert ctx._cancelled.wait(3)
        observe(ctx)

    b.on_event("tool_call", wait)
    b.on_event("tool_call", lambda ctx, data: observe(ctx))
    b.on_event("tool_call", call)
    host.admit(1, a)
    host.admit(2, b)
    abort = {"request_id": "r", "reason": "run aborted", "signal_only": True}

    host.event([[2, 1], [2, 2]], "tool_call", args={"input": {"text": ""}})
    assert running.wait(3)
    host.send(1, type="cancel", cancel=abort)
    assert host.reply() == {"result": {"taken": 3}, "error": None}
    assert seen == [(True, "run aborted")] * 2
    assert not contexts[0].is_cancelled() and contexts[0].cancellation_reason() is None

    host.event([[2, 3], [2, 2]], "tool_call", args={"input": {"text": ""}})
    host.state(2, "s1:r:1", "started", "segment")
    host.state(2, "s1:r:1", "blocked", "host_call")
    pending = host.read(2, "call")["id"]
    host.send(1, type="cancel", cancel=abort)
    assert contexts[-1]._cancelled.wait(3)
    host.send(2, type="call_result", id=pending, call_result={"result": "answered"})
    host.state(2, "s1:r:1", "progress")
    host.state(2, "s1:r:1", "completed", "segment")
    assert host.reply() == {"result": {"taken": 2, "result": {"_pigToolCallResult": None, "_pigToolCallInput": {"text": "answered"}}}, "error": None}
    assert seen == [(True, "run aborted")] * 3


def test_a_boundary_segment_ends_at_a_continue(host):
    """Pi accumulates the entries and the continue of every turn_end handler, also past one that fails (runner.ts emitBoundary). The runner does that, so a returned continue ends the segment."""
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    ran = []
    a.on_event("turn_end", lambda ctx, data: {"continue": True})
    b.on_event("turn_end", lambda ctx, data: ran.append("b"))
    host.admit(1, a)
    host.admit(2, b)
    host.event([[2, 1], [1, 1]], "turn_end", args={"message": {}, "toolResults": [], "entries": [], "continue": False})
    assert host.reply()["result"] == {"taken": 1, "result": {"_pigBoundaryEntries": [], "_pigBoundaryResult": {"continue": True}}}
    assert ran == []


def test_a_folded_prompt_is_rendered_for_the_edited_options(host):
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event("before_agent_start", lambda ctx, data: data["systemPromptOptions"].update(appendSystemPrompt="edited"))
    b.on_event("before_agent_start", lambda ctx, data: {"systemPrompt": data["systemPrompt"]})
    host.admit(1, a)
    host.admit(2, b)
    host.event([[2, 1], [1, 1]], "before_agent_start", args={"prompt": "hi", "systemPrompt": "stale", "systemPromptOptions": {"sections": {}}})
    host.state(2, "s1:r:1", "started", "segment")
    host.state(2, "s1:r:1", "blocked", "host_call")
    call = host.read(2, "call")
    assert call["call"]["method"] == "renderSystemPrompt" and call["call"]["args"]["options"]["appendSystemPrompt"] == "edited"
    host.send(2, type="call_result", id=call["id"], call_result={"result": {"prompt": "fresh"}})
    host.state(2, "s1:r:1", "progress")
    host.state(2, "s1:r:1", "completed", "segment")
    result = host.reply()["result"]
    assert result["taken"] == 2 and result["result"]["_pigPromptOptions"]["appendSystemPrompt"] == "edited"
    assert result["result"]["_pigPromptResult"] == {"systemPrompt": "fresh"}


# One event of each kind of segment, with the payload of a request for it.
SEGMENTS = {"input": {"type": "input", "text": "start"}, "message_update": {"message": {}}, "tool_call": {"input": {"text": ""}}}


@pytest.mark.parametrize("frame", ["call", "notify", "widget"])
@pytest.mark.parametrize("event", SEGMENTS)
def test_a_frame_of_any_member_ends_the_segment(host, event, frame):
    """The host refreshes a member's state before each ordinary request, so a frame of any member of the cell that can change it ends the segment, whichever handler was running. A frame sent before the segment began does not."""
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    send = {
        "call": lambda: a._write_call("setThinkingLevel", None, "", None, None, None),
        "notify": lambda: a._notify("probe"),
        "widget": lambda: a._send({"type": "widget_push", "widget_push": {"key": "probe", "lines": []}}),
    }[frame]

    def handler(ctx, data):
        thread = threading.Thread(target=send)
        thread.start()
        thread.join(3)

    a.on_event(event, lambda ctx, data: None)
    b.on_event(event, handler)
    b.on_event(event, lambda ctx, data: None)
    host.admit(1, a)
    host.admit(2, b)
    host.event([[2, 1], [2, 2]], event, args=SEGMENTS[event])
    host.read(1, "widget_push" if frame == "widget" else frame)
    assert host.reply() == {"result": {"taken": 2}, "error": None}
    host.event([[2, 2], [1, 1]], event, args=SEGMENTS[event])
    assert host.reply() == {"result": {"taken": 3}, "error": None}


@pytest.mark.parametrize("event", SEGMENTS)
def test_a_long_handler_ends_the_segment(host, event, monkeypatch):
    monkeypatch.setattr(_segment, "HANDLER_LIMIT", _HANDLER_LIMIT)
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event(event, lambda ctx, data: time.sleep(0.04))
    b.on_event(event, lambda ctx, data: None)
    host.admit(1, a)
    host.admit(2, b)
    host.event([[2, 1]], event, args=SEGMENTS[event])
    assert host.reply() == {"result": {"taken": 1}, "error": None}


def _reply_handler(event, text):
    if event == "input":
        return lambda ctx, data: {"action": "transform", "text": text}
    return lambda ctx, data: data["input"].update(text=text)


@pytest.mark.parametrize("event", ["input", "tool_call"])
def test_a_large_reply_leaves_alone(host, event):
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event(event, _reply_handler(event, "x" * ((1 << 20) + 1)))
    a.on_event(event, _reply_handler(event, "x" * (1 << 19)))
    b.on_event(event, lambda ctx, data: None)
    host.admit(1, a)
    host.admit(2, b)
    for lead in (1, 2):
        host.event([[2, 1]], event, args=SEGMENTS[event], handler_id=lead)
        reply = host.reply()
        assert reply["result"]["taken"] == lead and reply["result"]["result"]


@pytest.mark.parametrize("room", [0, 80])
@pytest.mark.parametrize("event", ["input", "tool_call", "turn_start", "raise"])
def test_a_reply_above_the_frame_limit_fails_its_handler(host, event, room, monkeypatch):
    """As an ordinary request reports it, and beside what the handlers before it left. With room, the handler's own reply can be framed and the segment's cannot."""
    limit = 4096
    kind = "tool_call" if event == "raise" else event
    a, b = pig_sdk.Extension("a"), pig_sdk.Extension("b")
    a.on_event(kind, (lambda ctx, data: None) if kind == "turn_start" else _reply_handler(kind, "kept"))

    def long(ctx, data):
        if event == "raise":
            raise RuntimeError("x" * (limit - room))
        if event == "turn_start":
            data["added"] = "x" * (limit - room)
            return None
        return _reply_handler(event, "x" * (limit - room))(ctx, data)

    b.on_event(kind, long)
    host.admit(1, a)
    host.admit(2, b)
    monkeypatch.setattr(pig_sdk, "MAX_FRAME_SIZE", limit)
    host.event([[2, 1]], kind, args=SEGMENTS.get(kind, {"turnIndex": 1}))
    if event == "raise" or not room:
        host.state(2, "s1:r:1", "started", "segment")
        host.state(2, "s1:r:1", "completed", "segment")
    response = host.reply()
    assert response["error"]["message"].startswith("frame too large: ")
    assert response["result"] == {
        "input": {"taken": 2, "prefix": {"action": "transform", "text": "kept"}},
        "tool_call": {"taken": 2, "result": {"_pigToolCallResult": None, "_pigToolCallInput": {"text": "kept"}}},
        "turn_start": {"taken": 2},
    }[kind]
