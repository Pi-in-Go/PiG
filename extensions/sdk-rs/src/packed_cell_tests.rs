use super::{BROADCAST, EOF};
use crate::{Extension, report_load_failure};
use serde_json::{Value, json};
use std::io::{Read, Write};
use std::os::unix::net::{UnixListener, UnixStream};
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::mpsc;
use std::thread::{self, JoinHandle};
use std::time::Duration;

struct Host {
    path: String,
    socket: UnixStream,
}

impl Host {
    fn parked() -> Self {
        static NEXT: AtomicU32 = AtomicU32::new(0);
        let (process, unique) = (std::process::id(), NEXT.fetch_add(1, Ordering::Relaxed));
        let path = std::env::temp_dir().join(format!("pig-cell-{process}-{unique}.sock"));
        let listener = UnixListener::bind(&path).unwrap();
        let path = path.to_str().unwrap().to_owned();
        report_load_failure(&format!("pig-cell:1:1:{path}")).unwrap();
        let (socket, _) = listener.accept().unwrap();
        std::fs::remove_file(&path).unwrap();
        socket
            .set_read_timeout(Some(Duration::from_secs(5)))
            .unwrap();
        let mut host = Self { path, socket };
        host.expect(EOF | 1, "eof");
        host
    }

    fn admit(&mut self, id: u32, group: u32, ext: Extension) -> JoinHandle<()> {
        let path = format!("pig-cell:{id}:{group}:{}", self.path);
        let handle = thread::spawn(move || ext.run_with_socket(&path).unwrap());
        self.expect(id, "register");
        self.send(
            id,
            json!({"type":"ready", "ready":{"cwd": format!("member-{id}"), "mode":"rpc"}}),
        );
        handle
    }

    fn send(&mut self, route: u32, value: Value) {
        let body = serde_json::to_vec(&value).unwrap();
        self.socket
            .write_all(&(4 + body.len() as u32).to_be_bytes())
            .unwrap();
        self.socket.write_all(&route.to_be_bytes()).unwrap();
        self.socket.write_all(&body).unwrap();
    }

    fn expect(&mut self, route: u32, kind: &str) -> Value {
        let mut header = [0; 8];
        self.socket.read_exact(&mut header).unwrap();
        let size = u32::from_be_bytes(header[..4].try_into().unwrap());
        assert_eq!(u32::from_be_bytes(header[4..].try_into().unwrap()), route);
        if kind == "eof" {
            assert_eq!(size, 4);
            return Value::Null;
        }
        let mut bytes = vec![0; (size - 4) as usize];
        self.socket.read_exact(&mut bytes).unwrap();
        let frame: Value = serde_json::from_slice(&bytes).unwrap();
        assert_eq!(frame["type"], kind, "{frame}");
        frame
    }

    fn state(&mut self, route: u32, id: &str, state: &str, reason: Value) {
        let frame = self.expect(route, "request_state");
        let report = &frame["request_state"];
        assert_eq!(report["request_id"], id);
        assert_eq!(report["state"], state);
        assert_eq!(report["reason"], reason);
    }

    /// The next frame of `kind`, past the request states before it.
    fn next(&mut self, kind: &str) -> Value {
        loop {
            let mut header = [0; 8];
            self.socket.read_exact(&mut header).unwrap();
            let size = u32::from_be_bytes(header[..4].try_into().unwrap());
            let mut bytes = vec![0; (size - 4) as usize];
            self.socket.read_exact(&mut bytes).unwrap();
            let frame: Value = serde_json::from_slice(&bytes).unwrap();
            if frame["type"] == kind {
                return frame;
            }
            assert_eq!(frame["type"], "request_state", "{frame}");
        }
    }

    fn answer(&mut self, route: u32, call: &Value, result: Value) {
        self.send(
            route,
            json!({"type":"call_result","id":call["id"],"call_result":{"result":result}}),
        );
    }

