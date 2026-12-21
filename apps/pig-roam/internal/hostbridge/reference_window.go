package hostbridge

import "strings"

// WindowStateName names each state of the desktop app window state machine.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`WindowStateName`).
type WindowStateName string

const (
	WindowConnecting   WindowStateName = "connecting"
	WindowWaitingForPi WindowStateName = "waitingForPi"
	WindowOpening      WindowStateName = "opening"
	WindowChecking     WindowStateName = "checking"
	WindowRedeeming    WindowStateName = "redeeming"
	WindowSignedOut    WindowStateName = "signedOut"
	WindowMeasuring    WindowStateName = "measuring"
	WindowLoading      WindowStateName = "loading"
	WindowShown        WindowStateName = "shown"
	WindowFallback     WindowStateName = "fallback"
)

// FallbackReason explains why the window entered the fallback state.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`FallbackReason`).
type FallbackReason string

const (
	FallbackCrashed       FallbackReason = "crashed"
	FallbackUnreachable   FallbackReason = "unreachable"
	FallbackSignInRefused FallbackReason = "signInRefused"
	FallbackNotReady      FallbackReason = "notReady"
)

// WindowEvent represents an input event to ReferenceWindow.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`WindowEvent`).
type WindowEvent struct {
	Kind     string `json:"kind"`
	Document bool   `json:"document,omitempty"`
	Settled  bool   `json:"settled,omitempty"`
	Result   string `json:"result,omitempty"`
	Measured bool   `json:"measured,omitempty"`
	Route    string `json:"route,omitempty"`
}

// WindowEffect represents a side effect requested by ReferenceWindow.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`WindowEffect`).
type WindowEffect struct {
	Kind  string `json:"kind"`
	Route string `json:"route,omitempty"`
}

// WindowView is the observable snapshot checked after each step in window conformance traces.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`WindowView`).
type WindowView struct {
	State     WindowStateName `json:"state"`
	Recovered bool            `json:"recovered"`
	Reason    FallbackReason  `json:"reason,omitempty"`
	Slow      bool            `json:"slow,omitempty"`
}

type retryState string

const (
	retryClear  retryState = "clear"
	retryOwed   retryState = "owed"
	retryAsking retryState = "asking"
)

// ReferenceWindow implements the desktop app window state machine shared by macOS and Windows apps.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`ReferenceWindow`).
type ReferenceWindow struct {
	state              WindowStateName
	recovered          bool
	route              string
	document           bool
	navigating         bool
	refusedOnce        bool
	helloOwed          bool
	retry              retryState
	slow               bool
	signedOutMeanwhile bool
	reason             FallbackReason
	webViewGone        bool
}

// NewReferenceWindow creates a ReferenceWindow starting in `connecting`, preserving route if it is
// a valid route outside `/_pi-roam/` and `/_p4/`.
func NewReferenceWindow(route string) *ReferenceWindow {
	return &ReferenceWindow{
		state: WindowConnecting,
		route: knownRoute(route),
		retry: retryClear,
	}
}

// View returns the current state and recovery fields.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`ReferenceWindow.view`).
func (w *ReferenceWindow) View() WindowView {
	v := WindowView{
		State:     w.state,
		Recovered: w.recovered,
	}
	if w.state == WindowFallback {
		v.Reason = w.reason
	}
	if w.state == WindowLoading && w.slow {
		v.Slow = true
	}
	return v
}

// Take processes event and returns the effects the app should run in order.
// Upstream: apps/p4/plugins/host-bridge/spec/reference-window.ts (`ReferenceWindow.take`).
func (w *ReferenceWindow) Take(event WindowEvent) []WindowEffect {
	switch w.state {
	case WindowConnecting, WindowWaitingForPi, WindowOpening, WindowChecking, WindowRedeeming:
		return w.signingIn(event)
	case WindowMeasuring:
		return w.measuring(event)
	case WindowLoading, WindowShown:
		return w.page(event)
	case WindowSignedOut, WindowFallback:
		return w.waitingForThePerson(event)
	default:
		return []WindowEffect{}
	}
}

