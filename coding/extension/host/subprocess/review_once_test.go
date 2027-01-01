//go:build !pig_strip_node_extensions

package subprocess

import (
	"fmt"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/extensions/sdk"
	"github.com/Pi-in-Go/PiG/internal/boundarywire"
	"github.com/Pi-in-Go/PiG/internal/toolchain"
)

func onceRunner(t *testing.T, isolation string, bodies ...string) *inproc.Runner {
	t.Helper()
	nodeCellRequireNode(t)
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	t.Cleanup(func() { h.Shutdown("done") })
	var configs []ExtConfig
	for i, body := range bodies {
		name := fmt.Sprintf("reader%d", i)
		path := filepath.Join(root, name+".mjs")
		write(t, path, `export default pi => pi.on('turn_end', e => { `+body+` });`)
		configs = append(configs, ExtConfig{Name: name, Source: path, Isolation: isolation, Enabled: true})
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatal(errs)
	}
	r := inproc.NewRunner(loaded, root)
	r.AddErrorListener(func(e *extension.ExtensionError) { t.Errorf("%s: %s", e.ExtensionPath, e.Error) })
	return r
}

func onceTurn(n int) extension.TurnEndEvent {
	return extension.TurnEndEvent{
		Type: "turn_end", TurnIndex: n, MessageEntryID: fmt.Sprint(n), ToolResultEntryIds: []string{},
		Message: wireMessage(map[string]any{
			"role": "assistant", "stopReason": "stop",
			"content": []any{map[string]any{"type": "text", "text": strings.Repeat("x", 512)}},
		}),
		ToolResults:   []extension.ToolResultMessage{},
		BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted},
	}
}

// Each dispatch pauses between its two handlers while the process handles other turns.
func TestReviewOnceLiveTurns(t *testing.T) {
	for _, isolation := range []string{"isolated", "shared-ok"} {
		for _, parallel := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/parallel=%t", isolation, parallel), func(t *testing.T) {
				r := onceRunner(t, isolation, `e.context.canContinue = false;`, `
if (!e.context.canContinue || e.messageEntryId !== String(e.turnIndex)) throw Error('wrong turn');
return {continue:true};`)
				const count = 9
				var barrier sync.WaitGroup
				barrier.Add(count)
				var emit func(int)
				emit = func(i int) {
					calls := 0
					out, err := r.EmitBoundary(t.Context(), onceTurn(i), func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
						calls++
						if calls == 2 {
							if parallel {
								barrier.Done()
								barrier.Wait()
							} else if i+1 < count {
								emit(i + 1)
							}
						}
						return extension.BoundaryContextPreview{CanContinue: true}, nil
					})
					if err != nil || !out.Continue {
						t.Errorf("turn %d lost handler: continue=%t err=%v", i, out.Continue, err)
					}
				}
				if !parallel {
					emit(0)
					return
				}
				var wg sync.WaitGroup
				for i := range count {
					wg.Go(func() { emit(i) })
				}
				wg.Wait()
			})
		}
	}
}

