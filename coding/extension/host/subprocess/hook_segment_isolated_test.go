//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/coding/extension/host/invocation"
)

// Pi runs the before_agent_start, tool_call and turn_end handlers of every extension in one loop over live session state (runner.ts emitBeforeAgentStart, emitToolCall, emitBoundary). These tests run the same handlers in processes of their own and in one shared process, and compare what each handler saw, the results, the errors with their owners and the effects on the host.
//
// hookCase is one dispatch of event over the Node members a, b and c, whose handlers are the function expressions of bodies.
type hookCase struct {
	name, event string
	bodies      [3]string
	input       string                      // tool_call input JSON, "{}" when empty
	native      bool                        // a Go handler runs between b and c
	during      func(w *hookWorld)          // runs when a handler opens ctx.ui.input, which then answers "ok"
	at          map[string]func(*hookWorld) // runs when a handler logs the key
	aborted     bool
	ack         bool // the caller waits for the first suspension, as rpcAwaitHandler does
}

type hookWorld struct {
	mu       sync.Mutex
	thinking string
	tools    []string
	effects  []string
	runner   *inproc.Runner
	cancel   context.CancelFunc
	signal   context.Context
	abort    func()
	during   func(*hookWorld)
	requests atomic.Int32
	loaded   []extension.Extension
	root     string
	failures []string
	h        *Host
	crashes  int
	configs  []ExtConfig
	tail     bool // a Go handler runs after c
}

func (w *hookWorld) effect(s string) { w.mu.Lock(); w.effects = append(w.effects, s); w.mu.Unlock() }

func (w *hookWorld) note(line string) {
	f, err := os.OpenFile(filepath.Join(w.root, "effects"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line + "\n")
	_ = f.Close()
}

type hookDialog struct {
	extension.UIContext
	w *hookWorld
}

func (d *hookDialog) Input(ctx context.Context, title, _ string, _ extension.ExtensionUIDialogOptions) (string, error) {
	d.w.effect("dialog " + title)
	if d.w.during != nil {
		d.w.during(d.w)
	}
	if title == "hang" {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(5 * time.Second):
			return "timeout", nil
		}
	}
	return "ok", nil
}

const hookWorldPrelude = `import {appendFileSync, existsSync} from 'node:fs';
const ME = %q;
const log = (...s) => appendFileSync(new URL('./effects', import.meta.url), ME + ':' + s.map(x => typeof x === 'string' ? x : JSON.stringify(x)).join(' ') + '\n');
const sleep = ms => new Promise(r => setTimeout(r, ms));
const waitFile = async n => { while (!existsSync(new URL('./' + n, import.meta.url))) await sleep(5); };
const st = {};
`

func newHookWorld(t *testing.T, cases []hookCase, isolated bool, mode string) *hookWorld {
	return newHookWorldRestarting(t, cases, isolated, mode, 1)
}

