package shellenv

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

func init() {
	if os.Getenv("GO_WANT_SHELLENV_HELPER") == "1" {
		mode := os.Getenv("GO_SHELLENV_HELPER_MODE")
		switch mode {
		case "echo_exit3":
			_, _ = os.Stdout.WriteString("changed\n")
			os.Exit(3)
		case "slow":
			_, _ = os.Stdout.WriteString("OPENAI_API_KEY=sk-slow\n")
			time.Sleep(30 * time.Second)
			os.Exit(0)
		}
	}
}

func markerOf(args []string) (string, error) {
	if len(args) == 0 {
		return "", errors.New("missing command arg")
	}
	re := regexp.MustCompile(`'(__pi_env_[^']+__)'`)
	m := re.FindStringSubmatch(args[len(args)-1])
	if len(m) < 2 {
		return "", errors.New("missing marker")
	}
	return m[1], nil
}

type recordedRun struct {
	file string
	args []string
	ps4  string
}

func standInShell(answer func(r recordedRun, marker string) (ShellOutput, error)) (RunShell, *[]recordedRun) {
	var mu sync.Mutex
	var runs []recordedRun
	run := func(_ context.Context, file string, args []string, env map[string]string, _ string) (ShellOutput, error) {
		r := recordedRun{
			file: file,
			args: append([]string(nil), args...),
			ps4:  env["PS4"],
		}
		mu.Lock()
		runs = append(runs, r)
		mu.Unlock()
		marker, err := markerOf(args)
		if err != nil {
			return ShellOutput{}, err
		}
		return answer(r, marker)
	}
	return run, &runs
}

func printedOutput(marker string, vars map[string]string, stderr, noise string) ShellOutput {
	var b strings.Builder
	b.WriteString(noise)
	b.WriteString(marker)
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(vars[k])
		b.WriteByte(0)
	}
	code := 0
	return ShellOutput{Code: &code, Stdout: []byte(b.String()), Stderr: []byte(stderr)}
}

func macSetup(shell string, run RunShell, platform string) ShellSetup {
	if platform == "" {
		platform = "darwin"
	}
	return ShellSetup{
		Platform: platform,
		Shell:    shell,
		Home:     "/home/ann",
		Env:      map[string]string{"PATH": "/usr/bin"},
		Run:      run,
	}
}

func nameSet(names ...string) map[string]struct{} {
	m := make(map[string]struct{}, len(names))
	for _, n := range names {
		m[n] = struct{}{}
	}
	return m
}

// ---------------------------------------------------------------------------
// login_shell_env tests (ports test/login-shell-env.test.ts)
// ---------------------------------------------------------------------------

func TestLoginShellRead(t *testing.T) {
	asked := nameSet("OPENAI_API_KEY", "ANTHROPIC_API_KEY")

	t.Run("runs zsh as interactive login shell tracing sourced files", asyncWrap(func(t *testing.T) {
		run, runs := standInShell(func(_ recordedRun, marker string) (ShellOutput, error) {
			return printedOutput(
				marker,
				map[string]string{"OPENAI_API_KEY": "sk-one", "UNASKED": "secret-other", "PATH": "/bin"},
				"+/home/ann/.zshenv:1> <sourcetrace>\n+/home/ann/.config/secrets.zsh:1> <sourcetrace>\nsome error\n",
				"Welcome!\n",
			), nil
		})
		read, err := ReadLoginShell(context.Background(), asked, macSetup("/bin/zsh", run, "darwin"))
		if err != nil {
			t.Fatalf("ReadLoginShell: %v", err)
		}
		if len(*runs) == 0 || !slices.Equal((*runs)[0].args[:5], []string{"-o", "SOURCE_TRACE", "-l", "-i", "-c"}) {
			t.Fatalf("unexpected args: %+v", *runs)
		}
		if (*runs)[0].ps4 != "+%N:%i> " {
			t.Fatalf("ps4 = %q, want +%%N:%%i> ", (*runs)[0].ps4)
		}
		if read.Kind != ShellReadShell {
			t.Fatalf("kind = %s", read.Kind)
		}
		if !reflect.DeepEqual(read.Values, map[string]string{"OPENAI_API_KEY": "sk-one"}) {
			t.Fatalf("values = %+v", read.Values)
		}
		if !slices.Contains(read.Files, "/home/ann/.config/secrets.zsh") {
			t.Fatalf("missing traced file in %+v", read.Files)
		}
		if !slices.Contains(read.Files, "/home/ann/.zshrc") {
			t.Fatalf("missing .zshrc in %+v", read.Files)
		}
		if strings.Contains(fmt.Sprint(read.Files, read.Folders), "secret-other") {
			t.Fatalf("leaked unasked variable")
		}
	}))

	t.Run("falls back to non-interactive login shell and fails with fixed text when both fail", func(t *testing.T) {
		run, runs := standInShell(func(r recordedRun, marker string) (ShellOutput, error) {
			if slices.Contains(r.args, "-i") {
				return ShellOutput{}, errors.New("timed out")
			}
			return printedOutput(marker, map[string]string{"ANTHROPIC_API_KEY": "sk-ant"}, "", ""), nil
		})
		read, err := ReadLoginShell(context.Background(), asked, macSetup("/bin/zsh", run, "darwin"))
		if err != nil {
			t.Fatalf("fallback ReadLoginShell: %v", err)
		}
		if len(*runs) != 2 || !slices.Contains((*runs)[0].args, "-i") || slices.Contains((*runs)[1].args, "-i") {
			t.Fatalf("expected interactive then non-interactive, got %+v", *runs)
		}
		if read.Values["ANTHROPIC_API_KEY"] != "sk-ant" {
			t.Fatalf("values = %+v", read.Values)
		}

		brokenRun, _ := standInShell(func(_ recordedRun, _ string) (ShellOutput, error) {
			c := 1
			return ShellOutput{Code: &c, Stdout: []byte("OPENAI_API_KEY=sk-leak")}, nil
		})
		_, err = ReadLoginShell(context.Background(), asked, macSetup("/bin/zsh", brokenRun, "darwin"))
		if err == nil || err.Error() != "shell-env: the login shell could not be read" {
			t.Fatalf("err = %v, want fixed unread text", err)
		}
	})

	t.Run("runs bash with command trace and keeps files without command payloads", func(t *testing.T) {
		run, runs := standInShell(func(_ recordedRun, marker string) (ShellOutput, error) {
			return printedOutput(
				marker,
				map[string]string{},
				"+/home/ann/.bash_profile:2> source .keys\n++.keys:1> export OPENAI_API_KEY=sk-traced-secret\n+:1> env -0\n",
				"",
			), nil
		})
		read, err := ReadLoginShell(context.Background(), asked, macSetup("/opt/homebrew/bin/bash", run, "darwin"))
		if err != nil {
			t.Fatalf("bash ReadLoginShell: %v", err)
		}
		if (*runs)[0].args[0] != "-x" || (*runs)[0].ps4 != "+${BASH_SOURCE}:${LINENO}> " {
			t.Fatalf("unexpected bash trace setup: %+v", (*runs)[0])
		}
		if !slices.Contains(read.Files, "/home/ann/.bash_profile") || !slices.Contains(read.Files, "/home/ann/.keys") {
			t.Fatalf("files = %+v", read.Files)
		}
		if strings.Contains(fmt.Sprint(read), "sk-traced-secret") {
			t.Fatalf("traced secret leaked into read result")
		}
	})

	t.Run("watches fish files and Linux session environment", func(t *testing.T) {
		run, runs := standInShell(func(_ recordedRun, marker string) (ShellOutput, error) {
			return printedOutput(marker, map[string]string{}, "", ""), nil
		})
		read, err := ReadLoginShell(context.Background(), asked, macSetup("/usr/bin/fish", run, "linux"))
		if err != nil {
			t.Fatalf("fish ReadLoginShell: %v", err)
		}
		if !slices.Equal((*runs)[0].args[:3], []string{"-l", "-i", "-c"}) {
			t.Fatalf("args = %+v", (*runs)[0].args)
		}
		for _, wantFile := range []string{
			"/home/ann/.config/fish/config.fish",
			"/home/ann/.config/fish/fish_variables",
			"/etc/environment",
		} {
			if !slices.Contains(read.Files, wantFile) {
				t.Fatalf("missing file %s in %+v", wantFile, read.Files)
			}
		}
		for _, wantFolder := range []string{
			"/home/ann/.config/fish/conf.d",
			"/home/ann/.config/environment.d",
		} {
			if !slices.Contains(read.Folders, wantFolder) {
				t.Fatalf("missing folder %s in %+v", wantFolder, read.Folders)
			}
		}
	})

	t.Run("skips nushell without spawning", func(t *testing.T) {
		run, runs := standInShell(func(_ recordedRun, marker string) (ShellOutput, error) {
			return printedOutput(marker, map[string]string{}, "", ""), nil
		})
		read, err := ReadLoginShell(context.Background(), asked, macSetup("/opt/homebrew/bin/nu", run, "darwin"))
		if err != nil {
			t.Fatalf("nu ReadLoginShell: %v", err)
		}
		if read.Kind != ShellReadSkipped || read.Shell != "nu" {
			t.Fatalf("read = %+v", read)
		}
		if len(*runs) != 0 {
			t.Fatalf("expected 0 runs for nushell, got %d", len(*runs))
		}
	})

	t.Run("rejects NUL bytes in shell or args", func(t *testing.T) {
		run, runs := standInShell(func(_ recordedRun, marker string) (ShellOutput, error) {
			return printedOutput(marker, map[string]string{}, "", ""), nil
		})
		_, err := ReadLoginShell(context.Background(), asked, macSetup("/bin/sh\x00evil", run, "darwin"))
		if err == nil {
			t.Fatalf("expected error on NUL byte in shell")
		}
		if len(*runs) != 0 {
			t.Fatalf("expected 0 runs on NUL byte")
		}
	})
}