    fn finish(&mut self, route: u32, handle: JoinHandle<()>) {
        self.send(route, json!({"type":"shutdown"}));
        self.expect(EOF | route, "eof");
        handle.join().unwrap();
    }
}

#[test]
fn segment_applies_group_state_and_stream_deltas_without_sharing_mutations() {
    let mut host = Host::parked();
    let mut first = Extension::new("lead");
    first.on_event("message_update", |_, value| {
        value["message"]["text"] = json!("private");
        None
    });
    let mut second = Extension::new("tail");
    let (tx, rx) = mpsc::channel();
    second.on_event_result("message_update", move |ctx, value| {
        tx.send((ctx.session_name(), value["message"]["text"].clone()))
            .unwrap();
        if value["message"]["text"] == "first!" {
            value["published"] = value["message"]["text"].take();
            return Err("after edit".into());
        }
        Ok(None)
    });
    let lead = host.admit(2, 2, first);
    let tail = host.admit(3, 2, second);
    let foreign = host.admit(4, 4, Extension::new("other"));
    for (group, revision, name) in [(2, 2, "right"), (2, 1, "old"), (4, 3, "foreign")] {
        host.send(
            BROADCAST | group,
            json!({"type":"notify", "notify":{"method":"state_update", "args":{
                "state_revision":revision,"members":[{"stream":3}],"pages":null,
                "state":{"session":{"sessionName":name}}
            }}}),
        );
    }
    for (id, expected) in [("a", "first"), ("b", "first!")] {
        let mut request = json!({"method":"event", "event":"message_update", "handler_id":1, "segment":[[3,1],[4,1]]});
        if id == "a" {
            request["stream"] = json!({"seq":1});
            request["args"] = json!({"message":{"text":"first"}});
        } else {
            request["stream"] = json!({"seq":2,"base":1,"ops":[{"op":"append", "path":["message","text"],"value":"!"}]});
        }
        host.send(2, json!({"type":"request", "id":id, "request":request}));
        host.state(2, id, "started", Value::Null);
        if id == "b" {
            host.state(3, "s2:b:1", "started", json!("segment"));
            host.state(3, "s2:b:1", "completed", json!("segment"));
        }
        host.state(2, id, "completed", Value::Null);
        let frame = host.expect(2, "response");
        if id == "a" {
            assert_eq!(frame["response"]["result"], json!({"taken":2}));
        } else {
            assert_eq!(frame["response"]["error"]["message"], "after edit");
            assert_eq!(frame["response"]["result"]["taken"], 2);
            assert_eq!(
                frame["response"]["result"]["result"]["_pigEventEdits"],
                json!([{"member":"published","value":"first!"}])
            );
        }
        assert_eq!(
            rx.recv_timeout(Duration::from_secs(1)).unwrap(),
            ("right".into(), json!(expected))
        );
    }
    host.finish(2, lead);
    host.finish(3, tail);
    host.finish(4, foreign);
    let next = host.admit(5, 5, Extension::new("next"));
    host.send(2, json!({"type":"shutdown"}));
    host.send(
        5 | (2 << 30),
        json!({"type":"ping", "ping":{"nonce":"live"}}),
    );
    assert_eq!(host.expect(5, "pong")["pong"]["nonce"], "live");
    host.finish(5, next);
}