func newHookWorldRestarting(t *testing.T, cases []hookCase, isolated bool, mode string, crashes int) *hookWorld {
	t.Helper()
	nodeCellRequireNode(t)
	root := t.TempDir()
	w := &hookWorld{root: root, thinking: "low", tools: []string{"read"}, crashes: crashes}
	h := NewHostWithConfigRoot(root, t.TempDir())
	w.h = h
	if mode != "" {
		h.SetMode(mode)
	}
	t.Cleanup(func() { h.Shutdown("test done") })
	bridge := NewUIBridge(nil)
	bridge.SetUIContext(&hookDialog{UIContext: extension.NoopUIContext, w: w})
	bridge.SetActions(&HostCallbacks{
		GetThinkingLevel: func() string { w.mu.Lock(); defer w.mu.Unlock(); return w.thinking },
		SetThinkingLevel: func(l string) {
			w.mu.Lock()
			w.thinking = l
			w.effects = append(w.effects, "thinking "+l)
			w.mu.Unlock()
		},
		GetActiveTools: func() []string { w.mu.Lock(); defer w.mu.Unlock(); return w.tools },
		SetActiveTools: func(n []string) {
			w.mu.Lock()
			w.tools = n
			w.effects = append(w.effects, "tools "+strings.Join(n, ","))
			w.mu.Unlock()
		},
		IsIdle:    func() bool { return true },
		GetSignal: func() context.Context { w.mu.Lock(); defer w.mu.Unlock(); return w.signal },
		SendMessage: func(m extension.CustomMessageRef, _ SendMessageOptions) error {
			w.effect(fmt.Sprintf("send %v", m.Content))
			return nil
		},
		AppendEntry: func(c string, d any, _ *DirectEntryAppend) error { w.effect("append " + c); return nil },
	})
	h.SetUIBridge(bridge)
	h.SetOutboundObserver(func(_ string, raw []byte) {
		if strings.Contains(string(raw), `"method":"event"`) {
			w.requests.Add(1)
		}
	})
	var configs []ExtConfig
	for i, name := range []string{"a", "b", "c"} {
		var src strings.Builder
		fmt.Fprintf(&src, hookWorldPrelude, name)
		src.WriteString("const key = e => e.type === 'before_agent_start' ? e.prompt : e.type === 'tool_call' ? e.toolCallId : e.messageEntryId;\nexport default pi => {\nconst cases = {\n")
		for _, tc := range cases {
			body := tc.bodies[i]
			if body == "" {
				body = "() => {}"
			}
			fmt.Fprintf(&src, "%q: %s,\n", tc.name, body)
		}
		src.WriteString(`};
for (const event of ['before_agent_start','tool_call','turn_end']) pi.on(event, function (e, ctx) { const f = cases[key(e)]; if (!f) return; return f.call(this, e, ctx, pi); });
pi.on('message_end', e => { st.ended = e.message; });
pi.on('agent_end', e => { log('agent_end', e.messages[0] === st.ended, e.messages[0] === st.turn, e.messages); });
};`)
		path := filepath.Join(root, name+".mjs")
		write(t, path, src.String())
		cfg := ExtConfig{Name: name, Source: path, Enabled: true, SupervisorConfig: SupervisorConfig{MaxCrashes: w.crashes}}
		if isolated {
			cfg.Isolation = "isolated"
		}
		configs = append(configs, cfg)
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != 3 {
		t.Fatalf("loaded %d: %v", len(loaded), errs)
	}
	w.loaded, w.configs = loaded, configs
	w.bind(loaded)
	want := int32(1)
	if isolated {
		want = 3
	}
	for deadline := time.Now().Add(20 * time.Second); ; {
		w.requests.Store(0)
		if _, err := w.runner.EmitToolCall(t.Context(), hookWorldCall("warm", "")); err != nil {
			t.Fatal(err)
		}
		if w.requests.Load() == want {
			break
		}
		if time.Now().After(deadline) {
			t.Logf("warm dispatch takes %d requests, want %d", w.requests.Load(), want)
			break
		}
	}
	return w
}

func (w *hookWorld) bind(loaded []extension.Extension) {
	w.runner = inproc.NewRunner(loaded, w.root)
	w.runner.AddErrorListener(func(e *extension.ExtensionError) {
		w.mu.Lock()
		w.failures = append(w.failures, fmt.Sprintf("%s/%s: %s (stack %t)", strings.TrimSuffix(filepath.Base(e.ExtensionPath), ".mjs"), e.Event, e.Error, e.Stack != ""))
		w.mu.Unlock()
	})
}

func hookWorldCall(id, input string) extension.CustomToolCallEvent {
	if input == "" {
		input = `{}`
	}
	var in map[string]any
	if err := json.Unmarshal([]byte(input), &in); err != nil {
		panic(err)
	}
	return extension.CustomToolCallEvent{Type: "tool_call", ToolCallID: id, ToolName: "probe", Input: in, WireInput: new(json.RawMessage)}
}

func hookWorldPreview(drafts []extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
	entries := make([]extension.ProjectedSessionEntry, len(drafts))
	for i, d := range drafts {
		if d.CustomType == "bad" {
			return extension.BoundaryContextPreview{}, errors.New("bad draft")
		}
		entries[i] = extension.ProjectedSessionEntry{SourceEntry: map[string]any{"type": d.Type, "customType": d.CustomType}, Messages: []extension.AgentMessage{}}
	}
	return extension.BoundaryContextPreview{ContextEntries: entries, ContextMessages: []extension.AgentMessage{}, LLMMessages: []ai.Message{}, PendingMessages: []extension.AgentMessage{}}, nil
}

// preview projects the drafts beside one live member, the thinking level, as agent-session.ts _buildBoundaryContext reads the session's queued messages.
func (w *hookWorld) preview(drafts []extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
	p, err := hookWorldPreview(drafts)
	w.mu.Lock()
	defer w.mu.Unlock()
	p.CanContinue = w.thinking == "high"
	return p, err
}

func (w *hookWorld) emit(t *testing.T, tc hookCase) string {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if tc.ack {
		ctx = invocation.WithSuspensionAcknowledgment(ctx, func() { w.note("ack") })
	}
	signal, abort := context.WithCancel(ctx)
	defer abort()
	w.mu.Lock()
	w.signal, w.abort = signal, func() {
		// The session hands a tool_call dispatch the run's context; a turn_end dispatch is not cancelled with the run (session_boundaries.go).
		if tc.event == "tool_call" {
			cancel()
		}
		abort()
	}
	w.thinking, w.tools, w.effects, w.failures, w.cancel, w.during = "low", []string{"read"}, nil, nil, cancel, tc.during
	w.mu.Unlock()
	write(t, filepath.Join(w.root, "effects"), "")
	if tc.aborted {
		cancel()
	}
	loaded := w.loaded
	if tc.native || w.tail {
		native := extension.Extension{Path: "native"}
		native.AddEventHandler(tc.event, 1, func(...any) (any, error) {
			w.note("native")
			return nil, nil
		})
		loaded = []extension.Extension{loaded[0], loaded[1], native, loaded[2]}
		if w.tail {
			loaded[2], loaded[3] = loaded[3], loaded[2]
		}
	}
	w.bind(loaded)
	stop := make(chan struct{})
	var watch sync.WaitGroup
	if len(tc.at) > 0 {
		watch.Go(func() {
			fired := map[string]bool{}
			for {
				data, _ := os.ReadFile(filepath.Join(w.root, "effects"))
				for key, fn := range tc.at {
					if !fired[key] && strings.Contains(string(data), key) {
						fired[key] = true
						fn(w)
					}
				}
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
				}
			}
		})
	}
	w.requests.Store(0)
	var value string
	switch tc.event {
	case "before_agent_start":
		result, err := w.runner.EmitBeforeAgentStart(ctx, extension.UserPromptTrigger(tc.name, nil), extension.BuildSystemPromptOptions{Cwd: "/w", SelectedTools: []string{"read", "bash"}, ToolSnippets: map[string]string{"read": "Read"}, PromptGuidelines: []string{"g"}})
		data, _ := json.Marshal(result)
		value = fmt.Sprintf("%s err=%v", data, err)
	case "tool_call":
		call := hookWorldCall(tc.name, tc.input)
		result, err := w.runner.EmitToolCall(ctx, call)
		in, _ := json.Marshal(call.Input)
		out, _ := json.Marshal(result)
		value = fmt.Sprintf("input=%s wire=%s result=%s err=%v", in, *call.WireInput, out, err)
	case "turn_end":
		msg := wireMessage(map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "hi"}}, "stopReason": "stop"})
		ctx := extension.WithMessageSequences(ctx, func() []uint64 { return []uint64{7} })
		if _, err := w.runner.EmitMessageEnd(ctx, extension.MessageEndEvent{Type: "message_end", Message: msg}); err != nil {
			t.Fatal(err)
		}
		result, err := w.runner.EmitBoundary(ctx, extension.TurnEndEvent{Type: "turn_end", MessageEntryID: tc.name, Message: msg, ToolResults: []extension.ToolResultMessage{}, BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted}}, w.preview)
		entries, _ := json.Marshal(result.Entries)
		m, _ := json.Marshal(msg)
		value = fmt.Sprintf("entries=%s continue=%t valid=%t err=%v msg=%s", entries, result.Continue, result.Valid, err, m)
		if _, err := w.runner.Emit(ctx, extension.AgentEndEvent{Type: "agent_end", Messages: []extension.AgentMessage{msg}}); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	watch.Wait()
	if tc.at != nil || tc.during != nil {
		time.Sleep(100 * time.Millisecond) // a cancelled handler runs on
	}
	time.Sleep(20 * time.Millisecond)
	log, _ := os.ReadFile(filepath.Join(w.root, "effects"))
	w.mu.Lock()
	defer w.mu.Unlock()
	return fmt.Sprintf("log:\n%svalue: %s\nfailures: %s\nhost: %s", log, value, strings.Join(w.failures, " | "), strings.Join(w.effects, " | "))
}

