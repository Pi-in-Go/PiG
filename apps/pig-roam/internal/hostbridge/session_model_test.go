// SPDX-License-Identifier: MIT
package hostbridge

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// exploreSessions replays every event sequence up to depth against real bridge values, breadth first. step runs one
// sequence from a fresh state, checks the invariants after each event, and returns the state's identity.
func exploreSessions(t *testing.T, events []string, depth, least int, step func(t *testing.T, path []string) string) {
	t.Helper()
	seen := map[string]bool{}
	frontier := [][]string{nil}
	sequences := 0
	for level := 0; level <= depth && len(frontier) > 0; level++ {
		var next [][]string
		for _, path := range frontier {
			sequences++
			key := step(t, path)
			if t.Failed() {
				t.Fatalf("counterexample: %s", strings.Join(path, " → "))
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			for _, event := range events {
				next = append(next, append(slices.Clone(path), event))
			}
		}
		frontier = next
	}
	t.Logf("exhaustive up to %d events: %d states, %d sequences", depth, len(seen), sequences)
	if len(seen) < least {
		t.Fatalf("explored only %d states", len(seen))
	}
}

func readHost(value any) (string, any, bool) {
	reading := ReadHostMessage(value)
	return reading.Message.Kind, reading.Message, reading.Kind == ReadingTake
}

type modelParent struct{ posts []sentFrame }

func (p *modelParent) PostMessage(message any, targetOrigin string) {
	inner := message.(FramedEnvelope).Message.(PageMessage)
	p.posts = append(p.posts, sentFrame{kind: inner.Kind, to: targetOrigin})
}

type modelPort struct {
	byes, closes int
	// taken is whether the message that brought the port was taken: only then is it the bridge's.
	taken bool
}

func (p *modelPort) PostMessage(any) { p.byes++ }
func (p *modelPort) Close()          { p.closes++ }

// TestFramedSessionModel checks the page's framed transport, with the real message reader, against every order of
// host messages, strangers' messages, page hiding and restoring, and listening stopped and started again.
func TestFramedSessionModel(t *testing.T) {
	const shell, other = "https://shell.test", "https://other.test"
	values := map[string]any{"insets": map[string]any{"top": 0.0, "right": 0.0, "bottom": 0.0, "left": 0.0}, "titlebarArea": map[string]any{"x": 0.0, "y": 0.0, "width": 0.0, "height": 0.0}, "regions": []any{}}
	host := func(kind string, version int) map[string]any {
		m := map[string]any{"kind": kind, "version": version, "sequence": 1, "values": values}
		if kind == "hello" {
			m["capabilities"] = []any{}
		}
		return m
	}
	if _, _, ok := readHost(host("hello", Version)); !ok {
		t.Fatalf("the model's hello is not one the page takes: %+v", ReadHostMessage(host("hello", Version)))
	}
	if _, _, ok := readHost(host("values", Version)); !ok {
		t.Fatalf("the model's values are not ones the page takes: %+v", ReadHostMessage(host("values", Version)))
	}
	events := []string{
		"hello+port", "hello", "hello-other+port", "values", "values-other", "stranger", "bare", "extra-key", "malformed+port", "foreign+port",
		"depart", "arrive", "say-hello", "say-route", "stop", "listen",
	}
	exploreSessions(t, events, 6, 16, func(t *testing.T, path []string) string {
		parent, bus := &modelParent{}, newFakeEventBus()
		tr := NewFramedTransport(parent, bus)
		var ports []*modelPort
		received := 0
		listen := func() func() {
			return tr.Listen(readHost, func(_ any, origin string) {
				received++
				if origin != shell && origin != other {
					t.Errorf("received from %q", origin)
				}
			})
		}
		stop := listen()
		listening, hidden, pinned := true, false, ""
		var current *modelPort
		for _, event := range path {
			name, withPort := strings.CutSuffix(event, "+port")
			ev := FrameMessageEvent{Source: ParentWindow(parent), Origin: shell}
			wrap := func(m any) any { return map[string]any{"channel": Channel, "message": m} }
			taken, message := false, true
			switch name {
			case "hello":
				ev.Data, taken = wrap(host("hello", Version)), pinned != other
			case "hello-other":
				ev.Origin, ev.Data, taken = other, wrap(host("hello", Version)), pinned != shell
			case "values":
				ev.Data, taken = wrap(host("values", Version)), pinned != other
			case "values-other":
				ev.Origin, ev.Data, taken = other, wrap(host("values", Version)), pinned != shell
			case "stranger":
				ev.Source, ev.Data = &modelParent{posts: []sentFrame{{}}}, wrap(host("hello", Version))
			case "bare":
				ev.Data = host("hello", Version)
			case "extra-key":
				ev.Data = map[string]any{"channel": Channel, "message": host("hello", Version), "more": 1}
			case "malformed":
				ev.Data = wrap(map[string]any{"kind": "hello", "version": Version, "sequence": "one"})
			case "foreign":
				ev.Data = wrap(host("hello", Version+1))
			default:
				message = false
			}
			before, sent, byes := received, len(parent.posts), 0
			if current != nil {
				byes = current.byes
			}
			if message {
				var port *modelPort
				if withPort {
					port = &modelPort{}
					ports = append(ports, port)
					ev.Ports = []MessagePort{port}
				}
				bus.dispatchMessage(ev)
				taken = taken && listening && !hidden
				if got := received - before; got != map[bool]int{true: 1}[taken] {
					t.Errorf("%s: received %d messages, want taken=%v", event, got, taken)
				}
				if taken && strings.HasPrefix(name, "hello") {
					pinned = ev.Origin
					if port != nil {
						current, port.taken = port, true
					}
				}
			}
			switch name {
			case "depart":
				hidden = true
				tr.Depart()
				if current != nil && current.byes != byes+1 {
					t.Error("bye did not go to the departure port")
				}
			case "arrive":
				hidden = false
				tr.Arrive()
			case "say-hello", "say-route":
				kind := strings.TrimPrefix(name, "say-")
				tr.Send(PageMessage{Kind: kind, Version: Version})
				want := []sentFrame{{kind: kind, to: pinned}}
				if pinned == "" {
					want = []sentFrame{{kind: kind, to: "*"}}
					if kind != "hello" {
						want = nil
					}
				}
				if got := parent.posts[sent:]; !slices.Equal(got, want) {
					t.Errorf("sent %v, want %v", got, want)
				}
				sent = len(parent.posts)
			case "stop":
				if listening {
					stop()
					listening, current = false, nil
				}
			case "listen":
				if !listening {
					stop = listen()
					listening = true
				}
			}
			if len(parent.posts) != sent {
				t.Errorf("%s: sent %v to the parent unasked", event, parent.posts[sent:])
			}
			if tr.PinnedOrigin() != pinned {
				t.Errorf("pinned %q, want %q", tr.PinnedOrigin(), pinned)
			}
			if got := len(bus.messageListeners); got != map[bool]int{true: 1}[listening] {
				t.Errorf("%d listeners while listening=%v", got, listening)
			}
			for i, p := range ports {
				if want := map[bool]int{true: 1}[p.taken && p != current]; p.closes != want {
					t.Errorf("port %d closed %d times, want %d", i, p.closes, want)
				}
				if !p.taken && p.byes > 0 {
					t.Errorf("port %d of a message not taken was used", i)
				}
			}
			if d, _ := tr.departure.(*modelPort); d != current {
				t.Error("the departure port is not the latest hello's")
			}
		}
		return fmt.Sprint(listening, hidden, pinned, current != nil)
	})
}

// TestHostHandshakeModel checks the host's handshake against every order of page messages, commits and value changes.
func TestHostHandshakeModel(t *testing.T) {
	events := []string{
		"hello", "ready", "ready-old", "signedOut", "signedOut-old", "bye", "commit", "values-changed",
		"foreign", "malformed", "unknown", "nothing",
	}
	exploreSessions(t, events, 7, 21, func(t *testing.T, path []string) string {
		h := NewReferenceHost()
		// What the page was asked, by the messages the host sent; the host's own fields are not read.
		var last, asked, answered int64
		left, signedOut := true, false
		for _, event := range path {
			page := func(kind string, sequence int64) HostEvent {
				m := map[string]any{"kind": kind, "version": Version}
				if sequence >= 0 {
					m["sequence"] = sequence
				}
				return HostEvent{Kind: "page", Message: m}
			}
			covered := h.Covered
			var ev HostEvent
			want := ""
			switch event {
			case "hello":
				ev, want = HostEvent{Kind: "page", Message: map[string]any{"kind": "hello", "version": Version, "appearance": "system"}}, "hello"
			case "ready":
				ev = page("ready", last)
			case "ready-old":
				ev = page("ready", max(asked-1, 0))
			case "signedOut":
				ev = page("signedOut", last)
			case "signedOut-old":
				ev = page("signedOut", max(asked-1, 0))
			case "bye":
				ev = page("bye", -1)
			case "commit":
				ev, want = HostEvent{Kind: "commit"}, "hello"
			case "values-changed":
				ev, want = HostEvent{Kind: "values-changed"}, "values"
			case "foreign":
				ev = HostEvent{Kind: "page", Message: map[string]any{"kind": "hello", "version": Version + 1, "appearance": "system"}}
			case "malformed":
				ev = HostEvent{Kind: "page", Message: map[string]any{"kind": "ready", "version": Version, "sequence": "one"}}
			case "unknown":
				ev = page("dance", 1)
			case "nothing":
				ev = HostEvent{Kind: "page"}
			}
			sends := h.Take(ev)
			if signedOut {
				if len(sends) != 0 || !h.SignedOut || !h.Covered {
					t.Errorf("%s: a signed-out host sent %v (covered=%v)", event, sends, h.Covered)
				}
				continue
			}
			if want == "" && len(sends) != 0 || want != "" && (len(sends) != 1 || sends[0].Kind != want || sends[0].Sequence != last+1) {
				t.Errorf("%s: sent %v, want one %q numbered %d", event, sends, want, last+1)
			}
			for _, s := range sends {
				last = s.Sequence
				if s.Kind == "hello" {
					asked, left = s.Sequence, false
				}
			}
			switch event {
			case "bye", "foreign":
				left = true
			case "ready":
				if !left {
					answered = asked
				}
			case "signedOut":
				signedOut = !left
			}
			if h.SignedOut != signedOut {
				t.Errorf("%s: signedOut=%v, want %v", event, h.SignedOut, signedOut)
			}
			if wantCovered := left || signedOut || answered != asked; h.Covered != wantCovered {
				t.Errorf("%s: covered=%v (before %v), want %v", event, h.Covered, covered, wantCovered)
			}
		}
		// Numbers only grow, so what tells states apart is how they compare.
		return fmt.Sprint(h.Covered, h.SignedOut, h.hasAsked, h.hasLatest, last-asked > 0, asked > 1, last == 0)
	})
}
