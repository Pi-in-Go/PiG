package terminals

import "testing"

func TestGhosttyMouseReports(t *testing.T) {
	vt := realVT(t, TerminalOptions{Cols: 80, Rows: 24})
	in := MouseInput{Action: "press", Button: "left", X: 17.5, Y: 20, Width: 640, Height: 384, CellWidth: 8, CellHeight: 16}
	report := func(want string) {
		t.Helper()
		if got := string(EncodeMouse(vt, in)); got != want {
			t.Fatalf("mouse %+v: got %q, want %q", in, got, want)
		}
	}
	report("")
	vt.Write([]byte("\x1b[?1000h"))
	report("\x1b[M #\"")
	vt.Write([]byte("\x1b[?1006h"))
	report("\x1b[<0;3;2M")
	in.Action = "release"
	report("\x1b[<0;3;2m")
	in.Action, in.Button = "press", "wheelDown"
	report("\x1b[<65;3;2M")
	in.Button, in.Ctrl = "right", true
	report("\x1b[<18;3;2M")
	in.Action, in.X, in.Ctrl = "motion", 25, false
	report("") // normal tracking doesn't report motion
	vt.Write([]byte("\x1b[?1002h"))
	in.X = 33
	report("\x1b[<34;5;2M")
	in.X++
	report("") // same cell
	in.Button, in.X = "", 41
	report("") // no button held
	vt.Write([]byte("\x1b[?1003h"))
	in.X = 49
	report("\x1b[<35;7;2M")
	in.CellWidth = 10
	report("\x1b[<35;5;2M")
	in.X--
	report("")
	vt.Write([]byte("\x1b[?1016h"))
	report("\x1b[<35;48;20M")
	in.X++
	report("\x1b[<35;49;20M")
	vt.Write([]byte("\x1b[?1003l"))
	in.Action, in.Button = "press", "left"
	report("") // stale client frame after the program stopped tracking
}

func TestGhosttyMouseRejectsInvalidEvents(t *testing.T) {
	vt := realVT(t, TerminalOptions{Cols: 80, Rows: 24})
	vt.Write([]byte("\x1b[?1003h\x1b[?1006h"))
	press := MouseInput{Action: "press", Button: "left", Width: 640, Height: 384, CellWidth: 8, CellHeight: 16}
	for _, change := range []func(*MouseInput){
		func(in *MouseInput) { in.CellWidth = 0.2 },
		func(in *MouseInput) { in.Height = 0 },
		func(in *MouseInput) { in.Width = 1e100 },
		func(in *MouseInput) { in.Y = -1e100 },
		func(in *MouseInput) { in.Action = "drag" },
		func(in *MouseInput) { in.Button = "unknown" },
		func(in *MouseInput) { in.Action, in.Button = "release", "wheelUp" },
	} {
		in := press
		change(&in)
		if got := EncodeMouse(vt, in); len(got) != 0 {
			t.Fatalf("invalid mouse %+v sent %q", in, got)
		}
	}
	if got := string(EncodeMouse(vt, press)); got != "\x1b[<0;1;1M" {
		t.Fatalf("first valid report: %q", got)
	}
}