// hookRequestIDs are the request ids and sizes an error text names; they depend on the requests before the dispatch.
var hookRequestIDs = regexp.MustCompile(`\b(s\d+:)?r\d+(:\d+)?\b|\b\d{9}\b`)

// comparePackedHooks runs every case isolated and packed in one pair of hosts and reports each difference.
func comparePackedHooks(t *testing.T, mode string, cases []hookCase) {
	t.Helper()
	isolated, packed := newHookWorld(t, cases, true, mode), newHookWorld(t, cases, false, mode)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want, got := hookRequestIDs.ReplaceAllString(isolated.emit(t, tc), "ID"), hookRequestIDs.ReplaceAllString(packed.emit(t, tc), "ID")
			t.Logf("packed used %d requests", packed.requests.Load())
			if want != got {
				t.Errorf("packed differs from isolated\n--- isolated\n%s\n--- packed\n%s", want, got)
			} else if testing.Verbose() {
				t.Logf("same:\n%s", got)
			}
		})
	}
}

const (
	hookWorldSeeOptions = `(e, ctx) => { log(e.systemPromptOptions, e.systemPrompt === ctx.getSystemPrompt(), e.systemPrompt.length); }`
	hookWorldSeeInput   = `e => { log(e); }`
	hookWorldSeeTurn    = `e => { log(e, e.message === st.ended); st.turn = e.message; }`
)

func bas(name, a, b, c string) hookCase {
	return hookCase{name: name, event: "before_agent_start", bodies: [3]string{a, b, c}}
}
func tcl(name, input, a, b, c string) hookCase {
	return hookCase{name: name, event: "tool_call", bodies: [3]string{a, b, c}, input: input}
}
func ten(name, a, b, c string) hookCase {
	return hookCase{name: name, event: "turn_end", bodies: [3]string{a, b, c}}
}

