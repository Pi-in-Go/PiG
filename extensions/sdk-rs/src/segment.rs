// pig additive (D20): a segment shares its payload and response, not its handlers' request parents, mutable arguments or runtime state.
use super::{
    Context, ErrorInfo, EventSubscriber, Extension, RequestCancel, RequestMsg, RequestThreads,
    member_edits, member_snapshot,
};
use crate::host_subscriptions::LoadedGate;
use crate::request_start_order::{RequestStart, RequestStartOrder};
use serde::Serialize;
use serde_json::{Value, json};
use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};

type Active = Mutex<HashMap<String, RequestCancel>>;

pub(crate) struct Runtime {
    base: Context,
    events: EventSubscriber,
    active: Arc<Active>,
    starts: Arc<RequestStartOrder>,
    loaded: Arc<LoadedGate>,
    threads: Arc<RequestThreads>,
    stopped: AtomicBool,
}

impl Runtime {
    pub(super) fn new(
        base: &Context,
        ext: &Extension,
        active: &Arc<Active>,
        starts: &Arc<RequestStartOrder>,
        loaded: &Arc<LoadedGate>,
    ) -> Arc<Self> {
        Arc::new(Self {
            base: base.clone(),
            events: ext.events.clone(),
            active: active.clone(),
            starts: starts.clone(),
            loaded: loaded.clone(),
            threads: ext.provider_objects.workers.clone(),
            stopped: AtomicBool::new(false),
        })
    }

    pub(super) fn stop(&self) {
        self.stopped.store(true, Ordering::Release);
        self.base.conn.member().unwrap().unbind();
    }

    fn join(&self, id: String) -> Option<Tail<'_>> {
        // Shutdown takes this lock before cancelling and draining the member's workers. If a member is still loading, resume through its ordinary host queue.
        let mut active = self.active.lock().unwrap();
        if self.stopped.load(Ordering::Acquire)
            || !self.loaded.is_open()
            || self.base.conn.is_closed()
        {
            return None;
        }
        let cancel = RequestCancel::new();
        let ctx = self
            .base
            .clone_for_request(cancel.clone(), None, id.clone());
        ctx.conn.mark_tail(ctx.request_parent.as_ref().unwrap());
        active.insert(id, cancel.clone());
        self.threads.start();
        Some(Tail {
            runtime: self,
            start: self.starts.reserve(),
            ctx,
            cancel,
        })
    }
}

struct Tail<'a> {
    runtime: &'a Runtime,
    start: Arc<RequestStart>,
    ctx: Context,
    cancel: RequestCancel,
}

impl Drop for Tail<'_> {
    fn drop(&mut self) {
        self.start.end();
        self.runtime
            .active
            .lock()
            .unwrap()
            .remove(&self.ctx.request_id);
        self.runtime.threads.finish();
    }
}

#[derive(Default, Serialize)]
struct Reply {
    taken: usize,
    #[serde(skip_serializing_if = "Option::is_none")]
    result: Option<Value>,
    #[serde(skip_serializing_if = "Option::is_none")]
    prefix: Option<Value>,
    #[serde(skip)]
    error: Option<ErrorInfo>,
}

fn failure(message: String) -> ErrorInfo {
    ErrorInfo {
        code: None,
        message,
        shell_exit: None,
    }
}

pub(super) fn dispatch(
    lead: &Context,
    events: &EventSubscriber,
    active: &Active,
    req: &mut RequestMsg,
    start: Option<&RequestStart>,
) {
    let mut reply = Reply::default();
    let id = &lead.request_id;
    if let Some(message) = req.args_error.take().or_else(|| req.stream_error.take()) {
        reply.taken = 1;
        reply.error = Some(failure(message));
    } else {
        let event = req.event.as_deref().unwrap_or_default();
        let mut data = req
            .args
            .take()
            .unwrap_or_else(|| Value::Object(Default::default()));
        let handler = events.handler(req.handler_id);
        if let Some(start) = start {
            start.begin();
        }
        if reply.invoke(lead, handler, event, req.handler_id, &mut data, false) {
            let member = lead.conn.member().unwrap();
            // Detach the lead's retained Context. Cancellation on the lead now belongs to the flight and, while one is running, its current tail alone.
            let flight = RequestCancel::new();
            let mut more = {
                let mut active = active.lock().unwrap();
                let current = active.get_mut(id).unwrap();
                let more = !current.request_ended();
                *current = flight.clone();
                more
            };
            for (index, &[stream, handler]) in req.segment.iter().enumerate() {
                if !more {
                    break;
                }
                let Some(peer) = member.peer(stream) else {
                    break;
                };
                let tail_id = format!("s{}:{id}:{}", member.id, index + 1);
                let Some(tail) = peer.join(tail_id) else {
                    break;
                };
                let callback = peer.events.handler(handler);
                tail.start.begin();
                {
                    let mut active = active.lock().unwrap();
                    if flight.request_ended()
                        || tail.cancel.request_ended()
                        || peer.stopped.load(Ordering::Acquire)
                    {
                        tail.ctx
                            .conn
                            .finish_segment(tail.ctx.request_parent.as_ref().unwrap(), false);
                        break;
                    }
                    let mut forward = tail.cancel.clone();
                    forward.forwarded = Some((tail.ctx.conn.clone(), tail.ctx.request_id.clone()));
                    *active.get_mut(id).unwrap() = forward;
                }
                more = reply.invoke(
                    &tail.ctx,
                    callback,
                    event,
                    handler,
                    &mut data,
                    index + 1 == req.segment.len(),
                );
                let mut active = active.lock().unwrap();
                *active.get_mut(id).unwrap() = flight.clone();
                more &= !tail.cancel.request_ended();
            }
        }
    }
    let error = reply.error.take();
    let _ = lead.conn.respond_serialized(id, Some(reply), error);
}

