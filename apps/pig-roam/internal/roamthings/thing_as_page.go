package roamthings

import (
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// Holding a thing through an interface on the page (`useThingAs`, `reportOnce`).
// Upstream: apps/p4/src/things/thing-as-page.ts.

// InterfaceHoldKind is the state of a page interface hold.
type InterfaceHoldKind string

const (
	InterfaceHoldLoading     InterfaceHoldKind = "loading"
	InterfaceHoldDenied      InterfaceHoldKind = "denied"
	InterfaceHoldUnavailable InterfaceHoldKind = "unavailable"
	InterfaceHoldReady       InterfaceHoldKind = "ready"
)

// InterfaceHold is the resolved page state of holding a thing as an interface.
type InterfaceHold[T any] struct {
	Kind    InterfaceHoldKind
	Binding *Bindable
	Ref     *InterfaceRef[T]
	Error   *PluginError
}

// PageBindingReporter reports INTERFACE_VERSION and INTERFACE_MISMATCH refusals
// at most once per (ThingPage registration, interface name@version).
// UNINSTALLED and NOT_ON_THIS_HOST are never reported.
type PageBindingReporter struct {
	mu     sync.Mutex
	told   map[*ThingPage]map[string]struct{}
	report func(msg string, err *PluginError)
}

// NewPageBindingReporter creates a deduplicating page binding error reporter.
func NewPageBindingReporter(report func(msg string, err *PluginError)) *PageBindingReporter {
	return &PageBindingReporter{
		told:   make(map[*ThingPage]map[string]struct{}),
		report: report,
	}
}

// ReportOnce reports err for (page, face) if its code is CodeInterfaceVersion or CodeInterfaceMismatch
// and it has not been reported for this registration yet.
func (r *PageBindingReporter) ReportOnce(page *ThingPage, face things.InterfaceIdentity, err *PluginError) {
	if page == nil || err == nil {
		return
	}
	if err.Code != CodeInterfaceVersion && err.Code != CodeInterfaceMismatch {
		return
	}
	key := fmt.Sprintf("%s@%d", face.Name, face.Version)
	r.mu.Lock()
	names, ok := r.told[page]
	if !ok {
		names = make(map[string]struct{})
		r.told[page] = names
	}
	if _, already := names[key]; already {
		r.mu.Unlock()
		return
	}
	names[key] = struct{}{}
	r.mu.Unlock()
	if r.report != nil {
		r.report(fmt.Sprintf("things: holding a thing as %s v%d", face.Name, face.Version), err)
	}
}

// ResolveThingAsPage executes the decision flow of useThingAs over Locate state, ThingPages,
// advertised ThingKindsView, and the resulting contract hold.
func ResolveThingAsPage[T any](
	face things.InterfaceIdentity,
	locatedKind string,
	locatedStatus string, // "loading" | "denied" | "ready"
	pages map[string]*ThingPage,
	advertised *Advertised,
	hold func(binding Bindable) ThingHold[InterfaceRef[T]],
	reporter *PageBindingReporter,
) InterfaceHold[T] {
	if locatedStatus == "denied" {
		return InterfaceHold[T]{Kind: InterfaceHoldDenied}
	}
	if locatedStatus != "ready" || locatedKind == "" || pages == nil || advertised == nil {
		return InterfaceHold[T]{Kind: InterfaceHoldLoading}
	}
	page := pages[locatedKind]
	var chain []PageKindVersion
	if page != nil {
		chain = page.Versions
	}
	choice := SelectPageBinding(face, locatedKind, chain, *advertised)
	if !choice.Bound {
		if reporter != nil && page != nil {
			reporter.ReportOnce(page, face, choice.Error)
		}
		return InterfaceHold[T]{Kind: InterfaceHoldUnavailable, Error: choice.Error}
	}
	if hold == nil {
		return InterfaceHold[T]{Kind: InterfaceHoldLoading, Binding: &choice.Binding}
	}
	h := hold(choice.Binding)
	switch h.Kind {
	case HoldDenied:
		return InterfaceHold[T]{Kind: InterfaceHoldDenied}
	case HoldReady:
		ref := h.Ref
		return InterfaceHold[T]{Kind: InterfaceHoldReady, Binding: &choice.Binding, Ref: &ref}
	default:
		return InterfaceHold[T]{Kind: InterfaceHoldLoading, Binding: &choice.Binding}
	}
}