func hookWorldEdits() []hookCase {
	so, si, tu := hookWorldSeeOptions, hookWorldSeeInput, hookWorldSeeTurn
	cs := []hookCase{
		bas("bas noop", so, so, so),
		bas("bas deep", so, `e => { e.systemPromptOptions.toolSnippets.read = 'X'; }`, so),
		bas("bas delete", so, `e => { delete e.systemPromptOptions.toolSnippets.read; delete e.systemPromptOptions.promptGuidelines; }`, so),
		bas("bas undefined", so, `e => { e.systemPromptOptions.cwd = undefined; }`, so),
		bas("bas tojson", so, `e => { e.systemPromptOptions.toolSnippets = {toJSON() { return {read:'J'}; }}; }`, so),
		bas("bas tojson throws", so, `e => { e.systemPromptOptions.x = {toJSON() { throw Error('tj'); }}; }`, so),
		bas("bas options tojson undefined", so, `e => { e.systemPromptOptions.toJSON = () => undefined; }`, so),
		bas("bas proxy", so, `e => { e.systemPromptOptions.toolSnippets = new Proxy({read:'P'}, {}); }`, so),
		bas("bas null", so, `e => { e.systemPromptOptions.promptGuidelines = null; }`, so),
		bas("bas restore", so, `e => { const o = e.systemPromptOptions; o.appendSystemPrompt = 'q'; log(e.systemPrompt.includes('q')); delete o.appendSystemPrompt; }`, so),
		bas("bas force", so, `(e, ctx) => { e.systemPromptOptions.forceSystemPrompt = 'F'; log(e.systemPrompt, ctx.getSystemPrompt()); }`, so),
		bas("bas force result", `() => ({systemPrompt:'R'})`, so, `(e, ctx) => { log(e.systemPrompt, ctx.getSystemPrompt()); return {systemPrompt: e.systemPrompt + '2'}; }`),
		bas("bas reassign options", so, `e => { e.systemPromptOptions = {cwd:'/other'}; }`, so),
		bas("bas reassign prompt", so, `e => { e.prompt = 'zz'; e.images = []; }`, `e => log(e.prompt, e.images ?? 'none', Object.keys(e))`),
		bas("bas section", so, `e => { e.systemPromptOptions.sections['x'] = 'hey'; }`, so),
		bas("bas same twice", `e => { e.systemPromptOptions.appendSystemPrompt = 'S'; }`, `e => { e.systemPromptOptions.appendSystemPrompt = 'T'; }`, `e => { e.systemPromptOptions.appendSystemPrompt = 'S'; return {message:{customType:'m',content:'c',display:false}}; }`),
		bas("bas result only after edit", `e => { e.systemPromptOptions.appendSystemPrompt = 'S'; return {message:{customType:'m',content:'1',display:false}}; }`, `() => ({message:{customType:'m',content:'2',display:false}})`, `() => ({message:{customType:'m',content:'2',display:false}})`),
		bas("bas selected tools", so, `e => { e.systemPromptOptions.selectedTools.push('zz'); }`, so),
		bas("bas selected then none", `e => { e.systemPromptOptions.selectedTools = undefined; }`, so, so),
		bas("bas surrogate", so, `e => { e.systemPromptOptions.appendSystemPrompt = '\ud800x'; return {message:{customType:'m',content:'\udc00',display:false}}; }`, so),
		bas("bas bigint result", so, `() => ({message: 1n})`, so),
		bas("bas bigint edit", so, `e => { e.systemPromptOptions.appendSystemPrompt = 1n; }`, so),
		bas("bas bigint throw", so, `e => { e.systemPromptOptions.appendSystemPrompt = 1n; throw Error('orig'); }`, so),
		bas("bas throw edit", so, `e => { e.systemPromptOptions.appendSystemPrompt = 'k'; throw Error('orig'); }`, so),
		bas("bas throw string", so, `() => { throw 'str'; }`, so),
		bas("bas throw undefined", so, `() => { throw undefined; }`, so),
		bas("bas throw all", `() => { throw 1; }`, `async () => { await null; throw null; }`, `() => { throw {toString() { return 'obj'; }}; }`),
		bas("bas late edit", so, `e => { setTimeout(() => { e.systemPromptOptions.appendSystemPrompt = 'late'; log('late'); }, 5); }`, `async e => { await sleep(40); log(e.systemPromptOptions); }`),
		bas("bas late edit self", so, `async e => { setImmediate(() => { e.systemPromptOptions.appendSystemPrompt = 'late'; }); await sleep(20); }`, so),
		bas("bas retained reads", `(e, ctx) => { st.e = e; st.ctx = ctx; setTimeout(() => { try { log(e.systemPrompt.length > 0, ctx.getSystemPrompt() === e.systemPrompt); } catch (x) { log('threw', x.message); } }, 10); }`, `async () => { await sleep(60); }`, so),
		bas("bas retained edit reads", `(e, ctx) => { st.e = e; setTimeout(() => { e.systemPromptOptions.appendSystemPrompt = 'LATE'; try { log(e.systemPrompt.includes('LATE'), ctx.getSystemPrompt().includes('LATE')); } catch (x) { log('threw', x.message); } }, 10); }`, `async () => { await sleep(80); }`, so),
		bas("bas tail retained edit reads", so, `(e, ctx) => { setTimeout(() => { e.systemPromptOptions.appendSystemPrompt = 'LATE'; try { log(e.systemPrompt.includes('LATE'), ctx.getSystemPrompt().includes('LATE')); } catch (x) { log('threw', x.message); } }, 10); }`, `async () => { await sleep(80); }`),
		bas("bas tail prompt edit", so, so, `async (e, ctx) => { e.systemPromptOptions.appendSystemPrompt = 'TAIL'; log(e.systemPrompt.includes('TAIL')); await sleep(5); e.systemPromptOptions.appendSystemPrompt = 'TAIL2'; log(ctx.getSystemPrompt().includes('TAIL2')); }`),
		tcl("call noop", `{"b":1,"a":{"z":[1,{"q":null}]}}`, si, si, si),
		tcl("call proto", `{"__proto__":{"x":1},"n":{"__proto__":5,"constructor":2}}`, si, si, `e => log(Object.keys(e.input), Object.keys(e.input.n))`),
		tcl("call deep", `{"a":{"z":[1,{"q":null}]}}`, si, `e => { e.input.a.z[1].q = 'n'; }`, si),
		tcl("call reorder", `{"b":1,"a":2}`, si, `e => { const b = e.input.b; delete e.input.b; e.input.b = b; }`, si),
		tcl("call undefined", `{"b":1}`, si, `e => { e.input.b = undefined; }`, si),
		tcl("call undefined new", `{"b":1}`, si, `e => { e.input.n = undefined; }`, `e => log(Object.keys(e.input))`),
		tcl("call tojson", `{"b":1}`, si, `e => { e.input.toJSON = () => ({t:1}); }`, si),
		tcl("call tojson throw", `{"b":1}`, si, `e => { e.input.x = {toJSON() { throw Error('tj'); }}; }`, si),
		tcl("call reassign", `{"b":1}`, si, `e => { e.input = {b:2}; }`, si),
		tcl("call reassign then mutate", `{"b":1}`, `e => { e.input = {b:2}; }`, `e => { e.input.b = 3; }`, si),
		tcl("call mutate then reassign", `{"b":1}`, `e => { e.input.b = 5; }`, `e => { e.input = {...e.input, c:1}; }`, `e => { log(e.input); e.input.d = 1; }`),
		tcl("call reassign equal", `{"b":1}`, si, `e => { e.input = {...e.input}; }`, `e => { log(e.input); e.input.b = 9; }`),
		tcl("call both", `{"b":1}`, si, `e => { e.input.b = 7; e.input = {n:1}; }`, si),
		tcl("call reassign undefined", `{"b":1}`, si, `e => { e.input = undefined; }`, si),
		tcl("call reassign null", `{"b":1}`, si, `e => { e.input = null; }`, si),
		tcl("call other member", `{"b":1}`, si, `e => { e.toolName = 'other'; e.x = 1; }`, si),
		tcl("call frozen", `{"b":1}`, si, `e => { Object.freeze(e.input); Object.freeze(e); }`, `e => { e.input.b = 2; }`),
		tcl("call empty result", `{"b":1}`, si, `() => ({})`, si),
		tcl("call false", `{"b":1}`, si, `() => false`, si),
		tcl("call zero", `{"b":1}`, si, `() => 0`, si),
		tcl("call empty string", `{"b":1}`, si, `() => ''`, si),
		tcl("call string", `{"b":1}`, si, `() => 'x'`, si),
		tcl("call null", `{"b":1}`, si, `() => null`, si),
		tcl("call nan", `{"b":1}`, si, `() => NaN`, si),
		tcl("call function", `{"b":1}`, si, `() => () => 1`, si),
		tcl("call symbol", `{"b":1}`, si, `() => Symbol('x')`, si),
		tcl("call array", `{"b":1}`, si, `() => []`, si),
		tcl("call result undefined json", `{"b":1}`, si, `() => ({toJSON() { return undefined; }})`, si),
		tcl("call result getter", `{"b":1}`, si, `() => ({get block() { log('get'); return true; }, reason:'g'})`, si),
		tcl("call result thenable", `{"b":1}`, si, `() => ({get then() { log('then'); return undefined; }, block:true})`, si),
		tcl("call result proxy", `{"b":1}`, si, `() => new Proxy({block:true,reason:'p'}, {})`, si),
		tcl("call block lead", `{"b":1}`, `() => ({block:true,reason:'l'})`, si, si),
		tcl("call block last", `{"b":1}`, si, si, `() => ({block:true,reason:'z'})`),
		tcl("call unblocked then", `{"b":1}`, `() => ({block:false,reason:'l'})`, si, `() => ({block:false,reason:'z'})`),
		tcl("call edit block", `{"b":1}`, si, `e => { e.input.b = 4; return {block:true,reason:'z'}; }`, si),
		tcl("call throw string", `{"b":1}`, si, `() => { throw 'str'; }`, si),
		tcl("call throw null", `{"b":1}`, `() => { throw null; }`, si, si),
		tcl("call throw last edit", `{"b":1}`, si, si, `async e => { await null; e.input.b = 8; throw 42; }`),
		tcl("call throw bigint", `{"b":1}`, si, `e => { e.input.b = 1n; throw Error('orig'); }`, si),
		tcl("call surrogate", `{"b":1}`, si, `e => { e.input.b = '\ud800'; return {block:true,reason:'\udc00'}; }`, si),
		tcl("call restore", `{"b":1}`, si, `async e => { e.input.b = 3; await sleep(5); e.input.b = 1; }`, si),
		tcl("call late", `{"b":1}`, `e => { setTimeout(() => { e.input.b = 'late'; log('late'); }, 5); }`, `async e => { await sleep(40); log(e.input); }`, si),
		tcl("call retained", `{"b":1}`, `e => { st.e = e; }`, si, `async e => { await sleep(3); }`),
		ten("turn noop", tu, tu, tu),
		ten("turn push", tu, `e => { e.entries.push({type:'custom',customType:'b',data:1}); }`, tu),
		ten("turn reassign entries", tu, `e => { e.entries = [{type:'custom',customType:'b',data:1}]; }`, tu),
		ten("turn result entries", tu, `e => ({entries:[{type:'custom',customType:'b',data:1}],continue:true})`, tu),
		ten("turn result null", tu, `e => ({entries:null,continue:null})`, tu),
		ten("turn message edit", tu, `e => { e.message.content[0].text = 'B'; }`, tu),
		ten("turn tail message edit", tu, tu, `e => { e.message.content[0].text = 'C'; e.message.content.push({type:'text',text:'more'}); }`),
		ten("turn message edit throw", tu, `e => { e.message.content[0].text = 'B'; throw Error('b'); }`, tu),
		ten("turn throw push", tu, `e => { e.entries.push({type:'custom',customType:'b',data:1}); throw 'z'; }`, tu),
		ten("turn false", tu, `() => false`, tu),
		ten("turn string", tu, `() => 'x'`, tu),
		ten("turn continue assigned", tu, `e => { e.continue = true; e.outcome = 'x'; e.context = null; }`, tu),
		ten("turn entries bigint", tu, `e => { e.entries.push(1n); }`, tu),
		ten("turn malformed entries", tu, `e => { e.entries.push(5); }`, tu),
		ten("turn entries null", tu, `e => { e.entries = null; }`, tu),
		ten("turn entries push then none", `e => { e.entries.push({type:'custom',customType:'a',data:{seen:0}}); }`, tu, tu),
	}
	for i := range cs {
		if i%7 == 3 {
			cs[i].native = true
		}
	}
	return cs
}