func asyncWrap(fn func(*testing.T)) func(*testing.T) { return fn }

func TestTraceParsers(t *testing.T) {
	gotZsh := ZshSourced("+/a/.zshenv:1> <sourcetrace>\n+/a/b:c.zsh:1> <sourcetrace>\n+/a/.zshenv:1> <sourcetrace>\nrel.zsh:1> <sourcetrace>\nx\n")
	if !slices.Equal(gotZsh, []string{"/a/.zshenv", "/a/b:c.zsh"}) {
		t.Fatalf("zsh = %+v", gotZsh)
	}
	gotBash := BashSourced("+/etc/profile:3> x=1\n+++rc:2> y\n+:1> env -0\nno trace\n", "/h")
	if !slices.Equal(gotBash, []string{"/etc/profile", "/h/rc"}) {
		t.Fatalf("bash = %+v", gotBash)
	}
}

func TestWindowsRegistryParsingAndResolution(t *testing.T) {
	userOut := strings.Join([]string{
		"",
		`HKEY_CURRENT_USER\Environment`,
		`    OPENAI_API_KEY    REG_SZ    sk-user`,
		`    Path    REG_EXPAND_SZ    %USERPROFILE%\bin`,
		`    KEY_HOME    REG_EXPAND_SZ    %USERPROFILE%\keys;%UNKNOWN%`,
		`    EMPTY    REG_SZ    `,
		"",
	}, "\r\n")
	systemOut := strings.Join([]string{
		"",
		`HKEY_LOCAL_MACHINE\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`,
		`    OPENAI_API_KEY    REG_SZ    sk-system`,
		`    ANTHROPIC_API_KEY    REG_SZ    sk-ant-system`,
		"",
	}, "\r\n")

	parsedUser := ParseRegistry(userOut)
	if parsedUser["OPENAI_API_KEY"] != (RegistryValue{Name: "OPENAI_API_KEY", Type: "REG_SZ", Value: "sk-user"}) {
		t.Fatalf("OPENAI_API_KEY = %+v", parsedUser["OPENAI_API_KEY"])
	}
	if parsedUser["EMPTY"].Value != "" || parsedUser["PATH"].Type != "REG_EXPAND_SZ" {
		t.Fatalf("parsedUser = %+v", parsedUser)
	}

	resolved := RegistryValues(
		nameSet("OPENAI_API_KEY", "anthropic_api_key", "KEY_HOME"),
		parsedUser,
		ParseRegistry(systemOut),
		map[string]string{"USERPROFILE": `C:\Users\ann`},
	)
	want := map[string]string{
		"OPENAI_API_KEY":    "sk-user",
		"anthropic_api_key": "sk-ant-system",
		"KEY_HOME":          `C:\Users\ann\keys;%UNKNOWN%`,
	}
	if !reflect.DeepEqual(resolved, want) {
		t.Fatalf("resolved = %+v, want %+v", resolved, want)
	}

	var mu sync.Mutex
	var runs [][]string
	regRun := func(_ context.Context, file string, args []string, _ map[string]string, _ string) (ShellOutput, error) {
		mu.Lock()
		runs = append(runs, append([]string{file}, args...))
		mu.Unlock()
		out := systemOut
		if len(args) >= 2 && strings.HasPrefix(args[1], "HKCU") {
			out = userOut
		}
		c := 0
		return ShellOutput{Code: &c, Stdout: []byte(out)}, nil
	}
	read, err := ReadLoginShell(context.Background(), nameSet("OPENAI_API_KEY", "ANTHROPIC_API_KEY"), ShellSetup{
		Platform: "win32",
		Shell:    `C:\Windows\cmd.exe`,
		Home:     `C:\home\ann`,
		Env:      map[string]string{},
		Run:      regRun,
	})
	if err != nil {
		t.Fatalf("win32 ReadLoginShell: %v", err)
	}
	if read.Kind != ShellReadRegistry || len(runs) != 2 {
		t.Fatalf("read = %+v, runs = %+v", read, runs)
	}
	if !reflect.DeepEqual(read.Values, map[string]string{
		"OPENAI_API_KEY":    "sk-user",
		"ANTHROPIC_API_KEY": "sk-ant-system",
	}) {
		t.Fatalf("win32 values = %+v", read.Values)
	}
}

