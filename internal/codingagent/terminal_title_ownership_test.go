package codingagent

import (
	"bytes"
	"context"
	"io"
	"slices"
	"testing"

	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/tui"
)

func newTitleRuntimeMode(t *testing.T, cwd string, runner *inproc.Runner) (*InteractiveMode, *terminalCalls) {
	t.Helper()
	ag := mustNewAgent(agent.AgentOptions{})
	m := NewInteractiveMode(nil, InteractiveModeOptions{
		CWD:               cwd,
		SessionHandle:     &recordingCompactHandle{inner: NewSession("title-runtime", cwd), agent: ag},
		ExtensionRunner:   runner,
		NoSkills:          true,
		NoThemes:          true,
		NoPromptTemplates: true,
	})
	m.runCtx = t.Context()
	m.abortCtx = t.Context()
	m.chatContainer = tui.NewContainer()
	m.loadedResourcesContainer = tui.NewContainer()
	m.editorContainer = tui.NewContainer()
	m.statusContainer = tui.NewContainer()
	m.pendingMessagesContainer = tui.NewContainer()
	m.widgetContainer = tui.NewContainer(tui.NewSpacer(1))
	m.widgetContainerBelow = tui.NewContainer()
	m.tuiInst = tui.NewWithOutput(io.Discard, 100, 30)
	m.statusLine = NewFooterComponent(nil, "", nil)
	m.editor = tui.NewEditor()
	m.editorContainer.Add(m.editor)
	m.layout = tui.NewContainer(m.loadedResourcesContainer, m.chatContainer, m.editorContainer, m.statusLine)
	m.tuiInst.SetFocus(m.editor)
	m.newRunner = runner
	m.slashRegistry = NewSlashRegistry()
	m.keybindings = NewKeybindingsManagerFromBindings(nil, "")
	m.agent = ag
	m.wireInprocContextActions()
	terminal := recordTerminalCalls(t, m)
	return m, terminal
}

func TestExtensionTitlePreservedAcrossStartupRebindAndHandedBackOnEmpty(t *testing.T) {
	cwd := "/work/opencode-demo"
	var runner *inproc.Runner
	runner = inproc.NewRunner([]extension.Extension{{
		Path: "/ext-title",
		Handlers: map[string][]extension.HandlerFn{
			EventSessionStart: {func(args ...any) (any, error) {
				runner.GetUIContext().SetTitle("OpenCode")
				return nil, nil
			}},
		},
	}}, cwd)

	m, terminal := newTitleRuntimeMode(t, cwd, runner)
	if err := m.bindStartupSession(t.Context()); err != nil {
		t.Fatalf("bindStartupSession: %v", err)
	}
	titles := terminal.takeTitles()
	if len(titles) == 0 || titles[len(titles)-1] != "OpenCode" {
		t.Fatalf("titles after startup bind = %q, want last title %q", titles, "OpenCode")
	}

	// Rebind preserves the extension title instead of overwriting it with the host default.
	leave := m.enterOwnerLoop()
	err := m.rebindCurrentSession(t.Context(), false)
	leave()
	if err != nil {
		t.Fatalf("rebindCurrentSession: %v", err)
	}
	titles = terminal.takeTitles()
	if len(titles) == 0 || titles[len(titles)-1] != "OpenCode" {
		t.Fatalf("titles after rebind = %q, want last title %q", titles, "OpenCode")
	}

	// Host title triggers (session name change, Windows package-update restore) re-apply the extension's title.
	m.handleAgentEvent(agent.SessionInfoChangedEvent{Name: "named"})
	m.finishPackageUpdateCheck("windows", nil)
	titles = terminal.takeTitles()
	if !slices.Equal(titles, []string{"OpenCode", "OpenCode"}) {
		t.Fatalf("titles after host updates while extension owns title = %q, want [OpenCode OpenCode]", titles)
	}

	// Setting an empty title hands ownership back to the host default.
	runner.GetUIContext().SetTitle("")
	wantDefault := tui.BuildTerminalTitle("", cwd)
	titles = terminal.takeTitles()
	if len(titles) == 0 || titles[len(titles)-1] != wantDefault {
		t.Fatalf("titles after empty SetTitle = %q, want last title %q", titles, wantDefault)
	}

	// Subsequent host updates use the host default again.
	m.updateTerminalTitle()
	if titles = terminal.takeTitles(); !slices.Equal(titles, []string{wantDefault}) {
		t.Fatalf("titles after hand-back updateTerminalTitle = %q, want [%q]", titles, wantDefault)
	}
}