func TestPackedHooksMatchIsolatedEdits(t *testing.T) {
	t.Parallel()
	comparePackedHooks(t, "", hookWorldEdits())
}

func hookWorldSetThinking(level string) func(*hookWorld) {
	return func(w *hookWorld) { w.mu.Lock(); w.thinking = level; w.mu.Unlock() }
}

func hookWorldStates() []hookCase {
	see := `(e, ctx, pi) => { log(pi.getThinkingLevel(), pi.getActiveTools()); }`
	wait := `async (e, ctx, pi) => { log('waiting'); await sleep(80); log(pi.getThinkingLevel()); }`
	var cs []hookCase
	for _, ev := range []string{"before_agent_start", "tool_call", "turn_end"} {
		add := func(name, a, b, c string, set func(*hookCase)) {
			tc := hookCase{name: ev + " " + name, event: ev, bodies: [3]string{a, b, c}}
			if set != nil {
				set(&tc)
			}
			cs = append(cs, tc)
		}
		change := func(tc *hookCase) { tc.at = map[string]func(*hookWorld){"waiting": hookWorldSetThinking("high")} }
		add("user changes thinking during lead wait", wait, see, see, change)
		add("user changes thinking during middle wait", see, wait, see, change)
		add("dialog changes thinking", see, `async (e, ctx, pi) => { log(await ctx.ui.input('q')); log(pi.getThinkingLevel()); }`, see, func(tc *hookCase) { tc.during = hookWorldSetThinking("high") })
		add("setThinking", see, `(e, ctx, pi) => { pi.setThinkingLevel('high'); }`, see, nil)
		add("setThinking async unawaited", see, `async (e, ctx, pi) => { await null; pi.setThinkingLevel('high'); }`, see, nil)
		add("setActiveTools", see, `(e, ctx, pi) => { pi.setActiveTools(['x']); }`, see, nil)
		add("sendMessage append", see, `async (e, ctx, pi) => { pi.sendMessage({customType:'m',content:'hey',display:false}); pi.appendEntry('k', {a:1}); }`, `(e, ctx, pi) => { log('c'); pi.appendEntry('k2', 1); }`, nil)
		add("setThinking by throwing", see, `(e, ctx, pi) => { pi.setThinkingLevel('high'); throw Error('after'); }`, see, nil)
		add("setThinking from waited timer", see, `async (e, ctx, pi) => { await new Promise(r => setTimeout(() => { pi.setThinkingLevel('high'); r(); }, 5)); }`, see, nil)
		add("setThinking from earlier member timer", `(e, ctx, pi) => { setTimeout(() => pi.setThinkingLevel('high'), 5); }`, `async () => { await sleep(80); }`, see, nil)
		add("on during dispatch", `(e, ctx, pi) => { const k = key(e); pi.on(e.type, x => { if (key(x) === k) log('new a'); }); }`, see, `(e, ctx, pi) => { const k = key(e); pi.on(e.type, x => { if (key(x) === k) log('new c'); }); }`, nil)
		add("events listener async sets thinking", `(e, ctx, pi) => { pi.events.on(e.type + 'y', async () => { await sleep(5); pi.setThinkingLevel('high'); }); }`, `async (e, ctx, pi) => { pi.events.emit(e.type + 'y', 1); await sleep(80); }`, see, nil)
		add("cancel before", see, see, see, func(tc *hookCase) { tc.aborted = true })
		add("cancel during lead", `async (e, ctx) => { log('waiting'); await sleep(60); log('done', !!ctx.signal?.aborted); }`, see, see, func(tc *hookCase) {
			tc.at = map[string]func(*hookWorld){"waiting": func(w *hookWorld) { w.cancel() }}
		})
		add("cancel during tail", see, `async (e, ctx) => { log('waiting'); await sleep(60); log('done', !!ctx.signal?.aborted); }`, see, func(tc *hookCase) {
			tc.at = map[string]func(*hookWorld){"waiting": func(w *hookWorld) { w.cancel() }}
		})
		add("cancel tail dialog", see, `async (e, ctx) => { try { log(await ctx.ui.input('q2')); } catch (x) { log('threw', x.message); } }`, see, func(tc *hookCase) {
			tc.during = func(w *hookWorld) { w.cancel(); time.Sleep(30 * time.Millisecond) }
		})
	}
	live := ten("turn context preview", `async e => { log('waiting'); await sleep(80); }`, `e => { log(e.context.canContinue); }`, `e => { log(e.context.canContinue); }`)
	live.at = map[string]func(*hookWorld){"waiting": hookWorldSetThinking("high")}
	cs = append(cs, live,
		ten("turn invalid entries", `e => { e.entries.push({type:'custom',customType:'bad'}); }`, `() => {}`, `() => {}`),
		ten("turn invalid then repair", `e => { e.entries.push({type:'custom',customType:'bad'}); }`, `() => {}`, `e => { e.entries.length = 0; }`),
	)
	return cs
}