#[test]
fn private_log_pages_append_without_replacing_shared_identity() {
    let mut host = Host::parked();
    let mut first = Extension::new("lead");
    first.on_event("agent_start", |_, _| None);
    let mut second = Extension::new("tail");
    second.on_event("agent_start", |ctx, _| {
        let entries = ctx.get_entries().unwrap();
        let ids: Vec<_> = entries.iter().map(|entry| &entry["id"]).collect();
        Some(json!({"ids":ids,"name":ctx.session_name()}))
    });
    let lead = host.admit(2, 2, first);
    let tail = host.admit(3, 2, second);
    host.send(
        3,
        json!({"type":"notify","notify":{"method":"state_update","args":{
            "state":{"session":{"sessionId":"s","sessionName":"old"}}
        }}}),
    );
    host.send(
        3,
        json!({"type":"request","id":"subscribe","request":{
            "method":"event","event":"agent_start","handler_id":1,"args":{}
        }}),
    );
    host.state(3, "subscribe", "started", Value::Null);
    for complete in [false, true] {
        host.state(3, "subscribe", "blocked", json!("host_call"));
        let watch = host.expect(3, "call");
        assert_eq!(watch["call"]["method"], "watchSessionLog");
        assert_eq!(
            watch["call"]["args"]["complete"]
                .as_bool()
                .unwrap_or_default(),
            complete
        );
        host.answer(3, &watch, json!({"entryCount":0,"entries":[]}));
        host.state(3, "subscribe", "progress", Value::Null);
    }
    host.state(3, "subscribe", "completed", Value::Null);
    assert_eq!(
        host.expect(3, "response")["response"]["result"],
        json!({"ids":[],"name":"old"})
    );
    host.send(
        BROADCAST | 2,
        json!({"type":"notify","notify":{"method":"state_update","args":{
            "state_revision":1,"members":[{"stream":2,"page":1},{"stream":3,"page":2}],
            "state":{"session":{"sessionId":"s","sessionName":"latest"}},
            "pages":[{"sessionId":"s","entryCount":1,"entriesAppended":[{"id":"other"}]},
                     {"sessionId":"s","entryCount":1,"entriesAppended":[{"id":"a"}]}]
        }}}),
    );
    host.send(
        BROADCAST | 2,
        json!({"type":"notify","notify":{"method":"state_update","args":{
            "state_revision":2,"members":[{"stream":3,"page":1}],
            "pages":[{"sessionId":"s","entryCount":2,"entriesAppended":[{"id":"b","parentId":"a"}]}]
        }}}),
    );
    host.send(
        2,
        json!({"type":"request","id":"read","request":{
            "method":"event","event":"agent_start","handler_id":1,"args":{},"segment":[[3,1],[2,1]]
        }}),
    );
    host.state(2, "read", "started", Value::Null);
    host.state(2, "read", "completed", Value::Null);
    let result = host.expect(2, "response");
    assert_eq!(
        result["response"]["result"],
        json!({"taken":2,"result":{"ids":["a","b"],"name":"latest"}})
    );
    host.finish(2, lead);
    host.finish(3, tail);
}

#[test]
fn factory_helpers_reuse_their_route_for_registration_or_failure() {
    let mut host = Host::parked();
    for id in [2, 3] {
        let path = format!("pig-cell:{id}:{id}:{}", host.path);
        let factory = {
            let path = path.clone();
            thread::spawn(move || {
                let _guard = crate::extension::registration_tests::env_lock()
                    .lock()
                    .unwrap();
                let saved = std::env::var_os("PIG_EXT_SOCKET");
                unsafe { std::env::set_var("PIG_EXT_SOCKET", path) };
                let answer = crate::parse_date("today");
                unsafe {
                    match saved {
                        Some(saved) => std::env::set_var("PIG_EXT_SOCKET", saved),
                        None => std::env::remove_var("PIG_EXT_SOCKET"),
                    }
                }
                answer.unwrap()
            })
        };
        let call = host.expect(id, "call");
        assert_eq!(call["call"]["method"], "date.parse");
        host.answer(id, &call, json!({"ms":123}));
        assert_eq!(factory.join().unwrap(), Some(123.0));
        if id == 2 {
            report_load_failure(&path).unwrap();
            host.expect(EOF | id, "eof");
        } else {
            let handle = host.admit(id, id, Extension::new("loaded"));
            host.finish(id, handle);
        }
    }
}

