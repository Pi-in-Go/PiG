package terminals

// What typing into a terminal's hidden field did, as a terminal sees it, and the
// key a character typed with the key row's sticky Ctrl or Alt stands for.
// Ports apps/p4/plugins/terminals/typed-change.ts.

import "strings"

// TypedChange describes a change of the input field: Deleted characters before
// the cursor go (Backspaces), then Inserted is typed.
type TypedChange struct {
	Deleted  int
	Inserted string
}

// CalcTypedChange computes what changing the field from before to after did.
// Everything from the first changed rune is retyped; newlines become CR.
func CalcTypedChange(before, after string) TypedChange {
	old := []rune(before)
	next := []rune(after)
	same := 0
	for same < len(old) && same < len(next) && old[same] == next[same] {
		same++
	}
	inserted := strings.ReplaceAll(string(next[same:]), "\r\n", "\r")
	inserted = strings.ReplaceAll(inserted, "\n", "\r")
	return TypedChange{
		Deleted:  len(old) - same,
		Inserted: inserted,
	}
}

// StickyModifiers are the key row's sticky modifiers applied to the next key or character.
type StickyModifiers struct {
	Ctrl bool
	Alt  bool
}

// StickyKey returns the KeyInput text stands for when typed with modifiers held,
// or nil without a modifier or for more than one rune.
func StickyKey(text string, modifiers StickyModifiers) *KeyInput {
	if !modifiers.Ctrl && !modifiers.Alt {
		return nil
	}
	chars := []rune(text)
	if len(chars) != 1 {
		return nil
	}
	r := chars[0]
	var code string
	switch {
	case r >= 'a' && r <= 'z':
		code = "Key" + string(r-'a'+'A')
	case r >= 'A' && r <= 'Z':
		code = "Key" + string(r)
	case r >= '0' && r <= '9':
		code = "Digit" + string(r)
	}
	return &KeyInput{
		Code: code,
		Key:  text,
		Ctrl: modifiers.Ctrl,
		Alt:  modifiers.Alt,
	}
}