func TestPackedHooksMatchIsolatedState(t *testing.T) {
	t.Parallel()
	comparePackedHooks(t, "", hookWorldStates())
}

// The prompt line of RPC mode is released at the first suspension of a before_agent_start handler (rpcAwaitHandler).
func TestPackedHooksMatchIsolatedRPCAck(t *testing.T) {
	t.Parallel()
	quick := `(e, ctx) => { log('ran'); }`
	micro := `async () => { for (let i = 0; i < 50; i++) await null; log('micro'); }`
	slow := `async () => { log('start'); await sleep(60); log('end'); }`
	var cs []hookCase
	add := func(tc hookCase, during func(*hookWorld)) {
		tc.ack = true
		tc.during = during
		cs = append(cs, tc)
	}
	pause := func(w *hookWorld) { time.Sleep(60 * time.Millisecond); w.note("answered") }
	dialog := `async (e, ctx) => { log(await ctx.ui.input('q')); }`
	add(bas("ack none", quick, quick, quick), nil)
	add(bas("ack micro", micro, micro, micro), nil)
	add(bas("ack lead sleep", slow, quick, quick), nil)
	add(bas("ack middle sleep", quick, slow, quick), nil)
	add(bas("ack last sleep", quick, micro, slow), nil)
	add(bas("ack two sleeps", slow, slow, quick), nil)
	add(bas("ack lead dialog", dialog, quick, quick), pause)
	add(bas("ack middle dialog", quick, dialog, quick), pause)
	add(bas("ack last dialog", quick, micro, dialog), pause)
	add(bas("ack short host call", quick, `async (e, ctx, pi) => { pi.setThinkingLevel('high'); await null; log('b'); }`, quick), nil)
	add(bas("ack edited then dialog", `e => { e.systemPromptOptions.appendSystemPrompt = 'x'; }`, dialog, quick), pause)
	comparePackedHooks(t, "rpc", cs)
}