#[test]
fn tail_effect_uses_updated_session_and_retained_context_loses_parent() {
    let mut host = Host::parked();
    let mut first = Extension::new("lead");
    first.on_event("input", |_, _| None);
    let mut second = Extension::new("tail");
    let (tx, rx) = mpsc::channel();
    second.on_event("input", move |ctx, _| {
        ctx.notify("now", "info");
        tx.send(ctx.clone()).unwrap();
        Some(json!({"action":"transform","text":ctx.session_name()}))
    });
    let lead = host.admit(2, 2, first);
    let tail = host.admit(3, 2, second);
    host.send(2, json!({"type":"request","id":"r","request":{
        "method":"event","event":"input","handler_id":1,"args":{"text":"x"},"segment":[[3,1],[2,1]]
    }}));
    host.state(2, "r", "started", Value::Null);
    host.state(3, "s2:r:1", "started", json!("segment"));
    let call = host.expect(3, "call");
    assert_eq!(call["call"]["parent_request_id"], "s2:r:1");
    host.send(3, json!({"type":"notify","notify":{"method":"state_update","args":{"state":{"session":{"sessionName":"new"}}}}}));
    host.answer(3, &call, Value::Null);
    host.state(3, "s2:r:1", "completed", json!("segment"));
    host.state(2, "r", "completed", Value::Null);
    let response = host.expect(2, "response");
    assert_eq!(
        response["response"]["result"],
        json!({"taken":2,"result":{"action":"transform","text":"new"}})
    );
    let retained = rx.recv_timeout(Duration::from_secs(1)).unwrap();
    let caller = thread::spawn(move || retained.notify("later", "info"));
    let later = host.expect(3, "call");
    assert_eq!(later["call"]["timer"], true);
    assert!(later["call"].get("parent_request_id").is_none());
    host.answer(3, &later, Value::Null);
    caller.join().unwrap();
    host.finish(2, lead);
    host.finish(3, tail);
}

#[test]
fn promoted_tail_calls_and_cancellation_use_its_parent_and_preserve_input_prefix() {
    let mut host = Host::parked();
    let mut first = Extension::new("lead");
    first.on_event("input", |_, _| {
        Some(json!({"action":"transform", "text":"one", "images":[]}))
    });
    first.on_event("input", |_, _| {
        Some(json!({"action":"transform", "text":"two"}))
    });
    let mut second = Extension::new("tail");
    second.on_event_result("input", |ctx, data| {
        assert_eq!(data["text"], "two");
        assert!(data.get("images").is_none());
        let result = ctx.get_flag("ask");
        assert!(result.is_err());
        assert!(ctx.is_cancelled());
        Err(ctx.cancellation_reason().unwrap())
    });
    let lead = host.admit(2, 2, first);
    let tail = host.admit(3, 2, second);
    host.send(
        2,
        json!({"type":"request","id":"r", "request":{
            "method":"event","event":"input","handler_id":1,"segment":[[2,2],[3,1],[2,1]],
            "args":{"type":"input","text":"zero","source":"user","images":[{"data":"x"}]}
        }}),
    );
    host.state(2, "r", "started", Value::Null);
    host.state(3, "s2:r:2", "started", json!("segment"));
    host.state(3, "s2:r:2", "blocked", json!("host_call"));
    let call = host.expect(3, "call");
    assert_eq!(call["call"]["parent_request_id"], "s2:r:2");
    assert_eq!(call["call"]["method"], "getFlag");
    host.send(
        2,
        json!({"type":"cancel", "cancel":{"request_id":"r", "reason":"stopped"}}),
    );
    host.state(3, "s2:r:2", "progress", Value::Null);
    host.state(3, "s2:r:2", "completed", json!("segment"));
    host.state(2, "r", "completed", Value::Null);
    let reply = host.expect(2, "response");
    assert_eq!(reply["response"]["error"]["message"], "stopped");
    assert_eq!(
        reply["response"]["result"],
        json!({"taken":3,"prefix":{"action":"transform","text":"two","images":[]}})
    );
    host.finish(3, tail);
    host.finish(2, lead);
}