func (w *ReferenceWindow) signingIn(event WindowEvent) []WindowEffect {
	switch event.Kind {
	case "connected":
		if w.state != WindowConnecting {
			return []WindowEffect{}
		}
		w.to(WindowOpening)
		w.document = false
		return []WindowEffect{{Kind: "open"}}
	case "noPi":
		if w.state != WindowConnecting {
			return []WindowEffect{}
		}
		w.to(WindowWaitingForPi)
		return []WindowEffect{{Kind: "wait"}}
	case "waited":
		if w.state != WindowWaitingForPi {
			return []WindowEffect{}
		}
		w.to(WindowConnecting)
		return []WindowEffect{{Kind: "ask"}}
	case "committed":
		if w.state == WindowOpening {
			w.document = event.Document
		}
		return []WindowEffect{}
	case "navigationEnded":
		if w.state != WindowOpening || !event.Settled {
			return []WindowEffect{}
		}
		if !w.document {
			return w.unreachable(nil)
		}
		w.to(WindowChecking)
		return []WindowEffect{{Kind: "check"}}
	case "checked":
		if w.state != WindowChecking {
			return []WindowEffect{}
		}
		if event.Result == "valid" {
			return w.signedIn(event.Measured)
		}
		if event.Result == "failed" {
			return w.unreachable(nil)
		}
		return w.redeem(false)
	case "redeemed":
		if w.state != WindowRedeeming {
			return []WindowEffect{}
		}
		if event.Result == "kept" {
			return w.signedIn(event.Measured)
		}
		if event.Result == "failed" {
			return w.unreachable(nil)
		}
		if !w.refusedOnce {
			return w.redeem(true)
		}
		return w.fallback(FallbackSignInRefused, false, nil)
	case "browserGone":
		w.learn(event.Route)
		if w.recovered {
			return w.gone(w.fallback(FallbackCrashed, false, nil))
		}
		w.recovered = true
		w.to(WindowConnecting)
		return []WindowEffect{{Kind: "recreate"}, {Kind: "ask"}}
	case "runStarted":
		w.to(WindowConnecting)
		return []WindowEffect{{Kind: "giveAgain"}, {Kind: "ask"}}
	default:
		return []WindowEffect{}
	}
}

func (w *ReferenceWindow) measuring(event WindowEvent) []WindowEffect {
	switch event.Kind {
	case "measured":
		owed := w.helloOwed
		effects := append(w.needWebView(), w.load()...)
		if owed {
			effects = append(effects, WindowEffect{Kind: "hello"})
		}
		return effects
	case "committed":
		if event.Document {
			w.helloOwed = true
		}
		return []WindowEffect{}
	case "browserGone":
		w.helloOwed = false
		return w.gone([]WindowEffect{})
	case "signInStarted":
		return w.signIn(event.Route)
	default:
		return []WindowEffect{}
	}
}

func (w *ReferenceWindow) page(event WindowEvent) []WindowEffect {
	switch event.Kind {
	case "committed":
		w.signedOutMeanwhile = false
		w.follow(event)
		w.to(WindowLoading)
		return []WindowEffect{{Kind: "hello"}}
	case "navigationEnded":
		effects := w.follow(event)
		if !event.Settled || !w.signedOutMeanwhile {
			return effects
		}
		w.signedOutMeanwhile = false
		w.to(WindowSignedOut)
		return effects
	case "navigationStarted", "delivered":
		return w.follow(event)
	case "ready":
		if w.state != WindowLoading {
			return []WindowEffect{}
		}
		w.to(WindowShown)
		w.recovered = false
		return []WindowEffect{}
	case "signedOut":
		if w.state != WindowShown && !w.document {
			return []WindowEffect{}
		}
		if w.navigating {
			w.signedOutMeanwhile = true
		} else {
			w.to(WindowSignedOut)
		}
		return []WindowEffect{}
	case "scriptFailed":
		return w.scriptFailed()
	case "crashed":
		if w.recovered {
			return w.fallback(FallbackCrashed, false, []WindowEffect{{Kind: "giveAgain"}})
		}
		w.recovered = true
		w.loading()
		return []WindowEffect{{Kind: "giveAgain"}, {Kind: "reload"}}
	case "browserGone":
		w.learn(event.Route)
		if w.recovered {
			return w.gone(w.fallback(FallbackCrashed, false, []WindowEffect{{Kind: "giveAgain"}}))
		}
		w.recovered = true
		w.loading()
		route := w.route
		if route == "" {
			route = "/"
		}
		return []WindowEffect{{Kind: "giveAgain"}, {Kind: "recreate"}, {Kind: "load", Route: route}}
	case "lost":
		w.learn(event.Route)
		return w.unreachable([]WindowEffect{{Kind: "giveAgain"}})
	case "slow":
		if w.state == WindowLoading {
			w.slow = true
		}
		return []WindowEffect{}
	case "showAnyway":
		if w.state != WindowLoading || !w.slow || !w.document {
			return []WindowEffect{}
		}
		w.to(WindowShown)
		w.recovered = false
		return []WindowEffect{}
	case "signInStarted":
		return w.signIn(event.Route)
	default:
		return []WindowEffect{}
	}
}

func (w *ReferenceWindow) waitingForThePerson(event WindowEvent) []WindowEffect {
	switch event.Kind {
	case "signInStarted":
		return w.signIn(event.Route)
	case "showAnyway":
		if w.state != WindowFallback || !w.document {
			return []WindowEffect{}
		}
		w.to(WindowShown)
		w.recovered = false
		return []WindowEffect{}
	case "crashed":
		if w.state == WindowFallback {
			w.documentLost()
		}
		return []WindowEffect{}
	case "committed":
		if w.state != WindowFallback {
			return []WindowEffect{}
		}
		w.signedOutMeanwhile = false
		return w.follow(event)
	case "navigationEnded":
		if w.state != WindowFallback {
			return []WindowEffect{}
		}
		effects := w.follow(event)
		if event.Settled && w.signedOutMeanwhile {
			w.signedOutMeanwhile = false
			w.to(WindowSignedOut)
		}
		return effects
	case "navigationStarted", "delivered":
		if w.state == WindowFallback {
			return w.follow(event)
		}
		return []WindowEffect{}
	case "scriptFailed":
		if w.state == WindowFallback {
			return w.scriptFailed()
		}
		return []WindowEffect{}
	case "browserGone":
		w.learn(event.Route)
		if w.state == WindowFallback {
			w.documentLost()
		}
		return w.gone([]WindowEffect{})
	default:
		return []WindowEffect{}
	}
}

