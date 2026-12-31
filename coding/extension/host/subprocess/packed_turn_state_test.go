//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
)

type packedTurnSnapshot struct {
	Observed []string
	Result   string
	Err      string
	Failures []string
}

type packedTurnGate struct {
	conn           net.Conn
	setLevel       func(string)
	cancelDispatch context.CancelFunc
	abortRun       context.CancelFunc
}

type packedTurnCase struct {
	name    string
	event   string
	sources func(log string, gatePort int) [3]string
	onGate  func(g packedTurnGate) error
	check   func(t *testing.T, got packedTurnSnapshot)
}

// TestPackedTurnHooksMatchIsolated compares packed and isolated real Node
// execution for before_agent_start, tool_call, and turn_end across true async
// awaits, explicit prompt edits, async handler errors, and cancellation,
// asserting the actual values observed by subsequent handlers.
func TestPackedTurnHooksMatchIsolated(t *testing.T) {
	nodeCellRequireNode(t)

	waitGateJS := func(port int) string {
		return fmt.Sprintf(`() => new Promise((resolve, reject) => {
  const s = createConnection(%d, '127.0.0.1');
  s.once('end', () => resolve());
  s.once('error', reject);
  s.resume();
})`, port)
	}

	waitAbortGateJS := func(port int) string {
		return fmt.Sprintf(`(ctx, onAbort) => new Promise((resolve, reject) => {
  if (!ctx?.signal) { reject(new Error('missing ctx.signal')); return; }
  if (ctx.signal.aborted) { reject(new Error('ctx.signal already aborted')); return; }
  const s = createConnection(%d, '127.0.0.1');
  let settled = false;
  const finish = () => {
    if (settled) return;
    settled = true;
    try {
      onAbort();
    } catch (err) {
      s.destroy();
      reject(err);
      return;
    }
    s.end('ok');
    resolve();
  };
  s.on('error', (err) => {
    if (settled) return;
    settled = true;
    ctx.signal.removeEventListener('abort', finish);
    reject(err);
  });
  ctx.signal.addEventListener('abort', finish, { once: true });
})`, port)
	}

	readGateAck := func(conn net.Conn) error {
		defer func() { _ = conn.Close() }()
		var buf [2]byte
		if _, err := io.ReadFull(conn, buf[:]); err != nil {
			return fmt.Errorf("gate ack: %w", err)
		}
		if string(buf[:]) != "ok" {
			return fmt.Errorf("gate ack = %q, want %q", string(buf[:]), "ok")
		}
		return nil
	}

	cases := []packedTurnCase{
		{
			name:  "before_agent_start_await_prompt_edit_and_async_error",
			event: "before_agent_start",
			sources: func(log string, port int) [3]string {
				return [3]string{
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
import {createConnection} from 'node:net';
const waitGate = %s;
export default pi => pi.on('before_agent_start', async (e, ctx) => {
  await waitGate();
  e.systemPromptOptions.appendSystemPrompt = 'AWAIT_EDIT';
  appendFileSync(%q, JSON.stringify({m:'0', promptHas: ctx.getSystemPrompt().includes('AWAIT_EDIT')}) + '\n');
});`, waitGateJS(port), log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('before_agent_start', async (e, ctx) => {
  appendFileSync(%q, JSON.stringify({
    m:'1',
    level: pi.getThinkingLevel(),
    append: e.systemPromptOptions.appendSystemPrompt,
    promptHas: e.systemPrompt.includes('AWAIT_EDIT'),
    ctxPromptHas: ctx.getSystemPrompt().includes('AWAIT_EDIT'),
  }) + '\n');
  e.systemPromptOptions.appendSystemPrompt += '+ERR_EDIT';
  await Promise.resolve();
  throw new Error('async-bas-boom');
});`, log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('before_agent_start', (e, ctx) => {
  const append = e.systemPromptOptions.appendSystemPrompt;
  appendFileSync(%q, JSON.stringify({
    m:'2',
    level: pi.getThinkingLevel(),
    append,
    ctxPromptHas: ctx.getSystemPrompt().includes('AWAIT_EDIT+ERR_EDIT'),
  }) + '\n');
  e.systemPromptOptions.appendSystemPrompt = append + '+AFTER_ERR';
  return {message:{customType:'note', content:'seen=' + append, display:false}};
});`, log),
				}
			},
			onGate: func(g packedTurnGate) error {
				g.setLevel("high")
				_ = g.conn.Close()
				return nil
			},
			check: func(t *testing.T, got packedTurnSnapshot) {
				wantObserved := []string{
					`{"m":"0","promptHas":true}`,
					`{"m":"1","level":"high","append":"AWAIT_EDIT","promptHas":true,"ctxPromptHas":true}`,
					`{"m":"2","level":"high","append":"AWAIT_EDIT+ERR_EDIT","ctxPromptHas":true}`,
				}
				if !slices.Equal(got.Observed, wantObserved) {
					t.Errorf("observed = %v, want %v", got.Observed, wantObserved)
				}
				if got.Result != "append=AWAIT_EDIT+ERR_EDIT+AFTER_ERR msgs=seen=AWAIT_EDIT+ERR_EDIT" {
					t.Errorf("result = %q", got.Result)
				}
				if !slices.Equal(got.Failures, []string{"member-1:async-bas-boom"}) {
					t.Errorf("failures = %v", got.Failures)
				}
			},
		},
		{
			name:  "tool_call_await_input_edit_and_async_error",
			event: "tool_call",
			sources: func(log string, port int) [3]string {
				return [3]string{
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
import {createConnection} from 'node:net';
const waitGate = %s;
export default pi => pi.on('tool_call', async (e) => {
  await waitGate();
  e.input.step = 'm0';
  e.input.tags = ['from-m0'];
  appendFileSync(%q, JSON.stringify({m:'0', step: e.input.step}) + '\n');
});`, waitGateJS(port), log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('tool_call', async (e) => {
  appendFileSync(%q, JSON.stringify({
    m:'1',
    level: pi.getThinkingLevel(),
    step: e.input.step,
    tags: e.input.tags,
  }) + '\n');
  e.input.step = 'm1';
  await Promise.resolve();
  throw new Error('async-tool-boom');
});`, log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('tool_call', (e) => {
  appendFileSync(%q, JSON.stringify({m:'2', step: e.input.step}) + '\n');
});`, log),
				}
			},
			onGate: func(g packedTurnGate) error {
				g.setLevel("high")
				_ = g.conn.Close()
				return nil
			},
			check: func(t *testing.T, got packedTurnSnapshot) {
				wantObserved := []string{
					`{"m":"0","step":"m0"}`,
					`{"m":"1","level":"high","step":"m0","tags":["from-m0"]}`,
				}
				if !slices.Equal(got.Observed, wantObserved) {
					t.Errorf("observed = %v, want %v", got.Observed, wantObserved)
				}
				if got.Result != "step=m1 block=false" {
					t.Errorf("result = %q", got.Result)
				}
				if !strings.Contains(got.Err, "async-tool-boom") {
					t.Errorf("err = %q, want async-tool-boom", got.Err)
				}
			},
		},
		{
			name:  "turn_end_await_draft_edit_and_async_error",
			event: "turn_end",
			sources: func(log string, port int) [3]string {
				return [3]string{
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
import {createConnection} from 'node:net';
const waitGate = %s;
export default pi => pi.on('turn_end', async (e) => {
  await waitGate();
  e.entries.push({type:'custom', customType:'from-m0', data:{step:'m0'}});
  appendFileSync(%q, JSON.stringify({m:'0', entries: e.entries.map(x => x.customType)}) + '\n');
  return {entries: e.entries, continue: true};
});`, waitGateJS(port), log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('turn_end', async (e) => {
  appendFileSync(%q, JSON.stringify({
    m:'1',
    level: pi.getThinkingLevel(),
    cont: e.continue,
    entries: e.entries.map(x => x.customType),
    ctxEntries: e.context.contextEntries.length,
  }) + '\n');
  e.entries.push({type:'custom', customType:'from-m1', data:{seenContinue: e.continue}});
  await Promise.resolve();
  throw new Error('async-turn-boom');
});`, log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('turn_end', (e) => {
  appendFileSync(%q, JSON.stringify({
    m:'2',
    level: pi.getThinkingLevel(),
    cont: e.continue,
    entries: e.entries.map(x => x.customType),
    ctxEntries: e.context.contextEntries.length,
  }) + '\n');
});`, log),
				}
			},
			onGate: func(g packedTurnGate) error {
				g.setLevel("high")
				_ = g.conn.Close()
				return nil
			},
			check: func(t *testing.T, got packedTurnSnapshot) {
				wantObserved := []string{
					`{"m":"0","entries":["from-m0"]}`,
					`{"m":"1","level":"high","cont":true,"entries":["from-m0"],"ctxEntries":1}`,
					`{"m":"2","level":"high","cont":true,"entries":["from-m0","from-m1"],"ctxEntries":2}`,
				}
				if !slices.Equal(got.Observed, wantObserved) {
					t.Errorf("observed = %v, want %v", got.Observed, wantObserved)
				}
				if got.Result != "entries=from-m0,from-m1 continue=true" {
					t.Errorf("result = %q", got.Result)
				}
				if !slices.Equal(got.Failures, []string{"member-1:async-turn-boom"}) {
					t.Errorf("failures = %v", got.Failures)
				}
			},
		},
		{
			name:  "tool_call_cancel_during_await_preserves_signal_and_edits",
			event: "tool_call",
			sources: func(log string, port int) [3]string {
				return [3]string{
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
import {createConnection} from 'node:net';
const waitAbort = %s;
export default pi => pi.on('tool_call', async (e, ctx) => {
  await waitAbort(ctx, () => {
    e.input.step = 'aborted-m0';
    appendFileSync(%q, JSON.stringify({m:'0', aborted: Boolean(ctx.signal?.aborted)}) + '\n');
  });
});`, waitAbortGateJS(port), log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('tool_call', (e, ctx) => {
  appendFileSync(%q, JSON.stringify({
    m:'1',
    level: pi.getThinkingLevel(),
    step: e.input.step,
    aborted: Boolean(ctx.signal?.aborted),
  }) + '\n');
  e.input.step = 'aborted-m1';
});`, log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('tool_call', (e, ctx) => {
  appendFileSync(%q, JSON.stringify({
    m:'2',
    level: pi.getThinkingLevel(),
    step: e.input.step,
    aborted: Boolean(ctx.signal?.aborted),
  }) + '\n');
});`, log),
				}
			},
			onGate: func(g packedTurnGate) error {
				g.setLevel("high")
				g.cancelDispatch()
				return readGateAck(g.conn)
			},
			check: func(t *testing.T, got packedTurnSnapshot) {
				wantObserved := []string{
					`{"m":"0","aborted":true}`,
					`{"m":"1","level":"high","step":"aborted-m0","aborted":true}`,
					`{"m":"2","level":"high","step":"aborted-m1","aborted":true}`,
				}
				if !slices.Equal(got.Observed, wantObserved) {
					t.Errorf("observed = %v, want %v", got.Observed, wantObserved)
				}
				if got.Result != "step=aborted-m1 block=false" || got.Err != "" || len(got.Failures) != 0 {
					t.Errorf("result=%q err=%q failures=%v", got.Result, got.Err, got.Failures)
				}
			},
		},
		{
			name:  "before_agent_start_cancel_during_await_keeps_prior_prompt_edit",
			event: "before_agent_start",
			sources: func(log string, port int) [3]string {
				return [3]string{
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('before_agent_start', (e) => {
  e.systemPromptOptions.appendSystemPrompt = 'PRE_CANCEL';
  appendFileSync(%q, JSON.stringify({m:'0', append: e.systemPromptOptions.appendSystemPrompt}) + '\n');
});`, log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
import {createConnection} from 'node:net';
const waitAbort = %s;
export default pi => pi.on('before_agent_start', async (e, ctx) => {
  const append = e.systemPromptOptions.appendSystemPrompt;
  await waitAbort(ctx, () => {
    appendFileSync(%q, JSON.stringify({m:'1', append, aborted: Boolean(ctx.signal?.aborted)}) + '\n');
  });
});`, waitAbortGateJS(port), log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('before_agent_start', () => {
  appendFileSync(%q, JSON.stringify({m:'2'}) + '\n');
});`, log),
				}
			},
			onGate: func(g packedTurnGate) error {
				g.cancelDispatch()
				return readGateAck(g.conn)
			},
			check: func(t *testing.T, got packedTurnSnapshot) {
				wantObserved := []string{
					`{"m":"0","append":"PRE_CANCEL"}`,
					`{"m":"1","append":"PRE_CANCEL","aborted":true}`,
				}
				if !slices.Equal(got.Observed, wantObserved) {
					t.Errorf("observed = %v, want %v", got.Observed, wantObserved)
				}
				if got.Result != "append=PRE_CANCEL msgs=" || got.Err != "" || len(got.Failures) != 0 {
					t.Errorf("result=%q err=%q failures=%v", got.Result, got.Err, got.Failures)
				}
			},
		},
		{
			name:  "turn_end_cancel_during_await_keeps_prior_draft",
			event: "turn_end",
			sources: func(log string, port int) [3]string {
				return [3]string{
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('turn_end', (e) => {
  e.entries.push({type:'custom', customType:'from-m0', data:{step:'m0'}});
  appendFileSync(%q, JSON.stringify({m:'0', entries: e.entries.map(x => x.customType)}) + '\n');
  return {entries: e.entries, continue: true};
});`, log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
import {createConnection} from 'node:net';
const waitAbort = %s;
export default pi => pi.on('turn_end', async (e, ctx) => {
  const entries = e.entries.map(x => x.customType);
  await waitAbort(ctx, () => {
    appendFileSync(%q, JSON.stringify({m:'1', entries, cont: e.continue, aborted: Boolean(ctx.signal?.aborted)}) + '\n');
  });
});`, waitAbortGateJS(port), log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('turn_end', () => {
  appendFileSync(%q, JSON.stringify({m:'2'}) + '\n');
});`, log),
				}
			},
			onGate: func(g packedTurnGate) error {
				g.cancelDispatch()
				return readGateAck(g.conn)
			},
			check: func(t *testing.T, got packedTurnSnapshot) {
				wantObserved := []string{
					`{"m":"0","entries":["from-m0"]}`,
					`{"m":"1","entries":["from-m0"],"cont":true,"aborted":true}`,
				}
				if !slices.Equal(got.Observed, wantObserved) {
					t.Errorf("observed = %v, want %v", got.Observed, wantObserved)
				}
				if got.Result != "entries=from-m0 continue=true" || got.Err != "" || len(got.Failures) != 0 {
					t.Errorf("result=%q err=%q failures=%v", got.Result, got.Err, got.Failures)
				}
			},
		},
		{
			name:  "turn_end_run_abort_during_await_continues_to_later_handlers",
			event: "turn_end",
			sources: func(log string, port int) [3]string {
				return [3]string{
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('turn_end', (e) => {
  e.entries.push({type:'custom', customType:'from-m0', data:{step:'m0'}});
  appendFileSync(%q, JSON.stringify({m:'0', entries: e.entries.map(x => x.customType)}) + '\n');
  return {entries: e.entries, continue: true};
});`, log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
import {createConnection} from 'node:net';
const waitAbort = %s;
export default pi => pi.on('turn_end', async (e, ctx) => {
  const entries = e.entries.map(x => x.customType);
  await waitAbort(ctx, () => {
    e.entries.push({type:'custom', customType:'from-m1', data:{step:'m1'}});
    appendFileSync(%q, JSON.stringify({m:'1', entries, cont: e.continue, aborted: Boolean(ctx.signal?.aborted)}) + '\n');
  });
});`, waitAbortGateJS(port), log),
					fmt.Sprintf(`import {appendFileSync} from 'node:fs';
export default pi => pi.on('turn_end', (e, ctx) => {
  appendFileSync(%q, JSON.stringify({
    m:'2',
    level: pi.getThinkingLevel(),
    entries: e.entries.map(x => x.customType),
    cont: e.continue,
    aborted: Boolean(ctx.signal?.aborted),
  }) + '\n');
  e.entries.push({type:'custom', customType:'from-m2', data:{step:'m2'}});
});`, log),
				}
			},
			onGate: func(g packedTurnGate) error {
				g.setLevel("high")
				g.abortRun()
				return readGateAck(g.conn)
			},
			check: func(t *testing.T, got packedTurnSnapshot) {
				wantObserved := []string{
					`{"m":"0","entries":["from-m0"]}`,
					`{"m":"1","entries":["from-m0"],"cont":true,"aborted":true}`,
					`{"m":"2","level":"high","entries":["from-m0","from-m1"],"cont":true,"aborted":true}`,
				}
				if !slices.Equal(got.Observed, wantObserved) {
					t.Errorf("observed = %v, want %v", got.Observed, wantObserved)
				}
				if got.Result != "entries=from-m0,from-m1,from-m2 continue=true" || got.Err != "" || len(got.Failures) != 0 {
					t.Errorf("result=%q err=%q failures=%v", got.Result, got.Err, got.Failures)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolated := runPackedTurnCase(t, tc, false)
			packed := runPackedTurnCase(t, tc, true)
			if !reflect.DeepEqual(packed, isolated) {
				t.Fatalf("packed != isolated\npacked:   %+v\nisolated: %+v", packed, isolated)
			}
			tc.check(t, packed)
		})
	}
}