#[test]
fn stalled_member_does_not_block_sibling_or_ping() {
    let mut host = Host::parked();
    let stalled = super::Member::connect(&format!("2:1:{}", host.path)).unwrap();
    let sibling = super::Member::connect(&format!("3:1:{}", host.path)).unwrap();

    let burst = 64; // exceeds the old 32-frame wait point
    for i in 0..burst {
        host.send(
            2,
            json!({"type":"notify","notify":{"method":"burst","args":{"i":i}}}),
        );
    }

    host.send(
        3 | (2 << 30),
        json!({"type":"ping","ping":{"nonce":"alive"}}),
    );
    assert_eq!(host.expect(3, "pong")["pong"]["nonce"], "alive");

    host.send(3, json!({"type":"notify","notify":{"method":"sibling"}}));
    let sibling_env = sibling.receive().unwrap();
    assert_eq!(sibling_env.notify.unwrap().method, "sibling");

    for i in 0..burst {
        let env = stalled.receive().unwrap();
        assert_eq!(env.notify.unwrap().args.unwrap()["i"], i);
    }

    stalled.close();
    host.expect(EOF | 2, "eof");
    sibling.close();
    host.expect(EOF | 3, "eof");
}

#[test]
fn backlog_overflow_closes_only_stalled_member() {
    let mut host = Host::parked();
    let stalled = super::Member::connect(&format!("2:1:{}", host.path)).unwrap();
    let sibling = super::Member::connect(&format!("3:1:{}", host.path)).unwrap();

    for i in 0..=super::MAX_MEMBER_BACKLOG_FRAMES {
        host.send(
            2,
            json!({"type":"notify","notify":{"method":"flood","args":{"i":i}}}),
        );
    }

    host.expect(EOF | 2, "eof");
    assert!(stalled.receive().is_err());

    host.send(
        3 | (2 << 30),
        json!({"type":"ping","ping":{"nonce":"healthy"}}),
    );
    assert_eq!(host.expect(3, "pong")["pong"]["nonce"], "healthy");

    host.send(3, json!({"type":"notify","notify":{"method":"after"}}));
    assert_eq!(sibling.receive().unwrap().notify.unwrap().method, "after");

    sibling.close();
    host.expect(EOF | 3, "eof");
}