func TestRealShellOnThisMachine(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell test")
	}
	home := t.TempDir()
	profile := filepath.Join(home, ".profile")
	if err := os.WriteFile(profile, []byte("echo 'hello from .profile'\nexport OPENAI_API_KEY=sk-profile\nexport ANTHROPIC_API_KEY='two\nlines'\n"), 0o600); err != nil {
		t.Fatalf("write .profile: %v", err)
	}
	read, err := ReadLoginShell(context.Background(), nameSet("OPENAI_API_KEY", "ANTHROPIC_API_KEY"), ShellSetup{
		Platform: runtime.GOOS,
		Shell:    "/bin/sh",
		Home:     home,
		Env:      map[string]string{"PATH": os.Getenv("PATH"), "HOME": home},
		Run:      RunShellOS,
	})
	if err != nil {
		t.Fatalf("ReadLoginShell real /bin/sh: %v", err)
	}
	if !reflect.DeepEqual(read.Values, map[string]string{
		"OPENAI_API_KEY":    "sk-profile",
		"ANTHROPIC_API_KEY": "two\nlines",
	}) {
		t.Fatalf("values = %+v", read.Values)
	}
	if !slices.Contains(read.Files, profile) {
		t.Fatalf("files = %+v missing %s", read.Files, profile)
	}
}

func TestRunShellOSTimeoutCancellation(t *testing.T) {
	// Cancel context quickly so test completes fast without waiting 5s.
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	env := map[string]string{
		"PATH":                    os.Getenv("PATH"),
		"GO_WANT_SHELLENV_HELPER": "1",
		"GO_SHELLENV_HELPER_MODE": "slow",
	}
	_, err := RunShellOS(ctx, os.Args[0], nil, env, t.TempDir())
	if err == nil {
		t.Fatalf("expected error for timed-out shell")
	}
}

// ---------------------------------------------------------------------------
// registry_watch tests (ports test/registry-watch.test.ts)
// ---------------------------------------------------------------------------

func decodeUTF16LEBase64(t *testing.T, encoded string) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("base64 decode: %v", err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	return string(utf16.Decode(u))
}

func TestRegistryWatch(t *testing.T) {
	type startedHelper struct {
		file     string
		args     []string
		env      map[string]string
		handlers HelperHandlers
		stopped  bool
	}
	var started []*startedHelper
	var lines int
	var ends []string

	run := func(_ context.Context, file string, args []string, env map[string]string, handlers HelperHandlers) RegistryWatch {
		one := &startedHelper{file: file, args: args, env: env, handlers: handlers}
		started = append(started, one)
		return &registryWatchHandle{stopFn: func() { one.stopped = true }}
	}

	watch := StartRegistryWatch(context.Background(), run, map[string]string{"PATH": `C:\Windows`}, 4242, RegistryHandlers{
		Line: func() { lines++ },
		End:  func(code string) { ends = append(ends, code) },
	})

	if len(started) != 1 {
		t.Fatalf("started = %d", len(started))
	}
	h := started[0]
	if h.file != "powershell.exe" || !slices.Equal(h.args[:3], []string{"-NoProfile", "-NonInteractive", "-EncodedCommand"}) {
		t.Fatalf("unexpected helper cmd: %s %+v", h.file, h.args)
	}
	if decodeUTF16LEBase64(t, h.args[3]) != RegistryWatchScript {
		t.Fatalf("decoded script mismatch")
	}
	if h.env["PI_SHELL_ENV_PARENT"] != "4242" || h.env["PATH"] != `C:\Windows` {
		t.Fatalf("env = %+v", h.env)
	}
	if strings.Contains(RegistryWatchScript, "GetValue") || strings.Contains(RegistryWatchScript, "Start-Sleep") {
		t.Fatalf("script reads values or sleeps")
	}

	// Chunked lines, blank lines ignored.
	h.handlers.Output([]byte("ready\r\n"))
	if lines != 1 {
		t.Fatalf("lines = %d, want 1", lines)
	}
	h.handlers.Output([]byte("chan"))
	if lines != 1 {
		t.Fatalf("half line triggered callback")
	}
	h.handlers.Output([]byte("ged\r\nchanged\n\r\n"))
	if lines != 3 {
		t.Fatalf("lines = %d, want 3", lines)
	}

	// Stop suppresses further output/end callbacks.
	watch.Stop()
	if !h.stopped {
		t.Fatalf("expected helper stopped")
	}
	h.handlers.Output([]byte("changed\n"))
	h.handlers.End("exit 1")
	if lines != 3 || len(ends) != 0 {
		t.Fatalf("callbacks fired after Stop: lines=%d ends=%+v", lines, ends)
	}

	// End code propagation.
	StartRegistryWatch(context.Background(), run, nil, 1, RegistryHandlers{
		End: func(code string) { ends = append(ends, code) },
	})
	started[1].handlers.End("exit 3")
	if !slices.Equal(ends, []string{"exit 3"}) {
		t.Fatalf("ends = %+v", ends)
	}
}

func TestRunHelperOS(t *testing.T) {
	endCh := make(chan string, 1)
	var outMu sync.Mutex
	var out strings.Builder
	h := RunHelperOS(
		context.Background(),
		os.Args[0],
		nil,
		map[string]string{
			"PATH":                    os.Getenv("PATH"),
			"GO_WANT_SHELLENV_HELPER": "1",
			"GO_SHELLENV_HELPER_MODE": "echo_exit3",
		},
		HelperHandlers{
			Output: func(chunk []byte) {
				outMu.Lock()
				out.Write(chunk)
				outMu.Unlock()
			},
			End: func(code string) { endCh <- code },
		},
	)
	defer h.Stop()
	code := <-endCh
	if code != "exit 3" {
		t.Fatalf("code = %q, want exit 3", code)
	}
	outMu.Lock()
	gotOut := out.String()
	outMu.Unlock()
	if gotOut != "changed\n" {
		t.Fatalf("out = %q, want changed\\n", gotOut)
	}

	missingCh := make(chan string, 1)
	h2 := RunHelperOS(context.Background(), "pi-shell-env-no-such-program", nil, nil, HelperHandlers{
		End: func(code string) { missingCh <- code },
	})
	defer h2.Stop()
	if got := <-missingCh; got != "ENOENT" {
		t.Fatalf("missing program code = %q, want ENOENT", got)
	}
}

