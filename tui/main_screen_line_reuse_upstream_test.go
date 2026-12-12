package tui

// Ports packages/tui/test/tui-render.test.ts describe("TUI line reuse") of Pi c4c99adbc (#12991 / #6665).

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

type lineReuseTestComponent struct {
	lines []string
}

func (c *lineReuseTestComponent) Render(_ int) []string { return c.lines }
func (c *lineReuseTestComponent) Invalidate()           {}

type lineReuseFuncComponent struct {
	render func(width int) []string
}

func (c *lineReuseFuncComponent) Render(width int) []string { return c.render(width) }
func (c *lineReuseFuncComponent) Invalidate()               {}

func TestTUILineReusePreparesOnlyChangedRows(t *testing.T) {
	var out bytes.Buffer
	ui := NewWithOutput(&out, 20, 5)
	comp := &lineReuseTestComponent{lines: make([]string, 30)}
	for i := range comp.lines {
		comp.lines[i] = fmt.Sprintf("Line %d", i)
	}
	ui.Add(comp)
	ui.Render()

	ui.resetLinesBuilt = 0
	out.Reset()
	next := append([]string(nil), comp.lines[:29]...)
	next = append(next, "Status")
	comp.lines = next
	ui.Render()
	if ui.resetLinesBuilt > 5 {
		t.Fatalf("resetLinesBuilt = %d, want <= 5 (reused unchanged rows above screen)", ui.resetLinesBuilt)
	}
	if !strings.Contains(out.String(), "Status") {
		t.Fatalf("expected Status in output, got %q", out.String())
	}

	// A changed line above the screen is prepared again and redrawn.
	ui.resetLinesBuilt = 0
	out.Reset()
	changed := append([]string{"Changed 0"}, comp.lines[1:]...)
	comp.lines = changed
	ui.Render()
	if ui.resetLinesBuilt == 0 {
		t.Fatalf("expected changed row 0 to be prepared")
	}
	if !strings.Contains(out.String(), "Changed 0") {
		t.Fatalf("expected Changed 0 in output, got %q", out.String())
	}
}

func TestTUILineReuseClearsRemovedTrailingEmptyLine(t *testing.T) {
	var out bytes.Buffer
	ui := NewWithOutput(&out, 20, 5)
	comp := &lineReuseTestComponent{lines: []string{"top", "a", ""}}
	ui.Add(comp)
	ui.Render()

	out.Reset()
	comp.lines = []string{"top", "a"}
	ui.Render()
	if !strings.Contains(out.String(), "\x1b[2K") {
		t.Fatalf("expected removed trailing empty row to be cleared with \\x1b[2K, got %q", out.String())
	}

	out.Reset()
	comp.lines = []string{"top", "a", "b"}
	ui.Render()
	if !strings.Contains(out.String(), "b") {
		t.Fatalf("expected appended row b in output, got %q", out.String())
	}
}

func TestTUILineReuseResolvesFakeCursorsAboveScreenOnHardwareCursorToggle(t *testing.T) {
	var out bytes.Buffer
	ui := NewWithOutput(&out, 20, 5)
	input := NewTextInput("")
	input.SetValue("abc")
	input.HandleInput("\x01") // Ctrl+A: cursor on "a"
	filler := &lineReuseTestComponent{lines: make([]string, 10)}
	for i := range filler.lines {
		filler.lines[i] = fmt.Sprintf("Line %d", i)
	}
	ui.Add(input)
	ui.Add(filler)
	ui.SetFocus(input)
	ui.Render()
	ui.Render()

	out.Reset()
	ui.SetShowHardwareCursor(true)
	ui.Render()
	writes := out.String()
	if !strings.Contains(writes, "> abc") {
		t.Fatalf("expected input row to be drawn again without fake cursor, got %q", writes)
	}
	if strings.Contains(writes, "\x1b[7m") {
		t.Fatalf("expected reverse-video fake cursor to be omitted when hardware cursor is shown, got %q", writes)
	}
}

