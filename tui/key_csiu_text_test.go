package tui

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// Shift+letter with a shifted alternate matches Pi; Shift+letter without one decodes as the uppercase letter, where Pi keeps the base letter (D185).
func TestDecodeKittyPrintable_ShiftAndText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string // "" means ok==false (not plain text)
	}{
		{"shift+a with shifted alternate -> A (as Pi)", "\x1b[97:65;2u", "A"},
		{"shift+a with a shifted alternate that is not the uppercase -> the alternate (as Pi)", "\x1b[97:98;2u", "b"},
		{"D185: shift+a base only -> A (Pi: a)", "\x1b[97;2u", "A"},
		{"D185: shift+z base only -> Z (Pi: z)", "\x1b[122;2u", "Z"},
		{"shift+A base only stays A (as Pi)", "\x1b[65;2u", "A"},
		{"plain a (report-all mode) -> a", "\x1b[97u", "a"},
		{"shift+1 with layout alternate -> !", "\x1b[49:33;2u", "!"},
		{"shift+digit no alternate -> base digit", "\x1b[49;2u", "1"},
		{"ctrl+a -> not text", "\x1b[97;5u", ""},
		{"alt+a -> not text", "\x1b[97;3u", ""},
		{"enter as CSI-u -> not text", "\x1b[13u", ""},
		{"escape as CSI-u -> not text", "\x1b[27u", ""},
		{"plain byte (not CSI-u) -> not text", "a", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := DecodeKittyPrintable(tc.in)
			if tc.want == "" {
				if ok {
					t.Errorf("DecodeKittyPrintable(%q) = (%q, true), want ok=false", tc.in, got)
				}
				return
			}
			if !ok || got != tc.want {
				t.Errorf("DecodeKittyPrintable(%q) = (%q, %v), want (%q, true)", tc.in, got, ok, tc.want)
			}
		})
	}
}

func TestDecodePrintableKey_ModifyOtherKeysShift(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"shift+a -> A", "\x1b[27;2;65~", "A"},
		{"shift+z -> Z", "\x1b[27;2;90~", "Z"},
		{"ctrl+a -> not text", "\x1b[27;5;97~", ""},
		{"alt+a -> not text", "\x1b[27;3;97~", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := DecodePrintableKey(tc.in)
			if tc.want == "" {
				if ok {
					t.Fatalf("DecodePrintableKey(%q) = (%q, true), want ok=false", tc.in, got)
				}
				return
			}
			if !ok || got != tc.want {
				t.Fatalf("DecodePrintableKey(%q) = (%q, %v), want (%q, true)", tc.in, got, ok, tc.want)
			}
		})
	}
}

// TestEditor_InsertsCapitalFromKittyCSIu guards the reported bug: in Kitty
// keyboard mode Shift+<letter> arrives as a CSI-u sequence, which the editor's
// text path dropped (it only accepted bytes >= 0x20), so no capital letters
// could be typed. The shifted-alternate form matches Pi; the base-only form
// inserts the capital where Pi inserts the base letter (D185).
func TestEditor_InsertsCapitalFromKittyCSIu(t *testing.T) {
	for _, tc := range []struct{ name, seq string }{
		{"shifted alternate (as Pi)", "\x1b[105:73;2u"},
		{"D185: base only (Pi types i)", "\x1b[105;2u"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := NewEditor()
			e.HandleInput("h") // plain lowercase byte
			e.HandleInput(tc.seq)
			if got := e.Text(); got != "hI" {
				t.Fatalf("editor text = %q, want %q (Shift+i must insert capital I)", got, "hI")
			}
		})
	}
}

func TestEditor_InsertsCapitalFromModifyOtherKeys(t *testing.T) {
	e := NewEditor()
	e.HandleInput("h")
	e.HandleInput("\x1b[27;2;73~") // Shift+i reported by xterm modifyOtherKeys
	if got := e.Text(); got != "hI" {
		t.Fatalf("editor text = %q, want %q", got, "hI")
	}
}

