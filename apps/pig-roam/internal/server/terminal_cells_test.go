package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/terminals"
	"github.com/gorilla/websocket"
)

func TestTerminalCellStream(t *testing.T) {
	if !ptySupported {
		t.Skip("no PTY on this platform")
	}
	root := t.TempDir()
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", root)
	s, err := New(Config{Host: "127.0.0.1", CWD: root, HomeDir: root, IsolatedRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	defer s.terminals.closeAll()
	resp, raw := doJSONRequest(t, ts.Client(), http.MethodPost, ts.URL+"/api/terminals", map[string]int{"cols": 80, "rows": 12})
	var opened struct {
		WSURL string `json:"wsUrl"`
	}
	if resp.StatusCode != 201 || json.Unmarshal(raw, &opened) != nil {
		t.Fatalf("open: %d %s", resp.StatusCode, raw)
	}
	url := "ws" + strings.TrimPrefix(ts.URL, "http") + opened.WSURL + "&format=cells"
	ws, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {ts.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if err := ws.SetReadDeadline(time.Now().Add(15 * time.Second)); err != nil {
		t.Fatal(err)
	}
	read := func() cellFrame {
		t.Helper()
		var f cellFrame
		if err := ws.ReadJSON(&f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	send := func(msg cellInput) {
		t.Helper()
		if err := ws.WriteJSON(msg); err != nil {
			t.Fatal(err)
		}
	}
	first := read()
	if len(first.Changed) != 12 || first.Cols != 80 || first.Scrollbar.Length != 12 || first.AlternateScroll || first.MouseTracking {
		t.Fatalf("initial frame: %d rows at %d cols, scrollbar %+v, alternate scroll %t, mouse %t", len(first.Changed), first.Cols, first.Scrollbar, first.AlternateScroll, first.MouseTracking)
	}
	send(cellInput{Type: "hold", Hold: true})
	send(cellInput{Type: "resize", Cols: 50, Rows: 10})
	send(cellInput{Type: "theme", Scheme: "light"})
	send(cellInput{Type: "hold", Hold: false})
	for {
		f := read()
		if f.Cols != 50 {
			continue
		}
		if f.Dirty != "full" || len(f.Changed) != 10 || f.Scrollbar.Length != 10 || f.Background == first.Background || f.Foreground == first.Foreground {
			t.Fatalf("released frame: %s, %d rows, scrollbar %+v, colors %06x/%06x", f.Dirty, len(f.Changed), f.Scrollbar, f.Foreground, f.Background)
		}
		break
	}

	send(cellInput{Type: "paste", Text: `printf '\033]2;build log\007\033[?1049h\033[?1007h\033[?1000h\033[2J\033[H\033[1mhello\n'`})
	send(cellInput{Type: "key", Key: *terminals.TmuxKey("Enter")})
	for {
		f := read()
		for _, row := range f.Changed {
			if f.Cols == 50 && f.Rows == 10 && row.Y == 0 && len(row.Cells) == 50 && row.Cells[0].Text == "h" && row.Cells[4].Text == "o" && row.Cells[0].Flags&terminals.CellBold != 0 {
				if f.Title != "build log" {
					t.Fatalf("active program title: %q", f.Title)
				}
				if !f.MouseTracking || !f.AlternateScroll {
					t.Fatalf("active program: alternate scroll %t, mouse %t", f.AlternateScroll, f.MouseTracking)
				}
				return
			}
		}
	}
}

func TestTerminalCellEdits(t *testing.T) {
	vt := (terminals.WazeroGhostty{}).NewTerminal(terminals.TerminalOptions{Cols: 20, Rows: 2})
	defer vt.Free()
	vt.Write([]byte("\x1b[?2004h"))
	msg := cellInput{Type: "text", Deleted: 2, Text: "café界"}
	if got := string(msg.encodeEdit(vt)); got != "\x7f\x7fcafé界" {
		t.Fatalf("typed correction in bracketed paste mode: %q", got)
	}
	for _, n := range []int{-1, 4097} {
		msg.Deleted = n
		if got := msg.encodeEdit(vt); len(got) != 0 {
			t.Fatalf("invalid correction (%d) partially applied: %q", n, got)
		}
	}
	vt.Write([]byte("\x1b[>9u"))
	bs, ok := vt.EncodeKey(*terminals.TmuxKey("BSpace"))
	if !ok {
		t.Fatal("no backspace encoding")
	}
	msg.Deleted = 2
	if got, want := string(msg.encodeEdit(vt)), strings.Repeat(string(bs), 2)+msg.Text; got != want {
		t.Fatalf("Kitty correction: got %q, want %q", got, want)
	}
	msg = cellInput{Type: "key", Deleted: 1, Key: *terminals.TmuxKey("C-c")}
	if got, want := string(msg.encodeEdit(vt)), string(bs)+"\x1b[99;5u"; got != want {
		t.Fatalf("modified correction: got %q, want %q", got, want)
	}
}

func TestTerminalCellSchemeReports(t *testing.T) {
	vt := (terminals.WazeroGhostty{}).NewTerminal(terminals.TerminalOptions{Cols: 20, Rows: 2})
	defer vt.Free()
	if got := cellSchemeReport(vt, "light"); len(got) != 0 {
		t.Fatalf("unsolicited color notification: %q", got)
	}
	vt.Write([]byte("\x1b[?2031h"))
	for scheme, want := range map[string]string{"light": "\x1b[?997;2n", "dark": "\x1b[?997;1n"} {
		if got := string(cellSchemeReport(vt, scheme)); got != want {
			t.Fatalf("%s report: got %q, want %q", scheme, got, want)
		}
	}
}
