//! One handler's view of an event whose reply carries what the handler left of it, for an ordinary request and for a member of a packed segment.
use super::{Context, EventHandler, call_event_handler, event_message_edits, event_message_texts};
use crate::context::SystemPromptState;
use serde_json::{Value, json};
use std::sync::Arc;

pub(super) struct Outcome {
    pub reply: Value,
    pub error: Option<String>,
    /// The handler returned nothing, left the event as it received it and did not fail.
    pub quiet: bool,
}

pub(super) fn handles(event: &str) -> bool {
    matches!(
        event,
        "before_agent_start" | "tool_call" | "turn_end" | "agent_before_settle"
    )
}

/// Runs the handler over `data`, its own copy of the event. `folded` reports that an earlier handler of the segment edited the event. `start` runs once the event is ready, just before the handler.
pub(super) fn run(
    ctx: &Context,
    handler: Result<&EventHandler, String>,
    event: &str,
    data: &mut Value,
    folded: bool,
    start: impl FnOnce(),
) -> Outcome {
    let invoke = |ctx: &Context, data: &mut Value| {
        let handler = handler?;
        start();
        call_event_handler(handler, ctx, data)
    };
    let (mut reply, edited, result);
    match event {
        "before_agent_start" => {
            if let Some(options) = data.get_mut("systemPromptOptions") {
                normalize_options(options);
            }
            // The emission's shared options: the handler edits them through its event, and the reply carries them.
            let state = Arc::new(SystemPromptState::new(data));
            if folded {
                state.forget_rendered();
            }
            let mut ctx = ctx.clone();
            ctx.system_prompt = Some(state.clone());
            result = invoke(&ctx, data);
            // The options hold the context files and skills, so they travel back only when the handler left them different.
            let options = state.edited_options();
            edited = options.is_some();
            reply = match options {
                Some(options) => json!({
                    "_pigPromptSections": options.get("sections"),
                    "_pigPromptSelectedTools": options.get("selectedTools"),
                    "_pigPromptOptions": options,
                }),
                None => json!({}),
            };
            reply["_pigPromptResult"] = returned(&result);
        }
        "tool_call" => {
            // Pi's handler edits event.input in place and the runner reads it back (runner.ts emitToolCall). The host cannot share the value, so the reply carries the input the handler left when it differs from the one it received. serde_json compares maps without their member order, and moving a member is an edit in Pi (the tool runs with the object in its new order), so compare the JSON text.
            let before = member_text(data, "input");
            result = invoke(ctx, data);
            reply = json!({ "_pigToolCallResult": returned(&result) });
            edited = member_text(data, "input") != before;
            if edited {
                reply["_pigToolCallInput"] = data.get("input").cloned().unwrap_or(Value::Null);
            }
        }
        _ => {
            // pig additive (D19): preserve boundary mutations alongside handler errors. A turn_end handler also edits the turn's messages in place (Pi hands every handler the turn's message objects): the reply carries the ones it left different, beside the boundary members.
            let entries = member_text(data, "entries");
            let messages = event_message_texts(Some(event), data);
            result = invoke(ctx, data);
            reply = json!({
                "_pigBoundaryEntries": data.get("entries"),
                "_pigBoundaryResult": returned(&result),
            });
            let edits = messages
                .map(|before| event_message_edits(Some(event), data, &before))
                .unwrap_or_default();
            edited = !edits.is_empty() || member_text(data, "entries") != entries;
            if !edits.is_empty() {
                reply["_pigEventEdits"] = Value::Array(edits);
            }
        }
    }
    Outcome {
        reply,
        quiet: !edited && matches!(result, Ok(None | Some(Value::Null))),
        error: result.err(),
    }
}

fn returned(result: &Result<Option<Value>, String>) -> Value {
    result.as_ref().ok().cloned().flatten().unwrap_or_default()
}

fn member_text(data: &Value, name: &str) -> Option<String> {
    data.get(name).map(Value::to_string)
}

/// Pi's normalized options always carry every collection; the host omits an empty one.
fn normalize_options(options: &mut Value) {
    let Some(options) = options.as_object_mut() else {
        return;
    };
    for name in [
        "selectedTools",
        "hiddenTools",
        "promptGuidelines",
        "contextFiles",
        "skills",
    ] {
        options
            .entry(name)
            .or_insert_with(|| Value::Array(Vec::new()));
    }
    for name in ["toolSnippets", "toolGuidelines"] {
        options
            .entry(name)
            .or_insert_with(|| Value::Object(Default::default()));
    }
}

/// Carries what a handler left of the event, its `reply`, to the next handler of the segment in `data`, as Pi's one event object does (runner.ts emitToolCall, emitBeforeAgentStart, emitBoundary), and reports whether it could. A returned value ends the segment: the runner reads each handler's own. So does every trace a turn_end handler leaves, because the host projects a new context from its entries and applies its message edits.
pub(super) fn fold(event: &str, data: &mut Value, reply: &Value) -> bool {
    match event {
        "tool_call" => {
            let Some(input) = reply
                .get("_pigToolCallInput")
                .filter(|_| reply["_pigToolCallResult"].is_null())
            else {
                return false;
            };
            data["input"] = input.clone();
            true
        }
        "before_agent_start" => {
            let mut received = data["systemPromptOptions"].take();
            normalize_options(&mut received);
            let options = &reply["_pigPromptOptions"];
            let foldable = reply["_pigPromptResult"].is_null()
                && match (received.as_object(), options.as_object()) {
                    (Some(received), Some(options)) => {
                        received.keys().chain(options.keys()).all(|name| {
                            let (was, now) = (received.get(name), options.get(name));
                            was.map(Value::to_string) == now.map(Value::to_string)
                                || now.is_some_and(|now| folded_option(name, now))
                        })
                    }
                    _ => false,
                };
            data["systemPromptOptions"] = if foldable { options.clone() } else { received };
            foldable
        }
        _ => false,
    }
}

/// Whether the host stores an edit of the option as it stands. An edit of any other option, or to another kind of value, goes to the host before the next handler runs: the host checks it and names the handler that made it.
fn folded_option(name: &str, value: &Value) -> bool {
    let strings = |value: &Value| {
        value
            .as_array()
            .is_some_and(|items| items.iter().all(Value::is_string))
    };
    let map_of = |check: &dyn Fn(&Value) -> bool| {
        value
            .as_object()
            .is_some_and(|members| members.values().all(check))
    };
    match name {
        "customPrompt" | "forceSystemPrompt" | "appendSystemPrompt" => value.is_string(),
        "selectedTools" | "promptGuidelines" => strings(value),
        "toolSnippets" => map_of(&Value::is_string),
        "toolGuidelines" => map_of(&strings),
        _ => false,
    }
}

/// The reply that stands for every handler so far, as if one had made all the edits.
pub(super) fn merge(prior: Option<Value>, reply: Value) -> Value {
    let Some(mut merged) = prior else {
        return reply;
    };
    if let (Some(merged), Value::Object(reply)) = (merged.as_object_mut(), reply) {
        merged.extend(reply);
    }
    merged
}