// With one handler in each process, no recipient can reuse a body. Even a
// successful, unedited turn should therefore need no cleanup messages.
func TestReviewOnceIsolatedTraffic(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	var releases atomic.Int32
	h.SetOutboundObserver(func(_ string, frame []byte) {
		if strings.Contains(string(frame), `"method":"args_release"`) {
			releases.Add(1)
		}
	})
	t.Cleanup(func() { h.Shutdown("done") })
	var configs []ExtConfig
	for _, name := range []string{"first", "second", "third"} {
		cfg := sharedGoFactory(t, name)
		cfg.Isolation = "isolated"
		write(t, filepath.Join(cfg.Source, "ext.go"), fmt.Sprintf(`package ext
import "github.com/Pi-in-Go/PiG/extensions/sdk"
func Extension() *sdk.Extension {
	e := sdk.New(%q)
	e.OnEvent("turn_end", func(sdk.Context, map[string]any) (any, error) { return nil, nil })
	return e
}`, name))
		configs = append(configs, cfg)
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatal(errs)
	}
	r := inproc.NewRunner(loaded, root)
	r.AddErrorListener(func(e *extension.ExtensionError) { t.Errorf("%s: %s", e.ExtensionPath, e.Error) })
	for i := range 2 {
		_, err := r.EmitBoundary(t.Context(), onceTurn(i), func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
			return extension.BoundaryContextPreview{}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := releases.Load(); got != 0 {
		t.Errorf("sent %d releases to processes with no second handler", got)
	}
}

// The inner dispatch ends and drops its reference before the next one begins.
func TestReviewOnceGoTwoLive(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	t.Cleanup(func() { h.Shutdown("done") })
	var configs []ExtConfig
	for _, name := range []string{"first", "second"} {
		cfg := sharedGoFactory(t, name)
		write(t, filepath.Join(cfg.Source, "ext.go"), fmt.Sprintf(`package ext
import "github.com/Pi-in-Go/PiG/extensions/sdk"
func Extension() *sdk.Extension {
	e := sdk.New(%[1]q)
	e.OnEvent("turn_end", func(_ sdk.Context, d map[string]any) (any, error) {
		if %[1]q == "second" { return map[string]any{"continue":true}, nil }
		return nil, nil
	})
	return e
}`, name))
		configs = append(configs, cfg)
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != 2 {
		t.Fatal(errs)
	}
	r := inproc.NewRunner(loaded, root)
	r.AddErrorListener(func(e *extension.ExtensionError) { t.Errorf("%s: %s", e.ExtensionPath, e.Error) })
	var emit func(int)
	emit = func(i int) {
		n := 0
		out, err := r.EmitBoundary(t.Context(), onceTurn(i), func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
			n++
			if i == 0 && n == 2 {
				for j := 1; j <= 8; j++ {
					emit(j)
				}
			}
			return extension.BoundaryContextPreview{}, nil
		})
		if err != nil || !out.Continue {
			t.Errorf("turn %d lost handler: continue=%t err=%v", i, out.Continue, err)
		}
	}
	emit(0)
}

// An embedder's buildContext may refill its buffers in place. Identity is not a revision.
func TestReviewOnceRebuiltPreview(t *testing.T) {
	for _, isolation := range []string{"isolated", "shared-ok"} {
		t.Run(isolation, func(t *testing.T) {
			r := onceRunner(t, isolation, ``, `
const got = e.context.contextEntries[0].sourceEntry.id;
if (got !== '2') throw Error('stale preview '+got);
return {continue:true};`)
			p := extension.BoundaryContextPreview{ContextEntries: make([]extension.ProjectedSessionEntry, 1)}
			n := 0
			out, err := r.EmitBoundary(t.Context(), onceTurn(1), func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
				n++
				p.ContextEntries[0].SourceEntry = map[string]any{"id": fmt.Sprint(n)}
				return p, nil
			})
			if err != nil || !out.Continue {
				t.Errorf("lost projection: continue=%t err=%v", out.Continue, err)
			}
		})
	}
}

func TestReviewOnceContextProperty(t *testing.T) {
	for _, isolation := range []string{"isolated", "shared-ok"} {
		t.Run(isolation, func(t *testing.T) {
			r := onceRunner(t, isolation,
				`const d=Object.getOwnPropertyDescriptor(e,'context'); if(!d.writable || !d.value?.canContinue) throw Error('context is not writable data');`,
				`Object.seal(e); e.context=42; if(e.context!==42) throw Error('sealed assignment lost');`,
				`if (!('context' in e) || !delete e.context || 'context' in e) throw Error('delete');`,
				`const c=Object.create(e); c.context=42; if(!e.context.canContinue || !Object.hasOwn(c,'context')) throw Error('assignment to child changed event');`)
			ctx, cache := boundarywire.WithCache(t.Context())
			p := extension.BoundaryContextPreview{CanContinue: true}
			_, err := r.EmitBoundary(ctx, onceTurn(1), func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
				cache.Built(p, boundarywire.Key{}, false, nil)
				return p, nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A standalone implementation of the previous contract reads request.args.
func TestReviewOnceStandalone(t *testing.T) {
	sdkPy, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "extensions", "sdk-py"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "reader.py")
	write(t, path, fmt.Sprintf(`import json, os, struct, sys
sys.path.insert(0, %q)
from pig_sdk import _connect_socket
s = _connect_socket(os.environ['PIG_EXT_SOCKET'])
f = s.makefile('rb')
def send(frame):
    b = json.dumps(frame).encode()
    s.sendall(struct.pack('>I', len(b)) + b)
send({'type':'register','register':{'name':'reader','handlers':[{'event':'tool_call','handler_id':i} for i in (1,2)]}})
while prefix := f.read(4):
    msg = json.loads(f.read(struct.unpack('>I', prefix)[0]))
    if msg['type']=='ping': send({'type':'pong','pong':msg['ping']})
    if msg['type']=='shutdown': break
    if msg['type']!='request': continue
    req = msg['request']
    result = None
    if req.get('handler_id')==2:
        result = {'_pigToolCallResult':{'block':True,'reason':req.get('args',{}).get('toolCallId','lost')}}
    send({'type':'response','id':msg['id'],'response':{'result':result}})
`, sdkPy))
	h := NewHostWithConfigRoot(root, t.TempDir())
	t.Cleanup(func() { h.Shutdown("done") })
	ext, err := h.Load(t.Context(), ExtConfig{Name: "reader", Enabled: true, Path: path, RuntimeLanguage: "python", EntrypointKind: "standalone"})
	if err != nil {
		t.Fatal(err)
	}
	checkSecondHandler(t, inproc.NewRunner([]extension.Extension{*ext}, root))
}

func TestReviewOnceDeletedContextReleased(t *testing.T) {
	nodeCellRequireNode(t)
	script := `import {decodeEnvelope} from './runtime-node/provider-socket.mjs';
const frame=Buffer.from('{"type":"request","context_start":29,"id":"r1","request":{"method":"event","event":"turn_end","args":{"type":"turn_end","context":{"blob":"'+'a'.repeat(16384)+'"}}}}');
async function memory() {
  for(let i=0;i<4;i++) { await new Promise(r=>setImmediate(r)); global.gc(); }
  return process.memoryUsage().arrayBuffers;
}
const events=[];
const before=await memory();
for(let i=0;i<1000;i++) {
  const e=decodeEnvelope(frame).request.args;
  if(!('context' in e)) throw Error('no context');
  delete e.context;
  events.push(e);
}
const retained=await memory()-before;
if(retained>1024*1024) throw Error(retained+' bytes still held after deleting '+events.length+' contexts');`
	if out, err := exec.CommandContext(t.Context(), "node", "--expose-gc", "--input-type=module", "-e", script).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func checkSecondHandler(t *testing.T, r *inproc.Runner) {
	t.Helper()
	for _, n := range []int{1, 512} {
		out, err := r.EmitToolCall(t.Context(), extension.CustomToolCallEvent{
			Type: "tool_call", ToolName: "probe", ToolCallID: "original", Input: map[string]any{"text": strings.Repeat("x", n)},
		})
		if err != nil || out == nil || out.Reason != "original" {
			t.Errorf("length %d second handler got %+v, err=%v", n, out, err)
		}
	}
}

func TestReviewOnceSecondHandler(t *testing.T) {
	for _, lang := range []string{"go", "lisp"} {
		t.Run(lang, func(t *testing.T) {
			root := t.TempDir()
			h := NewHostWithConfigRoot(root, t.TempDir())
			t.Cleanup(func() { h.Shutdown("done") })
			cfg := ExtConfig{Name: "reader", Enabled: true, RuntimeLanguage: lang, RuntimeKind: "subprocess", Isolation: "isolated", EntrypointKind: "factory"}
			if lang == "go" {
				ext, err := h.LoadInProcess(t.Context(), cfg, func(c net.Conn) error {
					e := sdk.New("reader")
					e.OnEvent("tool_call", func(sdk.Context, map[string]any) (any, error) { return nil, nil })
					e.OnEvent("tool_call", func(_ sdk.Context, d map[string]any) (any, error) {
						return map[string]any{"block": true, "reason": d["toolCallId"]}, nil
					})
					return e.RunWithConn(c)
				})
				if err != nil {
					t.Fatal(err)
				}
				checkSecondHandler(t, inproc.NewRunner([]extension.Extension{*ext}, root))
				return
			}
			sbcl := toolchain.SBCLExecutable(runtime.GOOS, exec.LookPath)
			if _, err := exec.LookPath(sbcl); err != nil {
				t.Skipf("%s not found: %v", sbcl, err)
			}
			withLispHooks(t, true)
			cfg.Source, cfg.Package, cfg.Factory, cfg.ContentHash = root, "reader", "new-extension", "reader"
			write(t, filepath.Join(root, "reader.lisp"), `(defpackage "reader" (:use "CL"))
(in-package "reader")
(defun new-extension ()
 (let ((ext (pig:make-extension "reader")))
  (pig:on ext "tool_call" (lambda (ctx data) (declare (ignore ctx data)) nil))
  (pig:on ext "tool_call" (lambda (ctx data) (declare (ignore ctx)) (pig:obj "block" t "reason" (pig:jget data "toolCallId" "lost"))))
  ext))`)
			loaded, errs := h.LoadAll(t.Context(), []ExtConfig{cfg})
			if len(errs) != 0 || len(loaded) != 1 {
				t.Fatal(errs)
			}
			checkSecondHandler(t, inproc.NewRunner(loaded, root))
		})
	}
}
