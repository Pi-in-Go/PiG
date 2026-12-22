package codingagent

import (
	"context"
	"encoding/json"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
	"github.com/Pi-in-Go/PiG/tui"
)

// promptObserver is an extension that forwards its ui_prompt_start events.
func promptObserver(name string, seen chan<- string) extension.Extension {
	return extension.Extension{
		Name: name,
		Handlers: map[string][]extension.HandlerFn{
			"ui_prompt_start": {func(args ...any) (any, error) {
				event := args[0].(extension.UIPromptStartEvent)
				seen <- name + ":" + string(event.Kind) + ":" + event.Title
				return nil, nil
			}},
		},
	}
}

// Subprocess dialogs reach the TUI through the bridge, which reports them
// through the runner that is current when the dialog arrives. A reload
// replaces the runner, so it must rebind the bridge.
func TestReplaceExtensionRunnerRebindsSubprocessPromptScope(t *testing.T) {
	bridge := subprocess.NewUIBridge(func() {})
	bridge.SetUIContext(&struct{ extension.UIContext }{extension.NoopUIContext})
	m := &InteractiveMode{
		tuiInst: tui.NewWithOutput(io.Discard, 80, 24),
		layout:  tui.NewContainer(),
		opts:    InteractiveModeOptions{CWD: t.TempDir(), SubprocessUIBridge: bridge},
	}
	seen := make(chan string, 4)
	selectCall := func(title string) {
		args, _ := json.Marshal(map[string]any{"title": title, "options": []string{"a"}})
		if _, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "ui.select", Args: args}); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-seen:
			if got != want {
				t.Fatalf("ui_prompt_start = %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("ui_prompt_start %q not delivered", want)
		}
	}

	if errs := m.replaceExtensionRunner([]extension.Extension{promptObserver("first", seen)}); len(errs) != 0 {
		t.Fatal(errs)
	}
	selectCall("Before")
	expect("first:select:Before")

	if errs := m.replaceExtensionRunner([]extension.Extension{promptObserver("second", seen)}); len(errs) != 0 {
		t.Fatal(errs)
	}
	selectCall("After")
	expect("second:select:After")
	select {
	case extra := <-seen:
		t.Fatalf("replaced runner still received %q", extra)
	case <-time.After(50 * time.Millisecond):
	}
}

func promptLifecycleObserver(seen chan<- string) extension.Extension {
	return extension.Extension{
		Name: "observer",
		Handlers: map[string][]extension.HandlerFn{
			"ui_prompt_start": {func(args ...any) (any, error) {
				event := args[0].(extension.UIPromptStartEvent)
				seen <- "start:" + string(event.Kind)
				return nil, nil
			}},
			"ui_prompt_end": {func(args ...any) (any, error) {
				event := args[0].(extension.UIPromptEndEvent)
				seen <- "end:" + string(event.Kind)
				return nil, nil
			}},
		},
	}
}

func drainPromptEvents(t *testing.T, seen <-chan string, n int) []string {
	t.Helper()
	got := make([]string, 0, n)
	for range n {
		select {
		case ev := <-seen:
			got = append(got, ev)
		case <-time.After(5 * time.Second):
			t.Fatalf("waited for %d prompt events, got %v", n, got)
		}
	}
	return got
}

func newPromptTestInteractiveMode(t *testing.T, seen chan<- string) *InteractiveMode {
	t.Helper()
	editor := tui.NewEditor()
	editorContainer := tui.NewContainer(editor)
	m := &InteractiveMode{
		tuiInst:         tui.NewWithOutput(io.Discard, 80, 24),
		layout:          tui.NewContainer(editorContainer),
		editor:          editor,
		editorContainer: editorContainer,
		modalInputCh:    make(chan []byte, 8),
		inputErrCh:      make(chan error, 1),
		uiTaskCh:        make(chan func(), 4),
		runCtx:          context.Background(),
		opts:            InteractiveModeOptions{CWD: t.TempDir()},
	}
	m.tuiInst.SetFocus(editor)
	if errs := m.replaceExtensionRunner([]extension.Extension{promptLifecycleObserver(seen)}); len(errs) != 0 {
		t.Fatal(errs)
	}
	return m
}

func TestNativeSelectorUIPromptEvents_ModelSelectorAndCustomOverlay(t *testing.T) {
	seen := make(chan string, 16)
	m := newPromptTestInteractiveMode(t, seen)

	// Open and close inside an active custom overlay (issue #664).
	endCustom := m.newRunner.BeginUIPrompt(extension.UIPromptKindCustom, "")
	ms := tui.NewModelSelectorComponent(m.tuiInst, nil, modelSelectorRuntime{m: m, registry: m.modelRegistryOrDefault(), ctx: context.Background()}, nil, nil, nil, "", nil, nil)
	done := m.showModelSelector(ms)
	done()
	done() // idempotent: must not emit a second end event
	endCustom()

	got := drainPromptEvents(t, seen, 4)
	want := []string{"start:custom", "start:select", "end:select", "end:custom"}
	if !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	select {
	case extra := <-seen:
		t.Fatalf("unexpected extra prompt event %q", extra)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestNativeSelectorUIPromptEvents_ConfirmSameValueAndCancel(t *testing.T) {
	seen := make(chan string, 16)
	m := newPromptTestInteractiveMode(t, seen)

	items := []tui.SelectItem{{Value: "medium", Label: "medium"}, {Value: "high", Label: "high"}}
	runSelect := func(input string) (cancelled bool) {
		t.Helper()
		ch := make(chan []byte, 1)
		ch <- []byte(input)
		m.modalInputCh = ch
		sel := tui.NewSelectSubmenu("Thinking", "", items, "medium")
		_, ok := m.runEditorSlotSelectSubmenu(sel)
		return !ok
	}

	// Same-value / no-op (Enter on initial item).
	if runSelect("\r") {
		t.Fatal("same-value selection reported cancelled")
	}
	// Cancel (Esc).
	if !runSelect("\x1b") {
		t.Fatal("Esc did not cancel selector")
	}
	// Tree selector cancel (Esc).
	ch := make(chan []byte, 1)
	ch <- []byte("\x1b")
	m.modalInputCh = ch
	ts := tui.NewTreeSelectorComponent("t", warmTreeRoots(nil))
	if _, ok := m.runEditorSlotTreeSelector(ts); ok {
		t.Fatal("Esc did not cancel tree selector")
	}

	got := drainPromptEvents(t, seen, 6)
	want := []string{"start:select", "end:select", "start:select", "end:select", "start:select", "end:select"}
	if !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
}