func (w *ReferenceWindow) follow(event WindowEvent) []WindowEffect {
	switch event.Kind {
	case "navigationStarted":
		w.navigating = true
		return []WindowEffect{}
	case "navigationEnded":
		w.navigating = !event.Settled
		if !event.Settled || w.retry != retryOwed {
			return []WindowEffect{}
		}
		w.retry = retryAsking
		return []WindowEffect{{Kind: "hello"}}
	case "committed":
		w.navigating = w.navigating && !event.Settled
		w.document = event.Document
		w.retry = retryClear
		return []WindowEffect{}
	case "delivered":
		if w.retry == retryAsking {
			w.retry = retryClear
		}
		return []WindowEffect{}
	default:
		return []WindowEffect{}
	}
}

func (w *ReferenceWindow) scriptFailed() []WindowEffect {
	if w.navigating {
		w.retry = retryOwed
		return []WindowEffect{}
	}
	if w.retry != retryAsking {
		w.retry = retryAsking
		return []WindowEffect{{Kind: "hello"}}
	}
	if w.state == WindowShown {
		return []WindowEffect{}
	}
	w.retry = retryClear
	if w.state == WindowFallback {
		return []WindowEffect{}
	}
	return w.fallback(FallbackNotReady, w.document, nil)
}

func (w *ReferenceWindow) unreachable(before []WindowEffect) []WindowEffect {
	page := (w.state == WindowLoading || w.state == WindowShown) && w.document
	if w.recovered {
		return w.fallback(FallbackUnreachable, page, before)
	}
	w.recovered = true
	w.to(WindowWaitingForPi)
	effects := make([]WindowEffect, 0, len(before)+1)
	effects = append(effects, before...)
	effects = append(effects, WindowEffect{Kind: "wait"})
	return effects
}

func (w *ReferenceWindow) redeem(refusedOnce bool) []WindowEffect {
	w.to(WindowRedeeming)
	w.refusedOnce = refusedOnce
	return []WindowEffect{{Kind: "redeem"}}
}

func (w *ReferenceWindow) signedIn(measured bool) []WindowEffect {
	if measured {
		return w.load()
	}
	w.to(WindowMeasuring)
	w.helloOwed = false
	return []WindowEffect{}
}

func (w *ReferenceWindow) load() []WindowEffect {
	w.loading()
	route := w.route
	if route == "" {
		route = "/"
	}
	return []WindowEffect{{Kind: "load", Route: route}}
}

func (w *ReferenceWindow) signIn(route string) []WindowEffect {
	w.learn(route)
	w.recovered = false
	w.signedOutMeanwhile = false
	w.to(WindowConnecting)
	effects := []WindowEffect{{Kind: "giveAgain"}}
	effects = append(effects, w.needWebView()...)
	effects = append(effects, WindowEffect{Kind: "ask"})
	return effects
}

func (w *ReferenceWindow) gone(effects []WindowEffect) []WindowEffect {
	w.webViewGone = true
	if effects == nil {
		return []WindowEffect{}
	}
	return effects
}

func (w *ReferenceWindow) needWebView() []WindowEffect {
	if !w.webViewGone {
		return nil
	}
	w.webViewGone = false
	return []WindowEffect{{Kind: "recreate"}}
}

func (w *ReferenceWindow) fallback(reason FallbackReason, document bool, effects []WindowEffect) []WindowEffect {
	if w.state != WindowLoading && w.state != WindowShown {
		w.navigating = false
		w.retry = retryClear
	}
	w.to(WindowFallback)
	w.reason = reason
	w.document = document
	if !document {
		w.signedOutMeanwhile = false
	}
	if effects == nil {
		return []WindowEffect{}
	}
	return effects
}

func (w *ReferenceWindow) documentLost() {
	w.document = false
	w.signedOutMeanwhile = false
}

func (w *ReferenceWindow) loading() {
	w.to(WindowLoading)
	w.document = false
	w.navigating = true
	w.retry = retryClear
	w.signedOutMeanwhile = false
}

func (w *ReferenceWindow) learn(route string) {
	if learned := knownRoute(route); learned != "" {
		w.route = learned
	}
}

func (w *ReferenceWindow) to(state WindowStateName) {
	if state == WindowLoading && w.state != WindowLoading {
		w.slow = false
	}
	w.state = state
}

func knownRoute(route string) string {
	if route == "" || strings.HasPrefix(route, "/_pi-roam/") || strings.HasPrefix(route, "/_p4/") {
		return ""
	}
	return route
}
