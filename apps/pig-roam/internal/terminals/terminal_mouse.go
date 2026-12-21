package terminals

import (
	"bytes"
	"math"
)

// MouseInput is a press, release or motion in content-area pixels. Motion
// carries the held button, if any; the wheel sends presses only.
type MouseInput struct {
	Action, Button        string
	X, Y                  float64
	Width, Height         float64
	CellWidth, CellHeight float64
	Shift, Ctrl, Alt      bool
}

// EncodeMouse returns a report in the program's current mouse protocol, or
// nil if it didn't request this event. The fallback VT has no mouse encoder.
func EncodeMouse(vt VtTerminal, in MouseInput) []byte {
	t, ok := vt.(*wasmVT)
	if !ok {
		return nil
	}
	// Pointer capture can deliver motion and release outside the content.
	// Bound coordinates, but leave edge clamping to Ghostty. Never give the
	// guest a zero divisor or a screen too small to hold a cell.
	const limit = 65535
	if !(in.X >= -limit && in.X <= limit && in.Y >= -limit && in.Y <= limit &&
		in.CellWidth >= 1 && in.CellWidth <= in.Width && in.Width <= limit &&
		in.CellHeight >= 1 && in.CellHeight <= in.Height && in.Height <= limit) {
		return nil
	}
	var action, button uint32
	switch in.Action {
	case "press":
		action = 0
	case "release":
		action = 1
	case "motion":
		action = 2
	default:
		return nil
	}
	switch in.Button {
	case "left":
		button = 1
	case "right":
		button = 2
	case "middle":
		button = 3
	case "wheelUp":
		button = 4
	case "wheelDown":
		button = 5
	case "":
		if in.Action != "motion" {
			return nil
		}
	default:
		return nil
	}
	if button >= 4 && in.Action != "press" {
		return nil
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.mouseTracking() {
		return nil
	}
	if t.mouseEncoder == 0 {
		t.mouseEncoder = t.create("mouse_encoder_new")
		t.mouseEvent = t.create("mouse_event_new")
		t.put(0, 1)
		t.call("mouse_encoder_set", t.mouseEncoder, 5, t.scratch) // track last cell
		t.mouseModesDirty = true
	}
	// Both setters clear Ghostty's last reported cell, even for identical
	// values. Only PTY output can change the program's tracking modes.
	if t.mouseModesDirty {
		t.call("mouse_encoder_set_from_terminal", t.mouseEncoder, t.handle)
		t.mouseModesDirty = false
	}
	size := [4]uint32{
		uint32(math.Round(in.Width)), uint32(math.Round(in.Height)),
		uint32(math.Round(in.CellWidth)), uint32(math.Round(in.CellHeight)),
	}
	if size != t.mouseSize {
		// GhosttyMouseEncoderSize (wasm32): size, dimensions, four paddings.
		t.put(0, 36)
		for i, value := range size {
			t.put(uint32(i+1)*4, value)
		}
		clear(t.read(t.scratch+20, 16))
		t.call("mouse_encoder_set", t.mouseEncoder, 3, t.scratch)
		t.mouseSize = size
	}
	var held uint32
	if in.Action == "motion" && button != 0 {
		held = 1
	}
	t.put(0, held)
	t.call("mouse_encoder_set", t.mouseEncoder, 4, t.scratch) // any button pressed
	t.call("mouse_event_set_action", t.mouseEvent, action)
	if button == 0 {
		t.call("mouse_event_clear_button", t.mouseEvent)
	} else {
		t.call("mouse_event_set_button", t.mouseEvent, button)
	}
	var mods uint32
	for i, on := range [...]bool{in.Shift, in.Ctrl, in.Alt} {
		if on {
			mods |= 1 << i
		}
	}
	t.call("mouse_event_set_mods", t.mouseEvent, mods)
	t.put(0, math.Float32bits(float32(in.X)))
	t.put(4, math.Float32bits(float32(in.Y)))
	t.call("mouse_event_set_position", t.mouseEvent, t.scratch)
	out := t.scratch + 16
	if t.call("mouse_encoder_encode", t.mouseEncoder, t.mouseEvent, out, 256, t.scratch) != 0 || t.err != nil {
		return nil
	}
	return bytes.Clone(t.read(out, t.word(0)))
}
