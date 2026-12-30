//go:build linux || darwin

package codingagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
	"github.com/Pi-in-Go/PiG/tui"
)

const (
	extensionTerminalChildEnv = "PIG_TEST_EXTENSION_TERMINAL_CHILD"
	// extensionTerminalShellEnv makes the child stand for the user's shell: it runs PiG as its foreground job and reports the terminal PiG left behind.
	extensionTerminalShellEnv = "PIG_TEST_EXTENSION_TERMINAL_SHELL"
)

// An extension that stopped the TUI takes over the real terminal: the host's one reader and decoder hand it what is typed, raw mode is entered and left for it,
// and the host takes the terminal back with the modes it left on undone. The interactive mode runs in a child whose stdin and stdout are a pseudo-terminal and
// which holds the master itself.
// The interrupt modes are an owner that hangs with its terminal stopped: the tty is cooked, and Ctrl+C ends PiG as it ends Pi. There and in the panic mode PiG
// ends while the extension goes on calling, and leaves the shell a cooked terminal on the main screen.
func TestExtensionTerminalHandoffOnPTY(t *testing.T) {
	for _, tuiMode := range []string{"regular", "fullscreen", "crash", "crash-alternate", "interrupt-tui-stop", "interrupt-terminal-stop", "interrupt-tui-stop-fullscreen", "panic-tui-stop-fullscreen", "panic-write", "interrupt-tui-stop-print", "interrupt-tui-stop-late", "interrupt-tui-stop-owner-write", "interrupt-tui-stop-starting", "panic-tui-stop-print-outlives", "reload-kept"} {
		t.Run(tuiMode, func(t *testing.T) { runExtensionTerminalChild(t, tuiMode) })
	}
}

func runExtensionTerminalChild(t *testing.T, tuiMode string) {
	t.Helper()
	master, slave := openTestPTY(t)
	statusReader, statusWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = statusReader.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), testbudget.Wait(t))
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestExtensionTerminalHandoffOnPTYChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), extensionTerminalChildEnv+"="+tuiMode, "TERM=xterm-256color", "PI_OFFLINE=1", "PI_TUI_ESC_TIMEOUT=5000", "TMPDIR="+t.TempDir())
	ends := strings.HasPrefix(tuiMode, "interrupt-") || strings.HasPrefix(tuiMode, "panic-")
	if ends {
		cmd.Env = append(cmd.Env, extensionTerminalShellEnv+"=1")
	}
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, &stderr
	cmd.ExtraFiles = []*os.File{master, statusWriter}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = statusWriter.Close()
	// A PiG that ends cannot read its own last bytes: the test reads all of them.
	output, drained := &ptyOutput{}, make(chan struct{})
	if ends {
		go func() {
			defer close(drained)
			output.read(master)
		}()
	}
	// The child reads the master until it has reported; what it writes while exiting is drained here.
	var report []byte
	buf := make([]byte, 4096)
	for !bytes.ContainsRune(report, 0) {
		n, err := statusReader.Read(buf)
		report = append(report, buf[:n]...)
		if err != nil {
			break
		}
	}
	if !ends {
		go func() { _, _ = io.Copy(io.Discard, master) }()
	}
	waitErr := cmd.Wait()
	if ends {
		_ = slave.Close()
		select {
		case <-drained:
		case <-ctx.Done():
			t.Fatal("the terminal did not close")
		}
		status := 130
		if strings.HasPrefix(tuiMode, "panic-") {
			status = 1
		}
		want := fmt.Sprintf("exit=%d echo=true icanon=true\x00", status)
		// The failed write is the crash of its mode: no other one stands in for it.
		if tuiMode == "panic-write" && !strings.Contains(stderr.String(), "bad file descriptor") {
			t.Errorf("the crash is not the failed write's: %s", stderr.String())
		}
		if waitErr != nil || string(report) != want {
			t.Fatalf("shell: %v, reported %q, want %q\n%s", waitErr, report, want, stderr.String())
		}
		all := output.since(0)
		// The owner's write in progress lands before the first restore, which turns off what it turned on.
		if strings.HasSuffix(tuiMode, "-owner-write") && (!strings.Contains(all, "\x1b[?1003h") || strings.LastIndex(all, "\x1b[?1003h") > strings.LastIndex(all, "\x1b[?1003l")) {
			t.Errorf("the owner's write in progress was not undone: %q", all[max(0, len(all)-600):])
		}
		// What an extension that outlived the termination prints after the restore reaches only its log.
		if strings.HasSuffix(tuiMode, "-outlives") && (strings.Contains(all, "LATE-STDOUT") || strings.Contains(stderr.String(), "LATE-STDERR")) {
			t.Errorf("printed after the restore: terminal %q, stderr %q", all[max(0, len(all)-600):], stderr.String())
		}
		if main, alternate, lowest, shown := terminalStacks(all); main != 1 || alternate != 0 || lowest != 1 || shown {
			t.Errorf("after PiG ended: keyboard stacks main %d, alternate %d, lowest %d, alternate screen shown %v: %q", main, alternate, lowest, shown, terminalStackSequences.FindAllString(all, -1))
		}
		if strings.LastIndex(all, "\x1b[?25l") > strings.LastIndex(all, "\x1b[?25h") {
			t.Errorf("after PiG ended the cursor is hidden: %q", all[max(0, len(all)-600):])
		}
		return
	}
	if status := strings.TrimSuffix(string(report), "\x00"); waitErr != nil || status != "ok" {
		t.Fatalf("child: %v\n%s\n%s", waitErr, status, stderr.String())
	}
}

// ptyOutput collects what the child writes to its terminal.
type ptyOutput struct {
	mu   sync.Mutex
	data []byte
}

func (p *ptyOutput) read(master *os.File) {
	buf := make([]byte, 4096)
	for {
		n, err := master.Read(buf)
		p.mu.Lock()
		p.data = append(p.data, buf[:n]...)
		p.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (p *ptyOutput) since(mark int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.data[mark:])
}

func (p *ptyOutput) mark() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.data)
}

var terminalStackSequences = regexp.MustCompile(`\x1b\[(?:\?([\d;]+)([hl])|([<>])(\d*)[\d;]*u)`)

// terminalStacks replays output as a terminal with a Kitty keyboard stack per screen does, the main one holding one level of the shell before pig ran. lowest
// is the smallest depth the main stack reached: 0 means the shell's level was popped.
func terminalStacks(output string) (main, alternate, lowest int, alternateShown bool) {
	depth, lowest, screen := [2]int{1, 0}, 1, 0
	for _, match := range terminalStackSequences.FindAllStringSubmatch(output, -1) {
		switch match[3] {
		case "":
			for mode := range strings.SplitSeq(match[1], ";") {
				if mode == "47" || mode == "1047" || mode == "1049" {
					screen = map[string]int{"h": 1, "l": 0}[match[2]]
				}
			}
		case ">":
			depth[screen]++
		case "<":
			popped, _ := strconv.Atoi(match[4])
			depth[screen] = max(0, depth[screen]-max(1, popped))
			lowest = min(lowest, depth[0])
		}
	}
	return depth[0], depth[1], lowest, screen == 1
}

