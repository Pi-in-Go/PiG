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

// hookFixture reads a file of testdata/hook-segments. The members are formats: their arguments are the extension's name and the path of the shared log.
func hookFixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "hook-segments", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func nodeHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".mjs")
	write(t, path, fmt.Sprintf(hookFixture(t, "member.mjs.txt"), name, log))
	return ExtConfig{Name: name, Source: path, Enabled: true}
}

func goHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	cfg := sharedGoFactory(t, name)
	write(t, filepath.Join(cfg.Source, "ext.go"), fmt.Sprintf(hookFixture(t, "member.go.txt"), name, log))
	return cfg
}

func pythonHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	dir, module := t.TempDir(), "hooks_"+name
	write(t, filepath.Join(dir, module+".py"), fmt.Sprintf(hookFixture(t, "member.py.txt"), name, log))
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
	write(t, filepath.Join(dir, "src", "lib.rs"), fmt.Sprintf(hookFixture(t, "member.rs.txt"), name, log))
	return packedRustFactoryConfig(name, dir, crate, name)
}

func lispHookFactory(t *testing.T, name, log string) ExtConfig {
	t.Helper()
	dir, pkg := t.TempDir(), "hooks_"+name
	write(t, filepath.Join(dir, pkg+".lisp"), fmt.Sprintf(hookFixture(t, "member.lisp.txt"), pkg, name, log))
	return ExtConfig{Name: name, Source: dir, Enabled: true, RuntimeKind: "subprocess", RuntimeLanguage: "lisp", EntrypointKind: "factory", Package: pkg, Factory: "new-extension", ContentHash: name}
}