// Pi awaits every tool_call handler through the run's abort (agent-loop.ts prepareToolCall), which fires the handler's signal, fails no host call and skips no handler.
#[test]
fn signal_only_cancel_reaches_the_running_and_every_later_member() {
    let mut host = Host::parked();
    let (seen, observed) = mpsc::channel();
    let (contexts, retained) = mpsc::channel();
    let mut first = Extension::new("lead");
    let lead_context = contexts.clone();
    first.on_event_result("tool_call", move |ctx, _| {
        lead_context.send(ctx.clone()).unwrap();
        Ok(None)
    });
    let mut second = Extension::new("tail");
    let running = contexts.clone();
    let signal = seen.clone();
    second.on_event_result("tool_call", move |ctx, _| {
        running.send(ctx.clone()).unwrap();
        while !ctx.is_cancelled() {
            thread::yield_now();
        }
        signal.send(ctx.cancellation_reason()).unwrap();
        Ok(None)
    });
    let signal = seen.clone();
    second.on_event_result("tool_call", move |ctx, _| {
        assert!(ctx.is_cancelled());
        signal.send(ctx.cancellation_reason()).unwrap();
        Ok(None)
    });
    second.on_event_result("tool_call", move |ctx, data| {
        contexts.send(ctx.clone()).unwrap();
        data["input"]["text"] = json!(ctx.get_editor_text().map_err(|err| err.to_string())?);
        assert!(ctx.is_cancelled());
        seen.send(ctx.cancellation_reason()).unwrap();
        Ok(None)
    });
    let lead = host.admit(2, 2, first);
    let tail = host.admit(3, 2, second);
    let wait = Duration::from_secs(5);
    let aborted = Some("run aborted".to_string());
    let cancel = json!({"type":"cancel","cancel":{"request_id":"r","reason":"run aborted","signal_only":true}});
    let request = |segment: Value| {
        json!({"type":"request","id":"r","request":{
            "method":"event","event":"tool_call","handler_id":1,"args":{"input":{"text":""}},"segment":segment
        }})
    };

    host.send(2, request(json!([[3, 1], [3, 2]])));
    host.state(2, "r", "started", Value::Null);
    let first_context = retained.recv_timeout(wait).unwrap();
    retained.recv_timeout(wait).unwrap();
    host.send(2, cancel.clone());
    host.state(2, "r", "completed", Value::Null);
    let response = host.expect(2, "response");
    assert_eq!(response["response"]["result"], json!({"taken":3}));
    assert_eq!(response["response"]["error"], Value::Null);
    for _ in 0..2 {
        assert_eq!(observed.recv_timeout(wait).unwrap(), aborted);
    }
    assert!(!first_context.is_cancelled());

    host.send(2, request(json!([[3, 3], [3, 2]])));
    host.state(2, "r", "started", Value::Null);
    host.state(3, "s2:r:1", "started", json!("segment"));
    let call = host.next("call");
    retained.recv_timeout(wait).unwrap();
    let running = retained.recv_timeout(wait).unwrap();
    host.send(2, cancel);
    while !running.is_cancelled() {
        thread::yield_now();
    }
    host.answer(3, &call, json!({"text":"answered"}));
    let response = host.next("response");
    assert_eq!(
        response["response"]["result"],
        json!({"taken":2,"result":{"_pigToolCallResult":null,"_pigToolCallInput":{"text":"answered"}}})
    );
    assert_eq!(observed.recv_timeout(wait).unwrap(), aborted);
    host.finish(2, lead);
    host.finish(3, tail);
}

// Pi accumulates the entries and the continue of every turn_end handler, also past one that fails (runner.ts emitBoundary). The runner does that, so a returned continue ends the segment.
#[test]
fn a_boundary_segment_ends_at_a_continue() {
    let mut host = Host::parked();
    let mut first = Extension::new("lead");
    first.on_event_result("turn_end", |_, _| Ok(Some(json!({"continue":true}))));
    let mut second = Extension::new("tail");
    second.on_event_result("turn_end", |_, _| {
        Err("ran before the runner read the continue".to_string())
    });
    let lead = host.admit(2, 2, first);
    let tail = host.admit(3, 2, second);
    host.send(2, json!({"type":"request","id":"r","request":{
        "method":"event","event":"turn_end","handler_id":1,"args":{"message":{},"toolResults":[],"entries":[],"continue":false},"segment":[[3,1],[2,1]]
    }}));
    host.state(2, "r", "started", Value::Null);
    host.state(2, "r", "completed", Value::Null);
    assert_eq!(
        host.expect(2, "response")["response"]["result"],
        json!({"taken":1,"result":{"_pigBoundaryEntries":[],"_pigBoundaryResult":{"continue":true}}})
    );
    host.finish(2, lead);
    host.finish(3, tail);
}