// runExtensionTerminalShell is the shell PiG ran from: it outlives PiG, so the terminal is still its controlling terminal when it looks at it.
func runExtensionTerminalShell(t *testing.T, master, status *os.File) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestExtensionTerminalHandoffOnPTYChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), extensionTerminalShellEnv+"=")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{master, status}
	cmd.SysProcAttr = &syscall.SysProcAttr{Foreground: true, Ctty: 0}
	_ = cmd.Run()
	state, err := unix.IoctlGetTermios(0, termiosRead)
	if err != nil || cmd.ProcessState == nil {
		t.Fatalf("after PiG: %v", err)
	}
	_, _ = fmt.Fprintf(status, "exit=%d echo=%v icanon=%v\x00", cmd.ProcessState.ExitCode(), state.Lflag&unix.ECHO != 0, state.Lflag&unix.ICANON != 0)
}

type ownerInput struct {
	data  string
	kitty bool
}

// parkingGate holds the first write through the terminal's stop gate until release.
type parkingGate struct {
	tui.StopGate
	once            sync.Once
	parked, release chan struct{}
}

func (g *parkingGate) WriteOutsideStop(write func()) {
	g.once.Do(func() {
		close(g.parked)
		<-g.release
	})
	g.StopGate.WriteOutsideStop(write)
}