func runPackedTurnCase(t *testing.T, tc packedTurnCase, packed bool) packedTurnSnapshot {
	t.Helper()
	root := t.TempDir()
	log := filepath.Join(root, "observed.jsonl")
	write(t, log, "")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	port := ln.Addr().(*net.TCPAddr).Port

	var level atomic.Pointer[string]
	setLevel := func(v string) { level.Store(&v) }
	setLevel("low")

	dispatchCtx, cancelDispatch := context.WithCancel(t.Context())
	defer cancelDispatch()
	runSignal, abortRun := context.WithCancel(dispatchCtx)
	defer abortRun()

	h := NewHostWithConfigRoot(root, t.TempDir())
	t.Cleanup(func() { h.Shutdown("test done") })
	bridge := NewUIBridge(nil)
	bridge.SetActions(&HostCallbacks{
		GetThinkingLevel: func() string { return *level.Load() },
		GetSignal:        func() context.Context { return runSignal },
	})
	h.SetUIBridge(bridge)

	sources := tc.sources(log, port)
	configs := make([]ExtConfig, len(sources))
	for i, src := range sources {
		name := fmt.Sprintf("member-%d", i)
		path := filepath.Join(root, name+".mjs")
		write(t, path, src)
		cfg := ExtConfig{Name: name, Source: path, Enabled: true, SupervisorConfig: SupervisorConfig{MaxCrashes: 1}}
		if !packed {
			cfg.Isolation = "isolated"
		}
		configs[i] = cfg
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatalf("packed=%v loaded %d extensions: %v", packed, len(loaded), errs)
	}
	present, keys := packedCellSnapshot(h, "member-0", "member-1", "member-2")
	shared := present[0] && present[1] && present[2] && keys[0] != "" && keys[0] == keys[1] && keys[1] == keys[2]
	if shared != packed {
		t.Fatalf("packed=%v presence=%v keys=%v", packed, present, keys)
	}

	runner := inproc.NewRunner(loaded, root)
	var failures []string
	runner.AddErrorListener(func(e *extension.ExtensionError) {
		idx := slices.IndexFunc(loaded, func(ext extension.Extension) bool { return ext.Path == e.ExtensionPath })
		owner := e.ExtensionPath
		if idx >= 0 {
			owner = fmt.Sprintf("member-%d", idx)
		}
		failures = append(failures, owner+":"+e.Error)
	})

	var gateAccepted atomic.Bool
	gateDone := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			gateDone <- nil
			return
		}
		gateAccepted.Store(true)
		gateDone <- tc.onGate(packedTurnGate{
			conn:           conn,
			setLevel:       setLevel,
			cancelDispatch: cancelDispatch,
			abortRun:       abortRun,
		})
	}()

	var snap packedTurnSnapshot
	switch tc.event {
	case "before_agent_start":
		res, err := runner.EmitBeforeAgentStart(dispatchCtx, extension.UserPromptTrigger("hello", nil), extension.BuildSystemPromptOptions{Cwd: root, SelectedTools: []string{"read"}})
		if err != nil {
			snap.Err = err.Error()
		}
		var appendPrompt string
		var msgs []string
		if res != nil {
			if res.SystemPromptOptions != nil {
				appendPrompt = res.SystemPromptOptions.AppendSystemPrompt
			}
			for _, m := range res.Messages {
				msgs = append(msgs, fmt.Sprint(m.Content))
			}
		}
		snap.Result = fmt.Sprintf("append=%s msgs=%s", appendPrompt, strings.Join(msgs, ","))
	case "tool_call":
		call := extension.CustomToolCallEvent{
			Type:       "tool_call",
			ToolCallID: "call-1",
			ToolName:   "probe",
			Input:      map[string]any{"step": "init"},
			WireInput:  new(json.RawMessage),
		}
		res, err := runner.EmitToolCall(dispatchCtx, call)
		if err != nil {
			snap.Err = err.Error()
		}
		step, _ := call.Input["step"].(string)
		blocked := res != nil && res.Block
		snap.Result = fmt.Sprintf("step=%s block=%t", step, blocked)
	case "turn_end":
		res, err := runner.EmitBoundary(dispatchCtx, extension.TurnEndEvent{
			Type:           "turn_end",
			MessageEntryID: "turn-1",
			Message:        wireMessage(map[string]any{"role": "assistant", "content": []any{}, "stopReason": "stop"}),
			ToolResults:    []extension.ToolResultMessage{},
			BoundaryState:  &extension.BoundaryState{Outcome: extension.AgentActivityCompleted},
		}, func(drafts []extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
			entries := make([]extension.ProjectedSessionEntry, len(drafts))
			for i, d := range drafts {
				entries[i] = extension.ProjectedSessionEntry{
					SourceEntry: map[string]any{"type": d.Type, "customType": d.CustomType},
					Messages:    []extension.AgentMessage{},
				}
			}
			return extension.BoundaryContextPreview{
				ContextEntries:  entries,
				ContextMessages: []extension.AgentMessage{},
				LLMMessages:     []ai.Message{},
				PendingMessages: []extension.AgentMessage{},
			}, nil
		})
		if err != nil {
			snap.Err = err.Error()
		}
		var names []string
		for _, entry := range res.Entries {
			names = append(names, entry.CustomType)
		}
		snap.Result = fmt.Sprintf("entries=%s continue=%t", strings.Join(names, ","), res.Continue)
	default:
		t.Fatalf("unexpected event %q", tc.event)
	}

	_ = ln.Close()
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	select {
	case gateErr := <-gateDone:
		if gateErr != nil {
			t.Errorf("packed=%v %v", packed, gateErr)
		}
	case <-timer.C:
		t.Fatalf("packed=%v gate handler did not settle", packed)
	}
	if !gateAccepted.Load() {
		t.Errorf("packed=%v gate was never reached (err=%q failures=%v)", packed, snap.Err, failures)
	}

	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "" {
			snap.Observed = append(snap.Observed, line)
		}
	}
	snap.Failures = failures
	return snap
}
