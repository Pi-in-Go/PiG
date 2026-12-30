package roamapi_test

import (
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamapi"
)

func TestPiMarkSVGHasNoInlineStyle(t *testing.T) {
	svg := roamapi.PiMarkSVG(24)
	if !strings.Contains(svg, `viewBox="0 0 4 4"`) || !strings.Contains(svg, `height="24"`) {
		t.Fatalf("unexpected SVG: %s", svg)
	}
	forbidden := "style" + "="
	if strings.Contains(strings.ToLower(svg), forbidden) {
		t.Fatalf("PiMarkSVG must not emit inline styles: %s", svg)
	}
	if len(roamapi.PiMarkCells) != 5 {
		t.Fatalf("expected 5 PiMarkCells, got %d", len(roamapi.PiMarkCells))
	}
}

func TestPopupState(t *testing.T) {
	win := newRecordedWindow([]string{"/a", "/b"})
	var changes []bool
	popup := roamapi.NewPopupState(win.Navigation(), func(open bool) {
		changes = append(changes, open)
	})
	popup.SetOpen(true)
	if !popup.Open() {
		t.Fatalf("popup should be open")
	}
	// Non-traverse entry change keeps popup open
	win.UpdateNavigationState()
	if !popup.Open() {
		t.Fatalf("non-traverse change should keep popup open")
	}
	// Traverse closes popup
	win.TraverseUser(-1)
	if popup.Open() {
		t.Fatalf("traverse should close popup")
	}
	if len(changes) != 2 || !changes[0] || changes[1] {
		t.Fatalf("unexpected popup change callbacks: %v", changes)
	}
}

func TestViewportTracker(t *testing.T) {
	vt := roamapi.NewViewportTracker(767)
	if vt.QueryMadeCount() != 0 {
		t.Fatalf("query should not be created before first read")
	}
	if !vt.IsNarrow() || vt.QueryMadeCount() != 1 {
		t.Fatalf("767px should be narrow with 1 query made")
	}
	// Repeated reads make no additional query
	_ = vt.IsNarrow()
	if vt.QueryMadeCount() != 1 {
		t.Fatalf("expected 1 query made, got %d", vt.QueryMadeCount())
	}

	crossings := 0
	unsub := vt.Subscribe(func() { crossings++ })
	vt.Resize(768)
	if vt.IsNarrow() || crossings != 1 {
		t.Fatalf("768px should be wide and notify subscriber: narrow=%v crossings=%d", vt.IsNarrow(), crossings)
	}
	vt.Resize(1024)
	if crossings != 1 {
		t.Fatalf("staying wide should not notify subscriber")
	}
	vt.Resize(767)
	if !vt.IsNarrow() || crossings != 2 {
		t.Fatalf("767px should cross back to narrow: crossings=%d", crossings)
	}
	unsub()
	vt.Resize(900)
	if crossings != 2 {
		t.Fatalf("unsubscribed listener should not fire")
	}
}