// ---------------------------------------------------------------------------
// env_watch tests (ports test/env-watch.test.ts)
// ---------------------------------------------------------------------------

type fakeTimer struct {
	fn      func()
	d       time.Duration
	cleared atomic.Bool
}

func (ft *fakeTimer) Stop() {
	ft.cleared.Store(true)
}

type fakeTimers struct {
	mu     sync.Mutex
	timers []*fakeTimer
}

func (t *fakeTimers) SetTimeout(d time.Duration, fn func()) WatchTimerHandle {
	ft := &fakeTimer{fn: fn, d: d}
	t.mu.Lock()
	t.timers = append(t.timers, ft)
	t.mu.Unlock()
	return ft
}

func (t *fakeTimers) pending() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, ft := range t.timers {
		if !ft.cleared.Load() {
			n++
		}
	}
	return n
}

func (t *fakeTimers) total() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.timers)
}

func (t *fakeTimers) firstDuration() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.timers) == 0 {
		return 0
	}
	return t.timers[0].d
}

func (t *fakeTimers) settle() {
	t.mu.Lock()
	var run []*fakeTimer
	for _, ft := range t.timers {
		if !ft.cleared.Load() {
			ft.cleared.Store(true)
			run = append(run, ft)
		}
	}
	t.mu.Unlock()
	for _, ft := range run {
		ft.fn()
	}
}

type fakeFolder struct {
	onEvent func(FolderEvent)
	closed  atomic.Bool
}

func (f *fakeFolder) Close() { f.closed.Store(true) }

type fakeHelper struct {
	handlers RegistryHandlers
	stopped  atomic.Bool
}

func (h *fakeHelper) Stop() { h.stopped.Store(true) }

type standInMachine struct {
	mu      sync.Mutex
	answer  func() (ShellRead, error)
	stamps  map[string]string
	links   map[string]string
	missing map[string]bool
	failing map[string]string
	folders map[string]*fakeFolder
	made    []*fakeFolder
	helpers []*fakeHelper
	timers  *fakeTimers
	log     []string
	told    []toldEvent
	stopped []StopReason
	reads   int
	stamped int
	gate    chan struct{}
	deps    WatchDeps
}

type toldEvent struct {
	name  string
	value *string
}

func shellAns(vals map[string]string, files, folders []string) ShellRead {
	if files == nil {
		files = []string{"/home/ann/.zshrc"}
	}
	return ShellRead{Kind: ShellReadShell, Values: vals, Files: files, Folders: folders}
}

func regAns(vals map[string]string) ShellRead {
	return ShellRead{Kind: ShellReadRegistry, Values: vals}
}

func newStandInMachine() *standInMachine {
	m := &standInMachine{
		answer:  func() (ShellRead, error) { return shellAns(map[string]string{}, nil, nil), nil },
		stamps:  make(map[string]string),
		links:   make(map[string]string),
		missing: make(map[string]bool),
		failing: make(map[string]string),
		folders: make(map[string]*fakeFolder),
		timers:  &fakeTimers{},
	}
	m.deps = WatchDeps{
		Read: func(ctx context.Context, _ map[string]struct{}) (ShellRead, error) {
			m.mu.Lock()
			m.reads++
			gate := m.gate
			ansFn := m.answer
			m.mu.Unlock()
			if gate != nil {
				select {
				case <-gate:
				case <-ctx.Done():
					return ShellRead{}, ctx.Err()
				}
			}
			return ansFn()
		},
		WatchFolder: func(folder string, onEvent func(FolderEvent)) WatchStart {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.missing[folder] {
				return WatchStart{Kind: WatchStartMissing}
			}
			if code, bad := m.failing[folder]; bad {
				return WatchStart{Kind: WatchStartFailed, Code: code}
			}
			ff := &fakeFolder{onEvent: onEvent}
			m.folders[folder] = ff
			m.made = append(m.made, ff)
			return WatchStart{Kind: WatchStartWatching, Watch: ff}
		},
		WatchRegistry: func(handlers RegistryHandlers) RegistryWatch {
			m.mu.Lock()
			defer m.mu.Unlock()
			fh := &fakeHelper{handlers: handlers}
			m.helpers = append(m.helpers, fh)
			return fh
		},
		Stamp: func(p string) string {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.stamped++
			return m.stamps[p]
		},
		Target: func(p string) string {
			m.mu.Lock()
			defer m.mu.Unlock()
			if t, ok := m.links[p]; ok {
				return t
			}
			return p
		},
		Timers: m.timers,
		Log: func(line string) {
			m.mu.Lock()
			m.log = append(m.log, line)
			m.mu.Unlock()
		},
	}
	return m
}