#[test]
fn a_folded_prompt_is_rendered_for_the_edited_options() {
    let mut host = Host::parked();
    let mut first = Extension::new("lead");
    first.on_before_agent_start(|_, event| {
        event.edit_system_prompt_options(|options| options["appendSystemPrompt"] = json!("edited"));
        Ok(None)
    });
    let mut second = Extension::new("tail");
    second.on_before_agent_start(|_, event| {
        let prompt = event.system_prompt().map_err(|err| err.to_string())?;
        Ok(Some(json!({ "systemPrompt": prompt })))
    });
    let lead = host.admit(2, 2, first);
    let tail = host.admit(3, 2, second);
    host.send(2, json!({"type":"request","id":"r","request":{
        "method":"event","event":"before_agent_start","handler_id":1,"args":{"prompt":"hi","systemPrompt":"stale","systemPromptOptions":{"sections":{}}},"segment":[[3,1],[2,1]]
    }}));
    let call = host.next("call");
    assert_eq!(call["call"]["method"], "renderSystemPrompt");
    assert_eq!(
        call["call"]["args"]["options"]["appendSystemPrompt"],
        "edited"
    );
    host.answer(3, &call, json!({"prompt":"fresh"}));
    let response = host.next("response");
    let result = &response["response"]["result"];
    assert_eq!(result["taken"], 2);
    assert_eq!(
        result["result"]["_pigPromptOptions"]["appendSystemPrompt"],
        "edited"
    );
    assert_eq!(
        result["result"]["_pigPromptResult"],
        json!({"systemPrompt":"fresh"})
    );
    host.finish(2, lead);
    host.finish(3, tail);
}

/// One event of each kind of segment, with the payload of a request for it.
fn segments() -> [(&'static str, Value); 3] {
    [
        ("input", json!({"type":"input","text":"start"})),
        ("message_update", json!({"message":{}})),
        ("tool_call", json!({"input":{"text":""}})),
    ]
}

fn segment_request(event: &str, args: &Value, lead: u32, segment: Value) -> Value {
    json!({"type":"request","id":"r","request":{
        "method":"event","event":event,"handler_id":lead,"args":args,"segment":segment
    }})
}

// The host refreshes a member's state before each ordinary request, so a frame of any member of the cell that can change it ends the segment, whichever handler was running. A frame sent before the segment began does not.
#[test]
fn a_frame_of_any_member_ends_the_segment() {
    for (event, args) in segments() {
        for frame in ["call", "notify", "widget_push"] {
            let mut host = Host::parked();
            let (contexts, retained) = mpsc::channel::<crate::Context>();
            let retained = std::sync::Mutex::new(retained);
            let mut first = Extension::new("lead");
            first.on_event_result(event, move |ctx, _| {
                contexts.send(ctx.clone()).unwrap();
                Ok(None)
            });
            let mut second = Extension::new("tail");
            second.on_event_result(event, move |_, _| {
                let sibling = retained.lock().unwrap().recv().unwrap();
                let send = move || match frame {
                    "call" => sibling
                        .conn
                        .begin_call_for(None, "setThinkingLevel", None)
                        .map(|_| ()),
                    "notify" => sibling.conn.notify("probe", None),
                    _ => sibling.conn.write_envelope(&crate::protocol::Envelope {
                        msg_type: "widget_push".into(),
                        ..Default::default()
                    }),
                };
                thread::spawn(send).join().unwrap().unwrap();
                Ok(None)
            });
            second.on_event_result(event, |_, _| Ok(None));
            let lead = host.admit(2, 2, first);
            let tail = host.admit(3, 2, second);
            host.send(2, segment_request(event, &args, 1, json!([[3, 1], [3, 2]])));
            host.next(frame);
            let response = host.next("response");
            assert_eq!(
                response["response"]["result"],
                json!({"taken":2}),
                "{event} {frame}"
            );
            host.send(2, segment_request(event, &args, 1, json!([[3, 2], [2, 1]])));
            let response = host.next("response");
            assert_eq!(
                response["response"]["result"],
                json!({"taken":3}),
                "{event} {frame}"
            );
            host.finish(2, lead);
            host.finish(3, tail);
        }
    }
}

#[test]
fn a_long_handler_ends_the_segment() {
    for (event, args) in segments() {
        let mut host = Host::parked();
        let mut first = Extension::new("lead");
        first.on_event_result(event, |_, _| {
            crate::extension::segment::TEST_HANDLER_LIMIT.set(true);
            thread::sleep(Duration::from_millis(40));
            Ok(None)
        });
        let mut second = Extension::new("tail");
        second.on_event_result(event, |_, _| Ok(None));
        let lead = host.admit(2, 2, first);
        let tail = host.admit(3, 2, second);
        host.send(2, segment_request(event, &args, 1, json!([[3, 1]])));
        let response = host.next("response");
        assert_eq!(
            response["response"]["result"],
            json!({"taken":1}),
            "{event}"
        );
        host.finish(2, lead);
        host.finish(3, tail);
    }
}

/// A handler that leaves `text` in its reply.
fn replying(
    event: &str,
    text: String,
) -> impl Fn(&crate::Context, &mut Value) -> Result<Option<Value>, String> + Send + Sync + 'static {
    let input = event == "input";
    move |_, data| {
        if input {
            return Ok(Some(json!({"action":"transform","text":text})));
        }
        data["input"]["text"] = json!(text);
        Ok(None)
    }
}

