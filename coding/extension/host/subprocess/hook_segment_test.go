//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/internal/orderedjson"
	"github.com/Pi-in-Go/PiG/internal/testenv"
	"github.com/Pi-in-Go/PiG/internal/toolchain"
)

// hookOutcome is what one dispatch over the packed members a, b and c did.
type hookOutcome struct {
	log      string // the members whose handler ran, in order
	requests int32
	failures string // "<member>=<error>", in order
	value    string // the edits the dispatch returned, then "+" and what a handler's result decided
}

// Pi awaits the before_agent_start, tool_call and turn_end handlers one after another over the one event object (runner.ts emitBeforeAgentStart, emitToolCall, emitBoundary). Members of one process share one request, and the process hands each handler the event as the one before it left it. A failure, a returned value the runner has to read or an edit the host has to check or project ends the request there. A blocked or failed tool_call runs no further handler, and no handler runs twice.
func TestCellSegmentHooks(t *testing.T) {
	for _, tc := range []struct {
		language, tool string
		factory        func(t *testing.T, name, log string) ExtConfig
	}{
		{"node", "node", nodeHookFactory},
		{"go", "go", goHookFactory},
		{"python", toolchain.PythonExecutable(runtime.GOOS, exec.LookPath), pythonHookFactory},
		{"rust", "cargo", rustHookFactory},
		{"lisp", toolchain.SBCLExecutable(runtime.GOOS, exec.LookPath), lispHookFactory},
	} {
		t.Run(tc.language, func(t *testing.T) {
			testenv.RequireSubprocess(t, tc.language)
			if _, err := exec.LookPath(tc.tool); err != nil {
				t.Skip(err)
			}
			if tc.language == "lisp" {
				withLispHooks(t, true)
			}
			testHookSegments(t, tc.factory)
		})
	}
}