func TestTUILineReuseRestoresRowsCoveredByOverlay(t *testing.T) {
	var out bytes.Buffer
	ui := NewWithOutput(&out, 20, 5)
	comp := &lineReuseTestComponent{lines: make([]string, 30)}
	for i := range comp.lines {
		comp.lines[i] = fmt.Sprintf("Line %d", i)
	}
	ui.Add(comp)
	ui.Render()

	overlay := &lineReuseTestComponent{lines: []string{"OVERLAY"}}
	handle := ui.ShowOverlay(overlay, overlayAt(0, 0, 10))
	ui.Render()
	if !strings.Contains(out.String(), "OVERLAY") {
		t.Fatalf("expected OVERLAY in output, got %q", out.String())
	}

	out.Reset()
	handle.Hide()
	ui.Render()
	if !strings.Contains(out.String(), "Line 25") {
		t.Fatalf("expected Line 25 restored after overlay hides, got %q", out.String())
	}
}

func TestTUILineReuseRedrawsImageAboveScreenHiddenByOverlayRegisteringTallerImage(t *testing.T) {
	var out bytes.Buffer
	ui := NewWithOutput(&out, 40, 5)
	comp := &lineReuseTestComponent{}
	ui.Add(comp)

	reach := GetMaxKittyImageRows() + 3
	image := EncodeKitty("AAAA", 2, reach, 93, false)
	filler := make([]string, 30)
	for i := range filler {
		filler[i] = fmt.Sprintf("Line %d", i)
	}
	imageRow := len(filler) - 5 - (reach - 1)
	if imageRow < 0 {
		filler = make([]string, reach+10)
		for i := range filler {
			filler[i] = fmt.Sprintf("Line %d", i)
		}
		imageRow = len(filler) - 5 - (reach - 1)
	}
	lines := append([]string(nil), filler...)
	lines[imageRow] = image
	comp.lines = lines
	ui.Render()

	overlay := &lineReuseFuncComponent{
		render: func(_ int) []string {
			RegisterKittyImageMetadata(KittyImageMetadata{ImageID: 94, Columns: 2, Rows: reach, WidthPx: 20, HeightPx: 20})
			return []string{"OVERLAY"}
		},
	}
	handle := ui.ShowOverlay(overlay, overlayAt(0, 0, 10))
	ui.Render()

	out.Reset()
	handle.Hide()
	ui.Render()
	if !strings.Contains(out.String(), image) {
		t.Fatalf("expected image line to be drawn again once overlay closes")
	}
}

func TestTUILineReuseRedrawsFormerImageRowAfterRestoreWhenEmpty(t *testing.T) {
	var out bytes.Buffer
	first := NewWithOutput(&out, 40, 5)
	comp := &lineReuseTestComponent{lines: []string{"top", EncodeKitty("AAAA", 2, 1, 95, false)}}
	first.Add(comp)
	first.Render()
	state := first.CaptureRenderState()
	first.StopWithOptions(StopOptions{PreserveScreen: true})

	second := NewWithOutput(&out, 40, 5)
	second.Add(comp)
	second.RestoreRenderState(state)
	comp.lines = []string{"top", ""}
	out.Reset()
	second.Render()
	if !strings.Contains(out.String(), "\x1b[2K") {
		t.Fatalf("expected former image row to be cleared after RestoreRenderState, got %q", out.String())
	}
}

func TestTUILineReuseDeletesImagesOfReusedRowsOnFullRedraw(t *testing.T) {
	var out bytes.Buffer
	ui := NewWithOutput(&out, 40, 5)
	comp := &lineReuseTestComponent{}
	ui.Add(comp)

	image := EncodeKitty("AAAA", 2, 1, 91, false)
	lines := make([]string, 11)
	lines[0] = image
	for i := 1; i < len(lines); i++ {
		lines[i] = fmt.Sprintf("Line %d", i-1)
	}
	comp.lines = lines
	ui.Render()

	updated := append([]string(nil), lines[:10]...)
	updated = append(updated, "Status")
	comp.lines = updated
	ui.Render()

	out.Reset()
	ui.setSize(50, 5)
	ui.Render()
	if !strings.Contains(out.String(), DeleteKittyImage(91)) {
		t.Fatalf("expected full redraw to delete Kitty image 91 from reused row above screen")
	}
}