func TestPackedHooksMatchIsolatedNested(t *testing.T) {
	t.Parallel()
	nested := func(w *hookWorld) {
		c := hookWorldCall("inner", `{"v":1}`)
		r, err := w.runner.EmitToolCall(context.Background(), c)
		in, _ := json.Marshal(c.Input)
		w.note(fmt.Sprintf("inner done %s %v %v", in, r, err))
	}
	inner := tcl("inner", "", `e => { log('inner', e.input); }`, `e => { log('inner', e.input); e.input.v = 2; }`, `async e => { await sleep(2); log('inner', e.input); }`)
	dialog := `async (e, ctx) => { log('before'); await ctx.ui.input('q'); log('after', key(e)); if (e.input) e.input.outer = 1; }`
	see := `(e, ctx) => { log(key(e), e.input ?? ''); }`
	cs := []hookCase{inner}
	for _, tc := range []hookCase{
		tcl("nested lead", "", dialog, see, see), tcl("nested middle", "", see, dialog, see), tcl("nested last", "", see, see, dialog),
		bas("nested bas middle", see, dialog, see), ten("nested turn middle", see, dialog, see),
	} {
		tc.during = nested
		cs = append(cs, tc)
	}
	comparePackedHooks(t, "", cs)
}

// Many tool_call dispatches overlap; each must see its own input only, once per handler and in order.
func TestPackedHooksMatchIsolatedConcurrent(t *testing.T) {
	t.Parallel()
	body := `async e => { if (e.input.n %% 3 === %d) await sleep(e.input.n %% 5); e.input.seen ??= []; if (e.input.n %% 4 === %d) e.input.seen.push(ME); st[e.input.n] = (st[e.input.n] ?? 0) + 1; if (st[e.input.n] !== 1) log('twice', e.input.n); if (e.input.n %% 7 === %d) return {block:true, reason: ME + e.input.n}; }`
	tc := hookCase{name: "par", event: "tool_call", bodies: [3]string{fmt.Sprintf(body, 0, 0, 0), fmt.Sprintf(body, 1, 1, 1), fmt.Sprintf(body, 2, 2, 2)}}
	w := newHookWorld(t, []hookCase{tc}, false, "")
	write(t, filepath.Join(w.root, "effects"), "")
	var wg sync.WaitGroup
	for n := range 400 {
		if n%16 == 0 {
			wg.Wait()
		}
		wg.Go(func() {
			c := hookWorldCall("par", fmt.Sprintf(`{"n":%d}`, n))
			r, err := w.runner.EmitToolCall(t.Context(), c)
			block := ""
			if n%7 < 3 {
				block = fmt.Sprintf("%c%d", 'a'+n%7, n)
			}
			got := ""
			if r != nil {
				got = r.Reason
			}
			if err != nil || got != block {
				t.Errorf("call %d: %q %v, want %q", n, got, err, block)
			}
			want := fmt.Sprintf(`{"n":%d,"seen":[]}`, n)
			if n%4 < 3 && (n%7 >= 3 || n%7 >= n%4) {
				want = fmt.Sprintf(`{"n":%d,"seen":["%c"]}`, n, 'a'+n%4)
			}
			if in, _ := json.Marshal(c.Input); string(in) != want {
				t.Errorf("call %d input %s, want %s", n, in, want)
			}
		})
	}
	wg.Wait()
	if data, _ := os.ReadFile(filepath.Join(w.root, "effects")); len(data) != 0 {
		t.Error(string(data))
	}
}

// A reply over the frame cap fails its own handler and no other.
func TestPackedHooksMatchIsolatedOversizedReply(t *testing.T) {
	t.Parallel()
	cs := []hookCase{
		bas("big lead", `e => { e.systemPromptOptions.appendSystemPrompt = 'x'.repeat(130 * 1024 * 1024); }`, `() => log('ran')`, `() => log('ran')`),
		bas("big middle", `() => log('ran')`, `() => ({message:{customType:'m',content:'x'.repeat(130 * 1024 * 1024),display:false}})`, `() => log('ran')`),
		tcl("big call", "", `() => log('ran')`, `() => ({block:true,reason:'x'.repeat(130 * 1024 * 1024)})`, `() => log('ran')`),
	}
	comparePackedHooks(t, "", cs)
}