impl Reply {
    fn invoke(
        &mut self,
        ctx: &Context,
        handler: Option<(Arc<super::EventHandler>, bool)>,
        event: &str,
        handler_id: u32,
        master: &mut Value,
        last: bool,
    ) -> bool {
        self.taken += 1;
        let before = ctx.conn.call_count();
        let mut data = if last { master.take() } else { master.clone() };
        let members = member_snapshot(Some(event), &data);
        let _binding = crate::host_helpers::bind(&ctx.conn);
        let result = match handler {
            None => Err(format!("unknown event handler {handler_id} for {event}")),
            Some((handler, lazy_branch)) if event == "session_before_compact" => {
                if lazy_branch {
                    let state = if let Some(token) = data
                        .get("_pigBranchEntriesToken")
                        .and_then(Value::as_str)
                        .map(str::to_string)
                    {
                        crate::context::CompactionBranchState::from_token(token)
                    } else {
                        let inline = data
                            .get("branchEntries")
                            .and_then(Value::as_array)
                            .cloned()
                            .unwrap_or_default();
                        crate::context::CompactionBranchState::from_inline(inline)
                    };
                    let mut ctx = ctx.clone();
                    ctx.compaction_branch = Some(Arc::new(state));
                    super::call_event_handler(&handler, &ctx, &mut data)
                } else if let Some(token) = data
                    .get("_pigBranchEntriesToken")
                    .and_then(Value::as_str)
                    .map(str::to_string)
                {
                    match ctx.load_compaction_branch_entries(&token) {
                        Ok(entries) => {
                            if let Value::Object(obj) = std::mem::take(&mut data) {
                                let mut entries = Some(entries);
                                let mut rebuilt = serde_json::Map::with_capacity(obj.len());
                                for (k, v) in obj {
                                    if k == "_pigBranchEntriesToken" {
                                        rebuilt.insert(
                                            "branchEntries".to_string(),
                                            Value::Array(entries.take().unwrap_or_default()),
                                        );
                                    } else {
                                        rebuilt.insert(k, v);
                                    }
                                }
                                data = Value::Object(rebuilt);
                            }
                            super::call_event_handler(&handler, ctx, &mut data)
                        }
                        Err(err) => Err(err.to_string()),
                    }
                } else {
                    super::call_event_handler(&handler, ctx, &mut data)
                }
            }
            Some((handler, _)) => super::call_event_handler(&handler, ctx, &mut data),
        };
        let mut result = result.unwrap_or_else(|message| {
            self.error = Some(failure(message));
            None
        });
        if let Some(members) = members {
            let edits = member_edits(&data, &members);
            if !edits.is_empty() {
                result = Some(json!({"_pigEventEdits": edits, "_pigEventResult": result}));
            }
        }
        let effect = ctx
            .conn
            .finish_segment(ctx.request_parent.as_ref().unwrap(), self.error.is_some());
        let more = !last && !effect && self.error.is_none() && before == ctx.conn.call_count();
        if event == "input" {
            if self.error.is_some() {
                self.prefix = self.result.take();
                return false;
            }
            if let Some(value) = result {
                return self.advance_input(value, master, more) && more;
            }
        } else if result.is_some() {
            self.result = result;
            return false;
        }
        more
    }

    fn advance_input(&mut self, mut value: Value, master: &mut Value, more: bool) -> bool {
        let action = value.get("action").and_then(Value::as_str).filter(|_| {
            (value["text"].is_null() || value["text"].is_string()) && valid_images(&value["images"])
        });
        match action {
            Some("continue") => return true,
            Some("handled") => {
                self.result = Some(value);
                return false;
            }
            Some("transform") if value["text"].is_string() => {
                let transform = self
                    .result
                    .get_or_insert_with(|| json!({"action":"transform"}));
                transform["text"] = value["text"].take();
                if more {
                    master["text"] = transform["text"].clone();
                }
                if let Some(images) = value.get_mut("images").and_then(Value::as_array_mut) {
                    // Match the host's image block, including field order. An explicit empty array clears the list but is omitted from the next handler's input.
                    for image in images.iter_mut() {
                        let mut block = json!({"type":"image"});
                        for key in ["data", "mimeType"] {
                            block[key] = image
                                .get_mut(key)
                                .filter(|v| v.is_string())
                                .map(Value::take)
                                .unwrap_or_else(|| Value::String(String::new()));
                        }
                        *image = block;
                    }
                    if more {
                        let mut next = Value::Object(Default::default());
                        next["type"] = master["type"].take();
                        next["text"] = master["text"].take();
                        if !images.is_empty() {
                            next["images"] = Value::Array(images.clone());
                        }
                        next["source"] = master["source"].take();
                        if let Some(behavior) = master.get_mut("streamingBehavior") {
                            next["streamingBehavior"] = behavior.take();
                        }
                        *master = next;
                    }
                    transform["images"] = Value::Array(std::mem::take(images));
                }
                return true;
            }
            _ => {}
        }
        // The ordinary host decoder owns coercion and malformed results, after applying the transforms already observed.
        self.prefix = self.result.take();
        self.result = Some(value);
        false
    }
}

fn valid_images(images: &Value) -> bool {
    images.is_null()
        || images.as_array().is_some_and(|items| {
            items.iter().all(|image| {
                image.is_object()
                    && ["data", "mimeType"]
                        .iter()
                        .all(|key| image.get(*key).is_none_or(|v| v.is_string() || v.is_null()))
            })
        })
}
