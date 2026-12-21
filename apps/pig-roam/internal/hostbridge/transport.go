package hostbridge

// FramedEnvelope wraps a bridge message on the cross-origin postMessage transport so it stays
// distinct from other postMessage traffic.
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`Framed`).
type FramedEnvelope struct {
	Channel string `json:"channel"`
	Message any    `json:"message"`
}

// Enveloped returns the inner message when data is a framed envelope (`{ channel: "pi-host",
// message: ... }` with no other keys), or (nil, false) for anything else.
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`enveloped`).
func Enveloped(data any) (any, bool) {
	switch d := data.(type) {
	case FramedEnvelope:
		if d.Channel != Channel {
			return nil, false
		}
		return d.Message, true
	case *FramedEnvelope:
		if d == nil || d.Channel != Channel {
			return nil, false
		}
		return d.Message, true
	case map[string]any:
		if d == nil || len(d) != 2 {
			return nil, false
		}
		ch, hasCh := d["channel"]
		msg, hasMsg := d["message"]
		if !hasCh || !hasMsg || ch != Channel {
			return nil, false
		}
		return msg, true
	default:
		return nil, false
	}
}

// MessageKind extracts the kind string from a decoded bridge message.
type KindedMessage interface {
	MessageKind() string
}

// MessageKind implements KindedMessage for HostMessage.
func (m HostMessage) MessageKind() string { return m.Kind }

// Reader validates an untrusted incoming message value at the transport trust boundary.
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`Reader<M>`).
type Reader func(value any) (kind string, message any, ok bool)

// Transport abstracts the bidirectional channel between the page and its host (either a native
// app webview channel or a cross-origin parent frame).
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`Transport`).
type Transport interface {
	Send(message PageMessage)
	Depart()
	Arrive()
	Listen(read Reader, received func(message any, origin string)) (stop func())
}

// ChannelSink represents WebKit's `window.webkit.messageHandlers.piHost` or WebView2's
// `window.chrome.webview` channel.
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`Channel`).
type ChannelSink interface {
	PostMessage(message any)
}

// MessagePort represents a transferred MessagePort used by framed hosts for departure `bye`.
type MessagePort interface {
	PostMessage(message any)
	Close()
}

// ParentWindow represents a cross-origin parent Window for the framed transport.
type ParentWindow interface {
	PostMessage(message any, targetOrigin string)
}

// HostEventDispatch represents a CustomEvent("pi-host") dispatched by an app on window.
type HostEventDispatch struct {
	Detail any
}

// FrameMessageEvent represents a DOM MessageEvent received on window.
type FrameMessageEvent struct {
	Source any
	Origin string
	Data   any
	Ports  []MessagePort
}

// EventBus abstracts window.addEventListener / removeEventListener for app and framed events.
type EventBus interface {
	AddHostListener(fn func(HostEventDispatch)) (remove func())
	AddMessageListener(fn func(FrameMessageEvent)) (remove func())
}

// HostEnvironment describes the page environment checked by HostTransport.
type HostEnvironment struct {
	WebKitHandler ChannelSink // window.webkit.messageHandlers.piHost
	WebView2      ChannelSink // window.chrome.webview
	Parent        ParentWindow
	SameOrigin    bool // true when window.parent === window or parent.location.href is readable
	Events        EventBus
}

// HostTransport detects and constructs the page's transport to its host: an app's channel takes
// precedence (WebKit handler, then WebView2), else a cross-origin parent frame, else nil.
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`hostTransport`).
func HostTransport(env HostEnvironment) Transport {
	if env.WebKitHandler != nil {
		return NewAppTransport(env.WebKitHandler, env.Events)
	}
	if env.WebView2 != nil {
		return NewAppTransport(env.WebView2, env.Events)
	}
	if env.Parent != nil && !env.SameOrigin {
		return NewFramedTransport(env.Parent, env.Events)
	}
	return nil
}

// AppTransport is the native app transport: channel one way, `pi-host` CustomEvents the other.
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`appTransport`).
type AppTransport struct {
	channel ChannelSink
	events  EventBus
	hidden  bool
}