// input.ts decodes both Kitty CSI-u and xterm modifyOtherKeys via decodePrintableKey (#12728, #12740),
// rejects DEL (0x7f) and C1 (0x80-0x9f), and deletes on Shift+Backspace / Shift+Delete.
func TestTextInputDecodesModifyOtherKeysAndShiftBackspace(t *testing.T) {
	ti := NewTextInput("")
	ti.HandleInput("x")
	ti.HandleInput("\x1b[27;2;89~") // Shift+Y (modifyOtherKeys)
	if got := ti.Text(); got != "xY" {
		t.Fatalf("text input = %q, want %q", got, "xY")
	}
	ti.HandleInput("\x1b[127;2u") // Shift+Backspace (Kitty CSI-u)
	if got := ti.Text(); got != "x" {
		t.Fatalf("after Shift+Backspace CSI-u = %q, want %q", got, "x")
	}
	ti.HandleInput("\x1b[27;2;127~") // Shift+Backspace (modifyOtherKeys)
	if got := ti.Text(); got != "" {
		t.Fatalf("after Shift+Backspace modifyOtherKeys = %q, want %q", got, "")
	}
	if _, ok := DecodePrintableKey("\x1b[127;2u"); ok {
		t.Fatal("DecodePrintableKey accepted DEL")
	}
	if _, ok := DecodePrintableKey("\x1b[133u"); ok {
		t.Fatal("DecodePrintableKey accepted C1 control 0x85")
	}
}