func TestNoExtensionTitleWritesHostDefault(t *testing.T) {
	cwd := "/work/plain-pig"
	runner := inproc.NewRunner([]extension.Extension{{
		Path: "/ext-no-title",
		Handlers: map[string][]extension.HandlerFn{
			EventSessionStart: {func(args ...any) (any, error) { return nil, nil }},
		},
	}}, cwd)

	m, terminal := newTitleRuntimeMode(t, cwd, runner)
	if err := m.bindStartupSession(t.Context()); err != nil {
		t.Fatalf("bindStartupSession: %v", err)
	}
	wantDefault := tui.BuildTerminalTitle("", cwd)
	if titles := terminal.takeTitles(); !slices.Equal(titles, []string{wantDefault}) {
		t.Fatalf("titles after startup bind without extension title = %q, want [%q]", titles, wantDefault)
	}

	leave := m.enterOwnerLoop()
	err := m.rebindCurrentSession(t.Context(), false)
	leave()
	if err != nil {
		t.Fatalf("rebindCurrentSession: %v", err)
	}
	if titles := terminal.takeTitles(); !slices.Equal(titles, []string{wantDefault}) {
		t.Fatalf("titles after rebind without extension title = %q, want [%q]", titles, wantDefault)
	}
}

func TestNativeFrontendSuppressesHostTerminalTitles(t *testing.T) {
	cwd := "/work/hermes-demo"
	var out bytes.Buffer
	session := &fakeFrontendSession{}
	ag := mustNewAgent(agent.AgentOptions{})
	m := newUnmountedSwitchTuiProbe(t, InteractiveModeOptions{
		CWD:               cwd,
		Frontend:          &fakeFrontend{session: session},
		TuiMode:           "regular",
		SessionHandle:     &recordingCompactHandle{inner: NewSession("fe-title", cwd), agent: ag},
		NoSkills:          true,
		NoThemes:          true,
		NoPromptTemplates: true,
	}, &out)
	m.slashRegistry = NewSlashRegistry()
	m.keybindings = NewKeybindingsManagerFromBindings(nil, "")
	m.agent = ag
	m.openFrontend()
	m.mountInteractiveTui(true)
	t.Cleanup(func() { m.teardownCurrentTui(); m.stopInteractiveTui(); m.backgroundTasks.Wait() })

	// Capture any title writes on the terminal underlying the frontend surface.
	calls := &terminalCalls{Terminal: m.tuiInst.Terminal()}
	recorded := tui.Terminal(calls)
	m.drawTerminal.Store(&recorded)

	// Drive every host title write path while the native frontend owns the screen.
	m.updateTerminalTitle()
	if err := m.bindStartupSession(context.Background()); err != nil {
		t.Fatalf("bindStartupSession: %v", err)
	}
	leave := m.enterOwnerLoop()
	err := m.rebindCurrentSession(context.Background(), false)
	leave()
	if err != nil {
		t.Fatalf("rebindCurrentSession: %v", err)
	}
	m.handleAgentEvent(agent.SessionInfoChangedEvent{Name: "named"})
	m.buildSlashContext(t.Context()).OnNameChange("named")
	if err := m.setExtensionSessionName("named"); err != nil {
		t.Fatalf("setExtensionSessionName: %v", err)
	}
	m.finishPackageUpdateCheck("windows", nil)
	(&ExtUIContext{m: m}).SetTitle("OpenCode")
	(&ExtUIContext{m: m}).SetTitle("")
	m.resetExtensionUI()

	if titles := calls.takeTitles(); len(titles) != 0 {
		t.Fatalf("host wrote titles %q while native frontend owns the screen, want none", titles)
	}
	if escapes := terminalTitlesIn(out.String()); len(escapes) != 0 {
		t.Fatalf("terminal output received OSC 0 titles %q while native frontend owns the screen, want none", escapes)
	}
}
