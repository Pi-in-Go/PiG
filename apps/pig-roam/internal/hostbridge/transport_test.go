package hostbridge

import (
	"fmt"
	"reflect"
	"testing"
)

type fakePort struct {
	posted []any
	closed bool
}

func (p *fakePort) PostMessage(message any) { p.posted = append(p.posted, message) }
func (p *fakePort) Close()                  { p.closed = true }

type sentFrame struct {
	kind string
	to   string
}

type fakeParent struct {
	sent []sentFrame
}

func (p *fakeParent) PostMessage(message any, targetOrigin string) {
	env, ok := message.(FramedEnvelope)
	if !ok {
		return
	}
	pm, ok := env.Message.(PageMessage)
	if !ok {
		return
	}
	p.sent = append(p.sent, sentFrame{kind: pm.Kind, to: targetOrigin})
}

type fakeChannel struct {
	sent []PageMessage
}

func (c *fakeChannel) PostMessage(message any) {
	if pm, ok := message.(PageMessage); ok {
		c.sent = append(c.sent, pm)
	}
}

type fakeEventBus struct {
	hostListeners    map[int]func(HostEventDispatch)
	messageListeners map[int]func(FrameMessageEvent)
	nextID           int
}

func newFakeEventBus() *fakeEventBus {
	return &fakeEventBus{
		hostListeners:    make(map[int]func(HostEventDispatch)),
		messageListeners: make(map[int]func(FrameMessageEvent)),
	}
}

func (b *fakeEventBus) AddHostListener(fn func(HostEventDispatch)) func() {
	b.nextID++
	id := b.nextID
	b.hostListeners[id] = fn
	return func() { delete(b.hostListeners, id) }
}

func (b *fakeEventBus) AddMessageListener(fn func(FrameMessageEvent)) func() {
	b.nextID++
	id := b.nextID
	b.messageListeners[id] = fn
	return func() { delete(b.messageListeners, id) }
}

func (b *fakeEventBus) dispatchHost(detail any) {
	for _, fn := range b.hostListeners {
		fn(HostEventDispatch{Detail: detail})
	}
}

func (b *fakeEventBus) dispatchMessage(ev FrameMessageEvent) {
	for _, fn := range b.messageListeners {
		fn(ev)
	}
}

func testReader(reads *int) Reader {
	return func(value any) (string, any, bool) {
		*reads++
		m, ok := value.(map[string]any)
		if !ok {
			return "", nil, false
		}
		if refused, _ := m["refused"].(bool); refused {
			return "", nil, false
		}
		kind, _ := m["kind"].(string)
		return kind, m, kind != ""
	}
}