func (m *standInMachine) openFolders() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for f, ff := range m.folders {
		if !ff.closed.Load() {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

func (m *standInMachine) newWatch() *EnvWatch {
	return NewEnvWatch(context.Background(), m.deps, WatchHandlers{
		Changed: func(name string, value *string) {
			var cp *string
			if value != nil {
				v := *value
				cp = &v
			}
			m.mu.Lock()
			m.told = append(m.told, toldEvent{name: name, value: cp})
			m.mu.Unlock()
		},
		Stopped: func(reason StopReason) {
			m.mu.Lock()
			m.stopped = append(m.stopped, reason)
			m.mu.Unlock()
		},
	})
}

func waitCond(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("condition timed out")
}

func strPtrVal(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestEnvWatchBehavior(t *testing.T) {
	t.Run("no ticker or polling anywhere in shellenv source", func(t *testing.T) {
		entries, err := os.ReadDir(".")
		if err != nil {
			t.Fatalf("ReadDir: %v", err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			raw, err := os.ReadFile(e.Name())
			if err != nil {
				t.Fatalf("read %s: %v", e.Name(), err)
			}
			if strings.Contains(string(raw), "time.NewTicker") || strings.Contains(string(raw), "time.Tick") {
				t.Fatalf("%s uses ticker/polling", e.Name())
			}
		}
	})

	t.Run("first read, newly followed, fewer followed, no timer without event", func(t *testing.T) {
		m := newStandInMachine()
		m.stamps["/home/ann/.zshrc"] = "1"
		m.answer = func() (ShellRead, error) {
			return shellAns(map[string]string{"OPENAI_API_KEY": "sk-1"}, nil, nil), nil
		}
		w := m.newWatch()
		defer w.Close()

		w.Follow(nameSet("OPENAI_API_KEY", "ANTHROPIC_API_KEY"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return len(m.told) == 2
		})
		m.mu.Lock()
		if m.told[0].name != "ANTHROPIC_API_KEY" || m.told[0].value != nil || m.told[1].name != "OPENAI_API_KEY" || strPtrVal(m.told[1].value) != "sk-1" {
			t.Fatalf("told = %+v", m.told)
		}
		stamped := m.stamped
		m.mu.Unlock()

		time.Sleep(15 * time.Millisecond)
		m.mu.Lock()
		if m.timers.total() != 0 || m.stamped != stamped || m.reads != 1 {
			t.Fatalf("unexpected activity without event: timers=%d stamped=%d/%d reads=%d", m.timers.total(), m.stamped, stamped, m.reads)
		}
		m.mu.Unlock()

		w.Follow(nameSet("OPENAI_API_KEY", "ANTHROPIC_API_KEY", "GEMINI_API_KEY"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.reads == 2 && len(m.told) == 3
		})

		w.Follow(nameSet("OPENAI_API_KEY"))
		time.Sleep(15 * time.Millisecond)
		m.mu.Lock()
		if m.reads != 2 {
			t.Fatalf("following fewer triggered read: %d", m.reads)
		}
		m.mu.Unlock()
	})

	t.Run("settle timer, unchanged stamp, ignored history, symlink target, missing parent, gone folder", func(t *testing.T) {
		m := newStandInMachine()
		m.stamps["/home/ann/.zshrc"] = "1"
		m.answer = func() (ShellRead, error) {
			return shellAns(map[string]string{"OPENAI_API_KEY": "sk-1", "ANTHROPIC_API_KEY": "sk-a"}, nil, nil), nil
		}
		w := m.newWatch()
		defer w.Close()
		w.Follow(nameSet("OPENAI_API_KEY", "ANTHROPIC_API_KEY"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return len(m.told) == 2 && m.folders["/home/ann"] != nil
		})

		// History file event is ignored without setting a timer or taking a stamp.
		m.mu.Lock()
		m.told = nil
		stampedBefore := m.stamped
		ff := m.folders["/home/ann"]
		m.mu.Unlock()

		hist := ".zsh_history"
		for i := 0; i < 50; i++ {
			ff.onEvent(FolderEvent{Kind: FolderEventChange, Name: &hist})
		}
		if m.timers.pending() != 0 {
			t.Fatalf("history event set timer")
		}
		m.mu.Lock()
		if m.stamped != stampedBefore {
			t.Fatalf("history event took stamp")
		}
		m.mu.Unlock()

		// Change event with same stamp reads nothing.
		rc := ".zshrc"
		ff.onEvent(FolderEvent{Kind: FolderEventChange, Name: &rc})
		if m.timers.pending() != 1 || m.timers.firstDuration() != SettleDuration {
			t.Fatalf("pending=%d dur=%v", m.timers.pending(), m.timers.firstDuration())
		}
		m.timers.settle()
		time.Sleep(15 * time.Millisecond)
		m.mu.Lock()
		if m.reads != 1 {
			t.Fatalf("same stamp caused read: %d", m.reads)
		}

		// Changed stamp + changed value -> re-reads and tells only changed variable.
		m.stamps["/home/ann/.zshrc"] = "2"
		m.answer = func() (ShellRead, error) {
			return shellAns(map[string]string{"OPENAI_API_KEY": "sk-2", "ANTHROPIC_API_KEY": "sk-a"}, nil, nil), nil
		}
		m.mu.Unlock()
		ff.onEvent(FolderEvent{Kind: FolderEventChange, Name: &rc})
		ff.onEvent(FolderEvent{Kind: FolderEventChange, Name: &rc})
		if m.timers.pending() != 1 {
			t.Fatalf("coalesced events pending=%d", m.timers.pending())
		}
		m.timers.settle()
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.reads == 2 && len(m.told) == 1
		})
		m.mu.Lock()
		if m.told[0].name != "OPENAI_API_KEY" || strPtrVal(m.told[0].value) != "sk-2" {
			t.Fatalf("told = %+v", m.told)
		}
		m.mu.Unlock()
	})

	t.Run("symlink target, missing folder via parent, gone folder retraces", func(t *testing.T) {
		m := newStandInMachine()
		m.links["/home/ann/.zshrc"] = "/home/ann/dotfiles/zshrc"
		m.stamps["/home/ann/dotfiles/zshrc"] = "1"
		w := m.newWatch()
		defer w.Close()
		w.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.folders["/home/ann"] != nil && m.folders["/home/ann/dotfiles"] != nil
		})
		m.mu.Lock()
		m.stamps["/home/ann/dotfiles/zshrc"] = "2"
		dot := m.folders["/home/ann/dotfiles"]
		m.mu.Unlock()
		name := "zshrc"
		dot.onEvent(FolderEvent{Kind: FolderEventChange, Name: &name})
		m.timers.settle()
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.reads == 2
		})
		w.Close()

		// Missing folder watched through nearest existing parent, then switched once made.
		m2 := newStandInMachine()
		m2.answer = func() (ShellRead, error) {
			return shellAns(map[string]string{}, []string{"/home/ann/.config/fish/config.fish"}, nil), nil
		}
		m2.missing["/home/ann/.config/fish"] = true
		m2.missing["/home/ann/.config"] = true
		w2 := m2.newWatch()
		defer w2.Close()
		w2.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool { return slices.Equal(m2.openFolders(), []string{"/home/ann"}) })

		m2.mu.Lock()
		delete(m2.missing, "/home/ann/.config")
		delete(m2.missing, "/home/ann/.config/fish")
		annF := m2.folders["/home/ann"]
		m2.mu.Unlock()
		cfg := ".config"
		annF.onEvent(FolderEvent{Kind: FolderEventChange, Name: &cfg})
		m2.timers.settle()
		waitCond(t, func() bool { return slices.Equal(m2.openFolders(), []string{"/home/ann/.config/fish"}) })

		// Gone folder retraces and watches nearest existing parent.
		m3 := newStandInMachine()
		m3.answer = func() (ShellRead, error) {
			return shellAns(map[string]string{}, []string{"/home/ann/.config/fish/config.fish"}, []string{"/home/ann/.config/fish/conf.d"}), nil
		}
		w3 := m3.newWatch()
		defer w3.Close()
		w3.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool {
			return slices.Equal(m3.openFolders(), []string{"/home/ann/.config/fish", "/home/ann/.config/fish/conf.d"})
		})
		m3.mu.Lock()
		m3.missing["/home/ann/.config/fish/conf.d"] = true
		confd := m3.folders["/home/ann/.config/fish/conf.d"]
		m3.mu.Unlock()
		confd.onEvent(FolderEvent{Kind: FolderEventGone})
		m3.timers.settle()
		waitCond(t, func() bool {
			m3.mu.Lock()
			defer m3.mu.Unlock()
			return m3.reads == 2
		})
		waitCond(t, func() bool { return slices.Equal(m3.openFolders(), []string{"/home/ann/.config/fish"}) })
	})

	t.Run("re-reads when file changed while shell ran", func(t *testing.T) {
		m := newStandInMachine()
		m.stamps["/home/ann/.zshrc"] = "1"
		w := m.newWatch()
		defer w.Close()
		w.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.reads == 1
		})

		gate := make(chan struct{})
		m.mu.Lock()
		m.gate = gate
		m.mu.Unlock()

		w.Follow(nameSet("OPENAI_API_KEY", "GEMINI_API_KEY"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.reads == 2
		})
		m.mu.Lock()
		m.stamps["/home/ann/.zshrc"] = "2"
		m.gate = nil
		m.mu.Unlock()
		close(gate)

		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.reads == 3
		})
	})

	t.Run("failure retry once then stop, unread, skipped, registry", func(t *testing.T) {
		// Folder failure: retries once then stops on second failure without leaking secrets.
		m := newStandInMachine()
		m.answer = func() (ShellRead, error) {
			return shellAns(map[string]string{"OPENAI_API_KEY": "sk-secret"}, nil, nil), nil
		}
		w := m.newWatch()
		defer w.Close()
		w.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return m.folders["/home/ann"] != nil
		})
		m.mu.Lock()
		first := m.folders["/home/ann"]
		m.failing["/home/ann"] = "ENOSPC"
		m.mu.Unlock()
		first.onEvent(FolderEvent{Kind: FolderEventFailed, Code: "ENOSPC"})
		waitCond(t, func() bool {
			m.mu.Lock()
			defer m.mu.Unlock()
			return len(m.stopped) == 1
		})
		m.mu.Lock()
		if m.reads != 2 || m.stopped[0] != (StopReason{Kind: StopReasonFolder, Folder: "/home/ann", Code: "ENOSPC"}) {
			t.Fatalf("reads=%d stopped=%+v", m.reads, m.stopped)
		}
		if len(m.log) != 1 || strings.Contains(m.log[0], "sk-") {
			t.Fatalf("log = %+v", m.log)
		}
		m.mu.Unlock()

		// First read failure retries once then stops.
		m2 := newStandInMachine()
		m2.answer = func() (ShellRead, error) { return ShellRead{}, errors.New("OPENAI_API_KEY=sk-leak") }
		w2 := m2.newWatch()
		defer w2.Close()
		w2.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool {
			m2.mu.Lock()
			defer m2.mu.Unlock()
			return len(m2.stopped) == 1
		})
		m2.mu.Lock()
		if m2.reads != 2 || m2.stopped[0].Kind != StopReasonUnread || strings.Contains(strings.Join(m2.log, "\n"), "sk-") {
			t.Fatalf("m2 reads=%d stopped=%+v log=%+v", m2.reads, m2.stopped, m2.log)
		}
		m2.mu.Unlock()

		// Skipped shell stops at once.
		m3 := newStandInMachine()
		m3.answer = func() (ShellRead, error) { return ShellRead{Kind: ShellReadSkipped, Shell: "nu"}, nil }
		w3 := m3.newWatch()
		defer w3.Close()
		w3.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool {
			m3.mu.Lock()
			defer m3.mu.Unlock()
			return len(m3.stopped) == 1
		})
		m3.mu.Lock()
		if m3.reads != 1 || m3.stopped[0] != (StopReason{Kind: StopReasonSkipped, Shell: "nu"}) {
			t.Fatalf("m3 reads=%d stopped=%+v", m3.reads, m3.stopped)
		}
		m3.mu.Unlock()

		// Registry watch: line triggers read, end retries once then stops.
		m4 := newStandInMachine()
		m4.answer = func() (ShellRead, error) { return regAns(map[string]string{"OPENAI_API_KEY": "sk-1"}), nil }
		w4 := m4.newWatch()
		defer w4.Close()
		w4.Follow(nameSet("OPENAI_API_KEY"))
		waitCond(t, func() bool {
			m4.mu.Lock()
			defer m4.mu.Unlock()
			return len(m4.helpers) == 1 && len(m4.told) == 1
		})
		m4.mu.Lock()
		m4.answer = func() (ShellRead, error) { return regAns(map[string]string{"OPENAI_API_KEY": "sk-2"}), nil }
		h0 := m4.helpers[0]
		m4.mu.Unlock()
		h0.handlers.Line()
		waitCond(t, func() bool {
			m4.mu.Lock()
			defer m4.mu.Unlock()
			return m4.reads == 2 && len(m4.told) == 2
		})
		h0.handlers.End("exit 1")
		waitCond(t, func() bool {
			m4.mu.Lock()
			defer m4.mu.Unlock()
			return len(m4.helpers) == 2
		})
		m4.mu.Lock()
		h1 := m4.helpers[1]
		m4.mu.Unlock()
		h1.handlers.End("ENOENT")
		waitCond(t, func() bool {
			m4.mu.Lock()
			defer m4.mu.Unlock()
			return len(m4.stopped) == 1
		})
		m4.mu.Lock()
		if m4.stopped[0] != (StopReason{Kind: StopReasonRegistry, Code: "ENOENT"}) {
			t.Fatalf("m4 stopped = %+v", m4.stopped)
		}
		m4.mu.Unlock()
	})
}

