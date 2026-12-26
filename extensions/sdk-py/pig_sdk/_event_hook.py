"""One handler's view of an event whose reply carries what the handler left of it, for an ordinary request and for a member of a packed segment."""
from __future__ import annotations

from typing import Any, Callable

import pig_sdk as sdk

# The host sends no segment of agent_before_settle.
SEGMENT_EVENTS = frozenset({"before_agent_start", "tool_call", "turn_end"})
EVENTS = SEGMENT_EVENTS | {"agent_before_settle"}


# Pi's normalized options always carry every collection; the host omits an empty one.
_COLLECTIONS: dict[str, type] = {"selectedTools": list, "hiddenTools": list, "toolSnippets": dict, "toolGuidelines": dict, "promptGuidelines": list, "contextFiles": list, "skills": list}


def run(ctx: sdk.Context, handler: Callable, event: str, data: dict[str, Any], folded: bool = False) -> tuple[dict[str, Any], dict[str, Any] | None, bool]:
    """Run ``handler`` over ``data``, its own copy of the event. Return the reply, the handler's error and whether the handler was quiet: it returned nothing, left the event as it received it and did not fail. ``folded`` reports that an earlier handler of the segment edited the event."""
    data, answer = _open(ctx, event, data)
    if folded and ctx._system_prompt is not None:
        # The host rendered the event's prompt for the options before that edit.
        ctx._system_prompt._key = None
    result = error = None
    if ctx._request_start is not None:
        ctx._request_start.begin()
    try:
        result = handler(ctx, data)
    except Exception as exc:  # noqa: BLE001 - The reply keeps the edits beside the handler's error.
        error = {"message": str(exc)}
    reply, edited, failure = answer(result)
    error = error or failure
    return reply, error, result is None and not edited and error is None


_Answer = Callable[[Any], tuple[dict[str, Any], bool, dict[str, Any] | None]]


def _open(ctx: sdk.Context, event: str, data: dict[str, Any]) -> tuple[dict[str, Any], _Answer]:
    """The event the handler receives, and the function that answers for its result: the reply, whether the event was edited, and an edit's own failure."""
    if event == "before_agent_start":
        return _open_before_agent_start(ctx, data)
    if event == "tool_call":
        return data, _open_tool_call(data)
    return data, _open_boundary(event, data)


def _open_boundary(event: str, data: dict[str, Any]) -> _Answer:
    # pig additive (D19): preserve boundary mutations alongside handler errors. A turn_end handler also edits the turn's messages in place (Pi hands every handler the turn's message objects): the reply carries the ones it left different, beside the boundary members.
    messages = sdk._event_edit_messages(event, data)
    before = sdk._snapshot_event_messages(messages)
    entries_before = sdk._json_text(data.get("entries", []))

    def answer(result: Any) -> tuple[dict[str, Any], bool, dict[str, Any] | None]:
        # The entries the handler left in data["entries"], assigned or edited in place, as the Go, Rust and Lisp SDKs carry them (v0.3.0, v0.7.0); the Node runtime follows Pi, which does not (runner.ts emitBoundary).
        entries = data.get("entries", [])
        reply = {"_pigBoundaryEntries": entries, "_pigBoundaryResult": result}
        edited = sdk._json_text(entries) != entries_before
        try:
            edits = sdk._event_message_edits(messages, before)
        except Exception as exc:  # noqa: BLE001 - A message that cannot be written is the handler's error.
            return reply, True, {"message": str(exc)}
        if edits:
            reply["_pigEventEdits"] = edits
        return reply, edited or bool(edits), None

    return answer


def _open_tool_call(data: dict[str, Any]) -> _Answer:
    # Pi's handler edits event.input in place and the runner reads it back (runner.ts emitToolCall). The host cannot share the dict, so the reply carries the input the handler left when it differs from the one it received, member order included, even if the handler failed. The tool runs with the object the event carried (agent-loop.ts prepareToolCall), so assigning a new dict to data["input"] changes nothing the tool receives.
    tool_input = data.get("input")
    before = sdk._json_text(tool_input)

    def answer(result: Any) -> tuple[dict[str, Any], bool, dict[str, Any] | None]:
        reply = {"_pigToolCallResult": result}
        if sdk._json_text(tool_input) != before:
            reply["_pigToolCallInput"] = tool_input
        # A new dict assigned to data["input"] is the input the next handlers read (runner.ts emitToolCall hands them the one event); the tool keeps the dict it carried.
        if data.get("input") is not tool_input:
            reply["_pigToolCallEventInput"] = data.get("input")
        return reply, len(reply) > 1, None

    return answer


def _open_before_agent_start(ctx: sdk.Context, data: dict[str, Any]) -> tuple[dict[str, Any], _Answer]:
    options = data["systemPromptOptions"]
    for name, empty in _COLLECTIONS.items():
        options.setdefault(name, empty())
    prompt = ctx._system_prompt = sdk._SystemPrompt(ctx, options, data.get("systemPrompt"))

    def answer(result: Any) -> tuple[dict[str, Any], bool, dict[str, Any] | None]:
        reply = prompt.reply(result)
        return reply, len(reply) > 1, None

    return sdk._BeforeAgentStartEvent(data, prompt), answer


def _is_string(value: Any) -> bool:
    return isinstance(value, str)


def _is_strings(value: Any) -> bool:
    return isinstance(value, list) and all(map(_is_string, value))


def _map_of(check: Callable[[Any], bool]) -> Callable[[Any], bool]:
    return lambda value: isinstance(value, dict) and all(map(check, value.values()))


# The options an edit of which the host stores as it stands, with the kind of value it stores. An edit of any other option, or to another kind of value, goes to the host before the next handler runs: the host checks it and names the handler that made it.
_FOLDED_OPTIONS: dict[str, Callable[[Any], bool]] = {
    "customPrompt": _is_string,
    "forceSystemPrompt": _is_string,
    "appendSystemPrompt": _is_string,
    "selectedTools": _is_strings,
    "toolSnippets": _map_of(_is_string),
    "toolGuidelines": _map_of(_is_strings),
    "promptGuidelines": _is_strings,
}


def fold(event: str, data: dict[str, Any], reply: dict[str, Any]) -> bool:
    """Carry what a handler left of the event, its decoded ``reply``, to the next handler of the segment in ``data``, as Pi's one event object does (runner.ts emitToolCall, emitBeforeAgentStart, emitBoundary), and return whether it could. A returned value ends the segment: the runner reads each handler's own. So does every trace a turn_end handler leaves, because the host projects a new context from its entries and applies its message edits."""
    if event == "tool_call":
        if reply["_pigToolCallResult"] is not None or "_pigToolCallEventInput" in reply:
            return False
        data["input"] = reply["_pigToolCallInput"]
        return True
    if event == "turn_end":
        return False
    if reply["_pigPromptResult"] is not None:
        return False
    options, received = reply["_pigPromptOptions"], dict(data["systemPromptOptions"])
    for name, empty in _COLLECTIONS.items():
        received.setdefault(name, empty())
    for name in received.keys() | options.keys():
        if name in received and name in options and sdk._json_text(received[name]) == sdk._json_text(options[name]):
            continue
        if name not in _FOLDED_OPTIONS or not _FOLDED_OPTIONS[name](options.get(name)):
            return False
    data["systemPromptOptions"] = options
    return True


def merge(prior: dict[str, Any] | None, reply: dict[str, Any]) -> dict[str, Any]:
    """The reply that stands for every handler so far, as if one had made all the edits."""
    return {**(prior or {}), **reply}