func testHookSegments(t *testing.T, factory func(t *testing.T, name, log string) ExtConfig) {
	root := t.TempDir()
	log := filepath.Join(root, "log")
	var configs []ExtConfig
	for _, name := range []string{"a", "b", "c"} {
		configs = append(configs, factory(t, name, log))
	}
	h := NewHostWithConfigRoot(root, t.TempDir())
	t.Cleanup(func() { h.Shutdown("test done") })
	var requests atomic.Int32
	h.SetOutboundObserver(func(_ string, raw []byte) {
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Error(err)
		} else if env.Request != nil && env.Request.Method == "event" {
			requests.Add(1)
		}
	})
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatalf("loaded %d extensions: %v", len(loaded), errs)
	}
	runner := inproc.NewRunner(loaded, root)
	var failures []string
	runner.AddErrorListener(func(e *extension.ExtensionError) {
		member := slices.IndexFunc(loaded, func(ext extension.Extension) bool { return ext.Path == e.ExtensionPath })
		failures = append(failures, fmt.Sprintf("%c=%s", 'a'+member, e.Error))
	})
	aborted, abort := context.WithCancel(t.Context())
	abort()
	emit := map[string]func(do string) string{
		"before_agent_start": func(do string) string {
			result, err := runner.EmitBeforeAgentStart(t.Context(), extension.UserPromptTrigger(do, nil), extension.BuildSystemPromptOptions{Cwd: root})
			if err != nil {
				t.Fatal(err)
			}
			if result == nil {
				return ""
			}
			var value string
			if result.SystemPromptOptions != nil {
				value = result.SystemPromptOptions.AppendSystemPrompt
			}
			for _, message := range result.Messages {
				value += fmt.Sprintf("+%v", message.Content)
			}
			return value
		},
		"tool_call": func(do string) string {
			ctx := t.Context()
			if rest, ok := strings.CutPrefix(do, "aborted "); ok {
				ctx, do = aborted, rest
			}
			call := extension.CustomToolCallEvent{Type: "tool_call", ToolCallID: "call", ToolName: "probe", Input: map[string]any{"do": do, "value": ""}, WireInput: new(json.RawMessage)}
			result, err := runner.EmitToolCall(ctx, call)
			if err != nil {
				failures = append(failures, "call="+err.Error())
			}
			value, _ := call.Input["value"].(string)
			if result != nil && result.Block {
				value += "+" + result.Reason
			}
			return value
		},
		"turn_end": func(do string) string {
			result, err := runner.EmitBoundary(t.Context(), extension.TurnEndEvent{Type: "turn_end", MessageEntryID: do, Message: wireMessage(map[string]any{"role": "assistant", "content": []any{}, "stopReason": "stop"}), ToolResults: []extension.ToolResultMessage{}, BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted}}, func(drafts []extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
				entries := make([]extension.ProjectedSessionEntry, len(drafts))
				for i, draft := range drafts {
					entries[i] = extension.ProjectedSessionEntry{SourceEntry: map[string]any{"type": draft.Type, "customType": draft.CustomType}, Messages: []extension.AgentMessage{}}
				}
				return extension.BoundaryContextPreview{ContextEntries: entries, ContextMessages: []extension.AgentMessage{}, LLMMessages: []ai.Message{}, PendingMessages: []extension.AgentMessage{}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			var value string
			for _, entry := range result.Entries {
				data, _ := orderedjson.Map(entry.Data)
				// seen is the number of drafts the handler found when it added its own.
				value += fmt.Sprintf("%s%v", entry.CustomType, data["seen"])
			}
			if result.Continue {
				value += "+continue"
			}
			return value
		},
	}
	dispatch := func(event, do string) hookOutcome {
		t.Helper()
		requests.Store(0)
		failures = nil
		if err := os.WriteFile(log, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		value := emit[event](do)
		ran, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		return hookOutcome{string(ran), requests.Load(), strings.Join(failures, " "), value}
	}
	// A member joins a segment once its runtime handled ready, which the load does not wait for.
	for deadline := time.Now().Add(30 * time.Second); dispatch("tool_call", "").requests != 1; {
		if time.Now().After(deadline) {
			t.Fatalf("a tool_call nobody touches still takes %d requests", requests.Load())
		}
	}
	for _, tc := range []struct {
		event, do string
		want      hookOutcome
	}{
		{"before_agent_start", "", hookOutcome{"abc", 1, "", ""}},
		{"before_agent_start", "b:edit c:edit", hookOutcome{"abc", 1, "", "bc"}},
		{"before_agent_start", "a:edit b:throw c:edit", hookOutcome{"abc", 2, "b=b failed", "abc"}},
		{"before_agent_start", "a:edit b:result c:edit", hookOutcome{"abc", 2, "", "ac+b"}},
		{"before_agent_start", "a:throw b:edit", hookOutcome{"abc", 2, "a=a failed", "ab"}},
		{"before_agent_start", "b:result", hookOutcome{"abc", 2, "", "+b"}},
		{"tool_call", "", hookOutcome{"abc", 1, "", ""}},
		{"tool_call", "b:edit c:edit", hookOutcome{"abc", 1, "", "bc"}},
		{"tool_call", "a:edit b:throw c:edit", hookOutcome{"ab", 1, "call=b failed", "ab"}},
		{"tool_call", "a:edit b:result c:edit", hookOutcome{"ab", 1, "", "a+b"}},
		{"tool_call", "b:throw c:edit", hookOutcome{"ab", 1, "call=b failed", "b"}},
		{"tool_call", "b:result c:edit", hookOutcome{"ab", 1, "", "+b"}},
		// The run's abort is the handler's signal and nothing else (agent-loop.ts awaits beforeToolCall): every handler still runs.
		{"tool_call", "aborted c:edit", hookOutcome{"abc", 1, "", "c"}},
		{"turn_end", "", hookOutcome{"abc", 1, "", ""}},
		{"turn_end", "b:edit c:edit", hookOutcome{"abc", 2, "", "b0c1"}},
		{"turn_end", "a:throw b:edit", hookOutcome{"abc", 3, "a=a failed", "a0b1"}},
		{"turn_end", "b:result", hookOutcome{"abc", 2, "", "+continue"}},
		// A continue one handler returned stands past a later handler that throws, edits or returns only entries.
		{"turn_end", "a:result b:throw", hookOutcome{"abc", 3, "b=b failed", "b0+continue"}},
		{"turn_end", "a:result b:edit", hookOutcome{"abc", 3, "", "b0+continue"}},
		{"turn_end", "a:result b:entries", hookOutcome{"abc", 3, "", "+continue"}},
		{"turn_end", "a:edit b:entries", hookOutcome{"abc", 3, "", ""}},
	} {
		got := dispatch(tc.event, tc.do)
		// An SDK ends a segment after a handler that took 20 ms, which a stalled machine can make of any handler. Only the number of requests may vary with that.
		for tries := 1; got.requests > tc.want.requests && tries < 5; tries++ {
			again := dispatch(tc.event, tc.do)
			if again.log != got.log || again.failures != got.failures || again.value != got.value {
				t.Errorf("%s %q: got %+v, then %+v", tc.event, tc.do, got, again)
			}
			got = again
		}
		if got != tc.want {
			t.Errorf("%s %q: got %+v, want %+v", tc.event, tc.do, got, tc.want)
		}
	}
}

// A process that dies inside a shared request leaves the outcome of every handler the request named unknown. None of them runs again, and the dispatch still ends.
func TestCellSegmentHookCrashReplaysNothing(t *testing.T) {
	for _, event := range []string{"before_agent_start", "tool_call"} {
		t.Run(event, func(t *testing.T) {
			root := t.TempDir()
			log := filepath.Join(root, "log")
			write(t, log, "")
			source := func(name, act string) string {
				return fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on(%q, e => { if ((e.prompt ?? e.input.do) === 'warm') return; appendFileSync(%q, %q); %s });`, event, log, name, act)
			}
			h := NewHostWithConfigRoot(root, t.TempDir())
			var requests atomic.Int32
			h.SetOutboundObserver(func(_ string, raw []byte) {
				if strings.Contains(string(raw), `"method":"event"`) {
					requests.Add(1)
				}
			})
			loaded := loadSegmentMembers(t, h, root, source("a", ""), source("b", "process.exit(7)"), source("c", ""))
			runner := inproc.NewRunner(loaded, root)
			emit := func(do string) error {
				if event == "tool_call" {
					_, err := runner.EmitToolCall(t.Context(), extension.CustomToolCallEvent{Type: event, ToolName: "probe", Input: map[string]any{"do": do}, WireInput: new(json.RawMessage)})
					return err
				}
				_, err := runner.EmitBeforeAgentStart(t.Context(), extension.UserPromptTrigger(do, nil), extension.BuildSystemPromptOptions{Cwd: root})
				return err
			}
			for deadline := time.Now().Add(30 * time.Second); ; {
				requests.Store(0)
				if err := emit("warm"); err != nil {
					t.Fatal(err)
				}
				if requests.Load() == 1 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("one dispatch still takes %d requests", requests.Load())
				}
			}
			err := emit("crash")
			// A tool call whose gate died must not run; a prompt goes on without its dead extensions.
			if (err != nil) != (event == "tool_call") {
				t.Errorf("dispatch error = %v", err)
			}
			// Nothing says which of the three ended the process, so recovery restarts them together and quarantines none.
			for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				h.transitionMu.Lock()
				crashes, faults := len(h.nodeCrashes), fmt.Sprint(h.nodeFaults)
				h.transitionMu.Unlock()
				if crashes != 0 {
					if faults != "map[]" {
						t.Errorf("quarantined %s for a crash of b", faults)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the crash was never recovered")
				}
			}
			if ran, _ := os.ReadFile(log); string(ran) != "ab" {
				t.Errorf("handlers that ran = %q, want each at most once and none after the crash", ran)
			}
		})
	}
}

func nodeHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".mjs")
	write(t, path, fmt.Sprintf(`import {appendFileSync} from 'node:fs';
const name = %q, log = %q;
export default pi => {
  const on = (event, action, edit, result) => pi.on(event, async e => {
    appendFileSync(log, name);
    const act = action(e).split(' ').find(a => a.startsWith(name + ':'))?.slice(2);
    if (name === 'c') await Promise.resolve();
    if (act === 'edit' || act === 'throw') edit(e);
    if (act === 'throw') throw new Error(name + ' failed');
    if (act === 'result') return result;
    if (act === 'entries') return {entries:[]};
  });
  on('before_agent_start', e => e.prompt, e => { const o = e.systemPromptOptions; o.appendSystemPrompt = (o.appendSystemPrompt ?? '') + name; }, {message:{customType:'m',content:name,display:false}});
  on('tool_call', e => e.input.do, e => { e.input.value += name; }, {block:true,reason:name});
  on('turn_end', e => e.messageEntryId, e => { e.entries.push({type:'custom',customType:name,data:{seen:e.entries.length}}); }, {continue:true});
};
`, name, log))
	return ExtConfig{Name: name, Source: path, Enabled: true}
}

func goHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	cfg := sharedGoFactory(t, name)
	write(t, filepath.Join(cfg.Source, "ext.go"), fmt.Sprintf(`package ext

import (
	"errors"
	"os"
	"strings"

	"github.com/Pi-in-Go/PiG/extensions/sdk"
)

const name, log = %q, %q

func Extension() *sdk.Extension {
	e := sdk.New(name)
	on := func(event string, action func(map[string]any) any, edit func(map[string]any), result any) {
		e.OnEvent(event, func(_ sdk.Context, data map[string]any) (any, error) {
			f, err := os.OpenFile(log, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				return nil, err
			}
			_, _ = f.WriteString(name)
			_ = f.Close()
			do, _ := action(data).(string)
			var act string
			for part := range strings.FieldsSeq(do) {
				if rest, ok := strings.CutPrefix(part, name+":"); ok {
					act = rest
				}
			}
			if act == "edit" || act == "throw" {
				edit(data)
			}
			if act == "throw" {
				return nil, errors.New(name + " failed")
			}
			if act == "result" {
				return result, nil
			}
			if act == "entries" {
				return map[string]any{"entries": []any{}}, nil
			}
			return nil, nil
		})
	}
	on("before_agent_start", func(d map[string]any) any { return d["prompt"] }, func(d map[string]any) {
		options := d["systemPromptOptions"].(map[string]any)
		text, _ := options["appendSystemPrompt"].(string)
		options["appendSystemPrompt"] = text + name
	}, map[string]any{"message": map[string]any{"customType": "m", "content": name, "display": false}})
	on("tool_call", func(d map[string]any) any { return d["input"].(map[string]any)["do"] }, func(d map[string]any) {
		input := d["input"].(map[string]any)
		input["value"] = input["value"].(string) + name
	}, map[string]any{"block": true, "reason": name})
	on("turn_end", func(d map[string]any) any { return d["messageEntryId"] }, func(d map[string]any) {
		entries := d["entries"].([]any)
		d["entries"] = append(entries, map[string]any{"type": "custom", "customType": name, "data": map[string]any{"seen": len(entries)}})
	}, map[string]any{"continue": true})
	return e
}
`, name, log))
	return cfg
}

func pythonHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	dir, module := t.TempDir(), "hooks_"+name
	write(t, filepath.Join(dir, module+".py"), fmt.Sprintf(`import pig_sdk

NAME, LOG = %q, %q


def new_extension() -> pig_sdk.Extension:
    ext = pig_sdk.Extension(NAME)

    def on(event, action, edit, result):
        def handler(ctx, data):
            with open(LOG, "a") as log:
                log.write(NAME)
            act = next((part[2:] for part in (action(data) or "").split() if part.startswith(NAME + ":")), "")
            if act in ("edit", "throw"):
                edit(data)
            if act == "throw":
                raise ValueError(NAME + " failed")
            return {"result": result, "entries": {"entries": []}}.get(act)

        ext.on_event(event, handler)

    def edit_options(data):
        options = data["systemPromptOptions"]
        options["appendSystemPrompt"] = (options.get("appendSystemPrompt") or "") + NAME

    def edit_input(data):
        data["input"]["value"] += NAME

    def edit_entries(data):
        data["entries"].append({"type": "custom", "customType": NAME, "data": {"seen": len(data["entries"])}})

    on("before_agent_start", lambda d: d["prompt"], edit_options, {"message": {"customType": "m", "content": NAME, "display": False}})
    on("tool_call", lambda d: d["input"]["do"], edit_input, {"block": True, "reason": NAME})
    on("turn_end", lambda d: d.get("messageEntryId"), edit_entries, {"continue": True})
    return ext
`, name, log))
	return packedPythonFactoryConfig(name, dir, module, name)
}

func rustHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	dir, crate := t.TempDir(), "hooks_"+name
	write(t, filepath.Join(dir, "Cargo.toml"), fmt.Sprintf(`[package]
name = %q
version = "0.1.0"
edition = "2024"
[dependencies]
pig-sdk = { path = %q }
serde_json = "1"
`, crate, filepath.ToSlash(filepath.Join(findModuleRoot(t), "extensions", "sdk-rs"))))
	write(t, filepath.Join(dir, "src", "lib.rs"), fmt.Sprintf(`use pig_sdk::Extension;
use serde_json::{Value, json};
use std::io::Write;

const NAME: &str = %q;
const LOG: &str = %q;

fn act(action: &Value) -> String {
    let mut log = std::fs::OpenOptions::new().append(true).open(LOG).unwrap();
    log.write_all(NAME.as_bytes()).unwrap();
    let action = action.as_str().unwrap_or_default();
    action
        .split(' ')
        .find_map(|part| part.strip_prefix(NAME)?.strip_prefix(':'))
        .unwrap_or_default()
        .to_string()
}

fn finish(act: &str, result: Value) -> Result<Option<Value>, String> {
    match act {
        "throw" => Err(format!("{NAME} failed")),
        "result" => Ok(Some(result)),
        "entries" => Ok(Some(json!({"entries":[]}))),
        _ => Ok(None),
    }
}

pub fn new_extension() -> Extension {
    let mut ext = Extension::new(NAME);
    ext.on_before_agent_start(|_, event| {
        let act = act(&event.payload()["prompt"]);
        if act == "edit" || act == "throw" {
            event.edit_system_prompt_options(|options| {
                let text = options["appendSystemPrompt"].as_str().unwrap_or_default().to_string();
                options["appendSystemPrompt"] = json!(text + NAME);
            });
        }
        finish(&act, json!({"message":{"customType":"m","content":NAME,"display":false}}))
    });
    ext.on_event_result("tool_call", |_, data| {
        let act = act(&data["input"]["do"]);
        if act == "edit" || act == "throw" {
            let text = data["input"]["value"].as_str().unwrap().to_string();
            data["input"]["value"] = json!(text + NAME);
        }
        finish(&act, json!({"block":true,"reason":NAME}))
    });
    ext.on_event_result("turn_end", |_, data| {
        let act = act(&data["messageEntryId"]);
        if act == "edit" || act == "throw" {
            let entries = data["entries"].as_array_mut().unwrap();
            let seen = entries.len();
            entries.push(json!({"type":"custom","customType":NAME,"data":{"seen":seen}}));
        }
        finish(&act, json!({"continue":true}))
    });
    ext
}
`, name, log))
	return packedRustFactoryConfig(name, dir, crate, name)
}

func lispHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	dir, pkg := t.TempDir(), "hooks_"+name
	write(t, filepath.Join(dir, pkg+".lisp"), fmt.Sprintf(`(defpackage %[1]q (:use "CL"))
(in-package %[1]q)
(defparameter *name* %[2]q)
(defun act (action)
  (with-open-file (log %[3]q :direction :output :if-exists :append) (write-string *name* log))
  (let ((at (and (stringp action) (search (concatenate 'string *name* ":") action))))
    (if at (subseq action (+ at 2) (position #\Space action :start at)) "")))
(defun hook (ext event action edit result)
  (pig:on ext event
    (lambda (ctx data)
      (declare (ignore ctx))
      (let ((act (act (funcall action data))))
        (when (member act '("edit" "throw") :test #'equal) (funcall edit data))
        (when (equal act "throw") (error "~A failed" *name*))
        (cond ((equal act "result") result)
              ((equal act "entries") (pig:obj "entries" (vector))))))))
(defun new-extension ()
  (let ((ext (pig:make-extension *name*)))
    (hook ext "before_agent_start" (lambda (d) (pig:jget d "prompt"))
      (lambda (d) (let* ((o (pig:jget d "systemPromptOptions")) (text (pig:jget o "appendSystemPrompt")))
        (setf (gethash "appendSystemPrompt" o) (concatenate 'string (if (stringp text) text "") *name*))))
      (pig:obj "message" (pig:obj "customType" "m" "content" *name* "display" :false)))
    (hook ext "tool_call" (lambda (d) (pig:jget (pig:jget d "input") "do"))
      (lambda (d) (let ((i (pig:jget d "input"))) (setf (gethash "value" i) (concatenate 'string (pig:jget i "value") *name*))))
      (pig:obj "block" t "reason" *name*))
    (hook ext "turn_end" (lambda (d) (pig:jget d "messageEntryId"))
      (lambda (d) (let ((entries (pig:jget d "entries")))
        (setf (gethash "entries" d) (concatenate 'vector entries (vector (pig:obj "type" "custom" "customType" *name* "data" (pig:obj "seen" (length entries))))))))
      (pig:obj "continue" t))
    ext))
`, pkg, name, log))
	return ExtConfig{Name: name, Source: dir, Enabled: true, RuntimeKind: "subprocess", RuntimeLanguage: "lisp", EntrypointKind: "factory", Package: pkg, Factory: "new-extension", ContentHash: name}
}
