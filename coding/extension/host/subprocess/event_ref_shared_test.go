//go:build !pig_strip_node_extensions

package subprocess

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/internal/boundarywire"
)

// An unannounced member between two participating ones must receive its
// full body, and its edits must invalidate the lead's cached body.
func TestEventRefMixedRegistration(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	var mu sync.Mutex
	var frames []RequestPayload
	h.SetOutboundObserver(func(_ string, data []byte) {
		var env Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			t.Error(err)
		} else if env.Request != nil && env.Request.Event == "tool_call" {
			mu.Lock()
			frames = append(frames, *env.Request)
			mu.Unlock()
		}
	})
	loaded := loadSegmentMembers(t, h, root,
		`export default pi => pi.on('tool_call', () => {});`,
		`export default pi => pi.on('tool_call', e => { if (e.input.marker === 'edit') e.input.marker = 'new'; });`,
		`export default pi => pi.on('tool_call', e => ({block:true, reason:e.input.marker}));`)
	h.mu.Lock()
	middle := h.exts["member-1"]
	h.mu.Unlock()
	state := *middle.registration()
	state.eventArgsRef = false
	middle.setRegistration(&state)
	r := inproc.NewRunner(loaded, root)
	for _, marker := range []string{"unchanged", "edit"} {
		out, err := r.EmitToolCall(t.Context(), extension.CustomToolCallEvent{
			Type: "tool_call", ToolName: "probe", ToolCallID: "test",
			Input: map[string]any{"marker": marker, "text": strings.Repeat("x", 1<<17)},
		})
		want := marker
		if marker == "edit" {
			want = "new"
		}
		if err != nil || out == nil || out.Reason != want {
			t.Fatalf("%s: %+v, %v", marker, out, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(frames) != 6 {
		t.Fatalf("got %d requests", len(frames))
	}
	for _, i := range []int{1, 4, 5} {
		if frames[i].ArgsRef != 0 || len(frames[i].Args) == 0 {
			t.Errorf("request %d: missing full body", i)
		}
	}
	if frames[0].ArgsRef == 0 || frames[2].ArgsRef != frames[0].ArgsRef || len(frames[2].Args) != 0 {
		t.Fatal("unchanged event was not shared across participating members")
	}
}

// A process, not an admission, owns the eight cached bodies. Keep the first
// host's dispatch open while the other host fills the remaining slots.
func TestEventRefSharedAdmissions(t *testing.T) {
	root := t.TempDir()
	var configs []ExtConfig
	for _, name := range []string{"first", "second"} {
		cfg := sharedGoFactory(t, name)
		write(t, filepath.Join(cfg.Source, "ext.go"), fmt.Sprintf(`package ext
import "github.com/Pi-in-Go/PiG/extensions/sdk"
func Extension() *sdk.Extension {
 e:=sdk.New(%[1]q)
 e.OnEvent("turn_end",func(_ sdk.Context,d map[string]any)(any,error){
  if %[1]q=="second" {return map[string]any{"continue": d["messageEntryId"]==d["context"].(map[string]any)["contextEntries"].([]any)[0].(map[string]any)["sourceEntry"].(map[string]any)["id"]},nil}; return nil,nil
 })
 return e
}`, name))
		configs = append(configs, cfg)
	}
	registry := NewCellRegistry()
	defer registry.Close()
	var hosts [2]*Host
	var runners [2]*inproc.Runner
	var mu sync.Mutex
	stores, drops := 0, 0
	for i := range hosts {
		h := NewHost(root)
		hosts[i] = h
		h.ShareCells(registry)
		defer h.Shutdown("done")
		h.SetOutboundObserver(func(_ string, frame []byte) {
			var env Envelope
			if err := json.Unmarshal(frame, &env); err != nil {
				t.Error(err)
				return
			}
			if req := env.Request; req != nil && req.Event == "turn_end" && req.ArgsRef != 0 {
				mu.Lock()
				defer mu.Unlock()
				if req.ArgsRefDrop {
					drops++
				} else if len(req.Args) > 0 {
					stores++
				}
			}
		})
		loadShared(t, h, configs)
		runners[i] = inproc.NewRunner(h.Extensions(), root)
		runners[i].AddErrorListener(func(e *extension.ExtensionError) { t.Errorf("%s: %s", e.ExtensionPath, e.Error) })
	}
	if memberShare(t, hosts[0], "first") != memberShare(t, hosts[1], "first") {
		t.Fatal("not shared")
	}
	var emit func(int)
	emit = func(n int) {
		r := runners[min(n, 1)]
		p := extension.BoundaryContextPreview{ContextEntries: []extension.ProjectedSessionEntry{{SourceEntry: map[string]any{"id": fmt.Sprint(n)}}}, ContextMessages: []extension.AgentMessage{wireMessage(map[string]any{"role": "user", "content": "one"})}}
		ctx, cache := boundarywire.WithCache(t.Context())
		calls := 0
		out, err := r.EmitBoundary(ctx, onceTurn(n), func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
			calls++
			if calls == 2 && n < 8 {
				emit(n + 1)
			}
			cache.Built(p, boundarywire.Key{Session: r, Revision: uint64(n)}, true, nil)
			return p, nil
		})
		if err != nil || !out.Continue {
			t.Errorf("turn %d lost handler: continue=%t err=%v", n, out.Continue, err)
		}
	}
	emit(0)
	mu.Lock()
	defer mu.Unlock()
	if stores != 8 || drops != 8 {
		t.Errorf("physical cache: %d stores %d drops; want eight paired references and one complete dispatch", stores, drops)
	}
}

// A split write can outlive its caller's dispatch. Pause the writer after its
// header, then drain a payload larger than one write chunk, including the
// metadata following args, and compare with the ordinary encoding.
func TestEventRefSplitWrite(t *testing.T) {
	wire, peer := net.Pipe()
	defer func() { _ = wire.Close() }()
	defer func() { _ = peer.Close() }()
	conn := NewConn("split", wire)
	conn.cell = &cellStream{id: 3, owner: conn, mux: &cellSocket{transport: &socketCellTransport{wire: wire}}}
	args, _ := json.Marshal(map[string]any{"text": strings.Repeat("<&>界\n", 50000), "nested": map[string]any{"args": 0}})
	env := &Envelope{Type: MsgRequest, ID: "r6", Request: &RequestPayload{Method: "event", Event: "turn_end", HandlerID: 4, Args: args, ArgsRef: 23, MessageSeqs: []uint64{3, 9}}, encodedEvent: true}
	want, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := conn.encodeEnvelope(env)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { err := conn.writeOne(outboundFrame{frame: frame}); frame.release(); done <- err }()
	var header [8]byte
	if _, err := io.ReadFull(peer, header[:]); err != nil {
		t.Fatal(err)
	}
	env.Request.Args = nil
	if int(binary.BigEndian.Uint32(header[:4])) != len(want)+4 || binary.BigEndian.Uint32(header[4:]) != 3 {
		t.Fatal("bad header")
	}
	got := make([]byte, len(want))
	if _, err := io.ReadFull(peer, got); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil || !bytes.Equal(got, want) {
		t.Fatalf("split frame differs: %v", err)
	}
}