func TestWatchFolderOS(t *testing.T) {
	root := t.TempDir()

	// Missing folder returns missing.
	if res := WatchFolderOS(filepath.Join(root, "none"), nil); res.Kind != WatchStartMissing {
		t.Fatalf("missing kind = %s", res.Kind)
	}

	// Entry creation emits change event by file name.
	evCh := make(chan FolderEvent, 16)
	start := WatchFolderOS(root, func(ev FolderEvent) {
		evCh <- ev
	})
	if start.Kind != WatchStartWatching {
		t.Fatalf("start = %+v", start)
	}
	if err := os.WriteFile(filepath.Join(root, ".zshrc"), []byte("export A=1\n"), 0o600); err != nil {
		t.Fatalf("write .zshrc: %v", err)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-evCh:
			if ev.Kind == FolderEventChange && ev.Name != nil && *ev.Name == ".zshrc" {
				goto doneCreate
			}
		case <-deadline:
			start.Watch.Close()
			t.Fatalf("timed out waiting for .zshrc change event")
		}
	}
doneCreate:
	start.Watch.Close()

	// Folder removal emits gone.
	sub := filepath.Join(root, "conf.d")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	goneCh := make(chan FolderEvent, 8)
	start2 := WatchFolderOS(sub, func(ev FolderEvent) {
		if ev.Kind != FolderEventChange {
			goneCh <- ev
		}
	})
	if start2.Kind != WatchStartWatching {
		t.Fatalf("start2 = %+v", start2)
	}
	if err := os.RemoveAll(sub); err != nil {
		start2.Watch.Close()
		t.Fatalf("rm: %v", err)
	}
	select {
	case ev := <-goneCh:
		if ev.Kind != FolderEventGone {
			t.Fatalf("expected gone, got %+v", ev)
		}
	case <-time.After(3 * time.Second):
		start2.Watch.Close()
		t.Fatalf("timed out waiting for FolderEventGone")
	}
	start2.Watch.Close()
}