// A process that dies or is reloaded in the middle of a dispatch: no handler runs twice, a handler after the packed ones still runs, and the errors name the handlers that had no answer. A cell that dies takes its members with it, so only the invariants are compared with the isolated run.
func TestPackedHooksMatchIsolatedCrashAndReload(t *testing.T) {
	t.Parallel()
	quick := `() => { log('ran'); }`
	for _, ev := range []string{"before_agent_start", "tool_call", "turn_end"} {
		for name, bodies := range map[string][3]string{
			"crash lead":         {`() => { log('ran'); process.exit(3); }`, quick, quick},
			"crash middle":       {quick, `() => { log('ran'); process.exit(3); }`, quick},
			"crash middle async": {quick, `async () => { log('ran'); await sleep(10); process.exit(3); }`, quick},
			"crash last":         {quick, quick, `async () => { log('ran'); await null; process.exit(3); }`},
			"crash after edit":   {quick, `(e, ctx, pi) => { log('ran'); pi.setThinkingLevel('high'); setImmediate(() => process.exit(3)); return new Promise(() => {}); }`, quick},
			"reload lead":        {`async () => { log('waiting'); await sleep(150); log('done'); }`, quick, quick},
			"reload lead long":   {`async () => { log('waiting'); await sleep(2500); log('done'); }`, quick, quick},
			"reload middle":      {quick, `async () => { log('waiting'); await sleep(150); log('done'); }`, quick},
		} {
			for _, isolated := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/isolated=%t", ev, name, isolated), func(t *testing.T) {
					tc := hookCase{name: "x", event: ev, bodies: bodies}
					w := newHookWorld(t, []hookCase{tc}, isolated, "")
					w.tail = true
					reloaded := make(chan struct{})
					if strings.HasPrefix(name, "reload") {
						configs := w.configs
						w.h.SetConfigLoader(func() ([]ExtConfig, error) { return configs, nil })
						tc.at = map[string]func(*hookWorld){"waiting": func(w *hookWorld) {
							go func() {
								defer close(reloaded)
								start := time.Now()
								defer func() { w.note("reload returned"); t.Logf("reload took %v", time.Since(start)) }()
								if _, err := w.h.Reload(t.Context()); err != nil {
									t.Error(err)
								}
							}()
						}}
					} else {
						close(reloaded)
					}
					start := time.Now()
					got := w.emit(t, tc)
					if time.Since(start) > 10*time.Second {
						t.Errorf("dispatch took %v", time.Since(start))
					}
					<-reloaded
					t.Logf("transcript:\n%s", got)
					for _, m := range []string{"a:ran", "b:ran", "c:ran", "a:waiting", "b:waiting"} {
						if strings.Count(got, m+"\n") > 1 {
							t.Errorf("%s twice", m)
						}
					}
					if ev != "tool_call" && !strings.Contains(got, "native") {
						t.Error("the handler after the cell did not run")
					}
				})
			}
		}
	}
}

// After the supervisor restarts a crashed process, the next dispatches run every handler again.
func TestPackedHooksMatchIsolatedAfterRestart(t *testing.T) {
	t.Parallel()
	for _, ev := range []string{"before_agent_start", "tool_call", "turn_end"} {
		for _, isolated := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/isolated=%t", ev, isolated), func(t *testing.T) {
				quick := `() => { log('ran'); }`
				cases := []hookCase{{name: "x", event: ev, bodies: [3]string{quick, `() => { log('ran'); process.exit(3); }`, quick}}, {name: "y", event: ev, bodies: [3]string{quick, quick, quick}}}
				w := newHookWorldRestarting(t, cases, isolated, "", 5)
				t.Logf("crash:\n%s", w.emit(t, cases[0]))
				var got string
				for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
					if got = w.emit(t, cases[1]); strings.Contains(got, "a:ran\nb:ran\nc:ran\n") {
						t.Logf("recovered with %d requests", w.requests.Load())
						return
					}
				}
				t.Errorf("12s after the crash the handlers still do not run:\n%s", got)
			})
		}
	}
}

// Removed and added handlers, the run's signal and errors with a cause, a code or no message.
func TestPackedHooksMatchIsolatedMisc(t *testing.T) {
	t.Parallel()
	var cs []hookCase
	see := `(e, ctx) => { log('ran', ctx.signal === undefined ? 'none' : ctx.signal.aborted); }`
	for _, ev := range []string{"before_agent_start", "tool_call", "turn_end"} {
		add := func(name, a, b, c string) *hookCase {
			cs = append(cs, hookCase{name: ev + " " + name, event: ev, bodies: [3]string{a, b, c}})
			return &cs[len(cs)-1]
		}
		add("signal", see, see, see)
		*add("signal aborts in lead", `async (e, ctx) => { log('waiting'); await new Promise(r => { if (ctx.signal.aborted) r(); ctx.signal.addEventListener('abort', r); }); log('abort seen', ctx.signal.aborted); }`, see, see) = hookCase{name: ev + " signal aborts in lead", event: ev, bodies: cs[len(cs)-1].bodies, at: map[string]func(*hookWorld){"waiting": func(w *hookWorld) { w.abort() }}}
		*add("signal aborts in tail", see, "", see) = hookCase{name: ev + " signal aborts in tail", event: ev, bodies: [3]string{see, `async (e, ctx) => { log('waiting'); await new Promise(r => { if (ctx.signal.aborted) r(); ctx.signal.addEventListener('abort', r); }); log('abort seen', ctx.signal.aborted); }`, see}, at: map[string]func(*hookWorld){"waiting": func(w *hookWorld) { w.abort() }}}
		add("off a handler of another member's snapshot", `(e, ctx, pi) => { const k = key(e); st[k] = pi.on(e.type, x => { if (key(x) === k) log('second'); }); }`, see, `(e, ctx, pi) => { pi.events.emit('x', 1); }`)
		add("error forms", `() => { throw Object.assign(new TypeError(''), {code: 'E1'}); }`, `() => { throw new Error('b', {cause: 1}); }`, `() => Promise.reject({message: 'plain'})`)
		add("then getter throws", see, `() => ({get then() { throw Error('then'); }})`, see)
		add("thenable", see, `() => ({then(r) { r(undefined); }})`, see)
		add("thenable result", see, `() => ({then(r) { log('then'); setTimeout(() => r({}), 5); }})`, see)
		add("freeze event", `e => { Object.freeze(e); }`, `e => { e.extra = 1; }`, `e => { log(Object.keys(e), e.extra ?? 'no extra'); }`)
		add("prototype", `e => { Object.setPrototypeOf(e, {evil: 1}); }`, `e => { log(e.evil ?? 'clean'); }`, see)
		add("long microtasks", see, `async () => { for (let i = 0; i < 2000; i++) await null; }`, see)
		add("immediate order", `() => { setImmediate(() => log('immediate')); process.nextTick(() => log('tick')); }`, `async () => { await sleep(20); }`, `() => {}`)
	}
	comparePackedHooks(t, "", cs)
}
