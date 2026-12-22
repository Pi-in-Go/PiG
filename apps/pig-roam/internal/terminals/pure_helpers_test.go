package terminals

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Mirrors test/messages.test.ts.
func TestMessagesCatalog(t *testing.T) {
	if PluginName != "pi.terminals" {
		t.Fatalf("PluginName = %q", PluginName)
	}
	if got := PluginID("store"); got != "pi.terminals.store" {
		t.Fatalf("PluginID(store) = %q", got)
	}
	for k, v := range EnglishMessages {
		if strings.TrimSpace(v) == "" {
			t.Fatalf("EnglishMessages[%q] is empty", k)
		}
		if got, ok := FormatMessage(k); !ok || got != v {
			t.Fatalf("FormatMessage(%q) = (%q, %v)", k, got, ok)
		}
	}
	for k := range MessageFormatters {
		got, ok := FormatMessage(k, "arg1", 2)
		if !ok || strings.TrimSpace(got) == "" {
			t.Fatalf("FormatMessage(%q) = (%q, %v)", k, got, ok)
		}
	}
	if got, _ := FormatMessage("cardTerminals", 1); got != "Used a terminal" {
		t.Fatalf("cardTerminals(1) = %q", got)
	}
	if got, _ := FormatMessage("cardTerminals", 3); got != "Used terminals 3 times" {
		t.Fatalf("cardTerminals(3) = %q", got)
	}
}

// Mirrors test/terminal-route.test.ts.
func TestTerminalRoute(t *testing.T) {
	term := TerminalId("t-1")
	formatted := TerminalRouteFormat(&term)
	if !reflect.DeepEqual(formatted, []string{"t-1"}) {
		t.Fatalf("format = %v", formatted)
	}
	parsed := TerminalRouteParse([]string{"t-1"})
	if !parsed.Valid || parsed.Terminal == nil || *parsed.Terminal != term {
		t.Fatalf("parse([t-1]) = %+v", parsed)
	}

	empty := TerminalRouteParse(nil)
	if !empty.Valid || empty.Terminal != nil {
		t.Fatalf("parse([]) = %+v", empty)
	}
	if f := TerminalRouteFormat(nil); len(f) != 0 {
		t.Fatalf("format(nil) = %v", f)
	}

	for _, bad := range [][]string{{"a b"}, {""}, {"t-1", "more"}} {
		if p := TerminalRouteParse(bad); p.Valid {
			t.Fatalf("expected invalid for %v, got %+v", bad, p)
		}
	}
}

// Mirrors test/plain-text.test.ts.
func TestPlainText(t *testing.T) {
	if got := PlainText("\x1b[1;31mred\x1b[0m \x1b]0;title\x07ok\x1b]8;;x\x1b\\\x1b(Bdone"); got != "red okdone" {
		t.Fatalf("got %q", got)
	}
	if got := PlainText("\u009b31mc1\u009d0;t\u009c!"); got != "c1!" {
		t.Fatalf("C1 got %q", got)
	}
	if got := PlainText("10%\r50%\r100%\n"); got != "100%\n" {
		t.Fatalf("CR got %q", got)
	}
	if got := PlainText("abc\bX\n"); got != "abX\n" {
		t.Fatalf("BS got %q", got)
	}
	if got := PlainText("long line\rshort\x1b[K\n"); got != "short\n" {
		t.Fatalf("EL got %q", got)
	}
	if got := PlainText("a   \n$ "); got != "a\n$ " {
		t.Fatalf("trim got %q", got)
	}
}

