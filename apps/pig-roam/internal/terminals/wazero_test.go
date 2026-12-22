package terminals

import (
	"bytes"
	"strings"
	"testing"
)

func realVT(t *testing.T, opts TerminalOptions) VtTerminal {
	t.Helper()
	v, err := newWasmVT(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if v.err != nil {
			t.Error(v.err)
		}
		v.Free()
	})
	return v
}

func TestFallbackViewportAndControlLimits(t *testing.T) {
	vt := PureGoGhostty{}.NewTerminal(TerminalOptions{Cols: 8, Rows: 2, Scrollback: 10})
	defer vt.Free()
	vt.Write([]byte("a\r\nb\r\nc"))
	vt.Frame(true)
	assertTop := func(want string) {
		t.Helper()
		f := vt.Frame(false)
		if len(f.Changed) != 2 || f.Changed[0].Cells[0].Text != want {
			t.Fatalf("expected full viewport at %q: %+v", want, f)
		}
	}
	vt.Scroll(-1)
	assertTop("a")
	vt.ScrollBottom()
	assertTop("b")
	vt.Write([]byte("\x1b[?1049hX"))
	assertTop("X")
	vt.Write([]byte("\x1b[?1049l"))
	assertTop("b")
	vt.Write([]byte("\x1b]2;title\x07\x1b]2;" + strings.Repeat("x", 65536)))
	vt.Write([]byte("\x07\x1b[" + strings.Repeat("0", 5000) + "mOK"))
	if vt.Title() != "title" || !strings.Contains(vt.Text(), "OK") {
		t.Fatalf("overflow recovery: %q, %q", vt.Title(), vt.Text())
	}
}

func TestGhosttyDifferential(t *testing.T) {
	opts := TerminalOptions{Cols: 16, Rows: 3, Scrollback: 32}
	ref := PureGoGhostty{}.NewTerminal(opts)
	defer ref.Free()
	vt := realVT(t, opts)
	for _, seq := range []string{"abc\r\ndef", "\x1b[?1049h\x1b[Halt", "\x1b[?1049l", "\x1b]2;build\x07\x1b[?2004h\x1b[?1000h", "\r\n3\r\n4\r\n5"} {
		ref.Write([]byte(seq))
		vt.Write([]byte(seq))
		if strings.TrimSpace(ref.Text()) != strings.TrimSpace(vt.Text()) || ref.AlternateScreen() != vt.AlternateScreen() || ref.Title() != vt.Title() || ref.MouseTracking() != vt.MouseTracking() || ref.Mode(2004, false) != vt.Mode(2004, false) {
			t.Fatalf("after %q: pure %q vs guest %q, title %q alt %t mouse %t paste %t", seq, ref.Text(), vt.Text(), vt.Title(), vt.AlternateScreen(), vt.MouseTracking(), vt.Mode(2004, false))
		}
	}
	if got := string(vt.EncodePaste("abc")); got != "\x1b[200~abc\x1b[201~" {
		t.Fatalf("paste %q", got)
	}
	for _, name := range []string{"C-c", "Up", "Enter", "Tab"} {
		k := *TmuxKey(name)
		want, _ := ref.EncodeKey(k)
		got, ok := vt.EncodeKey(k)
		if !ok || !bytes.Equal(got, want) {
			t.Errorf("%s: %q vs %q", name, got, want)
		}
	}
	bar := vt.Scrollbar()
	if bar.Total != 5 || bar.Offset != 2 || bar.Length != 3 {
		t.Fatalf("scrollback %+v", bar)
	}
	vt.Scroll(-2)
	if vt.Frame(true).Changed[0].Cells[0].Text != "a" {
		t.Fatal("top of history lost")
	}
	vt.ScrollBottom()
	if vt.Scrollbar() != bar {
		t.Fatal("did not return to bottom")
	}
	copyVT := realVT(t, opts)
	copyVT.Write(vt.Snapshot())
	if copyVT.Text() != vt.Text() || !copyVT.Mode(2004, false) {
		t.Fatalf("snapshot: %q vs %q", copyVT.Text(), vt.Text())
	}
}

func TestGhosttyClustersAndReflow(t *testing.T) {
	vt := realVT(t, TerminalOptions{Cols: 12, Rows: 4, Scrollback: 16})
	cluster := "e" + strings.Repeat("\u0301", 70)
	for _, b := range []byte("\x1b[1;4;38;2;18;52;86m界" + cluster) {
		vt.Write([]byte{b})
	}
	f := vt.Frame(true)
	row := f.Changed[0].Cells
	// The pinned guest retains 64 combining marks. This 129-byte cluster
	// still requires a second read beyond the ABI's initial 128-byte buffer.
	if row[0].Text != "界" || row[0].Width != 2 || row[1].Width != 0 || row[2].Text != "e"+strings.Repeat("\u0301", 64) || row[0].Fg != 0x123456 || row[0].Flags != CellBold|CellUnderline {
		t.Fatalf("cells: %+v", row[:3])
	}
	if next := vt.Frame(false); len(next.Changed) != 0 {
		t.Fatal("clean frame repainted")
	}
	vt.Write([]byte("\x1b[0m\r\nabcdefghij"))
	vt.Resize(6, 4)
	if !strings.Contains(vt.Text(), "abcdefghij") || vt.Cols() != 6 || !vt.Frame(true).Changed[1].Wrapped {
		t.Fatalf("wrap: %q", vt.Text())
	}
	vt.Resize(12, 4)
	if !strings.Contains(vt.Text(), "abcdefghij") || vt.Frame(true).Changed[1].Wrapped {
		t.Fatalf("unwrap: %q", vt.Text())
	}
}

func TestGhosttyGuestExitIsTerminal(t *testing.T) {
	v, err := newWasmVT(TerminalOptions{Cols: 20, Rows: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Free()
	v.Write([]byte("ready"))
	if err := v.guest.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	v.Write([]byte("lost"))
	if v.Err() == nil {
		t.Fatal("guest exit hidden from stream owner")
	}
	if _, ok := v.EncodeKey(*TmuxKey("Enter")); ok {
		t.Fatal("accepted input after guest exit")
	}
}

func TestGhosttyRepliesAndKitty(t *testing.T) {
	var replies bytes.Buffer
	vt := realVT(t, TerminalOptions{Cols: 20, Rows: 2, OnReply: func(b []byte) { replies.Write(b) }, ColorScheme: func() string { return "dark" }, Colors: &Colors{Foreground: 0xf6f6f6, Palette: []int{0, 0xec656b}}})
	vt.Write([]byte("\x1b[31mR\x1b]4;1;?\x07\x1b]10;?\x07\x1b[?996n\x1b[6n"))
	if got := replies.String(); got != "\x1b]4;1;rgb:ecec/6565/6b6b\x07\x1b]10;rgb:f6f6/f6f6/f6f6\x07\x1b[?997;1n\x1b[1;2R" {
		t.Fatalf("replies: %q", got)
	}
	if vt.Frame(true).Changed[0].Cells[0].Fg != 0xec656b {
		t.Fatal("palette not applied")
	}
	vt.Write([]byte("\x1b[>1u"))
	if b, ok := vt.EncodeKey(*TmuxKey("C-c")); !ok || string(b) != "\x1b[99;5u" {
		t.Fatalf("Kitty Ctrl-C: %q", b)
	}
	vt.Write([]byte("\x1b[<u"))
	if b, _ := vt.EncodeKey(*TmuxKey("C-c")); string(b) != "\x03" {
		t.Fatalf("legacy Ctrl-C: %q", b)
	}
}