// TestBackspaceSequenceProtocolAndReleaseContract pins Backspace matching across raw,
// Kitty CSI-u (varying lock bits and press/repeat/release event types), and xterm
// modifyOtherKeys, while keeping key matching distinct from higher-level release
// filtering (ShouldDeliverKey / IsKeyRelease).
func TestBackspaceSequenceProtocolAndReleaseContract(t *testing.T) {
	t.Setenv("WT_SESSION", "")

	editor := NewEditor()
	filter := NewFilterableList("", []string{"alpha", "beta"})
	kb := GetTUIKeybindings()

	for _, raw := range []string{"\x7f", "\b"} {
		if !MatchesKeyID(raw, Key.Backspace) {
			t.Errorf("MatchesKeyID(%q, backspace) = false, want true", raw)
		}
		if !kb.Matches(raw, KBEditorDeleteCharBack) {
			t.Errorf("kb.Matches(%q, deleteCharBackward) = false, want true", raw)
		}
		if IsKeyRelease(raw) {
			t.Errorf("IsKeyRelease(%q) = true, want false", raw)
		}
		if !ShouldDeliverKey(editor, raw) || !ShouldDeliverKey(filter, raw) {
			t.Errorf("ShouldDeliverKey(%q) = false, want true", raw)
		}
		if _, ok := DecodePrintableKey(raw); ok {
			t.Errorf("DecodePrintableKey(%q) = true, want false", raw)
		}
	}
	if !MatchesKeyID("\x08", Key.Ctrl("h")) {
		t.Error(`MatchesKeyID("\x08", ctrl+h) = false, want true`)
	}
	if MatchesKeyID("\x7f", Key.Ctrl("h")) {
		t.Error(`MatchesKeyID("\x7f", ctrl+h) = true, want false`)
	}

	lockMasks := []int{0, 64, 128, 192} // none, CapsLock, NumLock, CapsLock+NumLock
	events := []struct {
		suffix    string
		isRelease bool
	}{
		{"", false},
		{":1", false},
		{":2", false},
		{":3", true},
	}

	for _, shifted := range []bool{false, true} {
		wantID := Key.Backspace
		otherID := "shift+backspace"
		baseMod := 0
		if shifted {
			wantID = "shift+backspace"
			otherID = Key.Backspace
			baseMod = modShift
		}
		for _, lock := range lockMasks {
			wireMod := 1 + baseMod + lock
			for _, ev := range events {
				seq := fmt.Sprintf("\x1b[127;%d%su", wireMod, ev.suffix)
				if !MatchesKeyID(seq, wantID) {
					t.Errorf("MatchesKeyID(%q, %q) = false, want true", seq, wantID)
				}
				if MatchesKeyID(seq, otherID) {
					t.Errorf("MatchesKeyID(%q, %q) = true, want false", seq, otherID)
				}
				if !kb.Matches(seq, KBEditorDeleteCharBack) {
					t.Errorf("kb.Matches(%q, deleteCharBackward) = false, want true", seq)
				}
				if got := IsKeyRelease(seq); got != ev.isRelease {
					t.Errorf("IsKeyRelease(%q) = %v, want %v", seq, got, ev.isRelease)
				}
				wantDeliver := !ev.isRelease
				if got := ShouldDeliverKey(editor, seq); got != wantDeliver {
					t.Errorf("ShouldDeliverKey(editor, %q) = %v, want %v", seq, got, wantDeliver)
				}
				if got := ShouldDeliverKey(filter, seq); got != wantDeliver {
					t.Errorf("ShouldDeliverKey(filter, %q) = %v, want %v", seq, got, wantDeliver)
				}
				if _, ok := DecodePrintableKey(seq); ok {
					t.Errorf("DecodePrintableKey(%q) = true, want false", seq)
				}
			}
		}
	}

	// Unmodified Kitty CSI-u shorthand (\x1b[127u).
	if !MatchesKeyID("\x1b[127u", Key.Backspace) || IsKeyRelease("\x1b[127u") || !ShouldDeliverKey(editor, "\x1b[127u") {
		t.Error(`"\x1b[127u" failed plain Kitty backspace contract`)
	}

	// xterm modifyOtherKeys: exact modifier match (mirrors upstream keys.ts matchesModifyOtherKeys,
	// which does not mask LOCK_MASK).
	for _, tc := range []struct {
		seq       string
		wantPlain bool
		wantShift bool
	}{
		{"\x1b[27;1;127~", true, false},
		{"\x1b[27;2;127~", false, true},
		{"\x1b[27;65;127~", false, false},
		{"\x1b[27;129;127~", false, false},
		{"\x1b[27;193;127~", false, false},
		{"\x1b[27;66;127~", false, false},
	} {
		if got := MatchesKeyID(tc.seq, Key.Backspace); got != tc.wantPlain {
			t.Errorf("MatchesKeyID(%q, backspace) = %v, want %v", tc.seq, got, tc.wantPlain)
		}
		if got := MatchesKeyID(tc.seq, "shift+backspace"); got != tc.wantShift {
			t.Errorf("MatchesKeyID(%q, shift+backspace) = %v, want %v", tc.seq, got, tc.wantShift)
		}
		if IsKeyRelease(tc.seq) {
			t.Errorf("IsKeyRelease(%q) = true, want false", tc.seq)
		}
		if _, ok := DecodePrintableKey(tc.seq); ok {
			t.Errorf("DecodePrintableKey(%q) = true, want false", tc.seq)
		}
	}
}

type backspacePrintableInput struct {
	seq  string
	want string
}

var testBackspacePrintables = []backspacePrintableInput{
	{"a", "a"},
	{"Z", "Z"},
	{"5", "5"},
	{" ", " "},
	{"é", "é"},
	{"e\u0301", "e\u0301"},
	{"👨‍👩‍👧‍👦", "👨‍👩‍👧‍👦"},
	{"\x1b[97u", "a"},
	{"\x1b[99;1:1u", "c"},
	{"\x1b[100;1:2u", "d"},
	{"\x1b[101;65u", "e"},
	{"\x1b[102;129:1u", "f"},
	{"\x1b[103;193:2u", "g"},
	{"\x1b[233u", "é"},
	{"\x1b[97:65;2u", "A"},
	{"\x1b[104:72;66:1u", "H"},
	{"\x1b[105:73;130:2u", "I"},
	{"\x1b[106:74;194u", "J"},
	{"\x1b[27;1;107~", "k"},
	{"\x1b[27;2;76~", "L"},
	{"\x1b[27;65;109~", "m"},
	{"\x1b[27;66;78~", "N"},
}

