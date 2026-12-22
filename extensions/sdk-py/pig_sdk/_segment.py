"""Ordered callbacks over one packed event request; only the host commits the prefix."""
from __future__ import annotations

from typing import Any, Callable

import pig_sdk as sdk


def invoke(ctx: sdk.Context, handler: Callable, data: dict, notification: bool) -> tuple[Any, dict | None]:
    """Preserve top-level notification edits even if the handler raises."""
    before = dict(data) if notification else None
    result = error = None
    if ctx._request_start is not None:
        ctx._request_start.begin()
    try:
        result = handler(ctx, data)
    except Exception as exc:  # The host reports this handler's error before advancing.
        error = {"message": str(exc)}
        if isinstance(exc, sdk.HostCallError) and exc._shell_exit is not None:
            error["shellExit"] = exc._shell_exit
    if before is not None and (edits := sdk._event_member_edits(data, before)):
        result = {"_pigEventEdits": edits} if error else {"_pigEventEdits": edits, "_pigEventResult": result}
    return result, error


def _transform(data: dict, prior: dict | None, result: dict) -> dict | None:
    """Fold only well-typed transforms. Other shapes need the host's ordinary decoder."""
    text, images = result.get("text"), result.get("images")
    if not isinstance(text, str):
        return None
    if images is not None:
        if not isinstance(images, list):
            return None
        for image in images:
            if not isinstance(image, dict) or not all(isinstance(image.get(key, ""), str) for key in ("data", "mimeType")):
                return None
        images = [{"type": "image", "data": image.get("data", ""), "mimeType": image.get("mimeType", "")} for image in images]
    if prior is None:
        prior = {"action": "transform"}
    prior["text"] = data["text"] = text
    if images is not None:
        # Preserve the host's key order, omit an empty list for the next callback,
        # but retain the explicit clear even after a later text-only transform.
        prior["images"] = images
        source, behavior = data.get("source"), data.get("streamingBehavior")
        kind = data.get("type")
        data.clear()
        data.update(type=kind, text=text)
        if images:
            data["images"] = images
        data["source"] = source
        if behavior is not None:
            data["streamingBehavior"] = behavior
    return prior


class _Segment:
    def __init__(self, lead: sdk.Context, req: dict):
        self.lead = lead
        self.cancel = sdk.ProviderSignal()
        self.event = req.get("event", "")
        self.data = req.get("args") or {}
        self.reply: dict[str, Any] = {"taken": 0}
        self.error: dict | None = None

    def advance(self, result: Any) -> bool:
        if result is None:
            return True
        # Validate and detach the return value while the callback still owns it.
        result = sdk._decode_frame(sdk._encode_frame(result))
        if self.event == "input":
            if isinstance(result, dict):
                action = result.get("action")
                if action == "continue":
                    return True
                if action == "handled":
                    self.reply["result"] = result
                    return False
                if action == "transform":
                    folded = _transform(self.data, self.reply.get("result"), result)
                    if folded is not None:
                        self.reply["result"] = folded
                        return True
            self.prefix()
        self.reply["result"] = result
        return False

    def prefix(self) -> None:
        if "result" in self.reply:
            self.reply["prefix"] = self.reply.pop("result")

    def call(self, ctx: sdk.Context, handler_id: int) -> bool:
        ext = ctx.extension
        self.reply["taken"] += 1
        before = ext._call_id
        more = False
        try:
            with ext._event_lock:
                handler = ext._event_handlers.get(handler_id)
            if handler is None:
                raise RuntimeError(f"unknown event handler {handler_id} for {self.event}")
            result, self.error = invoke(ctx, handler, sdk._clone_stream_value(self.data), self.event != "input")
            more = self.advance(result)
        except Exception as exc:  # Lookup and encoding failures belong to this handler.
            self.error = {"message": str(exc)}
        if self.error and self.event == "input":
            self.prefix()
        with ext._write_lock:
            parent = ctx._parent
            if self.error:
                ext._promote_segment_locked(parent)
            # A retained Context ends here, not when a later member returns.
            ctx._cancel_reason = ctx.cancellation_reason()
            ctx._reason_provider = None
            ext._finish_parent_locked(ctx.request_id, self.cancel if ctx is self.lead else None)
            if parent.segment == "promoted":
                ext._send_locked({"type": "request_state", "request_state": {"request_id": ctx.request_id, "state": "completed", "reason": "segment"}})
            # Calls outside Context (e.g. a registration) can change host state too.
            return more and not self.error and parent.segment in ("lead", "tail") and before == ext._call_id

    def tail(self, stream: int, index: int, handler: int) -> bool:
        source = self.lead._parent.socket
        member = source.peer(stream)
        if member is None:
            return False
        ext = member.borrow(self.cancel)
        if ext is None:
            return False
        try:
            req_id = f"s{source.stream}:{self.lead.request_id}:{index}"
            ctx = ext._arm_request({"id": req_id})
            ctx._parent.segment = "tail"
            ctx._request_start = ext._request_starts.reserve("event", req_id)

            def cancel() -> None:
                reason = self.lead.extension._active.get(self.lead.request_id, (None, None))[1]
                ext._cancel_request(req_id, reason)

            unsubscribe = self.cancel.subscribe(cancel)
            try:
                if self.cancel.is_set() or ext._shutdown.is_set() or member.closed:
                    with ext._write_lock:
                        ext._finish_parent_locked(req_id)
                    return False
                return self.call(ctx, handler)
            finally:
                unsubscribe()
                ctx._request_start.end()
        finally:
            member.release()


def dispatch(lead: sdk.Context, req: dict) -> None:
    if req.get("_stream_error"):
        lead.extension._respond(lead.request_id, {"taken": 1}, {"message": req["_stream_error"]})
        return
    segment = _Segment(lead, req)
    lead._parent.segment = "lead"
    if segment.call(lead, req.get("handler_id", 0)):
        for index, (stream, handler) in enumerate(req["segment"], 1):
            if segment.cancel.is_set() or not segment.tail(stream, index, handler):
                break
    lead.extension._respond(lead.request_id, segment.reply, segment.error)
