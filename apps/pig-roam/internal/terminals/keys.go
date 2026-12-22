package terminals

// tmux key names (the agents' terminal__send) as key presses for the key encoder:
// Enter, C-c, M-x, S-Up, F5, ^D. Ports apps/p4/plugins/terminals/keys.ts.

import (
	"fmt"
	"strings"
)

// KeyInput describes a keyboard event for VtTerminal.EncodeKey.
// Ports KeyInput in apps/p4/plugins/terminals/ghostty.ts:113-123.
type KeyInput struct {
	Code   string
	Key    string
	Shift  bool
	Ctrl   bool
	Alt    bool
	Meta   bool
	Repeat bool
}

type namedKey struct {
	code  string
	key   string
	shift bool
}

var namedKeys = buildNamedKeys()

func buildNamedKeys() map[string]namedKey {
	m := map[string]namedKey{
		"Enter":    {code: "Enter", key: "Enter"},
		"Escape":   {code: "Escape", key: "Escape"},
		"Tab":      {code: "Tab", key: "Tab"},
		"BTab":     {code: "Tab", key: "Tab", shift: true},
		"BSpace":   {code: "Backspace", key: "Backspace"},
		"Space":    {code: "Space", key: " "},
		"Up":       {code: "ArrowUp", key: "ArrowUp"},
		"Down":     {code: "ArrowDown", key: "ArrowDown"},
		"Left":     {code: "ArrowLeft", key: "ArrowLeft"},
		"Right":    {code: "ArrowRight", key: "ArrowRight"},
		"Home":     {code: "Home", key: "Home"},
		"End":      {code: "End", key: "End"},
		"PageUp":   {code: "PageUp", key: "PageUp"},
		"PgUp":     {code: "PageUp", key: "PageUp"},
		"PPage":    {code: "PageUp", key: "PageUp"},
		"PageDown": {code: "PageDown", key: "PageDown"},
		"PgDn":     {code: "PageDown", key: "PageDown"},
		"NPage":    {code: "PageDown", key: "PageDown"},
		"IC":       {code: "Insert", key: "Insert"},
		"Insert":   {code: "Insert", key: "Insert"},
		"DC":       {code: "Delete", key: "Delete"},
		"Delete":   {code: "Delete", key: "Delete"},
	}
	for i := 1; i <= 12; i++ {
		f := fmt.Sprintf("F%d", i)
		m[f] = namedKey{code: f, key: f}
	}
	return m
}

var punctuationCodes = map[string]string{
	"`": "Backquote",
	`\`: "Backslash",
	"[": "BracketLeft",
	"]": "BracketRight",
	",": "Comma",
	"=": "Equal",
	"-": "Minus",
	".": "Period",
	"'": "Quote",
	";": "Semicolon",
	"/": "Slash",
}

// TmuxKey parses a tmux key name into a KeyInput, or returns nil when name
// names no key (meaning tmux sends it as literal text).
func TmuxKey(name string) *KeyInput {
	rest := name
	var ctrl, alt, shift bool
	for {
		if len(rest) > 2 && rest[1] == '-' && (rest[0] == 'C' || rest[0] == 'M' || rest[0] == 'S') {
			switch rest[0] {
			case 'C':
				ctrl = true
			case 'M':
				alt = true
			case 'S':
				shift = true
			}
			rest = rest[2:]
			continue
		}
		if len(rest) == 2 && rest[0] == '^' {
			ctrl = true
			rest = rest[1:]
		}
		break
	}
	// C-[ is Escape in tmux (and every terminal).
	if ctrl && rest == "[" {
		ctrl = false
		rest = "Escape"
	}
	if named, ok := namedKeys[rest]; ok {
		return &KeyInput{
			Code:  named.code,
			Key:   named.key,
			Shift: named.shift || shift,
			Ctrl:  ctrl,
			Alt:   alt,
		}
	}
	// A single character only names a key with a modifier: plain "a" is text.
	chars := []rune(rest)
	if len(chars) != 1 || rest == name {
		return nil
	}
	lower := strings.ToLower(rest)
	var code string
	switch {
	case len(lower) == 1 && lower[0] >= 'a' && lower[0] <= 'z':
		code = "Key" + strings.ToUpper(lower)
	case len(rest) == 1 && rest[0] >= '0' && rest[0] <= '9':
		code = "Digit" + rest
	case punctuationCodes[rest] != "":
		code = punctuationCodes[rest]
	case rest == " ":
		code = "Space"
	}
	outShift := shift || (!ctrl && rest != lower)
	key := lower
	if outShift {
		key = strings.ToUpper(rest)
	}
	return &KeyInput{
		Code:  code,
		Key:   key,
		Shift: outShift,
		Ctrl:  ctrl,
		Alt:   alt,
	}
}
