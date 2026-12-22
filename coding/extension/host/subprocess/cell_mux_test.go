//go:build !pig_strip_node_extensions

package subprocess

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/internal/jsloop"
)

// An observer must see the packet that actually carried a chain, not a
// simulation of the former one-request-per-member transport.
func TestCellObserversKeepOneRequestAndOrderedInput(t *testing.T) {
	nodeCellRequireNode(t)
	shortSockDir(t)
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	t.Cleanup(func() { h.Shutdown("done") })
	var mu sync.Mutex
	var wire, logical []string
	var timers, acknowledgments int
	h.SetInboundObserver(func(_ string, env *Envelope) {
		if env.Notify != nil && env.Notify.Method == NotifyTimerDeferAck {
			mu.Lock()
			acknowledgments++
			mu.Unlock()
		}
	})
	h.SetOutboundObserver(func(name string, data []byte) {
		var env Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			t.Error(err)
			return
		}
		if env.Notify != nil && env.Notify.Method == NotifyTimerDefer {
			mu.Lock()
			timers++
			mu.Unlock()
		}
		if env.Request != nil && env.Request.Event == "input" {
			mu.Lock()
			wire = append(wire, name)
			mu.Unlock()
		}
	})
	h.invocationObserver = func(name, event string, _ int) {
		if event == "input" {
			mu.Lock()
			logical = append(logical, name)
			mu.Unlock()
		}
	}
	var cfg []ExtConfig
	for _, name := range []string{"first", "middle", "last"} {
		file := filepath.Join(root, name+".mjs")
		write(t, file, `export default pi => pi.on("input", e => e.text === "stop:first" ? {action:"handled"} : {action:"transform",text:e.text+":`+name+`"});`)
		cfg = append(cfg, ExtConfig{Name: name, Source: file, Enabled: true})
	}
	exts, errs := h.LoadAll(t.Context(), cfg)
	if len(errs) != 0 || len(exts) != len(cfg) {
		t.Fatalf("loaded %d: %v", len(exts), errs)
	}
	var turns jsloop.Turns
	h.SetTimerTurns(&turns)
	release := turns.Arm(t.Context())
	runner := inproc.NewRunner(exts, root)
	for _, text := range []string{"go", "stop"} {
		got, err := runner.EmitInput(t.Context(), text, nil, "interactive", "")
		if err != nil {
			t.Fatal(err)
		}
		if text == "go" {
			if transform, ok := got.(extension.InputEventResultTransform); !ok || transform.Text != "go:first:middle:last" {
				t.Fatalf("chained result: %#v", got)
			}
		} else if _, ok := got.(extension.InputEventResultHandled); !ok {
			t.Fatalf("middle did not stop dispatch: %#v", got)
		}
	}
	release()
	// The next hold is also a wire fence: any reply to the release would have arrived ahead of this hold's acknowledgement.
	defer turns.Arm(t.Context())()
	mu.Lock()
	defer mu.Unlock()
	if timers != 3 || acknowledgments != 2 {
		t.Fatalf("timer hold, release and hold: frames %d, acks %d", timers, acknowledgments)
	}
	if !slices.Equal(wire, []string{"first", "first"}) || !slices.Equal(logical, []string{"first", "middle", "last", "first", "middle"}) {
		t.Fatalf("physical requests %v, logical invocations %v", wire, logical)
	}
}

func TestCellRouteRetirementDoesNotConsumeSiblingOrReplacementReply(t *testing.T) {
	wire, peer := net.Pipe()
	defer func() { _ = peer.Close() }()
	if err := peer.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	m := new(cellSocket)
	h := NewHost(t.TempDir())
	var observed []string
	h.SetInboundObserver(func(name string, env *Envelope) { observed = append(observed, name+":"+env.ID) })
	g := new(cellGroup)
	old := reserveCellStream(t, m, h, "first", g)
	sibling := reserveCellStream(t, m, h, "sibling", g)
	m.start(wire, t.Context().Done())
	send := func(route uint32, payload string) {
		t.Helper()
		if _, err := peer.Write(cellTestFrame(route, payload)); err != nil {
			t.Fatal(err)
		}
	}
	send(old.id|cellEOF, "")
	if _, err := old.receive(t.Context()); !errors.Is(err, io.EOF) {
		t.Fatalf("retired stream: %v", err)
	}
	current := reserveCellStream(t, m, h, "first", new(cellGroup))
	send(old.id, `{"type":"response","id":"stale","response":{}}`)
	// Drain even a retired frame that spans reads and would fail decoding.
	send(old.id, strings.Repeat("!", readBufferBytes+1))
	send(sibling.id, `{"type":"response","id":"ok","response":{}}`)
	send(current.id, `{"type":"response","id":"new","response":{}}`)
	for _, want := range []struct {
		s  *cellStream
		id string
	}{{current, "new"}, {sibling, "ok"}} {
		env, err := want.s.receive(t.Context())
		if err != nil || env.ID != want.id {
			t.Fatalf("reply = %+v, %v, want %s", env, err, want.id)
		}
		releaseResponse(env)
	}
	if !slices.Equal(observed, []string{"sibling:ok", "first:new"}) {
		t.Fatalf("observed %v", observed)
	}
	// A frame from an unassigned logical route cannot be reinterpreted as
	// a packet for any admitted member. End all pending reads on the wire.
	send(current.id+1|cellEOF, "")
	for _, s := range []*cellStream{current, sibling} {
		if _, err := s.receive(t.Context()); err == nil || errors.Is(err, io.EOF) {
			t.Fatalf("unassigned route did not fail %d: %v", s.id, err)
		}
	}
}
