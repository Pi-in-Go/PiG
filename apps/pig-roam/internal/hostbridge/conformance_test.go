package hostbridge

import (
	"reflect"
	"testing"
)

// Upstream: apps/p4/plugins/host-bridge/test/conformance.test.ts.

func TestConformanceHostMessages(t *testing.T) {
	cases := HostMessages()
	if len(cases) != 38 {
		t.Fatalf("HostMessages count = %d, want 38", len(cases))
	}
	for _, tc := range cases {
		got := ReadHostMessage(tc.Message)
		if got.Kind != tc.Expect {
			t.Errorf("%s: got %q (why=%q), want %q", tc.Name, got.Kind, got.Why, tc.Expect)
		}
	}
}

func TestConformancePageMessages(t *testing.T) {
	cases := PageMessages()
	if len(cases) != 50 {
		t.Fatalf("PageMessages count = %d, want 50", len(cases))
	}
	for _, tc := range cases {
		got := ReadPageMessage(tc.Message)
		if got.Kind != tc.Expect {
			t.Errorf("%s: got %q (why=%q), want %q", tc.Name, got.Kind, got.Why, tc.Expect)
		}
	}
}

func TestConformanceRouteKeys(t *testing.T) {
	cases := RouteKeys()
	if len(cases) != 19 {
		t.Fatalf("RouteKeys count = %d, want 19", len(cases))
	}
	for _, tc := range cases {
		if got := IsRouteKey(tc.Key); got != tc.Own {
			t.Errorf("IsRouteKey(%q) = %v, want %v", tc.Key, got, tc.Own)
		}
	}
}

func TestConformanceReferenceHostTraces(t *testing.T) {
	traces := Traces()
	if len(traces) != 21 {
		t.Fatalf("Traces count = %d, want 21", len(traces))
	}
	for _, trace := range traces {
		host := NewReferenceHost()
		for i, step := range trace.Steps {
			sends := host.Take(step.Event)
			if !reflect.DeepEqual(sends, step.Sends) {
				t.Errorf("%s, step %d: sends = %#v, want %#v", trace.Name, i+1, sends, step.Sends)
			}
			if host.Covered != step.Covered {
				t.Errorf("%s, step %d: covered = %v, want %v", trace.Name, i+1, host.Covered, step.Covered)
			}
			if host.SignedOut != step.SignedOut {
				t.Errorf("%s, step %d: signedOut = %v, want %v", trace.Name, i+1, host.SignedOut, step.SignedOut)
			}
		}
	}
}

func TestConformanceReferenceWindowTraces(t *testing.T) {
	traces := WindowTraces()
	if len(traces) != 47 {
		t.Fatalf("WindowTraces count = %d, want 47", len(traces))
	}
	for _, trace := range traces {
		win := NewReferenceWindow(trace.Route)
		for i, step := range trace.Steps {
			effects := win.Take(step.Event)
			if !reflect.DeepEqual(effects, step.Effects) {
				t.Errorf("%s, step %d: effects = %#v, want %#v", trace.Name, i+1, effects, step.Effects)
			}
			if gotView := win.View(); gotView != step.View {
				t.Errorf("%s, step %d: view = %+v, want %+v", trace.Name, i+1, gotView, step.View)
			}
		}
	}
}