// Mirrors test/output-ring.test.ts.
func TestOutputRing(t *testing.T) {
	ring := NewOutputRing(8)
	ring.Append([]byte("abcdef"))
	out, _ := ring.Since(2)
	if string(out) != "cdef" {
		t.Fatalf("since(2) = %q", string(out))
	}
	ring.Append([]byte("ghij"))
	if ring.Start() != 2 || ring.End() != 10 {
		t.Fatalf("start=%d end=%d", ring.Start(), ring.End())
	}
	kept, skipped := ring.Since(0)
	if string(kept) != "cdefghij" || skipped != 2 {
		t.Fatalf("kept=%q skipped=%d", string(kept), skipped)
	}

	ring2 := NewOutputRing(4)
	ring2.Append([]byte("abcdefg"))
	kept2, skipped2 := ring2.Since(0)
	if string(kept2) != "defg" || skipped2 != 3 || ring2.End() != 7 {
		t.Fatalf("large chunk: kept=%q skipped=%d end=%d", string(kept2), skipped2, ring2.End())
	}

	ring3 := NewOutputRing(8)
	ring3.Append([]byte("abc"))
	ring3.SkipTo(10)
	ring3.Append([]byte("xy"))
	kept3, skipped3 := ring3.Since(0)
	if string(kept3) != "xy" || skipped3 != 10 || ring3.End() != 12 {
		t.Fatalf("skipTo: kept=%q skipped=%d end=%d", string(kept3), skipped3, ring3.End())
	}
}

// Mirrors test/typed-change.test.ts.
func TestTypedChangeAndStickyKey(t *testing.T) {
	if got := CalcTypedChange("ls", "ls -la"); got != (TypedChange{Deleted: 0, Inserted: " -la"}) {
		t.Fatalf("insert = %+v", got)
	}
	if got := CalcTypedChange("teh", "the "); got != (TypedChange{Deleted: 2, Inserted: "he "}) {
		t.Fatalf("correct = %+v", got)
	}
	if got := CalcTypedChange("echo", "ec"); got != (TypedChange{Deleted: 2, Inserted: ""}) {
		t.Fatalf("delete = %+v", got)
	}
	if got := CalcTypedChange("a😀", "a"); got != (TypedChange{Deleted: 1, Inserted: ""}) {
		t.Fatalf("codepoint = %+v", got)
	}
	if got := CalcTypedChange("", "ls\n"); got != (TypedChange{Deleted: 0, Inserted: "ls\r"}) {
		t.Fatalf("newline = %+v", got)
	}
	if got := CalcTypedChange("", "a\r\nb"); got != (TypedChange{Deleted: 0, Inserted: "a\rb"}) {
		t.Fatalf("crlf = %+v", got)
	}

	if got := StickyKey("c", StickyModifiers{Ctrl: true}); got == nil || *got != (KeyInput{Code: "KeyC", Key: "c", Ctrl: true}) {
		t.Fatalf("StickyKey(c) = %+v", got)
	}
	if got := StickyKey("7", StickyModifiers{Alt: true}); got == nil || *got != (KeyInput{Code: "Digit7", Key: "7", Alt: true}) {
		t.Fatalf("StickyKey(7) = %+v", got)
	}
	if got := StickyKey("[", StickyModifiers{Ctrl: true}); got == nil || *got != (KeyInput{Code: "", Key: "[", Ctrl: true}) {
		t.Fatalf("StickyKey([) = %+v", got)
	}
	if got := StickyKey("c", StickyModifiers{}); got != nil {
		t.Fatalf("expected nil without modifier, got %+v", got)
	}
	if got := StickyKey("ls", StickyModifiers{Ctrl: true}); got != nil {
		t.Fatalf("expected nil for multi-char, got %+v", got)
	}
}