// NewAppTransport creates an AppTransport backed by channel and events.
func NewAppTransport(channel ChannelSink, events EventBus) *AppTransport {
	return &AppTransport{
		channel: channel,
		events:  events,
	}
}

// Send posts message to the app's message channel.
func (t *AppTransport) Send(message PageMessage) {
	if t.channel != nil {
		t.channel.PostMessage(message)
	}
}

// Depart marks the document hidden and posts `bye` on the app channel.
func (t *AppTransport) Depart() {
	t.hidden = true
	t.Send(PageMessage{Kind: "bye", Version: Version})
}

// Arrive clears the hidden flag after a back-forward cache restore.
func (t *AppTransport) Arrive() {
	t.hidden = false
}

// Listen subscribes to `pi-host` events, ignoring them while hidden, passing each read message to
// received with an empty origin (apps have no origin).
func (t *AppTransport) Listen(read Reader, received func(message any, origin string)) func() {
	if t.events == nil {
		return func() {}
	}
	return t.events.AddHostListener(func(ev HostEventDispatch) {
		if t.hidden {
			return
		}
		_, msg, ok := read(ev.Detail)
		if ok {
			received(msg, "")
		}
	})
}

// FramedTransport is the cross-origin iframe postMessage transport to a shell parent.
// Upstream: apps/p4/plugins/host-bridge/transport.ts (`framedTransport`).
type FramedTransport struct {
	parent    ParentWindow
	events    EventBus
	origin    string
	departure MessagePort
	hidden    bool
}

// NewFramedTransport creates a FramedTransport targeting parent.
func NewFramedTransport(parent ParentWindow, events EventBus) *FramedTransport {
	return &FramedTransport{
		parent: parent,
		events: events,
	}
}

// PinnedOrigin returns the origin pinned by the first accepted host hello, or empty before pinning.
func (t *FramedTransport) PinnedOrigin() string {
	return t.origin
}

// Send posts message wrapped in FramedEnvelope to parent. Before an origin is pinned, only `hello`
// is sent (to targetOrigin "*"). Once pinned, every message is sent exclusively to that origin.
func (t *FramedTransport) Send(message PageMessage) {
	if t.parent == nil {
		return
	}
	if t.origin != "" {
		t.parent.PostMessage(FramedEnvelope{Channel: Channel, Message: message}, t.origin)
	} else if message.Kind == "hello" {
		t.parent.PostMessage(FramedEnvelope{Channel: Channel, Message: message}, "*")
	}
}

// Depart marks the document hidden and posts framed `bye` on the departure port only (never via parent).
func (t *FramedTransport) Depart() {
	t.hidden = true
	if t.departure != nil {
		t.departure.PostMessage(FramedEnvelope{
			Channel: Channel,
			Message: PageMessage{Kind: "bye", Version: Version},
		})
	}
}

// Arrive clears the hidden flag while retaining any pinned origin across back-forward cache.
func (t *FramedTransport) Arrive() {
	t.hidden = false
}

// Listen subscribes to window message events from parent, checking envelope, pinned origin, and
// hidden state. The first accepted host `hello` pins the origin, and any accepted host `hello`
// carrying exactly one transferred MessagePort replaces and closes the prior departure port.
func (t *FramedTransport) Listen(read Reader, received func(message any, origin string)) func() {
	if t.events == nil {
		return func() {}
	}
	remove := t.events.AddMessageListener(func(ev FrameMessageEvent) {
		if t.hidden || ev.Source != t.parent || (t.origin != "" && ev.Origin != t.origin) {
			return
		}
		inner, ok := Enveloped(ev.Data)
		if !ok {
			return
		}
		kind, msg, ok := read(inner)
		if !ok {
			return
		}
		if kind == "hello" {
			t.origin = ev.Origin
			if len(ev.Ports) == 1 {
				if t.departure != nil {
					t.departure.Close()
				}
				t.departure = ev.Ports[0]
			}
		}
		received(msg, ev.Origin)
	})
	return func() {
		remove()
		if t.departure != nil {
			t.departure.Close()
			t.departure = nil
		}
	}
}
