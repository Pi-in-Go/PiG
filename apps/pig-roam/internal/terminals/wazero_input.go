package terminals

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Physical key order from libghostty-vt's include/ghostty/vt/key/event.h.
var ghosttyKeys = func() map[string]uint32 {
	codes := strings.Fields(`Backquote Backslash BracketLeft BracketRight Comma Digit0 Digit1 Digit2 Digit3 Digit4 Digit5 Digit6 Digit7
Digit8 Digit9 Equal IntlBackslash IntlRo IntlYen KeyA KeyB KeyC KeyD KeyE KeyF KeyG KeyH KeyI KeyJ KeyK KeyL
KeyM KeyN KeyO KeyP KeyQ KeyR KeyS KeyT KeyU KeyV KeyW KeyX KeyY KeyZ Minus Period Quote Semicolon Slash
AltLeft AltRight Backspace CapsLock ContextMenu ControlLeft ControlRight Enter MetaLeft MetaRight ShiftLeft
ShiftRight Space Tab Convert KanaMode NonConvert Delete End Help Home Insert PageDown PageUp ArrowDown
ArrowLeft ArrowRight ArrowUp NumLock Numpad0 Numpad1 Numpad2 Numpad3 Numpad4 Numpad5 Numpad6 Numpad7 Numpad8
Numpad9 NumpadAdd NumpadBackspace NumpadClear NumpadClearEntry NumpadComma NumpadDecimal NumpadDivide
NumpadEnter NumpadEqual NumpadMemoryAdd NumpadMemoryClear NumpadMemoryRecall NumpadMemoryStore
NumpadMemorySubtract NumpadMultiply NumpadParenLeft NumpadParenRight NumpadSubtract NumpadSeparator NumpadUp
NumpadDown NumpadRight NumpadLeft NumpadBegin NumpadHome NumpadEnd NumpadInsert NumpadDelete NumpadPageUp
NumpadPageDown Escape F1 F2 F3 F4 F5 F6 F7 F8 F9 F10 F11 F12 F13 F14 F15 F16 F17 F18 F19 F20 F21 F22 F23 F24
F25 Fn FnLock PrintScreen ScrollLock Pause`)
	keys := make(map[string]uint32, len(codes))
	for i, key := range codes {
		keys[key] = uint32(i + 1)
	}
	return keys
}()

func (t *wasmVT) EncodeKey(in KeyInput) ([]byte, bool) {
	key := ghosttyKeys[in.Code]
	ch, n := utf8.DecodeRuneInString(in.Key)
	printable := n == len(in.Key) && n > 0 && ch >= 32 && ch != 127
	if key == 0 && !printable {
		return nil, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return nil, false
	}
	if t.encoder == 0 {
		t.encoder = t.create("key_encoder_new")
		t.event = t.create("key_event_new")
	}
	t.call("key_encoder_set_from_terminal", t.encoder, t.handle)
	action := uint32(1)
	if in.Repeat {
		action = 2
	}
	t.call("key_event_set_action", t.event, action)
	t.call("key_event_set_key", t.event, key)
	var mods uint32
	for i, on := range [...]bool{in.Shift, in.Ctrl, in.Alt, in.Meta} {
		if on {
			mods |= 1 << i
		}
	}
	t.call("key_event_set_mods", t.event, mods)
	var unshifted rune
	switch {
	case key != 0 && strings.HasPrefix(in.Code, "Key"):
		unshifted = unicode.ToLower(rune(in.Code[3]))
	case key != 0 && strings.HasPrefix(in.Code, "Digit"):
		unshifted = rune(in.Code[5])
	case printable:
		unshifted = unicode.ToLower(ch)
	}
	t.call("key_event_set_unshifted_codepoint", t.event, uint32(unshifted))
	// Event borrows GhosttyString until cleared, outside the output buffer.
	text := func(ptr, size uint32) {
		t.put(520, ptr)
		t.put(524, size)
		t.call("key_event_set_utf8", t.event, t.scratch+520)
	}
	if printable {
		t.mem.WriteString(t.scratch+512, in.Key)
		text(t.scratch+512, uint32(n))
		defer text(0, 0)
	}
	out := t.scratch + 8
	if t.call("key_encoder_encode", t.encoder, t.event, out, 256, t.scratch) != 0 || t.err != nil {
		return nil, false
	}
	b := bytes.Clone(t.read(out, t.word(0)))
	return b, len(b) > 0
}

func (t *wasmVT) EncodePaste(text string) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return nil
	}
	var bracketed uint32
	if t.mode(2004, false) {
		bracketed = 1
	}
	n := uint32(len(text))
	size := max(1, n)
	in := t.alloc(size)
	if t.err != nil {
		return nil
	}
	defer t.call("wasm_free", in, size)
	t.mem.WriteString(in, text)
	for capacity := n + 16; ; {
		out := t.alloc(capacity)
		if t.err != nil {
			return nil
		}
		rc := int32(t.call("paste_encode", in, n, bracketed, out, capacity, t.scratch))
		written := t.word(0)
		if rc == -3 && written > capacity {
			t.call("wasm_free", out, capacity)
			capacity = written
			continue
		}
		defer t.call("wasm_free", out, capacity)
		if rc != 0 || t.err != nil {
			return nil
		}
		return bytes.Clone(t.read(out, written))
	}
}