// Mirrors test/call-line.test.ts.
func TestCallLineAndUsedTerminal(t *testing.T) {
	line := func(tool string, val map[string]any) string {
		return CallLine(CallLines[tool], CardArgs{Kind: "object", Value: val})
	}
	got := []string{
		line(OpenTool, map[string]any{"name": "dev", "command": "npm run dev", "match": "ready"}),
		line(OpenTool, map[string]any{}),
		line(SendTool, map[string]any{"window": 1, "keys": []string{"C-c"}}),
		line(SendTool, map[string]any{"window": "dev", "keys": []string{"ls -la", "Enter", ""}}),
		line(ReadTool, map[string]any{"window": 2, "match": "tick 6"}),
		line(CaptureTool, map[string]any{"window": 2, "scrollback": 10}),
		line(ListTool, map[string]any{}),
		line(CloseTool, map[string]any{"window": 3}),
	}
	want := []string{
		"open dev: npm run dev until /ready/",
		"open",
		"send 1: C-c",
		`send dev: "ls -la" Enter ""`,
		"read 2 until /tick 6/",
		"capture 2",
		"list",
		"close 3",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}

	if cut := CallLine(CallLines[SendTool], CardArgs{Kind: "cut", Text: `{"window":1,"keys":["q"]}`}); cut != "send 1: q" {
		t.Fatalf("cut whole = %q", cut)
	}
	if cut := CallLine(CallLines[SendTool], CardArgs{Kind: "cut", Text: `{"window":1,"keys":["very lo`}); cut != "send ?: " {
		t.Fatalf("cut partial = %q", cut)
	}

	u := ParseUsedTerminal(map[string]any{"terminal": "t1", "window": 2})
	if u == nil || u.Terminal != "t1" || u.Window != 2 {
		t.Fatalf("ParseUsedTerminal = %+v", u)
	}
	for _, bad := range []any{
		nil,
		map[string]any{"terminal": "t 1", "window": 2},
		map[string]any{"terminal": "t1"},
		[]any{"t1", 2},
	} {
		if p := ParseUsedTerminal(bad); p != nil {
			t.Fatalf("expected nil for %v, got %+v", bad, p)
		}
	}
}

// Mirrors test/tool-text.test.ts.
func TestToolText(t *testing.T) {
	term := TerminalId("t1")
	baseRead := ToolRead{Window: 1, Terminal: term, Running: true}

	r1 := baseRead
	r1.Output = "$ ls\nREADME.md"
	r1.Waited = WaitedQuiet
	if got := ReadText(r1); got != "window 1 · at the prompt\n$ ls\nREADME.md" {
		t.Fatalf("r1 = %q", got)
	}

	fgNpm := "npm"
	r2 := baseRead
	r2.Foreground = &fgNpm
	r2.Output = "tick 82"
	r2.Skipped = 1200
	r2.Waited = WaitedTimeout
	want2 := "window 1 · running npm\n… 1200 characters left out before this\ntick 82\n(the wait timed out; still running npm)"
	if got := ReadText(r2); got != want2 {
		t.Fatalf("r2 = %q", got)
	}

	fgVim := "vim"
	r3 := baseRead
	r3.Foreground = &fgVim
	r3.Screen = true
	r3.Output = "~\n~"
	if got := ReadText(r3); got != "window 1 · running vim · full-screen program, its screen:\n~\n~" {
		t.Fatalf("r3 = %q", got)
	}

	code2 := 2
	r4 := baseRead
	r4.Running = false
	r4.ExitCode = &code2
	r4.Waited = WaitedExit
	if got := ReadText(r4); got != "window 1 · ended with exit code 2" {
		t.Fatalf("r4 = %q", got)
	}

	if got := CaptureText(ToolWindow{Window: 2, Terminal: term, Running: false}, "done"); got != "window 2 · ended\ndone" {
		t.Fatalf("capture = %q", got)
	}
	if got := ListText(nil); got != "No terminals." {
		t.Fatalf("empty list = %q", got)
	}
	loc := harness.Location{Machine: "m1", Folder: "/home/anna/webshop"}
	gotList := ListText([]ListedWindow{
		{Window: 1, Terminal: term, Name: "dev", Location: loc, Opener: "agent", Running: true, Foreground: &fgNpm},
		{Window: 2, Terminal: term, Name: "", Location: loc, Opener: "person", Running: true},
	})
	wantList := "1: dev · /home/anna/webshop · opened by an agent · running npm\n2: /home/anna/webshop · opened by a person · at the prompt"
	if gotList != wantList {
		t.Fatalf("list = %q", gotList)
	}
	if got := CloseText(3); got != "Closed window 3." {
		t.Fatalf("close = %q", got)
	}
}

