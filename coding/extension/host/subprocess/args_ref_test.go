package subprocess

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/internal/boundarywire"
)

// TestEventArgsRefMissingAndStaleFailLoudly verifies across the Node runtime
// and Go SDK that:
// 1) a missing args_ref fails loudly rather than falling back to stale data,
// 2) an args_ref is gone after args_ref_drop or args_release (dispatch end),
// 3) bounded retention (max 8 entries) evicts the oldest entry and fails loudly if referenced.
func TestEventArgsRefMissingAndStaleFailLoudly(t *testing.T) {
	nodeCellRequireNode(t)
	root := t.TempDir()
	entry := filepath.Join(root, "refcheck.mjs")
	src := `export default pi => {
  pi.on('tool_call', e => ({ block: true, reason: String(e.input?.marker ?? 'none') }));
};`
	if err := os.WriteFile(entry, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHostWithConfigRoot(root, t.TempDir())
	t.Cleanup(func() { h.Shutdown("test done") })
	loaded, errs := h.LoadAll(t.Context(), []ExtConfig{{Name: "refcheck", Source: entry, Enabled: true}})
	if len(errs) != 0 || len(loaded) != 1 {
		t.Fatalf("load: %v", errs)
	}
	h.mu.Lock()
	me := h.exts["refcheck"]
	h.mu.Unlock()
	conn := me.connection()
	const handlerID = 1

	callRaw := func(req RequestPayload) (*Envelope, error) {
		return conn.Request(t.Context(), &Envelope{Type: MsgRequest, Request: &req})
	}

	// 1. Unknown ref must fail loudly.
	resp, err := callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, ArgsRef: 999})
	if err != nil {
		t.Fatalf("transport err: %v", err)
	}
	if resp.Response == nil || resp.Response.Error == nil || !strings.Contains(resp.Response.Error.Message, "missing event args_ref 999") {
		t.Fatalf("unknown args_ref did not fail loudly: %+v", resp.Response)
	}

	// 2. Store ref 1, reuse it, then drop it on the next call; a subsequent call must fail loudly.
	body := json.RawMessage(`{"type":"tool_call","toolCallId":"c1","toolName":"probe","input":{"marker":"v1"}}`)
	resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, Args: body, ArgsRef: 1})
	if err != nil || resp.Response == nil || resp.Response.Error != nil || !strings.Contains(string(resp.Response.Result), "v1") {
		t.Fatalf("store ref 1 failed: err=%v resp=%+v", err, resp.Response)
	}
	resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, ArgsRef: 1, ArgsRefDrop: true})
	if err != nil || resp.Response == nil || resp.Response.Error != nil || !strings.Contains(string(resp.Response.Result), "v1") {
		t.Fatalf("drop ref 1 failed: err=%v resp=%+v", err, resp.Response)
	}
	resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, ArgsRef: 1})
	if err != nil || resp.Response == nil || resp.Response.Error == nil || !strings.Contains(resp.Response.Error.Message, "missing event args_ref 1") {
		t.Fatalf("stale dropped args_ref did not fail loudly: err=%v resp=%+v", err, resp.Response)
	}

	// 3. Explicit args_release notify evicts ref immediately.
	resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, Args: body, ArgsRef: 2})
	if err != nil || resp.Response == nil || resp.Response.Error != nil {
		t.Fatalf("store ref 2 failed: err=%v resp=%+v", err, resp.Response)
	}
	if err := conn.Send(&Envelope{Type: MsgNotify, Notify: &NotifyPayload{Method: "args_release", Args: json.RawMessage(`{"ref":2}`)}}); err != nil {
		t.Fatal(err)
	}
	resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, ArgsRef: 2})
	if err != nil || resp.Response == nil || resp.Response.Error == nil || !strings.Contains(resp.Response.Error.Message, "missing event args_ref 2") {
		t.Fatalf("released args_ref did not fail loudly: err=%v resp=%+v", err, resp.Response)
	}

	// 4. Bounded retention (max 8): storing refs 10..18 evicts 10, keeping 18.
	for r := uint64(10); r <= 18; r++ {
		resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, Args: body, ArgsRef: uint32(r)})
		if err != nil || resp.Response == nil || resp.Response.Error != nil {
			t.Fatalf("store ref %d failed: err=%v resp=%+v", r, err, resp.Response)
		}
	}
	resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, ArgsRef: 10})
	if err != nil || resp.Response == nil || resp.Response.Error == nil || !strings.Contains(resp.Response.Error.Message, "missing event args_ref 10") {
		t.Fatalf("evicted args_ref 10 did not fail loudly: err=%v resp=%+v", err, resp.Response)
	}
	resp, err = callRaw(RequestPayload{Method: "event", Event: "tool_call", HandlerID: handlerID, ArgsRef: 18, ArgsRefDrop: true})
	if err != nil || resp.Response == nil || resp.Response.Error != nil || !strings.Contains(string(resp.Response.Result), "v1") {
		t.Fatalf("newest args_ref 18 did not resolve: err=%v resp=%+v", err, resp.Response)
	}
}

