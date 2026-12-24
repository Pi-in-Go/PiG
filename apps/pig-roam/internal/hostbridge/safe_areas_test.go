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

func TestTitlebarAreaInsetRightAndPlatformDefaults(t *testing.T) {
	// macOS: traffic lights on the left, zero right inset.
	macVals := DefaultTitlebarValues("darwin", 42, 1360)
	if macVals.TitlebarArea.X != 78 || macVals.TitlebarArea.Y != 0 || macVals.TitlebarArea.Width != 1282 || macVals.TitlebarArea.Height != 42 {
		t.Fatalf("darwin TitlebarArea = %+v", macVals.TitlebarArea)
	}
	if macVals.TitlebarAreaInsetRight == nil || *macVals.TitlebarAreaInsetRight != 0 {
		t.Fatalf("darwin TitlebarAreaInsetRight = %v, want 0", macVals.TitlebarAreaInsetRight)
	}
	if len(macVals.Regions) != 1 || macVals.Regions[0].ID != "window-controls" || macVals.Regions[0].X != 14 {
		t.Fatalf("darwin Regions = %+v", macVals.Regions)
	}
	if macVals.Insets != (Insets{Top: 42}) {
		t.Fatalf("darwin Insets = %+v, want only the top", macVals.Insets)
	}
	macCSS := FormatSafeAreaCSS(macVals)
	if macCSS["--titlebar-area-x"] != "78px" || macCSS["--titlebar-area-width"] != "calc(100vw - 78px - 0px)" || macCSS["--titlebar-area-height"] != "42px" {
		t.Fatalf("darwin CSS = %#v", macCSS)
	}

	// Windows: caption controls on the right, X = 0.
	winVals := DefaultTitlebarValues("windows", 42, 1200)
	if winVals.TitlebarArea.X != 0 || winVals.TitlebarArea.Y != 0 || winVals.TitlebarArea.Width != 1062 || winVals.TitlebarArea.Height != 42 {
		t.Fatalf("windows TitlebarArea = %+v", winVals.TitlebarArea)
	}
	if winVals.TitlebarAreaInsetRight == nil || *winVals.TitlebarAreaInsetRight != 138 {
		t.Fatalf("windows TitlebarAreaInsetRight = %v, want 138", winVals.TitlebarAreaInsetRight)
	}
	if len(winVals.Regions) != 1 || winVals.Regions[0].ID != "window-controls-right" || winVals.Regions[0].X != 1062 || winVals.Regions[0].Width != 138 {
		t.Fatalf("windows Regions = %+v", winVals.Regions)
	}
	if winVals.Insets != (Insets{Top: 42}) {
		t.Fatalf("windows Insets = %+v, want only the top", winVals.Insets)
	}
	winCSS := FormatSafeAreaCSS(winVals)
	if winCSS["--titlebar-area-x"] != "0px" || winCSS["--titlebar-area-width"] != "calc(100vw - 0px - 138px)" {
		t.Fatalf("windows CSS = %#v", winCSS)
	}

	// Fallback / browser defaults: full width, zero insets, no TitlebarAreaInsetRight calc override.
	browserVals := DefaultTitlebarValues("browser", 0, 1280)
	if browserVals.TitlebarArea.X != 0 || browserVals.TitlebarArea.Width != 1280 || browserVals.TitlebarArea.Height != 0 {
		t.Fatalf("browser TitlebarArea = %+v", browserVals.TitlebarArea)
	}
	if browserVals.TitlebarAreaInsetRight != nil || len(browserVals.Regions) != 0 {
		t.Fatalf("browser unexpected inset/regions: %+v", browserVals)
	}
	browserCSS := FormatSafeAreaCSS(browserVals)
	if browserCSS["--titlebar-area-width"] != "1280px" || browserCSS["--titlebar-area-height"] != "0px" {
		t.Fatalf("browser CSS = %#v", browserCSS)
	}

	// Fullscreen clears insets and regions while preserving viewport width.
	fsVals := ValuesFromTitlebarMetrics(TitlebarMetrics{
		Height:        42,
		Left:          78,
		ViewportWidth: 1440,
		FullScreen:    true,
	})
	if fsVals.TitlebarArea.Height != 0 || fsVals.TitlebarArea.X != 0 || fsVals.TitlebarArea.Width != 1440 || len(fsVals.Regions) != 0 {
		t.Fatalf("fullscreen Values = %+v", fsVals)
	}
}