// Mirrors test/tool-wait.test.ts.
func TestToolWait(t *testing.T) {
	quiet := WaitDefault{Until: "quiet", TimeoutS: 10}
	none := WaitDefault{Until: "none", TimeoutS: 10}

	w1, err := BuildToolWait(WaitArgs{}, quiet)
	if err != nil || w1 == nil || w1.Until != "quiet" || w1.TimeoutMs != 10_000 {
		t.Fatalf("w1 = %+v err=%v", w1, err)
	}
	w2, err := BuildToolWait(WaitArgs{}, none)
	if err != nil || w2 != nil {
		t.Fatalf("w2 = %+v err=%v", w2, err)
	}
	t25 := 2.5
	w3, err := BuildToolWait(WaitArgs{Timeout: &t25}, WaitDefault{Until: "quiet", TimeoutS: 5})
	if err != nil || w3 == nil || w3.Until != "quiet" || w3.TimeoutMs != 2500 {
		t.Fatalf("w3 = %+v err=%v", w3, err)
	}

	exitStr := "exit"
	if w, err := BuildToolWait(WaitArgs{Wait: &exitStr}, quiet); err != nil || w.Until != "exit" || w.TimeoutMs != 10_000 {
		t.Fatalf("wait exit = %+v err=%v", w, err)
	}
	quietStr := "quiet"
	t1 := 1.0
	if w, err := BuildToolWait(WaitArgs{Wait: &quietStr, Timeout: &t1}, none); err != nil || w.Until != "quiet" || w.TimeoutMs != 1000 {
		t.Fatalf("wait quiet = %+v err=%v", w, err)
	}
	noneStr := "none"
	if w, err := BuildToolWait(WaitArgs{Wait: &noneStr}, quiet); err != nil || w != nil {
		t.Fatalf("wait none = %+v err=%v", w, err)
	}

	m1 := "tick 6"
	t30 := 30.0
	wm1, err := BuildToolWait(WaitArgs{Wait: &exitStr, Match: &m1, Timeout: &t30}, none)
	if err != nil || wm1.Until != "match" || wm1.Pattern != "tick 6" || wm1.IgnoreCase || wm1.TimeoutMs != 30_000 {
		t.Fatalf("wm1 = %+v err=%v", wm1, err)
	}
	m2 := "ready"
	ic := true
	wm2, err := BuildToolWait(WaitArgs{Match: &m2, IgnoreCase: &ic}, none)
	if err != nil || wm2.Until != "match" || wm2.Pattern != "ready" || !wm2.IgnoreCase || wm2.TimeoutMs != 10_000 {
		t.Fatalf("wm2 = %+v err=%v", wm2, err)
	}
	m3 := "(?i)listening on"
	wm3, err := BuildToolWait(WaitArgs{Match: &m3}, quiet)
	if err != nil || wm3.Until != "match" || wm3.Pattern != "listening on" || !wm3.IgnoreCase || wm3.TimeoutMs != 10_000 {
		t.Fatalf("wm3 = %+v err=%v", wm3, err)
	}

	for _, bad := range []string{"tick (6", "(?s)a.b", "(?i)"} {
		b := bad
		_, err := BuildToolWait(WaitArgs{Match: &b}, quiet)
		if _, ok := data.IsChordErrorCode(err, data.CodeInvalid); !ok {
			t.Fatalf("expected invalid error for %q, got %v", bad, err)
		}
	}
}