func TestExtensionTerminalHandoffOnPTYChild(t *testing.T) {
	tuiMode := os.Getenv(extensionTerminalChildEnv)
	if tuiMode == "" {
		t.Skip("runs only as the pty child of TestExtensionTerminalHandoffOnPTY")
	}
	master, status := os.NewFile(3, "master"), os.NewFile(4, "status")
	if os.Getenv(extensionTerminalShellEnv) != "" {
		runExtensionTerminalShell(t, master, status)
		return
	}
	t.Setenv("PIG_HOME", t.TempDir())
	failure := "ok"
	t.Cleanup(func() {
		if t.Failed() && failure == "ok" {
			failure = "the child failed"
		}
		_, _ = status.WriteString(failure + "\x00")
	})
	fail := func(format string, args ...any) {
		t.Helper()
		t.Logf(format, args...)
		failure = strings.TrimSpace(strings.ReplaceAll(fmt.Sprintf(format, args...), "\x00", ""))
		t.FailNow()
	}
	interrupt, interrupting := strings.CutPrefix(tuiMode, "interrupt-")
	panicked, panicking := strings.CutPrefix(tuiMode, "panic-")
	output := &ptyOutput{}
	if !interrupting && !panicking {
		go output.read(master)
	}

	crash, crashAlternate := tuiMode == "crash", tuiMode == "crash-alternate"
	exitRecord := ending
	// ending names how PiG's process is ended in this mode, "" in the modes that go on.
	ending := ""
	switch {
	case interrupting:
		ending = interrupt
	case panicking:
		ending = panicked
	}
	if crash || crashAlternate || interrupting || panicking {
		tuiMode = "regular"
		if strings.HasSuffix(ending, "-fullscreen") {
			tuiMode = "fullscreen"
		}
	}
	m := NewInteractiveMode(nil, InteractiveModeOptions{CWD: t.TempDir(), AgentDir: t.TempDir(), NoThemes: true, TuiMode: tuiMode})
	t.Cleanup(func() { _ = m.Stop() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	termiosBefore, err := unix.IoctlGetTermios(0, termiosRead)
	if err != nil {
		fail("termios: %v", err)
	}
	termiosBefore.Lflag &^= unix.PENDIN
	if err := m.Init(ctx); err == nil || m.rawRestore == nil || m.inputReader == nil {
		fail("Init without a session: %v, raw %v", err, m.rawRestore != nil)
	}
	var seenMu sync.Mutex
	var seen []string
	m.addTerminalInputListenerEntry(terminalInputListener{handler: func(data string) extension.TerminalInputResult {
		seenMu.Lock()
		seen = append(seen, data)
		seenMu.Unlock()
		return extension.TerminalInputResult{}
	}})
	hostSaw := func() []string {
		seenMu.Lock()
		defer seenMu.Unlock()
		return slices.Clone(seen)
	}
	done, left := make(chan struct{}), make(chan error, 1)
	go func() { left <- m.inputLoopUntil(ctx, os.Stdin, done) }()
	defer func() {
		close(done)
		m.postUITask(func() {})
		<-left
	}()

	onLoop := func(work func()) {
		t.Helper()
		if err := m.runOnMainAndWait(ctx, func() error { work(); return nil }); err != nil {
			fail("owner loop: %v", err)
		}
	}
	typeKeys := func(data string) {
		t.Helper()
		if _, err := master.WriteString(data); err != nil {
			fail("type %q: %v", data, err)
		}
	}
	// read waits for the reader to take what was typed, for input that produces nothing yet.
	read := func() { time.Sleep(200 * time.Millisecond) }
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(testbudget.Wait(t) / 4); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				fail("%s: not seen; host listener %q, output tail %q", what, hostSaw(), output.since(max(0, output.mark()-600)))
			}
		}
	}
	wrote := func(mark int, sequence string) {
		t.Helper()
		eventually("output "+strconv.Quote(sequence), func() bool { return strings.Contains(output.since(mark), sequence) })
	}
	// mark is the position after everything written to the terminal so far: the reading goroutine may lag behind the writes.
	marks := 0
	mark := func() int {
		t.Helper()
		marks++
		tag := fmt.Sprintf("<mark %d>", marks)
		if _, err := os.Stdout.WriteString(tag); err != nil {
			fail("mark: %v", err)
		}
		wrote(0, tag)
		all := output.since(0)
		return strings.Index(all, tag) + len(tag)
	}
	cooked := func() bool {
		state, err := unix.IoctlGetTermios(0, termiosRead)
		if err != nil {
			fail("termios: %v", err)
		}
		return state.Lflag&unix.ICANON != 0
	}

	u := &ExtUIContext{m: m}
	inputs := make(chan ownerInput, 64)
	sizes := make(chan [2]int, 8)
	var resume func(context.Context, func() []string) (int, int, error)
	suspend := func() {
		t.Helper()
		var err error
		if resume, err = u.SuspendExtensionTerminal(ctx, true); err != nil {
			fail("suspend: %v", err)
		}
		if !cooked() {
			fail("tui.stop left the terminal raw")
		}
	}
	start := func() {
		t.Helper()
		columns, rows, err := u.StartExtensionTerminal(ctx, func(data string, kitty bool) <-chan struct{} {
			inputs <- ownerInput{data, kitty}
			return nil
		}, func(columns, rows int) { sizes <- [2]int{columns, rows} })
		if err != nil || columns == 0 || rows == 0 || cooked() {
			fail("terminal.start: %v, %dx%d, cooked %v", err, columns, rows, cooked())
		}
	}
	stop := func() {
		t.Helper()
		if err := u.StopExtensionTerminal(ctx); err != nil || !cooked() {
			fail("terminal.stop: %v, cooked %v", err, cooked())
		}
	}
	giveBack := func(typeAhead ...string) {
		t.Helper()
		if columns, rows, err := resume(ctx, func() []string { return typeAhead }); err != nil || columns == 0 || rows == 0 || cooked() {
			fail("tui.start: %v, %dx%d, cooked %v", err, columns, rows, cooked())
		}
	}
	received := func(want string) ownerInput {
		t.Helper()
		select {
		case got := <-inputs:
			if got.data != want {
				fail("owner received %q, want %q", got.data, want)
			}
			return got
		case <-time.After(testbudget.Wait(t) / 4):
			fail("owner received nothing, want %q", want)
			return ownerInput{}
		}
	}
	sawHost := func(want string) {
		t.Helper()
		eventually("host input "+strconv.Quote(want), func() bool { return slices.Contains(hostSaw(), want) })
	}
	// checkStacks requires the shell's level, pig's own level on the screen its renderer draws on, and nothing else.
	wantMain, wantAlternate := 2, 0
	if tuiMode == "fullscreen" {
		wantMain, wantAlternate = 1, 1
	}
	checkStacks := func(when string) {
		t.Helper()
		mark()
		if main, alternate, lowest, shown := terminalStacks(output.since(0)); main != wantMain || alternate != wantAlternate || lowest != 1 || shown != (wantAlternate == 1) {
			fail("%s: keyboard stacks main %d, alternate %d, lowest %d, alternate shown %v: %q", when, main, alternate, lowest, shown, terminalStackSequences.FindAllString(output.since(0), -1))
		}
	}

	// tui.start() does not wait for a key kept for a listener's verdict: an Enter on /reload needs the event loop of the extension that gave the terminal back,
	// which that call blocks. The extension opens as pi-extensible-workflows' /agents does, as an overlay that stops the TUI in a
	// microtask, here without taking the focus, so the editor keeps it.
	if tuiMode == "reload-kept" {
		marks := t.TempDir() + string(filepath.Separator)
		entry := filepath.Join(t.TempDir(), "takeover.mjs")
		source := `import { writeFileSync } from "node:fs";
export default function (pi) {
  const mark = (name) => writeFileSync(` + strconv.Quote(marks) + ` + name, "");
  pi.on("session_shutdown", () => mark("shutdown"));
  pi.on("session_start", (event) => { if (event.reason === "reload") mark("restarted"); });
  pi.registerCommand("takeover", { handler: async (_args, ctx) => {
    await ctx.ui.custom((tui, _theme, _keybindings, done) => {
      queueMicrotask(() => {
        tui.stop();
        tui.terminal.start((data) => {
          if (data !== "q") return;
          tui.terminal.stop();
          tui.start();
          mark("started");
          done();
        }, () => {});
      });
      return { render: () => [], invalidate() {} };
    }, { overlay: true, overlayOptions: { nonCapturing: true } });
  } });
}`
		if err := os.WriteFile(entry, []byte(source), 0o600); err != nil {
			fail("write the extension: %v", err)
		}
		host := subprocess.NewHost(t.TempDir())
		host.SetMode(string(extension.ModeTUI))
		bridge := subprocess.NewUIBridge(func() {})
		bridge.SetUIContext(u)
		bridge.SetNotifyFunc(u.Notify)
		host.SetUIBridge(bridge)
		t.Cleanup(func() { host.Shutdown("test done") })
		loaded, err := host.Load(ctx, subprocess.ExtConfig{Name: "takeover", Source: entry, Enabled: true})
		if err != nil {
			fail("load the extension: %v", err)
		}
		runner := inproc.NewRunner([]extension.Extension{*loaded}, t.TempDir())
		bridge.SetUIPromptScope(runner)
		verdict := make(chan struct{})
		m.addTerminalInputListenerEntry(terminalInputListener{remote: func(_ context.Context, data string) extension.TerminalInputResult {
			if data == "\r" {
				<-verdict
			}
			return extension.TerminalInputResult{}
		}})
		onLoop(func() {
			m.newRunner, m.opts.SubprocessUIBridge = runner, bridge
			m.editor.SetText("/reload")
		})
		typeKeys("\r")
		sawHost("\r")
		command := make(chan error, 1)
		go func() { command <- loaded.Commands["takeover"].Handler(ctx, "") }()
		// stuck ends the child at once: the cleanups would wait for the stuck owner loop.
		stuck := func(format string, args ...any) {
			_, _ = fmt.Fprintf(status, format+"\x00", args...)
			os.Exit(3)
		}
		// onLoopSoon is onLoop for a check that must fail, not hang, when the owner loop is stuck.
		onLoopSoon := func(work func()) {
			bounded, cancelBounded := context.WithTimeout(ctx, testbudget.Wait(t)/8)
			defer cancelBounded()
			if err := m.runOnMainAndWait(bounded, func() error { work(); return nil }); err != nil {
				stuck("the owner loop is stuck: %v", err)
			}
		}
		eventually("the extension's terminal", func() bool {
			started := false
			onLoopSoon(func() { started = m.extensionTerminal.resize != nil })
			return started
		})
		close(verdict)
		eventually("the key kept for the give-back", func() bool {
			kept := 0
			onLoopSoon(func() { kept = len(m.extensionTerminal.keys) })
			return kept == 1
		})
		typeKeys("q")
		for _, name := range []string{"started", "shutdown", "restarted"} {
			for deadline := time.Now().Add(testbudget.Wait(t) / 4); ; time.Sleep(10 * time.Millisecond) {
				if _, err := os.Stat(marks + name); err == nil {
					break
				}
				if time.Now().After(deadline) {
					stuck("the give-back and the reload did not finish: no %s", name)
				}
			}
		}
		select {
		case err := <-command:
			if err != nil {
				fail("takeover: %v", err)
			}
		case <-time.After(testbudget.Wait(t) / 4):
			fail("the command did not return")
		}
		var chat string
		onLoopSoon(func() { chat = strings.Join(m.chatContainer.Render(200), "\n") })
		if !strings.Contains(chat, "Reloaded") || strings.Contains(chat, "Reload failed") {
			fail("the reload did not finish cleanly: %q", chat)
		}
		return
	}

	// print has a real extension process write to the terminal itself, past tui.terminal, which puts it on the alternate screen with a hidden cursor.
	var print func()
	afterRestore := filepath.Join(t.TempDir(), "restored")
	if strings.Contains(ending, "-print") {
		late := ""
		if strings.HasSuffix(ending, "-outlives") {
			// The extension prints again once the test has seen that the restore is behind it.
			late = `const wait = setInterval(() => {
      if (!process.getBuiltinModule("node:fs").existsSync(` + strconv.Quote(afterRestore) + `)) return;
      clearInterval(wait);
      process.stdout.write("LATE-STDOUT\x1b[?1049h", () => setTimeout(() => process.stderr.write("LATE-STDERR\n"), 100));
    }, 20);`
		}
		entry := filepath.Join(t.TempDir(), "print.mjs")
		source := `export default function (pi) {
  pi.registerTool({ name: "print", label: "print", description: "print", parameters: { type: "object", properties: {} }, execute: async () => {
    await new Promise((resolve) => process.stdout.write("\x1b[?1049h\x1b[?25l", resolve));
    ` + late + `
    return { content: [] };
  } });
}`
		if err := os.WriteFile(entry, []byte(source), 0o600); err != nil {
			fail("write the extension: %v", err)
		}
		host := subprocess.NewHost(t.TempDir())
		host.SetMode(string(extension.ModeTUI))
		t.Cleanup(func() { host.Shutdown("test done") })
		loaded, err := host.Load(ctx, subprocess.ExtConfig{Name: "print", Source: entry, Enabled: true})
		if err != nil {
			fail("load the extension: %v", err)
		}
		print = func() {
			if _, err := loaded.Tools["print"].Definition.Execute(ctx, "print", json.RawMessage(`{}`), nil); err != nil {
				fail("print: %v", err)
			}
			// The host copies what the process printed on a goroutine of its own.
			time.Sleep(200 * time.Millisecond)
		}
	}

	if interrupting || panicking {
		// What the extension does while PiG ends its process: its connection closes, which gives the terminal back, and its late calls arrive.
		m.opts.TerminateExtensionProcesses = func() {
			ended, cancelEnded := context.WithTimeout(ctx, testbudget.Wait(t)/4)
			defer cancelEnded()
			// A release that lands after the restore would have the last word, so none starts the terminal from here on.
			if columns, _, err := resume(ctx, nil); err != nil || columns != 0 {
				_, _ = fmt.Fprintf(status, "the terminal was given back and started while PiG ended: %d columns, %v\x00", columns, err)
			}
			// An interrupt has restored the terminal by now, after any start that was in progress: resume(ctx, nil) has waited for that one.
			if interrupting && !cooked() {
				_, _ = status.WriteString("a start in progress landed after the first restore\x00")
			}
			_, _, _ = u.StartExtensionTerminal(ended, func(string, bool) <-chan struct{} { return nil }, func(int, int) {})
			_ = u.StopExtensionTerminal(ended)
			u.WriteHandedOffTerminal("\x1b[?1049h\x1b[?25l")
			_ = u.RestoreExtensionTerminal(ended, "\x1b[?25l", "")
			// A write outside the takeover, such as a sibling's: an interrupt has restored the terminal by now, a panic restores it after this.
			if interrupting {
				u.WriteExtensionTerminal("\x1b[?1049h")
			}
			u.SetShowHardwareCursor(false)
			// The loop has served the posts above.
			time.Sleep(200 * time.Millisecond)
			_ = m.runOnMainAndWait(ended, func() error { return nil })
			if print != nil {
				print()
			}
			// What outlived the exit's wait lands after its first restore: a copy of output stuck on the terminal, and a start of the terminal.
			if strings.HasSuffix(ending, "-late") {
				_, _ = os.Stdout.WriteString("\x1b[?1049h\x1b[?25l")
				if _, err := tui.EnterRawMode(); err != nil {
					_, _ = status.WriteString("raw mode: " + err.Error() + "\x00")
				}
			}
		}
		suspend()
		if print != nil {
			print()
		}
		if ending == "write" {
			// A write of the owner fails for another reason than a gone terminal: its handler ends the process on the writing goroutine, inside the write.
			m.opts.TerminateExtensionProcesses = nil
			t.Cleanup(m.exitOnDeadTerminalWrite())
			readOnly, err := os.Open(os.DevNull)
			if err != nil {
				fail("open: %v", err)
			}
			os.Stdout = readOnly
			go func() {
				time.Sleep(testbudget.Wait(t) / 4)
				_, _ = status.WriteString("PiG hangs in the write\x00")
				os.Exit(3)
			}()
			u.WriteHandedOffTerminal("x")
			fail("PiG survived the failed write")
		}
		if strings.HasPrefix(ending, "terminal-stop") {
			start()
			stop()
		}
		if strings.HasSuffix(ending, "-owner-write") {
			// The write is inside WriteHandedOffTerminal, past its check for an exit and short of the terminal, when the signal arrives.
			parked := &parkingGate{StopGate: *m.terminalGate.Load(), parked: make(chan struct{}), release: make(chan struct{})}
			var gate tui.StopGate = parked
			m.terminalGate.Store(&gate)
			go u.WriteHandedOffTerminal("\x1b[?1003h")
			<-parked.parked
			go func() {
				time.Sleep(time.Second)
				close(parked.release)
			}()
		}
		if strings.HasSuffix(ending, "-starting") {
			// tui.start() is on the owner loop, before it enters raw mode, when the signal arrives.
			starting := make(chan struct{})
			go func() {
				_, _, _ = resume(ctx, func() []string {
					close(starting)
					time.Sleep(time.Second)
					return nil
				})
			}()
			<-starting
		}
		if strings.HasSuffix(ending, "-outlives") {
			// The exit is held after its restore until the extension, which outlived the termination, has printed again.
			exitRecord.claim()
			go func() {
				defer exitRecord.flush()
				deadline := time.Now().Add(testbudget.Wait(t) / 4)
				until := func(what string, ok func() bool) bool {
					for !ok() {
						if time.Now().After(deadline) {
							_, _ = status.WriteString(what + "\x00")
							return false
						}
						time.Sleep(10 * time.Millisecond)
					}
					return true
				}
				// A crash is recorded after the restore (uncaughtOffLoop).
				if !until("no crash record", func() bool { _, err := os.Stat(CrashLogPath(m.opts.AgentDir)); return err == nil }) {
					return
				}
				if err := os.WriteFile(afterRestore, nil, 0o600); err != nil {
					_, _ = status.WriteString(err.Error() + "\x00")
					return
				}
				if until("the late output reached no log", func() bool {
					logs, _ := filepath.Glob(filepath.Join(os.TempDir(), "pig-ext-print-*.log"))
					return slices.ContainsFunc(logs, func(log string) bool {
						data, _ := os.ReadFile(log)
						return strings.Contains(string(data), "LATE-STDERR")
					})
				}) {
					time.Sleep(200 * time.Millisecond)
				}
			}()
		}
		if panicking {
			m.uncaughtOffLoop("boom", nil)
		}
		typeKeys("\x03")
		time.Sleep(testbudget.Wait(t) / 4)
		fail("PiG survived Ctrl+C with the owner's terminal stopped")
	}

	// A crash while an extension holds the terminal skips the take-back: the exit restore undoes the owner's modes.
	if crash {
		suspend()
		start()
		u.WriteHandedOffTerminal("\x1b[?1049h\x1b[?1003h")
		stop()
		from := mark()
		tui.RestoreTerminalOnExit()
		wrote(from, "\x1b[?1003l")
		wrote(from, "\x1b[?1049l")
		// The owner's terminal was stopped, so no restore of a raw mode sealed it: nothing of the owner or the renderer follows all the same.
		from = mark()
		u.WriteHandedOffTerminal("LATE-WRITE\x1b[?25l")
		u.SetShowHardwareCursor(false)
		read()
		onLoop(func() {})
		mark()
		if late := output.since(from); strings.Contains(late, "LATE-WRITE") || strings.Contains(late, "\x1b[?25l") {
			fail("written after the exit restore: %q", late)
		}
		return
	}

	// A crash while the owner's terminal is started on the alternate screen pops the host's Kitty flags there, not the shell's on the main screen.
	if crashAlternate {
		suspend()
		u.WriteHandedOffTerminal("\x1b[?1049h")
		start()
		u.WriteHandedOffTerminal("\x1b[>1u")
		tui.RestoreTerminalOnExit()
		mark()
		if main, alternate, lowest, shown := terminalStacks(output.since(0)); main != 1 || alternate != 0 || lowest != 1 || shown || !cooked() {
			fail("after the exit restore: keyboard stacks main %d, alternate %d, lowest %d, alternate shown %v, cooked %v", main, alternate, lowest, shown, cooked())
		}
		return
	}

	// A frontend draws the screen: there is no terminal to give.
	var refused error
	onLoop(func() { m.surface = &tui.TuiSurface{} })
	_, refused = u.SuspendExtensionTerminal(ctx, true)
	onLoop(func() { m.surface = nil })
	if refused == nil || cooked() {
		fail("suspend with a frontend: %v", refused)
	}
	typeKeys("p")
	sawHost("p")

	// A continue leaves the terminal cooked while the owner has not started it.
	continued := func(when string) {
		t.Helper()
		from := mark()
		onLoop(m.rearmTerminal)
		read()
		if !cooked() || strings.Contains(output.since(from), "\x1b[?2004h") {
			fail("%s: a continue armed the terminal: cooked %v, %q", when, cooked(), output.since(from))
		}
	}

	// What an extension wrote before the TUI stops is out first. What another writes afterwards, while the bridge has not stored the owner yet, is dropped.
	stopping := mark()
	m.remoteEditorEvents.mu.Lock()
	m.remoteEditorEvents.draining = true // only the stop runs the queue
	m.remoteEditorEvents.mu.Unlock()
	u.WriteExtensionTerminal("BEFORE-STOP")
	suspend()
	wrote(stopping, "BEFORE-STOP")
	u.WriteExtensionTerminal("AFTER-STOP")
	read()
	onLoop(func() {})
	read()
	if strings.Contains(output.since(stopping), "AFTER-STOP") {
		fail("an extension without the terminal wrote to it: %q", output.since(stopping))
	}

	// Type-ahead between tui.stop() and terminal.start() is the owner's.
	continued("before terminal.start")
	typeKeys("ab")
	read()
	start()
	received("a")
	received("b")

	// A sequence split across each switch arrives whole, and start and stop repeat.
	typeKeys("\x1b")
	read()
	stop()
	start()
	typeKeys("[A")
	received("\x1b[A")
	typeKeys("\x1b")
	read()
	giveBack()
	typeKeys("[B")
	sawHost("\x1b[B")
	typeKeys("\x1b")
	read()
	suspend()
	start()
	typeKeys("[C")
	received("\x1b[C")

	// Pastes arrive re-wrapped in one piece, ctrl+c is input, and the protocol state the decoder negotiated travels with each sequence.
	typeKeys("\x1b[200~one\ntwo\x1b[201~")
	received("\x1b[200~one\ntwo\x1b[201~")
	typeKeys("\x03")
	received("\x03")
	// The terminal's answer reaches the owner with no key behind it.
	typeKeys("\x1b[?7u")
	if got := received(""); !got.kitty {
		fail("the owner was told the kitty protocol is off after the terminal answered it")
	}
	typeKeys("\x1b[97u")
	if got := received("\x1b[97u"); !got.kitty {
		fail("a key decoded under the kitty protocol says it is off")
	}

	// The status is kept and written once the terminal says it supports OSC 7501.
	from := mark()
	u.SetExtensionProgramStatus(tui.ProgramStatus{State: tui.ProgramStateBlocked, Kind: tui.ProgramStatusKindQuestion})
	read()
	if strings.Contains(output.since(from), "\x1b]7501;state=") {
		fail("a status was written before the terminal confirmed support: %q", output.since(from))
	}
	typeKeys("\x1b]7501;?\x1b\\")
	wrote(from, "\x1b]7501;state=blocked:kind=question\x1b\\")

	// A new size reaches the owner.
	if err := unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 40, Col: 120}); err != nil {
		fail("resize: %v", err)
	}
	m.onTerminalResize()
	select {
	case size := <-sizes:
		if size != [2]int{120, 40} {
			fail("resized to %v", size)
		}
	case <-time.After(testbudget.Wait(t) / 4):
		fail("no resize reached the owner")
	}

	// A modal of the host's sees nothing while the owner reads.
	modal := make(chan []byte, 8)
	m.setModalInputChannel(modal)
	typeKeys("m")
	received("m")
	m.setModalInputChannel(nil)
	if len(modal) != 0 {
		fail("the modal took %q", <-modal)
	}

	// A sequence parked on a busy modal when the terminal starts goes to the owner.
	giveBack()
	busy := make(chan []byte)
	m.setModalInputChannel(busy)
	typeKeys("q")
	read()
	suspend()
	start()
	received("q")
	m.setModalInputChannel(nil)

	// A listener's verdict that arrives after an extension took the terminal keeps its key for the give-back, and ctrl+z suspends nothing meanwhile.
	verdict := make(chan struct{})
	unsubscribe := m.addTerminalInputListenerEntry(terminalInputListener{remote: func(_ context.Context, data string) extension.TerminalInputResult {
		if data == "V" {
			<-verdict
		}
		return extension.TerminalInputResult{}
	}})
	stop()
	giveBack()
	onLoop(func() { m.editor.SetText("") })
	typeKeys("V")
	sawHost("V")
	suspend()
	start()
	close(verdict)
	read()
	var meanwhile string
	onLoop(func() { meanwhile = m.editor.Text() })
	if meanwhile != "" {
		fail("the host handled %q while the extension held the terminal", meanwhile)
	}
	typeKeys("w")
	received("w")
	var stops atomic.Int32
	kill := suspendKill
	suspendKill = func(int) error { stops.Add(1); return nil }
	var suspendErr error
	onLoop(func() { suspendErr = m.handleSuspend() })
	suspendKill = kill
	if suspendErr != nil || stops.Load() != 0 || cooked() {
		fail("ctrl+z while the extension held the terminal: %v, %d stops, cooked %v", suspendErr, stops.Load(), cooked())
	}
	// The kept key is handled only once tui.start() has been answered, and nothing typed meanwhile passes it. An extension that takes the terminal again
	// before that keeps the key for its own give-back.
	unsubscribe()
	var answered func()
	later := extension.WithCallerSettlement(ctx, func(fn func()) { answered = fn })
	notHandled := func(when string) {
		t.Helper()
		read()
		var text string
		onLoop(func() { text = m.editor.Text() })
		if text != "" {
			fail("%s: the host handled %q", when, text)
		}
	}
	if _, _, err := resume(later, func() []string { return nil }); err != nil || answered == nil {
		fail("tui.start: %v, work left for after its answer %v", err, answered != nil)
	}
	typeKeys("W")
	notHandled("before the answer of tui.start()")
	suspend()
	answered()
	notHandled("after the terminal was taken again")
	answered = nil
	if _, _, err := resume(later, func() []string { return nil }); err != nil || answered == nil {
		fail("tui.start: %v, work left for after its answer %v", err, answered != nil)
	}
	notHandled("before the answer of the second tui.start()")
	answered()
	eventually("the key of the verdict and the one after it", func() bool {
		var text string
		onLoop(func() { text = m.editor.Text() })
		if text == "WV" {
			fail("a later key was handled ahead of the kept one")
		}
		return text == "VW"
	})
	onLoop(func() { m.editor.SetText("") })
	suspend()
	start()

	// A chunk the owner loop holds because nothing read the terminal is the owner's.
	stop()
	continued("after terminal.stop")
	onLoop(func() { _ = m.dispatchInputChunk(ctx, "h", nil) })
	start()
	received("h")

	// drainInput discards what arrives while it runs.
	typeKeys("\x1b[?7u")
	received("")
	drained := make(chan error, 1)
	from = mark()
	go func() { drained <- u.DrainExtensionTerminal(ctx, 2*time.Second, 500*time.Millisecond) }()
	wrote(from, "\x1b[<u")
	typeKeys("zzz")
	if err := <-drained; err != nil {
		fail("drain: %v", err)
	}
	// Draining turns the protocol off.
	if got := received(""); got.kitty {
		fail("the owner was told the kitty protocol is on after a drain")
	}
	typeKeys("k")
	received("k")

	// Pi's drain ends at once when either wait is zero: the protocol goes off and what is typed meanwhile stays the owner's (terminal.js drainInput).
	for name, waits := range map[string][2]time.Duration{"drainInput(0)": {0, time.Hour}, "drainInput(ms, 0)": {time.Hour, 0}} {
		// A new start pushes the flags the earlier drain popped.
		stop()
		start()
		typeKeys("\x1b[?7u")
		received("")
		from = mark()
		if err := u.DrainExtensionTerminal(ctx, waits[0], waits[1]); err != nil {
			fail("%s: %v", name, err)
		}
		wrote(from, "\x1b[<u")
		if got := received(""); got.kitty {
			fail("%s: the owner was told the kitty protocol is on", name)
		}
		// Typed while nothing reads, so the keys are pending when the drain begins: a drain that reads at all loses them.
		onLoop(func() { m.inputReader.pause() })
		typeKeys("qq")
		if err := u.DrainExtensionTerminal(ctx, waits[0], waits[1]); err != nil {
			fail("%s: %v", name, err)
		}
		received("q")
		received("q")
	}

	// A drain ends with its call and with the terminal's stop, however long it was asked to wait.
	for name, end := range map[string]func(context.CancelFunc){
		"the call ends":      func(cancel context.CancelFunc) { cancel() },
		"the terminal stops": func(context.CancelFunc) { stop() },
	} {
		drainCtx, cancelDrain := context.WithCancel(ctx)
		go func() { drained <- u.DrainExtensionTerminal(drainCtx, time.Minute, time.Minute) }()
		read()
		end(cancelDrain)
		select {
		case <-drained:
		case <-time.After(testbudget.Wait(t) / 4):
			fail("%s: the drain still runs", name)
		}
		cancelDrain()
		if cooked() {
			start()
		}
		// The protocol state the drain left may be told first.
		for len(inputs) > 0 {
			if got := <-inputs; got.data != "" {
				fail("%s: the owner received %q", name, got.data)
			}
		}
		typeKeys("k")
		received("k")
	}

	// A write made while drainInput runs lands on the screen the owner shows, also when the host's keyboard flags are on the other one.
	u.WriteHandedOffTerminal("\x1b[?1049h")
	from = mark()
	go func() { drained <- u.DrainExtensionTerminal(ctx, 5*time.Second, 500*time.Millisecond) }()
	read()
	// Keys keep arriving, so the drain is still running when the owner writes.
	fed := make(chan struct{})
	go func() {
		defer close(fed)
		for range 15 {
			_, _ = master.WriteString("z")
			time.Sleep(100 * time.Millisecond)
		}
	}()
	started := time.Now()
	u.WriteHandedOffTerminal("DURING-DRAIN")
	if waited := time.Since(started); waited > time.Second {
		fail("the write waited %v for the drain", waited)
	}
	wrote(from, "DURING-DRAIN")
	<-fed
	if err := <-drained; err != nil {
		fail("drain: %v", err)
	}
	all := output.since(0)
	if _, _, _, alternateShown := terminalStacks(all[:strings.LastIndex(all, "DURING-DRAIN")]); !alternateShown {
		fail("the write during drainInput went to the main screen: %q", output.since(from))
	}
	u.WriteHandedOffTerminal("\x1b[?1049l")
	// While another screen is shown for the host's own write, a write of the owner waits for the way back.
	from = mark()
	serialized := make(chan struct{})
	m.onExtensionScreen(true, func() {
		go func() {
			defer close(serialized)
			u.WriteHandedOffTerminal("SERIALIZED")
		}()
		read()
		if strings.Contains(output.since(from), "SERIALIZED") {
			fail("a write landed while another screen was shown: %q", output.since(from))
		}
	})
	<-serialized
	wrote(from, "SERIALIZED")

	// A continue re-arms the modes and draws nothing over the owner. Re-arming resets the negotiated protocol, which the owner hears of.
	typeKeys("\x1b[?7u")
	received("")
	from = mark()
	onLoop(m.rearmTerminal)
	if got := received(""); got.kitty {
		fail("the owner was told the kitty protocol is on after a re-arm")
	}
	wrote(from, "\x1b[?2004h")
	read()
	if strings.Contains(output.since(from), "\x1b[?25l") {
		fail("the renderer started while an extension held the terminal: %q", output.since(from))
	}

	// restoreOnExit writes the resets between its two parts and changes nothing else: the terminal stays raw and keeps reading for the owner.
	typeKeys("\x1b[?7u")
	received("")
	from = mark()
	if err := u.RestoreExtensionTerminal(ctx, "BEFORE", "AFTER"); err != nil {
		fail("restoreOnExit: %v", err)
	}
	wrote(from, "AFTER")
	written := output.since(from)
	for _, part := range []string{"BEFORE", "\x1b[?2004l", "\x1b[<u", "AFTER"} {
		at := strings.Index(written, part)
		if at < 0 {
			fail("restoreOnExit wrote %q, want %q next in it", output.since(from), part)
		}
		written = written[at+len(part):]
	}
	if cooked() {
		fail("restoreOnExit left the terminal cooked")
	}
	// The pop ended the negotiated protocol, so the owner hears of it and the next key is decoded without it.
	if got := received(""); got.kitty || tui.IsKittyProtocolActive() {
		fail("the kitty protocol is still on after its flags were popped")
	}
	typeKeys("r")
	if got := received("r"); got.kitty {
		fail("a key after restoreOnExit says the kitty protocol is on")
	}
	// The pop it wrote is not written again when the terminal stops: the shell's level stays.
	stop()
	if _, _, lowest, _ := terminalStacks(output.since(0)); lowest != 1 {
		fail("a second pop took the shell's keyboard level: %q", terminalStackSequences.FindAllString(output.since(0), -1))
	}
	start()

	for _, owner := range slices.Concat([]string{"a", "b", "m", "q", "h", "k"}, []string{"\x1b[A", "\x1b[C", "\x03", "\x1b[97u"}) {
		if slices.Contains(hostSaw(), owner) {
			fail("a host listener saw %q, which was the owner's", owner)
		}
	}

	// The owner goes away with every mode left on. It started on the main screen and entered the alternate one afterwards, in writes that split and combine
	// sequences, with keyboard flags pushed on both screens.
	stop()
	giveBack()
	suspend()
	start()
	for _, data := range []string{"\x1b[>1u", "\x1b[?10", "49;1000;1003h", "\x1b[>", "5u\x1b[?7l\x1b[?2026h\x1b[?25l\x1b[?2031h"} {
		u.WriteHandedOffTerminal(data)
	}
	from = mark()
	giveBack()
	for _, sequence := range []string{"\x1b[?1049l", "\x1b[?1000l", "\x1b[?1003l", "\x1b[?1006l", "\x1b[?7h", "\x1b[?2026l", "\x1b[?25h", "\x1b[>4;0m", "\x1b[?2031l"} {
		wrote(from, sequence)
	}
	checkStacks("after a disconnect")

	// It started on the alternate screen, left it, and then stopped its terminal.
	suspend()
	u.WriteHandedOffTerminal("\x1b[?1049h")
	start()
	u.WriteHandedOffTerminal("\x1b[>1u")
	u.WriteHandedOffTerminal("\x1b[?1049l")
	stop()
	giveBack()
	checkStacks("after terminal.stop on the other screen")

	// The user types into PiG again.
	typeKeys("xy")
	eventually("typing into the editor", func() bool {
		var text string
		onLoop(func() { text = m.editor.Text() })
		return strings.HasSuffix(text, "xy")
	})

	// What was typed for the owner and never taken is what PiG reads first, ahead of what is still on the terminal.
	suspend()
	start()
	stop()
	typeKeys("Y")
	read()
	giveBack("X", "\x1b[200~Z\x1b[201~")
	eventually("type-ahead in the editor", func() bool {
		var text string
		onLoop(func() { text = m.editor.Text() })
		return strings.HasSuffix(text, "xyXZY")
	})

	// A give-back in the middle of one read keeps its order: what the owner never acknowledged, then the rest of the read. The owner is behind from "c" on,
	// which holds the reader between two sequences of the read.
	editorText := func() (text string) {
		onLoop(func() { text = m.editor.Text() })
		return text
	}
	startBehind := func() chan struct{} {
		t.Helper()
		full := make(chan struct{})
		if _, _, err := u.StartExtensionTerminal(ctx, func(data string, kitty bool) <-chan struct{} {
			inputs <- ownerInput{data, kitty}
			if data == "c" {
				return full
			}
			return nil
		}, func(int, int) {}); err != nil {
			fail("terminal.start: %v", err)
		}
		return full
	}
	readOneToC := func() chan struct{} {
		t.Helper()
		onLoop(func() { m.editor.SetText("") })
		suspend()
		full := startBehind()
		typeKeys("abcde")
		for _, want := range []string{"a", "b", "c"} {
			received(want)
		}
		read()
		if len(inputs) != 0 {
			fail("an owner that is behind was handed %q", (<-inputs).data)
		}
		return full
	}
	for name, before := range map[string]func(){"tui.start": func() {}, "terminal.stop and tui.start": stop} {
		readOneToC()
		before()
		read()
		heldByLoop := false
		onLoop(func() { heldByLoop = m.externalEditorInput != nil })
		if heldByLoop {
			fail("%s: the loop holds input read while the owner had the terminal", name)
		}
		giveBack("a", "b", "c")
		eventually(name+": the read in order", func() bool { return editorText() == "abcde" })
	}
	// Once it catches up, the rest of the read is its own.
	close(readOneToC())
	received("d")
	received("e")
	giveBack()

	// Nothing more reaches the owner once tui.start() asks what it never took.
	suspend()
	start()
	stillDelivering := false
	if _, _, err := resume(ctx, func() []string {
		stillDelivering = m.extensionTerminal.toOwner("late")
		return nil
	}); err != nil || stillDelivering {
		fail("tui.start: %v, the owner still took input %v", err, stillDelivering)
	}

	// A second takeover before the first one's type-ahead was read takes it from the head, and what it gives back untaken stays ahead of the rest.
	busyAgain := make(chan []byte)
	m.setModalInputChannel(busyAgain)
	suspend()
	giveBack("1", "2", "3")
	read()
	suspend()
	behind := make(chan struct{})
	if _, _, err := u.StartExtensionTerminal(ctx, func(data string, kitty bool) <-chan struct{} {
		inputs <- ownerInput{data, kitty}
		return behind
	}, func(int, int) {}); err != nil {
		fail("terminal.start: %v", err)
	}
	received("1")
	giveBack("1")
	for _, want := range []string{"1", "2", "3"} {
		select {
		case got := <-busyAgain:
			if string(got) != want {
				fail("the next reader got %q, want %q", got, want)
			}
		case <-time.After(testbudget.Wait(t) / 4):
			fail("the type-ahead %q is lost", want)
		}
	}
	m.setModalInputChannel(nil)

	// A read that a takeover cuts short does not keep the loop, which serves the extension's calls, waiting for its rest.
	suspend()
	returned := make(chan struct{})
	if err := m.postToMain(ctx, func() {
		defer close(returned)
		never := make(chan inputChunk)
		_ = m.dispatchTerminalRead(ctx, inputChunk{ticket: newInputTicket(), more: true}, &never, nil)
	}); err != nil {
		fail("post the read: %v", err)
	}
	select {
	case <-returned:
	case <-time.After(testbudget.Wait(t) / 4):
		fail("the owner loop waits for a read the takeover kept")
	}
	giveBack()

	// Nor while kept keys wait for their replay, which only this loop runs: a takeover inside a nested phase of the read's first key can leave that replay
	// posted when the phase ends.
	returned = make(chan struct{})
	// A loop left waiting is released, so the failure is reported instead of hanging the child.
	readCtx, cancelRead := context.WithCancel(ctx)
	defer cancelRead()
	if err := m.postToMain(ctx, func() {
		defer close(returned)
		m.extensionTerminal.replaying.Add(1)
		defer m.extensionTerminal.replaying.Add(-1)
		never := make(chan inputChunk)
		_ = m.dispatchTerminalRead(readCtx, inputChunk{ticket: newInputTicket(), more: true}, &never, nil)
	}); err != nil {
		fail("post the read: %v", err)
	}
	select {
	case <-returned:
	case <-time.After(testbudget.Wait(t) / 4):
		cancelRead()
		<-returned
		fail("the owner loop waits for a read while kept keys wait for their replay")
	}

	// The external editor does not open while an extension holds the terminal: the tty has its one owner, and Pi's stopped TUI reads no ctrl+g. It opens once
	// the terminal is given back, and no takeover starts while it has the terminal. In fullscreen mode it leaves the transcript behind first
	// (stopForExternalEditor).
	editorDir := t.TempDir()
	running, release, editor := filepath.Join(editorDir, "running"), filepath.Join(editorDir, "release"), filepath.Join(editorDir, "editor.sh")
	script := "#!/bin/sh\n: > '" + running + "'\nwhile [ ! -e '" + release + "' ]; do sleep 0.01; done\nprintf edited > \"$1\"\n"
	if err := os.WriteFile(editor, []byte(script), 0o700); err != nil {
		fail("write the editor: %v", err)
	}
	edited := make(chan string, 2)
	openEditor := func() {
		t.Helper()
		onLoop(func() {
			m.openExternalEditorBuffer(ctx, editor, "draft", func(text string) { edited <- text }, func(message string) { edited <- message })
		})
	}
	suspend()
	start()
	openEditor()
	// A started editor would have left the tty cooked and the reader paused.
	if cooked() {
		fail("the external editor took the terminal from its owner")
	}
	typeKeys("o")
	received("o")
	giveBack()
	if _, err := os.Stat(running); err == nil || len(edited) != 0 {
		fail("the external editor ran while an extension held the terminal: %v, %d results", err, len(edited))
	}
	// A row in the middle of more rows than the terminal holds: only the dump of the whole transcript writes it once the alternate screen is left. The
	// fullscreen renderer's own stop leaves a single row of the transcript.
	rows := tui.NewText(strings.Repeat("filler\n", 100) + "SCROLLBACK-MIDDLE" + strings.Repeat("\nfiller", 100))
	if tuiMode == "fullscreen" {
		onLoop(func() { m.chatContainer.Add(rows) })
	}
	beforeEditor := mark()
	openEditor()
	eventually("the external editor", func() bool { _, err := os.Stat(running); return err == nil })
	// The editor waits for release, so what is written by now was written for it to start.
	if tuiMode == "fullscreen" {
		// mark first: it waits until the reader has everything written so far.
		end := mark()
		written := output.since(0)[beforeEditor:end]
		left := strings.LastIndex(written, "\x1b[?1049l")
		if left < 0 || !strings.Contains(written[left:], "SCROLLBACK-MIDDLE") {
			fail("the transcript was not left in the scrollback before the external editor started: %q", written[max(0, len(written)-600):])
		}
		onLoop(func() { m.chatContainer.Remove(rows) })
	}
	if _, err := u.SuspendExtensionTerminal(ctx, true); err == nil || !cooked() {
		fail("a takeover while the external editor has the terminal: %v, cooked %v", err, cooked())
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		fail("release the editor: %v", err)
	}
	select {
	case got := <-edited:
		if got != "edited" {
			fail("the external editor returned %q", got)
		}
	case <-time.After(testbudget.Wait(t) / 4):
		fail("the external editor did not return")
	}
	onLoop(func() { m.editor.SetText("") })
	checkStacks("after the external editor")
	typeKeys("p")
	eventually("input after the external editor", func() bool {
		var text string
		onLoop(func() { text = m.editor.Text() })
		return text == "p"
	})

	// The editor key of an extension's ExtensionEditorComponent reaches this editor through the host (RunExternalEditor): it has the terminal as PiG's own
	// does, the terminal is given back and the next key arrives.
	for _, path := range []string{running, release} {
		if err := os.Remove(path); err != nil {
			fail("reset the editor: %v", err)
		}
	}
	var component *string
	var componentFailure string
	ran := make(chan error, 1)
	go func() {
		content, failure, err := u.RunExternalEditor(context.WithoutCancel(ctx), editor, "draft")
		component, componentFailure = content, failure
		ran <- err
	}()
	eventually("the component's external editor", func() bool { _, err := os.Stat(running); return err == nil })
	if !cooked() {
		fail("the component's external editor has no cooked terminal")
	}
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		fail("release the component's editor: %v", err)
	}
	select {
	case err := <-ran:
		if err != nil || component == nil || *component != "edited" || componentFailure != "" {
			fail("the component's external editor returned %v, %v, %q", err, component, componentFailure)
		}
	case <-time.After(testbudget.Wait(t) / 4):
		fail("the component's external editor did not return")
	}
	if cooked() {
		fail("the terminal is still cooked after the component's external editor")
	}
	checkStacks("after the component's external editor")
	typeKeys("q")
	eventually("input after the component's external editor", func() bool {
		var text string
		onLoop(func() { text = m.editor.Text() })
		return text == "pq"
	})

	// The editor has the user's terminal and the edit: the end of the component's call, as when its extension's connection ends, ends neither. The editor runs on
	// as the one reader of the tty, and PiG takes the terminal back only when it exits.
	for _, path := range []string{running, release} {
		if err := os.Remove(path); err != nil {
			fail("reset the editor: %v", err)
		}
	}
	keyRead, rawEditor := filepath.Join(editorDir, "key"), filepath.Join(editorDir, "raw-editor.sh")
	// A failed run leaves no process behind: the child's exit hangs up the terminal, which ends dd, and the wait ends with the script.
	rawScript := "#!/bin/sh\nsaved=$(stty -g)\nstty raw -echo\necho $$ > '" + running + "'\ndd bs=1 count=1 of='" + keyRead + "' 2>/dev/null\n" +
		"while [ -e \"$0\" ] && [ ! -e '" + release + "' ]; do sleep 0.01; done\nstty \"$saved\"\n"
	if err := os.WriteFile(rawEditor, []byte(rawScript), 0o700); err != nil {
		fail("write the raw editor: %v", err)
	}
	callCtx, cancelCall := context.WithCancel(ctx)
	defer cancelCall()
	go func() {
		_, _, err := u.RunExternalEditor(callCtx, rawEditor, "draft")
		ran <- err
	}()
	editorPID := 0
	eventually("the raw external editor", func() bool {
		data, err := os.ReadFile(running)
		if err != nil || !bytes.HasSuffix(data, []byte("\n")) {
			return false
		}
		editorPID, err = strconv.Atoi(strings.TrimSpace(string(data)))
		return err == nil
	})
	cancelCall()
	select {
	case err := <-ran:
		if !errors.Is(err, context.Canceled) {
			fail("the cancelled call returned %v", err)
		}
	case <-time.After(testbudget.Wait(t) / 4):
		fail("the call did not end with its context")
	}
	// Time for a kill of the editor to land and for PiG to take the terminal back.
	read()
	waiting := false
	onLoop(func() { waiting = m.externalEditorActive })
	if err := syscall.Kill(editorPID, 0); err != nil || !waiting {
		fail("the end of the call ended the external editor: process %v, PiG waits for it %v", err, waiting)
	}
	typeKeys("k")
	eventually("the key in the external editor", func() bool {
		data, err := os.ReadFile(keyRead)
		return err == nil && string(data) == "k"
	})
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		fail("release the raw editor: %v", err)
	}
	eventually("the terminal after the external editor", func() bool {
		active := true
		onLoop(func() { active = m.externalEditorActive })
		return !active
	})
	checkStacks("after an external editor whose call ended")
	typeKeys("s")
	eventually("input after an external editor whose call ended", func() bool {
		var text string
		onLoop(func() { text = m.editor.Text() })
		return text == "pqs"
	})
	onLoop(func() { m.editor.SetText("p") })
	suspend()
	start()
	typeKeys("r")
	received("r")
	giveBack()
	checkStacks("after a takeover that follows the external editor")

	// A quit while the terminal is held takes it back first. Nothing of the owner follows, though its process runs on through session_shutdown: not a
	// frame written meanwhile, not a late one, and its stop() and start() do nothing.
	suspend()
	start()
	u.WriteHandedOffTerminal("\x1b[?1049h\x1b[?1000h")
	from = mark()
	quitting, spun := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(spun)
		for {
			u.WriteHandedOffTerminal("FRAME\x1b[?25l")
			select {
			case <-quitting:
				return
			case <-time.After(100 * time.Microsecond):
			}
		}
	}()
	wrote(from, "FRAME")
	stopped := make(chan error, 1)
	quit := make(chan error, 1)
	if err := m.postToMain(ctx, func() {
		err := m.finishInteractiveShutdown()
		// The owner loop serves nothing more: the owner's stop() reaches it from outside.
		go func() { stopped <- u.StopExtensionTerminal(ctx) }()
		if stopErr := <-stopped; stopErr != nil {
			err = errors.Join(err, fmt.Errorf("terminal.stop: %w", stopErr))
		}
		quit <- err
	}); err != nil {
		fail("post the quit: %v", err)
	}
	if err := <-quit; err != nil {
		fail("quit: %v", err)
	}
	close(quitting)
	<-spun
	wrote(from, "\x1b[?1000l")
	u.WriteHandedOffTerminal("LATE-FRAME")
	mark()
	restored := output.since(from)
	// From the take-back on: the first mouse-off after the owner turned the mouse on.
	_, restored, mouseOff := strings.Cut(restored, "\x1b[?1000l")
	if !mouseOff || strings.Contains(restored, "FRAME") {
		fail("the owner wrote after the restore: %q", restored)
	}
	if !cooked() {
		fail("the quit left the terminal raw")
	}
	// The shell gets back the modes it had: none that another program set on the terminal was taken for them.
	termiosAfter, err := unix.IoctlGetTermios(0, termiosRead)
	if err != nil {
		fail("termios: %v", err)
	}
	// The line discipline sets PENDIN by itself.
	termiosAfter.Lflag &^= unix.PENDIN
	if *termiosAfter != *termiosBefore {
		fail("termios after the quit %+v, before PiG started %+v", *termiosAfter, *termiosBefore)
	}
	if _, _, err := resume(ctx, nil); err != nil || !cooked() {
		fail("tui.start after the quit: %v, cooked %v", err, cooked())
	}
	// tui.start() does not throw either when the owner loop refuses the post itself.
	cancel()
	for m.postUITask(func() {}) {
	}
	if _, _, err := resume(ctx, nil); err != nil {
		fail("tui.start after the quit, with the loop gone: %v", err)
	}
	eventually("terminal stacks after the quit", func() bool {
		main, alternate, lowest, shown := terminalStacks(output.since(0))
		return main == 1 && alternate == 0 && lowest == 1 && !shown
	})
}