// TestNodeLazyContextFrozenReadAndWrite verifies that reading a frozen
// turn_end.context succeeds and writing to a frozen turn_end.context throws
// TypeError in both packed and isolated modes.
func TestNodeLazyContextFrozenReadAndWrite(t *testing.T) {
	nodeCellRequireNode(t)
	for _, isolation := range []string{"", "always"} {
		t.Run("isolation="+isolation, func(t *testing.T) {
			root := t.TempDir()
			log := filepath.Join(root, "log")
			var configs []ExtConfig
			for i, body := range []string{
				`Object.freeze(e); log('read:' + e.context.canContinue); try { e.context = null; log('wrote'); } catch (err) { log('err:' + err.name); } log('after:' + e.context.canContinue);`,
				`log('second:' + e.context.canContinue);`,
			} {
				name := fmt.Sprintf("f%d", i)
				p := filepath.Join(root, name+".mjs")
				src := fmt.Sprintf(`import {appendFileSync} from 'node:fs';
const log = v => appendFileSync(%q, %q + ':' + v + '\n');
export default pi => pi.on('turn_end', async e => { %s });`, log, name, body)
				if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
				configs = append(configs, ExtConfig{Name: name, Source: p, Enabled: true, Isolation: isolation})
			}
			h := NewHostWithConfigRoot(root, t.TempDir())
			t.Cleanup(func() { h.Shutdown("test done") })
			loaded, errs := h.LoadAll(t.Context(), configs)
			if len(errs) != 0 {
				t.Fatal(errs)
			}
			runner := inproc.NewRunner(loaded, root)
			runner.AddErrorListener(func(e *extension.ExtensionError) { t.Errorf("%s: %s", e.ExtensionPath, e.Error) })
			event := extension.TurnEndEvent{
				Type: "turn_end", TurnIndex: 0, MessageEntryID: "m0", ToolResultEntryIds: []string{},
				Message:       wireMessage(map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": strings.Repeat("x", 1000)}}, "stopReason": "stop"}),
				ToolResults:   []extension.ToolResultMessage{},
				BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted},
			}
			ctx, cache := boundarywire.WithCache(context.WithoutCancel(t.Context()))
			res, err := runner.EmitBoundary(ctx, event, func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
				preview := extension.BoundaryContextPreview{
					ContextEntries:  []extension.ProjectedSessionEntry{{SourceEntry: map[string]any{"type": "custom"}, Messages: []extension.AgentMessage{}}},
					ContextMessages: []extension.AgentMessage{wireMessage(map[string]any{"role": "custom", "content": strings.Repeat("y", 1000)})},
					LLMMessages:     []ai.Message{},
					PendingMessages: []extension.AgentMessage{},
					CanContinue:     true,
				}
				cache.Built(preview, boundarywire.Key{}, false, nil)
				return preview, nil
			})
			if err != nil || !res.Valid {
				t.Fatalf("EmitBoundary: res=%+v err=%v", res, err)
			}
			got, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			want := "f0:read:true\nf0:err:TypeError\nf0:after:true\nf1:second:true\n"
			if string(got) != want {
				t.Errorf("got:\n%swant:\n%s", got, want)
			}
		})
	}
}

// TestEventArgsRefFirstSendUsesSplitFraming verifies that the first send of a
// referenced event body uses split framing (zero copy of Args into the envelope
// buffer) while later sends omit Args and carry only args_ref.
func TestEventArgsRefFirstSendUsesSplitFraming(t *testing.T) {
	args := json.RawMessage(`{"type":"turn_end","context":{"messages":[{"role":"user","content":"` + strings.Repeat("x", 128<<10) + `"}]}}`)
	conn := NewConn("split-ref", nil)
	first, err := conn.encodeEnvelope(&Envelope{
		Type:         MsgRequest,
		ID:           "r1",
		Request:      &RequestPayload{Method: "event", Event: "turn_end", HandlerID: 1, Args: args, ArgsRef: 1},
		encodedEvent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer first.release()
	if first.argsAt == 0 || first.buf.Cap() > maxPooledEncodedFrame {
		t.Fatalf("first send did not use split framing: argsAt=%d bufCap=%d", first.argsAt, first.buf.Cap())
	}
	if !strings.Contains(string(first.payload()), `"args_ref":1`) {
		t.Fatalf("first send missing args_ref")
	}
	second, err := conn.encodeEnvelope(&Envelope{
		Type:         MsgRequest,
		ID:           "r2",
		Request:      &RequestPayload{Method: "event", Event: "turn_end", HandlerID: 2, ArgsRef: 1, ArgsRefDrop: true},
		encodedEvent: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer second.release()
	got := string(second.payload())
	if second.argsAt != 0 || len(got) >= 200 || strings.Contains(got, `"args":`) || !strings.Contains(got, `"args_ref":1`) || !strings.Contains(got, `"args_ref_drop":true`) {
		t.Fatalf("second send unexpected: argsAt=%d len=%d payload=%s", second.argsAt, len(got), got)
	}
}