// Mirrors test/unseen.test.ts.
func TestUnseen(t *testing.T) {
	const now = 1000.0
	later := now + GraceMs
	loc := harness.Location{Machine: "m", Folder: "/tmp"}
	mkRow := func(term string, ended ...int64) TerminalRow {
		run := TerminalRun{Kind: "running"}
		if len(ended) > 0 {
			code := 0
			run = TerminalRun{Kind: "ended", At: base.EpochMs(ended[0]), ExitCode: &code}
		}
		return TerminalRow{
			Terminal: TerminalId(term),
			Number:   1,
			Location: loc,
			Opener:   things.PersonCaller("p"),
			OpenedAt: 1,
			Run:      run,
		}
	}
	mkScreen := func(term string, outputAt int64) TerminalScreen {
		return TerminalScreen{
			Terminal:  TerminalId(term),
			Cols:      80,
			Rows:      24,
			Reachable: true,
			OutputAt:  base.EpochMs(outputAt),
		}
	}
	idPtr := func(s string) *TerminalId {
		v := TerminalId(s)
		return &v
	}

	// 1. Sees every terminal at its first sight.
	looked := make(map[TerminalId]Looked)
	rows := []TerminalRow{mkRow("a"), mkRow("b"), mkRow("c", 50)}
	screens := []TerminalScreen{mkScreen("a", 10), mkScreen("b", 20)}
	NoteLooked(looked, rows, screens, idPtr("a"), now)
	if got := UnseenOf(rows, screens, idPtr("a"), looked, later); len(got) != 0 {
		t.Fatalf("first sight unseen = %v", got)
	}

	// 2. Marks hidden terminal that printed or ended since; never shown one.
	looked = make(map[TerminalId]Looked)
	rows = []TerminalRow{mkRow("a"), mkRow("b"), mkRow("c")}
	NoteLooked(looked, rows, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 20), mkScreen("c", 30)}, idPtr("a"), now)
	laterRows := []TerminalRow{mkRow("a"), mkRow("b"), mkRow("c", 40)}
	laterScreens := []TerminalScreen{mkScreen("a", 99), mkScreen("b", 21)}
	got := UnseenOf(laterRows, laterScreens, idPtr("a"), looked, later)
	if len(got) != 2 || !got["b"] || !got["c"] {
		t.Fatalf("expected b,c unseen, got %v", got)
	}

	// 3. Sees a terminal once shown.
	looked = make(map[TerminalId]Looked)
	rows = []TerminalRow{mkRow("a"), mkRow("b")}
	NoteLooked(looked, rows, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 20)}, idPtr("a"), now)
	NoteLooked(looked, rows, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 25)}, idPtr("b"), now)
	if g := UnseenOf(rows, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 25)}, idPtr("a"), looked, later); len(g) != 0 {
		t.Fatalf("expected empty after showing b, got %v", g)
	}
	if g := UnseenOf(rows, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 26)}, idPtr("a"), looked, later); !g["b"] || len(g) != 1 {
		t.Fatalf("expected b unseen after 26, got %v", g)
	}

	// 4. Waits for running terminal's screen before counting it seen.
	looked = make(map[TerminalId]Looked)
	NoteLooked(looked, rows, []TerminalScreen{mkScreen("a", 10)}, idPtr("a"), now)
	screens = []TerminalScreen{mkScreen("a", 10), mkScreen("b", 500)}
	if g := UnseenOf(rows, screens, idPtr("a"), looked, later); len(g) != 0 {
		t.Fatalf("expected empty before first sight, got %v", g)
	}
	NoteLooked(looked, rows, screens, idPtr("a"), now)
	if g := UnseenOf(rows, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 501)}, idPtr("a"), looked, later); !g["b"] {
		t.Fatalf("expected b unseen at 501, got %v", g)
	}

	// 5. Grace after switching away.
	looked = make(map[TerminalId]Looked)
	NoteLooked(looked, rows, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 20)}, idPtr("a"), now)
	late := []TerminalScreen{mkScreen("a", 11), mkScreen("b", 20)}
	if g := UnseenOf(rows, late, idPtr("b"), looked, now+500); len(g) != 0 {
		t.Fatalf("expected grace, got %v", g)
	}
	NoteLooked(looked, rows, late, idPtr("b"), now+500)
	after := []TerminalScreen{mkScreen("a", 12), mkScreen("b", 20)}
	if g := UnseenOf(rows, after, idPtr("b"), looked, later); !g["a"] {
		t.Fatalf("expected a unseen after grace, got %v", g)
	}

	// 6. Forgets terminal no longer listed.
	looked = make(map[TerminalId]Looked)
	NoteLooked(looked, []TerminalRow{mkRow("a"), mkRow("b")}, []TerminalScreen{mkScreen("a", 10), mkScreen("b", 20)}, idPtr("a"), now)
	NoteLooked(looked, []TerminalRow{mkRow("a")}, []TerminalScreen{mkScreen("a", 10)}, idPtr("a"), now)
	if len(looked) != 1 || looked["a"].At != 10 {
		t.Fatalf("expected only a, got %v", looked)
	}
}