#[test]
fn a_large_reply_leaves_alone() {
    for (event, args) in segments() {
        if event == "message_update" {
            continue;
        }
        let mut host = Host::parked();
        let mut first = Extension::new("lead");
        first.on_event_result(event, replying(event, "x".repeat((1 << 20) + 1)));
        first.on_event_result(event, replying(event, "x".repeat(1 << 19)));
        let mut second = Extension::new("tail");
        second.on_event_result(event, |_, _| Ok(None));
        let lead = host.admit(2, 2, first);
        let tail = host.admit(3, 2, second);
        for taken in 1..=2 {
            host.send(2, segment_request(event, &args, taken, json!([[3, 1]])));
            let response = host.next("response");
            let result = &response["response"]["result"];
            assert_eq!(result["taken"], taken, "{event}");
            assert!(result["result"].is_object(), "{event}");
        }
        host.finish(2, lead);
        host.finish(3, tail);
    }
}

// As an ordinary request reports it, and beside what the handlers before it left.
#[test]
fn a_reply_above_the_frame_limit_fails_its_handler() {
    const LIMIT: usize = 4096;
    let kept_input = json!({"taken":2,"prefix":{"action":"transform","text":"kept"}});
    let kept_edit =
        json!({"taken":2,"result":{"_pigToolCallResult":null,"_pigToolCallInput":{"text":"kept"}}});
    for (event, fails, want) in [
        ("input", false, kept_input),
        ("tool_call", false, kept_edit.clone()),
        ("tool_call", true, kept_edit),
        ("turn_start", false, json!({"taken":2})),
    ] {
        let mut host = Host::parked();
        let mut first = Extension::new("lead");
        let kept = replying(event, "kept".into());
        first.on_event_result(event, move |ctx, data| {
            crate::protocol::TEST_FRAME_LIMIT.set(LIMIT);
            if event == "turn_start" {
                return Ok(None);
            }
            kept(ctx, data)
        });
        let mut second = Extension::new("tail");
        let long = replying(event, "x".repeat(LIMIT));
        second.on_event_result(event, move |ctx, data| {
            if fails {
                return Err("x".repeat(LIMIT));
            }
            if event == "turn_start" {
                data["added"] = json!("x".repeat(LIMIT));
                return Ok(None);
            }
            long(ctx, data)
        });
        let lead = host.admit(2, 2, first);
        let tail = host.admit(3, 2, second);
        let args = json!({"input":{"text":""}});
        host.send(2, segment_request(event, &args, 1, json!([[3, 1]])));
        let response = host.next("response");
        let error = &response["response"]["error"]["message"];
        assert!(
            error.as_str().unwrap().starts_with("frame too large: "),
            "{event}: {error}"
        );
        assert_eq!(response["response"]["result"], want, "{event}");
        host.finish(2, lead);
        host.finish(3, tail);
    }
}