func TestFramedTransportRules(t *testing.T) {
	// Upstream: apps/p4/plugins/host-bridge/test/transport.test.ts
	const shell = "https://shell.test"
	helloHost := func(seq int, refused bool) map[string]any {
		m := map[string]any{"kind": "hello", "version": Version, "sequence": seq}
		if refused {
			m["refused"] = true
		}
		return m
	}
	valuesHost := func(seq int) map[string]any {
		return map[string]any{"kind": "values", "version": Version, "sequence": seq}
	}

	pageMsg := func(kind string) PageMessage {
		switch kind {
		case "route":
			return PageMessage{Kind: "route", Version: Version, Key: "/me", Title: "Pi", Entry: RouteEntryReplace}
		case "hello":
			return PageMessage{Kind: "hello", Version: Version, Appearance: AppearanceSystem}
		case "ready":
			return PageMessage{Kind: "ready", Version: Version, Sequence: 1}
		default:
			return PageMessage{Kind: "bye", Version: Version}
		}
	}

	t.Run("sends only hello to wildcard before origin is pinned", func(t *testing.T) {
		bus := newFakeEventBus()
		parent := &fakeParent{}
		tr := HostTransport(HostEnvironment{Parent: parent, Events: bus})
		if tr == nil {
			t.Fatal("HostTransport returned nil")
		}
		for _, k := range []string{"hello", "route", "ready", "bye"} {
			tr.Send(pageMsg(k))
		}
		want := []sentFrame{{kind: "hello", to: "*"}}
		if !reflect.DeepEqual(parent.sent, want) {
			t.Fatalf("sent = %#v, want %#v", parent.sent, want)
		}
	})

	t.Run("pins origin at first accepted host hello and filters others", func(t *testing.T) {
		bus := newFakeEventBus()
		parent := &fakeParent{}
		tr := HostTransport(HostEnvironment{Parent: parent, Events: bus})
		var reads int
		var taken []string
		stop := tr.Listen(testReader(&reads), func(msg any, _ string) {
			m := msg.(map[string]any)
			taken = append(taken, fmt.Sprintf("%s %d", m["kind"], m["sequence"]))
		})
		defer stop()

		receive := func(host map[string]any, origin string) {
			bus.dispatchMessage(FrameMessageEvent{
				Source: parent,
				Origin: origin,
				Data:   map[string]any{"channel": Channel, "message": host},
			})
		}

		receive(valuesHost(2), shell)
		receive(helloHost(1, true), shell)
		tr.Send(pageMsg("route"))
		if len(parent.sent) != 0 {
			t.Fatalf("expected nothing sent before origin pinned, got %#v", parent.sent)
		}

		receive(helloHost(1, false), shell)
		for _, k := range []string{"hello", "route", "bye"} {
			tr.Send(pageMsg(k))
		}
		wantSent := []sentFrame{{kind: "hello", to: shell}, {kind: "route", to: shell}, {kind: "bye", to: shell}}
		if !reflect.DeepEqual(parent.sent, wantSent) {
			t.Fatalf("sent = %#v, want %#v", parent.sent, wantSent)
		}

		receive(valuesHost(3), "https://other.test")
		receive(valuesHost(4), shell)
		wantTaken := []string{"values 2", "hello 1", "values 4"}
		if !reflect.DeepEqual(taken, wantTaken) {
			t.Fatalf("taken = %#v, want %#v", taken, wantTaken)
		}
	})

	t.Run("ignores non-parent and non-envelope without calling reader", func(t *testing.T) {
		bus := newFakeEventBus()
		parent := &fakeParent{}
		other := &fakeParent{}
		tr := HostTransport(HostEnvironment{Parent: parent, Events: bus})
		var reads int
		var taken int
		stop := tr.Listen(testReader(&reads), func(any, string) { taken++ })
		defer stop()

		bus.dispatchMessage(FrameMessageEvent{Source: other, Origin: shell, Data: map[string]any{"channel": Channel, "message": helloHost(1, false)}})
		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: helloHost(1, false)})
		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: map[string]any{"channel": Channel, "message": helloHost(1, false), "more": 1}})
		if reads != 0 || taken != 0 {
			t.Fatalf("reads=%d taken=%d, want 0/0", reads, taken)
		}
	})

	t.Run("keeps latest accepted hello port for bye and closes on replace and stop", func(t *testing.T) {
		bus := newFakeEventBus()
		parent := &fakeParent{}
		tr := HostTransport(HostEnvironment{Parent: parent, Events: bus})
		var reads int
		stop := tr.Listen(testReader(&reads), func(any, string) {})

		tr.Depart()
		tr.Arrive()
		first := &fakePort{}
		second := &fakePort{}
		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: FramedEnvelope{Channel: Channel, Message: helloHost(1, false)}, Ports: []MessagePort{first}})
		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: FramedEnvelope{Channel: Channel, Message: valuesHost(2)}, Ports: []MessagePort{&fakePort{}}})
		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: FramedEnvelope{Channel: Channel, Message: helloHost(3, true)}, Ports: []MessagePort{&fakePort{}}})

		tr.Depart()
		tr.Arrive()
		wantBye := []any{FramedEnvelope{Channel: Channel, Message: PageMessage{Kind: "bye", Version: Version}}}
		if !reflect.DeepEqual(first.posted, wantBye) {
			t.Fatalf("first.posted = %#v, want %#v", first.posted, wantBye)
		}

		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: FramedEnvelope{Channel: Channel, Message: helloHost(4, false)}, Ports: []MessagePort{second}})
		if !first.closed {
			t.Fatal("expected first port to be closed when replaced")
		}
		tr.Depart()
		if len(first.posted) != 1 || len(second.posted) != 1 || len(parent.sent) != 0 {
			t.Fatalf("unexpected posts: first=%d second=%d parent=%d", len(first.posted), len(second.posted), len(parent.sent))
		}
		stop()
		if !second.closed {
			t.Fatal("expected second port to be closed on stop")
		}
	})

	t.Run("takes nothing while hidden and preserves pinned origin across bfcache", func(t *testing.T) {
		bus := newFakeEventBus()
		parent := &fakeParent{}
		tr := HostTransport(HostEnvironment{Parent: parent, Events: bus})
		var reads int
		var taken []string
		stop := tr.Listen(testReader(&reads), func(msg any, _ string) {
			m := msg.(map[string]any)
			taken = append(taken, fmt.Sprintf("%s %d", m["kind"], m["sequence"]))
		})
		defer stop()

		port := &fakePort{}
		tr.Depart()
		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: FramedEnvelope{Channel: Channel, Message: helloHost(1, false)}, Ports: []MessagePort{port}})
		tr.Send(pageMsg("route"))
		tr.Depart()
		if len(taken) != 0 || len(parent.sent) != 0 || len(port.posted) != 0 {
			t.Fatalf("expected no activity while hidden: taken=%v sent=%v port=%v", taken, parent.sent, port.posted)
		}

		tr.Arrive()
		bus.dispatchMessage(FrameMessageEvent{Source: parent, Origin: shell, Data: FramedEnvelope{Channel: Channel, Message: helloHost(1, false)}, Ports: []MessagePort{port}})
		if !reflect.DeepEqual(taken, []string{"hello 1"}) {
			t.Fatalf("taken after arrive = %#v", taken)
		}

		// Pinned origin survives depart + arrive.
		tr.Depart()
		tr.Arrive()
		tr.Send(pageMsg("hello"))
		want := []sentFrame{{kind: "hello", to: shell}}
		if !reflect.DeepEqual(parent.sent, want) {
			t.Fatalf("sent after bfcache = %#v, want %#v", parent.sent, want)
		}
	})
}