type testScheduler struct {
	nextID int
	cbs    []func()
}

func (s *testScheduler) Request(fn func()) int {
	s.nextID++
	s.cbs = append(s.cbs, fn)
	return s.nextID
}

func (s *testScheduler) Cancel(_ int) {}

func (s *testScheduler) runAll() {
	cbs := s.cbs
	s.cbs = nil
	for _, fn := range cbs {
		fn()
	}
}

type testPumpTarget struct {
	ready   bool
	applied []string
	parsed  []int
}

func (p *testPumpTarget) Ready() bool { return p.ready }
func (p *testPumpTarget) Apply(d Delivered) {
	p.applied = append(p.applied, d.Kind)
}
func (p *testPumpTarget) Parsed(n int) {
	p.parsed = append(p.parsed, n)
}

// Mirrors test/output-pump.test.ts.
func TestOutputPump(t *testing.T) {
	now := time.Unix(1000, 0)
	clock := func() time.Time { return now }

	// 1. In order at next frame.
	sched := &testScheduler{}
	target := &testPumpTarget{ready: true}
	pump := NewOutputPump(target, sched, clock)
	pump.Push(Delivered{Kind: "snapshot", Cols: 80, Rows: 24, Bytes: make([]byte, 10)})
	pump.Push(Delivered{Kind: "bytes", Bytes: make([]byte, 5)})
	pump.Push(Delivered{Kind: "size", Cols: 100, Rows: 30})
	pump.Push(Delivered{Kind: "bytes", Bytes: make([]byte, 1)})
	if len(target.applied) != 0 {
		t.Fatalf("applied before frame: %v", target.applied)
	}
	sched.runAll()
	if !reflect.DeepEqual(target.applied, []string{"snapshot", "bytes", "size", "bytes"}) {
		t.Fatalf("applied = %v", target.applied)
	}
	if !reflect.DeepEqual(target.parsed, []int{16}) {
		t.Fatalf("parsed = %v", target.parsed)
	}

	// 2. Slices large output.
	sched = &testScheduler{}
	target = &testPumpTarget{ready: true}
	pump = NewOutputPump(target, sched, clock)
	pump.Push(Delivered{Kind: "bytes", Bytes: make([]byte, 64*1024*3+1)})
	for len(sched.cbs) > 0 {
		sched.runAll()
	}
	if !reflect.DeepEqual(target.applied, []string{"bytes", "bytes", "bytes", "bytes"}) {
		t.Fatalf("slices = %v", target.applied)
	}

	// 3. Waits for Ready, then parses once Resumed.
	sched = &testScheduler{}
	target = &testPumpTarget{ready: false}
	pump = NewOutputPump(target, sched, clock)
	pump.Push(Delivered{Kind: "bytes", Bytes: make([]byte, 3)})
	sched.runAll()
	if len(target.applied) != 0 {
		t.Fatalf("applied before ready: %v", target.applied)
	}
	target.ready = true
	pump.Resume()
	sched.runAll()
	if !reflect.DeepEqual(target.applied, []string{"bytes"}) {
		t.Fatalf("after resume = %v", target.applied)
	}

	// 4. Drops queued items and returns dropped byte count.
	sched = &testScheduler{}
	target = &testPumpTarget{ready: true}
	pump = NewOutputPump(target, sched, clock)
	pump.Push(Delivered{Kind: "bytes", Bytes: make([]byte, 3)})
	pump.Push(Delivered{Kind: "size", Cols: 10, Rows: 3})
	pump.Push(Delivered{Kind: "snapshot", Cols: 10, Rows: 3, Bytes: make([]byte, 4)})
	if dropped := pump.Drop(); dropped != 7 {
		t.Fatalf("dropped = %d", dropped)
	}
	sched.runAll()
	if len(target.applied) != 0 {
		t.Fatalf("applied after drop: %v", target.applied)
	}
}

