package hostbridge

import (
	"reflect"
	"testing"
)

func TestApplyAndRemoveSafeAreas(t *testing.T) {
	// Upstream: apps/p4/plugins/host-bridge/test/safe-areas.test.ts
	style := NewCSSStyleMap()
	vals := Values{
		Insets:       Insets{Top: 52, Right: 4, Bottom: 6, Left: 2},
		TitlebarArea: Rect{X: 80, Y: 0, Width: 1200, Height: 52},
		Regions:      []Region{{ID: "window-controls", X: 19, Y: 19, Width: 52, Height: 14}},
	}
	ApplySafeAreas(style, vals)

	want := map[string]string{
		"--safe-area-inset-top":    "52px",
		"--safe-area-inset-right":  "4px",
		"--safe-area-inset-bottom": "6px",
		"--safe-area-inset-left":   "2px",
		"--titlebar-area-x":        "80px",
		"--titlebar-area-y":        "0px",
		"--titlebar-area-width":    "1200px",
		"--titlebar-area-height":   "52px",
	}
	if got := style.Snapshot(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %#v, want %#v", got, want)
	}
	if got := FormatSafeAreaCSS(vals); !reflect.DeepEqual(got, want) {
		t.Fatalf("FormatSafeAreaCSS() = %#v, want %#v", got, want)
	}

	// Update: fullscreen bar moved down 24px.
	next := Values{
		Insets:       Insets{Top: 76, Right: 0, Bottom: 0, Left: 0},
		TitlebarArea: Rect{X: 80, Y: 24, Width: 1200, Height: 52},
	}
	ApplySafeAreas(style, next)
	if got := style.GetPropertyValue("--titlebar-area-y"); got != "24px" {
		t.Fatalf("--titlebar-area-y = %q, want 24px", got)
	}
	if got := style.GetPropertyValue("--safe-area-inset-top"); got != "76px" {
		t.Fatalf("--safe-area-inset-top = %q, want 76px", got)
	}

	// Fractional values preserve decimals cleanly.
	ApplySafeAreas(style, Values{
		Insets:       Insets{Top: 44.5},
		TitlebarArea: Rect{X: 77.25, Y: 0, Width: 900, Height: 44.5},
	})
	if got := style.GetPropertyValue("--titlebar-area-x"); got != "77.25px" {
		t.Fatalf("--titlebar-area-x = %q, want 77.25px", got)
	}

	// RemoveSafeAreas removes all eight properties without touching unrelated custom properties.
	style.SetProperty("--unrelated", "keep")
	RemoveSafeAreas(style)
	if len(style.Snapshot()) != 1 || style.GetPropertyValue("--unrelated") != "keep" {
		t.Fatalf("after RemoveSafeAreas, got %#v", style.Snapshot())
	}
}