func TestAppTransportAndDetectionPrecedence(t *testing.T) {
	bus := newFakeEventBus()
	ch := &fakeChannel{}
	parent := &fakeParent{}

	// WebKit channel takes precedence over cross-origin parent.
	tr := HostTransport(HostEnvironment{WebKitHandler: ch, Parent: parent, Events: bus})
	var reads int
	var taken []string
	stop := tr.Listen(testReader(&reads), func(msg any, origin string) {
		m := msg.(map[string]any)
		taken = append(taken, fmt.Sprintf("%s %q", m["kind"], origin))
	})
	defer stop()

	bus.dispatchHost(map[string]any{"kind": "hello", "version": Version, "sequence": 1})
	tr.Send(PageMessage{Kind: "hello", Version: Version, Appearance: AppearanceSystem})
	tr.Depart()
	bus.dispatchHost(map[string]any{"kind": "hello", "version": Version, "sequence": 2}) // ignored while hidden
	tr.Arrive()
	bus.dispatchHost(map[string]any{"kind": "values", "version": Version, "sequence": 3})

	if len(ch.sent) != 2 || ch.sent[0].Kind != "hello" || ch.sent[1].Kind != "bye" {
		t.Fatalf("ch.sent = %#v", ch.sent)
	}
	wantTaken := []string{`hello ""`, `values ""`}
	if !reflect.DeepEqual(taken, wantTaken) {
		t.Fatalf("taken = %#v, want %#v", taken, wantTaken)
	}

	// WebView2 fallback when WebKit is absent.
	wv2 := &fakeChannel{}
	if HostTransport(HostEnvironment{WebView2: wv2, Events: bus}) == nil {
		t.Fatal("expected WebView2 transport")
	}

	// Same-origin parent returns nil (not a host).
	if HostTransport(HostEnvironment{Parent: parent, SameOrigin: true, Events: bus}) != nil {
		t.Fatal("expected nil transport for same-origin parent")
	}
	if HostTransport(HostEnvironment{Events: bus}) != nil {
		t.Fatal("expected nil transport when no host present")
	}
}