func TestLocationWords(t *testing.T) {
	home := base.FolderPath("/home/anna")
	deep := base.FolderPath("/home/anna/src/apps/p4")
	w := FormatLocationWords(&TerminalPlace{Machine: "m1", Folder: &deep}, &home, []MachineEntry{{Machine: "m1", Name: "This device"}})
	if w == nil || w.Text != "This device · ~/…/apps/p4" || w.Full != "This device · ~/src/apps/p4" {
		t.Fatalf("deep = %+v", w)
	}
	wHome := FormatLocationWords(&TerminalPlace{Machine: "m1"}, &home, []MachineEntry{})
	if wHome == nil || wHome.Text != "a machine no longer here · ~" {
		t.Fatalf("home = %+v", wHome)
	}
}

func TestKeptTagAndSocketProtocol(t *testing.T) {
	tag := TagOf(map[string]any{
		"owner":    map[string]any{"kind": "session", "session": "s1"},
		"terminal": "t1",
		"number":   1,
		"name":     "dev",
		"folder":   "/tmp/work",
	})
	if tag == nil || tag.Owner.Session != "s1" || tag.Terminal != "t1" || tag.Number != 1 {
		t.Fatalf("valid tag = %+v", tag)
	}
	for _, bad := range []any{
		nil,
		map[string]any{"owner": map[string]any{"kind": "other", "session": "s1"}, "terminal": "t1", "number": 1, "name": ""},
		map[string]any{"owner": map[string]any{"kind": "session", "session": "s1"}, "terminal": "bad id", "number": 1, "name": ""},
		map[string]any{"owner": map[string]any{"kind": "session", "session": "s1"}, "terminal": "t1", "number": 0, "name": ""},
		map[string]any{"owner": map[string]any{"kind": "session", "session": "s1"}, "terminal": "t1", "number": 1, "name": "", "extra": true},
	} {
		if got := TagOf(bad); got != nil {
			t.Fatalf("expected nil for bad tag %v, got %+v", bad, got)
		}
	}

	if _, err := ParseViewerMessage([]byte(`{"type":"ack","bytes":128}`)); err != nil {
		t.Fatalf("valid ack err = %v", err)
	}
	if _, err := ParseViewerMessage([]byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatalf("valid resize err = %v", err)
	}
	if _, err := ParseViewerMessage([]byte(`{"type":"theme","foreground":1,"background":2,"scheme":"dark"}`)); err != nil {
		t.Fatalf("valid theme err = %v", err)
	}
	for _, bad := range []string{
		`{nope`,
		`{"type":"resize","cols":0,"rows":5}`,
		`{"type":"ack","bytes":-1}`,
		`{"type":"theme","foreground":1,"background":2,"scheme":"blue"}`,
		`{"type":"ack","bytes":1,"extra":2}`,
	} {
		if _, err := ParseViewerMessage([]byte(bad)); err == nil {
			t.Fatalf("expected error for %s", bad)
		}
	}
}

func TestTmuxKeys(t *testing.T) {
	if k := TmuxKey("C-c"); k == nil || !k.Ctrl || k.Code != "KeyC" || k.Key != "c" {
		t.Fatalf("C-c = %+v", k)
	}
	if k := TmuxKey("C-["); k == nil || k.Ctrl || k.Code != "Escape" {
		t.Fatalf("C-[ = %+v", k)
	}
	if k := TmuxKey("S-Up"); k == nil || !k.Shift || k.Code != "ArrowUp" {
		t.Fatalf("S-Up = %+v", k)
	}
	if k := TmuxKey("^D"); k == nil || !k.Ctrl || k.Code != "KeyD" {
		t.Fatalf("^D = %+v", k)
	}
	if k := TmuxKey("a"); k != nil {
		t.Fatalf("plain a = %+v", k)
	}
	vt := PureGoGhostty{}.NewTerminal(TerminalOptions{Cols: 80, Rows: 24})
	defer vt.Free()
	if b, ok := vt.EncodeKey(*TmuxKey("C-c")); !ok || len(b) != 1 || b[0] != 0x03 {
		t.Fatalf("EncodeKey(C-c) = %v %v", b, ok)
	}
	if _, ok := vt.EncodeKey(*TmuxKey("C-\u0001")); ok {
		t.Fatal("expected C-\\x01 to fail EncodeKey")
	}
}
