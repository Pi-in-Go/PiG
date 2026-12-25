//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/internal/boundarywire"
)

// Pi hands a turn_end handler the projected context by reference (agent-session.ts _dispatchTurnEndBoundary), so a handler that ignores it pays nothing for a long session. The Node runtime leaves the context's bytes undecoded until a handler reads the member. Every way of reading it still gives the whole value: a handler's own copy, in the event's member order, also from an event kept until after the dispatch, and data that looks like the member's start does not mislead the decoder.
func TestNodeBoundaryContextDecodesWhenRead(t *testing.T) {
	const decoy = `,"context":{"contextEntries":[]},"context_start":1,"args":`
	for _, isolation := range []string{"", "always"} {
		for _, size := range []int{1, 400_000} { // the runtime receives a small frame as text and a large one as bytes
			t.Run(fmt.Sprintf("isolation=%s/%d", isolation, size), func(t *testing.T) {
				root := t.TempDir()
				log := filepath.Join(root, "log")
				source := func(name, body string) string {
					return fmt.Sprintf(`import {appendFileSync} from 'node:fs';
const log = value => appendFileSync(%q, %q + ':' + value + '\n');
const show = c => [c.contextEntries.length, c.contextMessages[0].content.length, c.contextMessages[0].content.slice(0, 5), c.contextMessages[0].content.endsWith('é😀'), c.canContinue].join();
let kept;
export default pi => pi.on('turn_end', async e => { %s });`, log, name, body)
				}
				bodies := []string{
					`if (kept) log('kept ' + show(kept.context)); kept ??= e;`,
					// A context still behind its accessor has not been decoded.
					`log(typeof Object.getOwnPropertyDescriptor(e, 'context').get); log(Object.keys(e).join()); log(show(e.context)); log(e.context === e.context); e.context.contextMessages.length = 0; e.context.canContinue = 'mine';`,
					`log(show(JSON.parse(JSON.stringify(e)).context)); log(show({...e}.context)); e.context = null; log(e.context);`,
					`log(show(structuredClone(e).context)); log(e.message.content[0].text.length + ' ' + e.toolResults[0].details.context.contextEntries.length);`,
				}
				h := NewHostWithConfigRoot(root, t.TempDir())
				t.Cleanup(func() { h.Shutdown("test done") })
				nodeCellRequireNode(t)
				var configs []ExtConfig
				for i, body := range bodies {
					name := fmt.Sprintf("m%d", i)
					path := filepath.Join(root, name+".mjs")
					write(t, path, source(name, body))
					configs = append(configs, ExtConfig{Name: name, Source: path, Enabled: true, Isolation: isolation})
				}
				loaded, errs := h.LoadAll(t.Context(), configs)
				if len(errs) != 0 {
					t.Fatal(errs)
				}
				runner := inproc.NewRunner(loaded, root)
				runner.AddErrorListener(func(e *extension.ExtensionError) { t.Errorf("%s: %s", e.ExtensionPath, e.Error) })
				text := strings.Repeat("x", size) + "é😀"
				var want strings.Builder
				accessor := "function"
				if isolation != "" && size == 1 {
					accessor = "undefined" // a small frame of one extension is decoded whole
				}
				for turn := range 2 {
					event := extension.TurnEndEvent{Type: "turn_end", TurnIndex: turn, MessageEntryID: "id", ToolResultEntryIds: []string{},
						Message:       wireMessage(map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": decoy}}, "stopReason": "stop"}),
						ToolResults:   []extension.ToolResultMessage{{Role: "toolResult", ToolCallID: "c", ToolName: "t", Content: []ai.ToolResultMessageContent{}, Details: map[string]any{"a": 1, "context": map[string]any{"contextEntries": []any{}}}}},
						BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted}}
					ctx, cache := boundarywire.WithCache(context.WithoutCancel(t.Context()))
					result, err := runner.EmitBoundary(ctx, event, func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
						preview := extension.BoundaryContextPreview{ContextEntries: []extension.ProjectedSessionEntry{{SourceEntry: map[string]any{"type": "custom"}, Messages: []extension.AgentMessage{}}}, ContextMessages: []extension.AgentMessage{wireMessage(map[string]any{"role": "custom", "content": fmt.Sprint("turn", turn) + text})}, LLMMessages: []ai.Message{}, PendingMessages: []extension.AgentMessage{}, CanContinue: true}
						cache.Built(preview, boundarywire.Key{}, false, nil)
						return preview, nil
					})
					if err != nil || !result.Valid || len(result.Entries) != 0 {
						t.Fatalf("result %+v, err %v", result, err)
					}
					shown := func(n int) string { return fmt.Sprintf("1,%d,turn%d,true,true", len("turn0")+size+3, n) }
					if turn == 1 {
						want.WriteString("m0:kept " + shown(0) + "\n")
					}
					fmt.Fprintf(&want, "m1:%[3]s\nm1:type,turnIndex,message,toolResults,messageEntryId,toolResultEntryIds,outcome,entries,continue,context\nm1:%[1]s\nm1:true\nm2:%[1]s\nm2:%[1]s\nm2:null\nm3:%[1]s\nm3:%[2]d 0\n", shown(turn), len(decoy), accessor)
				}
				got, err := os.ReadFile(log)
				if err != nil || string(got) != want.String() {
					t.Errorf("handlers saw\n%swant\n%s", got, want.String())
				}
			})
		}
	}
}