var testBackspaceSequences = []string{
	"\x7f",
	"\b",
	"\x1b[127u",
	"\x1b[127;1u",
	"\x1b[127;1:1u",
	"\x1b[127;1:2u",
	"\x1b[127;65u",
	"\x1b[127;65:1u",
	"\x1b[127;65:2u",
	"\x1b[127;129u",
	"\x1b[127;129:2u",
	"\x1b[127;193u",
	"\x1b[127;193:1u",
	"\x1b[127;2u",
	"\x1b[127;2:1u",
	"\x1b[127;2:2u",
	"\x1b[127;66u",
	"\x1b[127;66:2u",
	"\x1b[127;130:1u",
	"\x1b[127;194:2u",
	"\x1b[27;1;127~",
	"\x1b[27;2;127~",
}

var testBackspaceReleaseSequences = []string{
	"\x1b[127;1:3u",
	"\x1b[127;65:3u",
	"\x1b[127;129:3u",
	"\x1b[127;193:3u",
	"\x1b[127;2:3u",
	"\x1b[127;66:3u",
	"\x1b[97;1:3u",
	"\x1b[97:65;2:3u",
}

// runRepeatedBackspaceInterleavedProperty drives repeated Backspace sequences
// (raw, Kitty CSI-u with lock bits/press/repeat/shift, modifyOtherKeys)
// interleaved with printable/shifted/combining/ZWJ inputs and filtered CSI-u
// release events, checking deletion at empty and immediate next-key reflection.
func runRepeatedBackspaceInterleavedProperty(
	t *testing.T,
	seed uint64,
	newTarget func() (Component, func(string), func(t *testing.T, ctx, want string)),
) {
	t.Helper()
	t.Setenv("WT_SESSION", "")

	rng := rand.New(rand.NewPCG(seed, 1))
	for trial := range 48 {
		comp, handleInput, assertState := newTarget()
		dispatch := func(seq string) {
			if ShouldDeliverKey(comp, seq) {
				handleInput(seq)
			}
		}
		var want []string

		for range 3 {
			dispatch(testBackspaceSequences[rng.IntN(len(testBackspaceSequences))])
			dispatch(testBackspaceReleaseSequences[rng.IntN(len(testBackspaceReleaseSequences))])
		}
		assertState(t, fmt.Sprintf("trial %d empty", trial), "")

		for step := range 40 {
			switch rng.IntN(10) {
			case 0, 1, 2, 3, 4:
				p := testBackspacePrintables[rng.IntN(len(testBackspacePrintables))]
				dispatch(p.seq)
				want = append(want, p.want)
				if rng.IntN(2) == 0 {
					dispatch(testBackspaceReleaseSequences[rng.IntN(len(testBackspaceReleaseSequences))])
				}
			case 5, 6, 7, 8:
				burst := 1 + rng.IntN(5)
				for range burst {
					dispatch(testBackspaceSequences[rng.IntN(len(testBackspaceSequences))])
					if len(want) > 0 {
						want = want[:len(want)-1]
					}
					if rng.IntN(2) == 0 {
						dispatch(testBackspaceReleaseSequences[rng.IntN(len(testBackspaceReleaseSequences))])
					}
				}
				assertState(t, fmt.Sprintf("trial %d step %d post-bs", trial, step), strings.Join(want, ""))
				next := testBackspacePrintables[rng.IntN(len(testBackspacePrintables))]
				dispatch(next.seq)
				want = append(want, next.want)
			case 9:
				for range 1 + rng.IntN(3) {
					dispatch(testBackspaceReleaseSequences[rng.IntN(len(testBackspaceReleaseSequences))])
				}
			}
			assertState(t, fmt.Sprintf("trial %d step %d", trial, step), strings.Join(want, ""))
		}
	}
}

func TestEditor_RepeatedBackspaceInterleavedProperty(t *testing.T) {
	runRepeatedBackspaceInterleavedProperty(t, 66201, func() (Component, func(string), func(*testing.T, string, string)) {
		e := NewEditor()
		return e, e.HandleInput, func(t *testing.T, ctx, want string) {
			t.Helper()
			if got := e.Text(); got != want {
				t.Fatalf("%s: text = %q, want %q", ctx, got, want)
			}
		}
	})
}
