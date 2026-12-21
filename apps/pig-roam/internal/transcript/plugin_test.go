package transcript

import (
	"math"
	"reflect"
	"testing"
)

func TestPluginAndPreferences(t *testing.T) {
	if PluginName != "pi.transcript" {
		t.Fatalf("PluginName = %q", PluginName)
	}
	if SessionView != "pi.transcript.session" {
		t.Fatalf("SessionView = %q", SessionView)
	}
	if DetailPreferenceName != "pi.transcript.detail" {
		t.Fatalf("DetailPreferenceName = %q", DetailPreferenceName)
	}
	spec := PreferencesContribution()
	if spec.Default != DetailDefault || !reflect.DeepEqual(spec.Values, []Detail{1, 2, 3, 4}) {
		t.Fatalf("spec = %+v", spec)
	}
	if ParseDetail(3) != DetailThought || ParseDetail(99) != DetailDefault || ParseDetail("2") != DetailDefault || ParseDetail(2.5) != DetailDefault {
		t.Fatalf("ParseDetail mismatch")
	}
	if got := StepsShownKey("sess-1"); got != "pi.transcript.steps-shown:sess-1" {
		t.Fatalf("StepsShownKey = %q", got)
	}
	if TouchMediaQuery != "(pointer: coarse)" {
		t.Fatalf("TouchMediaQuery = %q", TouchMediaQuery)
	}
}

func TestMessageLabelsAndWaitingLines(t *testing.T) {
	labels := ResolveMessageLabels(func(k string) string { return "tr:" + k })
	if labels.You != "tr:you" || labels.Role != "tr:messageRole" || labels.Queued("steer") != "tr:queuedSteer" || labels.Queued("followUp") != "tr:queuedFollowUp" {
		t.Fatalf("unexpected labels: %+v", labels)
	}

	w := NewWaitingLines()
	el1 := &struct{ id int }{1}
	el2 := &struct{ id int }{2}
	stop1 := w.Show("act:e:1", el1)
	if w.Get("act:e:1") != el1 {
		t.Fatalf("expected el1")
	}
	_ = w.Show("act:e:1", el2)
	stop1() // must not delete el2
	if w.Get("act:e:1") != el2 {
		t.Fatalf("stop1 deleted newer element el2")
	}
}

func TestGlideHelpers(t *testing.T) {
	if got := ParseDurationMs("300ms"); got != 300 {
		t.Fatalf("300ms = %g", got)
	}
	if got := ParseDurationMs("0.3s"); math.Abs(got-300) > 1e-9 {
		t.Fatalf("0.3s = %g", got)
	}
	if got := ParseDurationMs(""); got != 0 {
		t.Fatalf("empty = %g", got)
	}
	if got := GlideStart(100, 1000, 200); got != 600 {
		t.Fatalf("GlideStart = %g, want 600", got)
	}
	pos, done := GlidePosition(600, 1000, 200, 300, 300)
	if !done || pos != 800 {
		t.Fatalf("GlidePosition end = (%g, %v)", pos, done)
	}
	mid, doneMid := GlidePosition(0, 1000, 200, 150, 300)
	if doneMid || math.Abs(mid-700) > 1e-9 {
		t.Fatalf("GlidePosition mid = (%g, %v)", mid, doneMid)
	}
}