// ---------------------------------------------------------------------------
// Server integration tests (ports test/server.test.ts)
// ---------------------------------------------------------------------------

func TestShellEnvServerContractAndFollowers(t *testing.T) {
	ctx := context.Background()

	var mu sync.Mutex
	held := map[string]string{}
	var helpers []RegistryHandlers
	var made int
	var closed int
	type followerTold struct {
		follower string
		name     string
		value    *string
	}
	var told []followerTold
	var notFollowed []struct {
		follower string
		names    []string
	}

	runStandIn := func(_ context.Context, _ string, args []string, _ map[string]string, _ string) (ShellOutput, error) {
		marker, _ := markerOf(args)
		mu.Lock()
		snap := make(map[string]string, len(held))
		for k, v := range held {
			snap[k] = v
		}
		mu.Unlock()
		return printedOutput(marker, snap, "", ""), nil
	}
	setup := func() ShellSetup {
		return ShellSetup{Platform: "darwin", Shell: "/bin/zsh", Home: "/home/ann", Env: map[string]string{}, Run: runStandIn}
	}
	deps := func() WatchDeps {
		mu.Lock()
		made++
		mu.Unlock()
		return WatchDeps{
			Read: func(_ context.Context, names map[string]struct{}) (ShellRead, error) {
				mu.Lock()
				vals := make(map[string]string)
				for k := range names {
					if v, ok := held[k]; ok {
						vals[k] = v
					}
				}
				mu.Unlock()
				return ShellRead{Kind: ShellReadRegistry, Values: vals}, nil
			},
			WatchFolder: func(_ string, _ func(FolderEvent)) WatchStart {
				return WatchStart{Kind: WatchStartWatching, Watch: &fakeFolder{}}
			},
			WatchRegistry: func(handlers RegistryHandlers) RegistryWatch {
				mu.Lock()
				helpers = append(helpers, handlers)
				mu.Unlock()
				return &registryWatchHandle{stopFn: func() {
					mu.Lock()
					closed++
					mu.Unlock()
				}}
			},
			Stamp:  func(string) string { return "" },
			Target: func(p string) string { return p },
			Timers: realWatchTimers{},
			Log:    func(string) {},
		}
	}

	makeFollowerFacet := func(names ...string) host.Facet {
		return host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
			list := make([]ShellVariableFollower, 0, len(names))
			for _, f := range names {
				follower := f
				list = append(list, ShellVariableFollower{
					Follower: follower,
					Changed: func(_ context.Context, name string, value *string) error {
						var cp *string
						if value != nil {
							v := *value
							cp = &v
						}
						mu.Lock()
						told = append(told, followerTold{follower: follower, name: name, value: cp})
						mu.Unlock()
						return nil
					},
					NotFollowed: func(_ context.Context, ns []string) error {
						mu.Lock()
						notFollowed = append(notFollowed, struct {
							follower string
							names    []string
						}{follower: follower, names: append([]string(nil), ns...)})
						mu.Unlock()
						return nil
					},
				})
			}
			return self.Contribute(base.EraseRegistry(ShellVariableFollowers), list)
		})
	}

	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: delta.JsonObjectOf("kind", "server"),
		OnError:   func(e host.HostError) { t.Errorf("host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	shellFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeShellEnv(fh, setup, deps)
	})
	followersFacet := makeFollowerFacet("test.a", "test.b")
	report, err := h.Load([]host.HostFacet{
		{Name: PluginName, Facet: shellFacet},
		{Name: "test-followers", Facet: followersFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}

	ref, err := h.Get(ctx, ShellEnv, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get ShellEnv: %v", err)
	}

	// 1. Read returns only asked and set variables without starting a watch.
	mu.Lock()
	held = map[string]string{"OPENAI_API_KEY": "sk-1", "OTHER": "x"}
	mu.Unlock()
	res, err := ref.Call("read", delta.JsonObjectOf("names", []any{"OPENAI_API_KEY", "GEMINI_API_KEY"}), ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	obj := res.(*delta.JsonObject)
	if obj.Value("OPENAI_API_KEY") != "sk-1" || obj.Value("GEMINI_API_KEY") != nil || obj.Value("OTHER") != nil {
		t.Fatalf("read result = %v", obj)
	}
	mu.Lock()
	if made != 0 {
		t.Fatalf("read started a watch")
	}
	mu.Unlock()

	// 2. Follow tells follower initial value and changes; second follower gets already-known value at once.
	mu.Lock()
	held = map[string]string{"OPENAI_API_KEY": "sk-1", "GEMINI_API_KEY": "g-1"}
	mu.Unlock()
	if _, err := ref.Call("follow", delta.JsonObjectOf("follower", "test.a", "names", []any{"OPENAI_API_KEY"}), ctx); err != nil {
		t.Fatalf("follow test.a: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(told) >= 1 && len(helpers) >= 1
	})
	mu.Lock()
	if told[0].follower != "test.a" || told[0].name != "OPENAI_API_KEY" || strPtrVal(told[0].value) != "sk-1" {
		t.Fatalf("told[0] = %+v", told[0])
	}
	held = map[string]string{"OPENAI_API_KEY": "sk-2", "GEMINI_API_KEY": "g-2"}
	hList := append([]RegistryHandlers(nil), helpers...)
	mu.Unlock()
	for _, hh := range hList {
		hh.Line()
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(told) >= 2
	})
	mu.Lock()
	last := told[len(told)-1]
	if last.follower != "test.a" || last.name != "OPENAI_API_KEY" || strPtrVal(last.value) != "sk-2" {
		t.Fatalf("last = %+v", last)
	}
	mu.Unlock()

	// Second follower starting on an already-read variable gets it immediately.
	if _, err := ref.Call("follow", delta.JsonObjectOf("follower", "test.b", "names", []any{"OPENAI_API_KEY"}), ctx); err != nil {
		t.Fatalf("follow test.b: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(told) >= 3
	})
	mu.Lock()
	last = told[len(told)-1]
	if last.follower != "test.b" || last.name != "OPENAI_API_KEY" || strPtrVal(last.value) != "sk-2" {
		t.Fatalf("test.b immediate = %+v", last)
	}
	if made != 1 {
		t.Fatalf("made = %d, want 1", made)
	}
	mu.Unlock()

	// Unfollowing one keeps watch alive; unfollowing last stops watch.
	if _, err := ref.Call("follow", delta.JsonObjectOf("follower", "test.a", "names", []any{}), ctx); err != nil {
		t.Fatalf("unfollow test.a: %v", err)
	}
	mu.Lock()
	if closed != 0 {
		t.Fatalf("closed = %d, want 0", closed)
	}
	mu.Unlock()
	if _, err := ref.Call("follow", delta.JsonObjectOf("follower", "test.b", "names", []any{}), ctx); err != nil {
		t.Fatalf("unfollow test.b: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return closed == 1
	})

	// Follow again then reload -> closes watch cleanly and recreates.
	if _, err := ref.Call("follow", delta.JsonObjectOf("follower", "test.a", "names", []any{"OPENAI_API_KEY"}), ctx); err != nil {
		t.Fatalf("refollow test.a: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(helpers) >= 2
	})
	ref.Release()

	shellFacet2 := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeShellEnv(fh, setup, deps)
	})
	if _, err := h.Reload([]host.HostFacet{
		{Name: PluginName, Facet: shellFacet2},
		{Name: "test-followers", Facet: followersFacet},
	}, ctx, host.ReloadOptions{}); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return closed >= 2
	})

	// Stopped watch notifies current and later followers until next reload.
	ref2, err := h.Get(ctx, ShellEnv, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get ref2: %v", err)
	}
	defer ref2.Release()
	mu.Lock()
	helpersBefore := len(helpers)
	mu.Unlock()
	if _, err := ref2.Call("follow", delta.JsonObjectOf("follower", "test.a", "names", []any{"OPENAI_API_KEY"}), ctx); err != nil {
		t.Fatalf("follow on ref2: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(helpers) >= helpersBefore+1
	})
	mu.Lock()
	hFirst := helpers[helpersBefore]
	mu.Unlock()
	hFirst.End("exit 1")
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(helpers) >= helpersBefore+2
	})
	mu.Lock()
	hSecond := helpers[helpersBefore+1]
	mu.Unlock()
	hSecond.End("exit 1")
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(notFollowed) >= 1
	})
	mu.Lock()
	if notFollowed[0].follower != "test.a" || !slices.Equal(notFollowed[0].names, []string{"OPENAI_API_KEY"}) {
		t.Fatalf("notFollowed[0] = %+v", notFollowed[0])
	}
	mu.Unlock()

	if _, err := ref2.Call("follow", delta.JsonObjectOf("follower", "test.b", "names", []any{"GEMINI_API_KEY"}), ctx); err != nil {
		t.Fatalf("follow test.b after stop: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(notFollowed) >= 2
	})
	mu.Lock()
	if notFollowed[1].follower != "test.b" || !slices.Equal(notFollowed[1].names, []string{"GEMINI_API_KEY"}) {
		t.Fatalf("notFollowed[1] = %+v", notFollowed[1])
	}
	mu.Unlock()
	_ = data.CodeInvalid
}

func TestShellEnvServerRealShellEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell test")
	}
	ctx := context.Background()
	home := t.TempDir()
	profile := filepath.Join(home, ".profile")
	if err := os.WriteFile(profile, []byte("export OPENAI_API_KEY=sk-first\n"), 0o600); err != nil {
		t.Fatalf("write .profile: %v", err)
	}
	setup := func() ShellSetup {
		return ShellSetup{
			Platform: runtime.GOOS,
			Shell:    "/bin/sh",
			Home:     home,
			Env:      map[string]string{"PATH": os.Getenv("PATH"), "HOME": home},
			Run:      RunShellOS,
		}
	}

	var mu sync.Mutex
	var gotVals []string

	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:   &srvAddr,
		Principal: delta.JsonObjectOf("kind", "server"),
		OnError:   func(e host.HostError) { t.Errorf("host error: %+v", e) },
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(ctx) }()

	shellFacet := host.DefineFacet(func(fh host.FacetHost, _ host.FacetSelf) error {
		return ServeShellEnv(fh, setup, func() WatchDeps {
			d := SystemWatchDeps(setup())
			origWatch := d.WatchFolder
			d.WatchFolder = func(folder string, onEvent func(FolderEvent)) WatchStart {
				res := origWatch(folder, onEvent)
				// In sandboxed test environments, watching /etc can fail with EACCES.
				if (folder == "/etc" || folder == "/private/etc") && res.Kind == WatchStartFailed && res.Code == "EACCES" {
					return WatchStart{Kind: WatchStartWatching, Watch: &fakeFolder{}}
				}
				return res
			}
			return d
		})
	})
	followerFacet := host.DefineFacet(func(_ host.FacetHost, self host.FacetSelf) error {
		return self.Contribute(base.EraseRegistry(ShellVariableFollowers), []ShellVariableFollower{
			{
				Follower: "test.a",
				Changed: func(_ context.Context, _ string, value *string) error {
					mu.Lock()
					if value != nil {
						gotVals = append(gotVals, *value)
					}
					mu.Unlock()
					return nil
				},
			},
		})
	})

	report, err := h.Load([]host.HostFacet{
		{Name: PluginName, Facet: shellFacet},
		{Name: "test-follower", Facet: followerFacet},
	}, ctx)
	if err != nil || len(report.Failed) > 0 {
		t.Fatalf("Load: err=%v failed=%+v", err, report.Failed)
	}

	ref, err := h.Get(ctx, ShellEnv, delta.NewJsonObject(0), host.GetOptions{})
	if err != nil {
		t.Fatalf("Get ShellEnv: %v", err)
	}
	defer ref.Release()

	if _, err := ref.Call("follow", delta.JsonObjectOf("follower", "test.a", "names", []any{"OPENAI_API_KEY"}), ctx); err != nil {
		t.Fatalf("follow: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(gotVals) >= 1 && gotVals[0] == "sk-first"
	})

	if err := os.WriteFile(profile, []byte("export OPENAI_API_KEY=sk-second\n"), 0o600); err != nil {
		t.Fatalf("update .profile: %v", err)
	}
	waitCond(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(gotVals) >= 2 && gotVals[len(gotVals)-1] == "sk-second"
	})
}