// TestDecodeEnvelopeTrailingBracesAndBufferRetention verifies that decodeEnvelope
// locates the end of args.context even when trailing request fields contain
// closing braces (in strings or nested objects) and does not retain the outer
// multi-MB frame Buffer while context remains lazy.
func TestDecodeEnvelopeTrailingBracesAndBufferRetention(t *testing.T) {
	nodeCellRequireNode(t)
	module := filepath.Join(findModuleRoot(t), "coding", "extension", "host", "subprocess", "runtime-node", "provider-socket.mjs")
	script := `import assert from "node:assert/strict";
import {pathToFileURL} from "node:url";
const {decodeEnvelope} = await import(pathToFileURL(process.argv[1]));

const makeFrame = (messageText, contextObj, trailingJSON) => {
  const headArgs = JSON.stringify({type: "turn_end", message: {text: messageText}});
  const contextStart = headArgs.length - 1 + ',"context":'.length;
  const contextJSON = JSON.stringify(contextObj);
  const full = '{"type":"request","context_start":' + contextStart + ',"id":"r1","request":{"method":"event","event":"turn_end","args":' + headArgs.slice(0, -1) + ',"context":' + contextJSON + '}' + trailingJSON + '}}';
  return Buffer.from(full);
};

// 1. Trailing string and nested object containing '}' must not corrupt args or context.
for (const trailing of [
  ',"batch":"foo}bar\\"}}"',
  ',"stream":{"base":1,"ops":[{"text":"}"}]},"segment":[[1,2]]',
  ',"segment":[[1,2]],"note":"{nested} }"',
]) {
  const env = decodeEnvelope(makeFrame("ok", {entries: [{k: "a}b"}], canContinue: true}, trailing));
  assert.equal(typeof Object.getOwnPropertyDescriptor(env.request.args, "context").get, "function");
  assert.deepEqual(env.request.args.context, {entries: [{k: "a}b"}], canContinue: true});
  assert.equal(env.request.args.message.text, "ok");
}

// 2. Multi-MB frame Buffer must be collectable while context stays unread.
function decodeWithRef() {
  const raw = makeFrame("x".repeat(4 * 1024 * 1024), {entries: [1, 2], canContinue: false}, ',"batch":"a}b"');
  return {env: decodeEnvelope(raw), ref: new WeakRef(raw.buffer)};
}
const {env, ref} = decodeWithRef();
for (let i = 0; i < 6 && ref.deref() !== undefined; i++) {
  await new Promise(r => setTimeout(r, 10));
  globalThis.gc?.();
}
assert.equal(ref.deref(), undefined, "decodeEnvelope retained the outer multi-MB frame Buffer");
assert.deepEqual(env.request.args.context, {entries: [1, 2], canContinue: false});
`
	cmd := exec.CommandContext(t.Context(), "node", "--expose-gc", "--input-type=module", "-e", script, module)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("decodeEnvelope check failed: %v\n%s", err, output)
	}
}
