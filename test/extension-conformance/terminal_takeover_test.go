package extensionconformance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

// The UIs of these tests have a terminal to hand over, as the interactive mode does.
func init() { subprocess.EnableTerminalHandoff() }

// takeoverExtension registers a command named by name that takes the terminal over with Pi's TuiAltScreen, and one that reads pi-tui's key state.
const takeoverExtension = `
import { TuiAltScreen, isKittyProtocolActive } from "@earendil-works/pi-tui";
const name = %NAME%;
// takeOver stops the TUI and draws an alternate screen on its terminal until "q".
function takeOver(tui, terminal, seen, done) {
  tui.stop({ preserveScreen: true });
  const alt = new TuiAltScreen(terminal, false, undefined, {});
  const component = {
    render: () => ["ALT " + name],
    handleInput(data) {
      if (data !== "q") return void seen.push(data);
      alt.stop({ preserveScreen: true });
      tui.start();
      done();
    },
    invalidate() {},
  };
  alt.addChild(component);
  alt.setFocus(component);
  alt.start();
}
export default function (pi) {
  pi.registerCommand(name + "-kitty", { handler: async (_args, ctx) => ctx.ui.notify(name + " kitty " + isKittyProtocolActive()) });
  // As pi-extensible-workflows' /agents (openAgentsWorkspace): an overlay whose factory returns its component first and stops the TUI in a microtask, after
  // the ui.custom call was sent, with a proxy of tui.terminal that wraps start's callbacks.
  pi.registerCommand(name + "-later", { handler: async (_args, ctx) => {
    const seen = [];
    await ctx.ui.custom((tui, _theme, _keybindings, done) => {
      queueMicrotask(() => takeOver(tui, new Proxy(tui.terminal, {
        get(target, key) {
          if (key === "start") return (onInput, onResize) => target.start((data) => onInput(data), () => onResize());
          const value = Reflect.get(target, key);
          return typeof value === "function" ? (...args) => Reflect.apply(value, target, args) : value;
        },
      }), seen, done));
      return { render: () => ["opening " + name], invalidate() {} };
    }, { overlay: true });
    ctx.ui.notify(name + " later left " + seen.join(""));
  } });
  pi.registerCommand(name, {
    handler: async (_args, ctx) => {
      const seen = [];
      try {
        await ctx.ui.custom((tui, _theme, _keybindings, done) => {
          takeOver(tui, tui.terminal, seen, done);
          return { render: () => [], invalidate() {} };
        });
        ctx.ui.notify(name + " left " + seen.join("") + " pid " + process.pid);
      } catch (error) {
        ctx.ui.notify(name + " refused " + error.message);
      }
    },
  });
}
`

// takeoverUI is the interactive UI's side of the terminal handoff, holding the terminal for whichever extension stopped the TUI.
type takeoverUI struct {
	*recordingUI
	started chan func(string, bool) <-chan struct{}
	// resumed, when set, takes the type-ahead of each tui.start().
	resumed chan []string

	mu       sync.Mutex
	overlays []*controllableOverlay
}

func (u *takeoverUI) SuspendExtensionTerminal(context.Context, bool) (func(context.Context, func() []string) (int, int, error), error) {
	return func(_ context.Context, untaken func() []string) (int, int, error) {
		typeAhead := untaken()
		if u.resumed != nil {
			u.resumed <- typeAhead
		}
		return 100, 30, nil
	}, nil
}

func (u *takeoverUI) WriteHandedOffTerminal(string) {}

func (u *takeoverUI) StartExtensionTerminal(_ context.Context, onInput func(string, bool) <-chan struct{}, _ func(int, int)) (int, int, error) {
	u.started <- onInput
	return 100, 30, nil
}

func (u *takeoverUI) StopExtensionTerminal(context.Context) error { return nil }
func (u *takeoverUI) DrainExtensionTerminal(context.Context, time.Duration, time.Duration) error {
	return nil
}
func (u *takeoverUI) RestoreExtensionTerminal(context.Context, string, string) error { return nil }

// RunRemoteOverlay keeps a custom component mounted until it, or the test as the host, closes it.
func (u *takeoverUI) RunRemoteOverlay(_ extension.RemoteOverlayOptions, _ extension.RemoteOverlayHost, onHandle func(extension.RemoteOverlayHandle)) (any, bool) {
	overlay := &controllableOverlay{changed: make(chan struct{}, 1), closed: make(chan struct{})}
	u.mu.Lock()
	u.overlays = append(u.overlays, overlay)
	u.mu.Unlock()
	onHandle(overlay)
	<-overlay.closed
	return overlay.result, true
}

// takeoverHost runs the commands of the loaded extensions over a host whose interactive UI is a takeoverUI.
type takeoverHost struct {
	host   *subprocess.Host
	bridge *subprocess.UIBridge
	ctx    context.Context
	// run starts a command; its channel is closed when the handler returned.
	run      func(command string) <-chan error
	finished func(done <-chan error)
	started  func() func(string, bool) <-chan struct{}
	// notified waits for a notification that starts with prefix.
	notified func(prefix string) string
}

// newTakeoverHost loads one extension on a connection of its own, and several in the cells they share.
func newTakeoverHost(t *testing.T, ui *takeoverUI, configs ...subprocess.ExtConfig) takeoverHost {
	t.Helper()
	bridge := subprocess.NewUIBridge(hostEffects.notify)
	bridge.SetUIContext(ui)
	bridge.SetNotifyFunc(ui.RecordNotify)
	bridge.SetActions(conformanceActions(&[]string{}))
	h := subprocess.NewHost(harnessHostCwd(t))
	h.SetMode(harnessHostMode())
	h.SetHostInfo(conformanceHostInfo)
	h.ShareCells(conformanceCellRegistry)
	h.SetUIBridge(bridge)
	t.Cleanup(func() { h.Shutdown("test done") })
	var extensions []extension.Extension
	if len(configs) > 1 {
		loaded, errs := h.LoadAll(context.Background(), configs)
		if len(errs) != 0 || len(loaded) != len(configs) {
			t.Fatalf("packed load: %d loaded, %v", len(loaded), errs)
		}
		extensions = loaded
	} else {
		loaded, err := h.Load(context.Background(), configs[0])
		if err != nil {
			t.Fatal(err)
		}
		extensions = []extension.Extension{*loaded}
	}
	runner := inproc.NewRunner(extensions, t.TempDir())
	bridge.SetUIPromptScope(runner)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	return takeoverHost{
		host:   h,
		bridge: bridge,
		ctx:    ctx,
		run: func(command string) <-chan error {
			registered, ok := findCommand(runner, command)
			if !ok {
				t.Fatalf("command %s is not registered", command)
			}
			done := make(chan error, 1)
			go func() { done <- registered.Handler(ctx, "") }()
			return done
		},
		finished: func(done <-chan error) {
			t.Helper()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatalf("the command did not return; notified %q", ui.Recorded())
			}
		},
		started: func() func(string, bool) <-chan struct{} {
			t.Helper()
			select {
			case onInput := <-ui.started:
				return onInput
			case <-ctx.Done():
				t.Fatalf("no takeover started its terminal; notified %q", ui.Recorded())
				return nil
			}
		},
		notified: func(prefix string) string {
			t.Helper()
			var found string
			if !awaitCondition(testbudget.Context(t), func() bool {
				for _, message := range ui.Recorded() {
					if strings.HasPrefix(message, prefix) {
						found = message
					}
				}
				return found != ""
			}) {
				t.Fatalf("notified %q, want %q", ui.Recorded(), prefix)
			}
			return found
		},
	}
}

// A Node extension takes the terminal over the same way on a connection of its own and in a packed cell it shares with a sibling that does the same: only the
// takeover that stopped the TUI reads it, and a former one that leaves late leaves pi-tui's key state, which the cell's members share, alone.
func TestNodeTerminalTakeoverIsolatedAndPacked(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping terminal takeover conformance in short mode (starts Node)")
	}
	for _, packed := range []bool{false, true} {
		name := "isolated"
		if packed {
			name = "packed"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := func(command string) subprocess.ExtConfig {
				path := filepath.Join(dir, command+".mjs")
				if err := os.WriteFile(path, []byte(strings.Replace(takeoverExtension, "%NAME%", `"`+command+`"`, 1)), 0o600); err != nil {
					t.Fatal(err)
				}
				return subprocess.ExtConfig{Name: command, Source: path, Enabled: true}
			}
			ui := &takeoverUI{recordingUI: newRecordingUI(&[]string{}, &[]string{}), started: make(chan func(string, bool) <-chan struct{}, 4)}
			configs := []subprocess.ExtConfig{source("first")}
			if packed {
				configs = append(configs, source("sibling"))
			}
			h := newTakeoverHost(t, ui, configs...)
			bridge, run, finished, notified := h.bridge, h.run, h.finished, h.notified
			started := func() func(string) {
				t.Helper()
				onInput := h.started()
				return func(data string) { onInput(data, false) }
			}

			// First, so that a terminal.start() that drops its callbacks fails here. The host is takeoverUI: this covers the order of the runtime's calls, not the mount of
			// an overlay over a stopped renderer, which TestExtensionTerminalHandoffOnPTY/reload-kept runs on the interactive mode.
			later := run("first-later")
			input := started()
			input("l")
			input("q")
			finished(later)
			if got := notified("first later left "); !strings.HasPrefix(got, "first later left l") {
				t.Errorf("the takeover that starts after its factory returned: %q", got)
			}

			first := run("first")
			input = started()
			input("a")
			if packed {
				finished(run("sibling"))
				if got := notified("sibling refused"); !strings.Contains(got, "already handed off") {
					t.Errorf("a sibling's takeover while the terminal is held: %q", got)
				}
			}
			input("b")
			input("q")
			finished(first)
			pid := notified("first left ab pid ")[len("first left ab pid "):]
			if !packed {
				return
			}
			second := run("sibling")
			input = started()
			input("c")
			input("q")
			finished(second)
			if got := notified("sibling left c pid "); got != "sibling left c pid "+pid {
				t.Fatalf("the members do not share a cell: %q, first ran in %s", got, pid)
			}

			// The host takes the first member's terminal back, the sibling takes over under Kitty, and only then does the first component close.
			mounted := func() []*controllableOverlay {
				ui.mu.Lock()
				defer ui.mu.Unlock()
				return ui.overlays
			}
			before := len(mounted())
			former := run("first")
			started()
			// The factory starts the terminal before the host mounts its component.
			waitFor(t, func() bool { return len(mounted()) > before })
			formerOverlay := mounted()[before]
			bridge.ResetExtensionUI()
			var current <-chan error
			var currentInput func(string, bool) <-chan struct{}
			waitFor(t, func() bool {
				// The take-back runs beside the reset; a takeover that arrives before it ends is refused.
				if current == nil {
					current = run("sibling")
				}
				select {
				case currentInput = <-ui.started:
					return true
				case <-current:
					current = nil
				default:
				}
				return false
			})
			currentInput("d", true)
			formerOverlay.Close(nil)
			finished(former)
			finished(run("sibling-kitty"))
			if got := notified("sibling kitty "); !strings.HasPrefix(got, "sibling kitty true") {
				t.Errorf("after the former takeover closed: %q", got)
			}
			currentInput("q", true)
			finished(current)
		})
	}
}

// typeAheadExtension restarts its terminal and leaves from inside onInput with keys queued behind, and takes a burst longer than the host keeps untaken.
const typeAheadExtension = `
export default function (pi) {
  pi.registerCommand("reenter", { handler: async (_args, ctx) => {
    const got = [];
    await ctx.ui.custom((tui, _theme, _keybindings, done) => {
      tui.stop();
      const second = (data) => {
        got.push("second " + data);
        if (data !== "q") return;
        tui.terminal.stop();
        tui.start();
        done();
      };
      tui.terminal.start((data) => {
        got.push("first " + data);
        // Busy while the keys behind arrive.
        if (data === "a") for (const end = Date.now() + 500; Date.now() < end;);
        if (data !== "r") return;
        tui.terminal.stop();
        tui.terminal.start(second, () => {});
      }, () => {});
      return { render: () => [], invalidate() {} };
    });
    ctx.ui.notify("reentered: " + got.join(", "));
  } });
  pi.registerCommand("burst", { handler: async (_args, ctx) => {
    let count = 0, inOrder = true;
    await ctx.ui.custom((tui, _theme, _keybindings, done) => {
      tui.stop();
      tui.terminal.start((data) => {
        if (data !== "q") return void (inOrder &&= data === String(count++ % 10));
        tui.terminal.stop();
        tui.start();
        done();
      }, () => {});
      return { render: () => [], invalidate() {} };
    });
    ctx.ui.notify("burst: " + count + " " + inOrder);
  } });
}
`

func TestNodeTerminalTypeAhead(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping terminal takeover conformance in short mode (starts Node)")
	}
	path := filepath.Join(t.TempDir(), "typeahead.mjs")
	if err := os.WriteFile(path, []byte(typeAheadExtension), 0o600); err != nil {
		t.Fatal(err)
	}
	ui := &takeoverUI{recordingUI: newRecordingUI(&[]string{}, &[]string{}), started: make(chan func(string, bool) <-chan struct{}, 4), resumed: make(chan []string, 4)}
	h := newTakeoverHost(t, ui, subprocess.ExtConfig{Name: "typeahead", Source: path, Enabled: true})
	ctx, run, finished, started, notified := h.ctx, h.run, h.finished, h.started, h.notified
	resumed := func() []string {
		t.Helper()
		select {
		case typeAhead := <-ui.resumed:
			return typeAhead
		case <-time.After(20 * time.Second):
			t.Fatalf("the terminal did not go back; notified %q", ui.Recorded())
			return nil
		}
	}

	reentered := run("reenter")
	input := started()
	for _, data := range []string{"a", "r", "b", "q", "x", "y"} {
		input(data, false)
	}
	if got := resumed(); !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("tui.start reads %q first, want the two keys the extension never took", got)
	}
	finished(reentered)
	// The recording UI appends the level, which is empty here.
	const want = "reentered: first a, first r, second b, second q:"
	if got := notified(want); got != want {
		t.Fatalf("notified %q, want %q", got, want)
	}
	<-ui.started // the restart inside onInput

	// More keys than the host keeps untaken arrive as fast as the reader can hand them over, as tmux send-keys sends them: the reader waits for room, and
	// the real runtime gets every one.
	burst := run("burst")
	input = started()
	const keys = 5 * 4096
	sendStart, held := time.Now(), 0
	for i := range keys + 1 {
		data := "q"
		if i < keys {
			data = strconv.Itoa(i % 10)
		}
		if full := input(data, false); full != nil {
			held++
			select {
			case <-full:
			case <-ctx.Done():
				t.Fatalf("key %d: the runtime took nothing", i)
			}
		}
	}
	if got := resumed(); len(got) != 0 {
		t.Errorf("the burst left %d keys untaken", len(got))
	}
	t.Logf("%d keys in %v, reader held %d times", keys, time.Since(sendStart), held)
	finished(burst)
	want2 := fmt.Sprintf("burst: %d true:", keys)
	if got := notified(want2); got != want2 {
		t.Fatalf("notified %q, want %q", got, want2)
	}
}

// withSessionTakeover takes the terminal over from a withSession callback: the tui.stop() belongs to the with_session request, so the replacement Session
// serves it, and the runtime sends the give-back with no parent, to the outgoing Host.
const withSessionTakeover = `
export default function (pi) {
  pi.registerCommand("replace", { handler: async (_args, ctx) => {
    await ctx.newSession({ withSession: async (next) => {
      await next.ui.custom((tui) => {
        tui.stop();
        tui.start();
        return { render: () => [], invalidate() {} };
      });
    } });
  } });
}
`

func TestNodeTerminalTakeoverInWithSession(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping terminal takeover conformance in short mode (starts Node)")
	}
	path := filepath.Join(t.TempDir(), "replace.mjs")
	if err := os.WriteFile(path, []byte(withSessionTakeover), 0o600); err != nil {
		t.Fatal(err)
	}
	config := subprocess.ExtConfig{Name: "replace", Source: path, Enabled: true}
	newUI := func() *takeoverUI {
		return &takeoverUI{recordingUI: newRecordingUI(&[]string{}, &[]string{}), resumed: make(chan []string, 4)}
	}
	outgoingUI, replacementUI := newUI(), newUI()
	outgoing, replacement := newTakeoverHost(t, outgoingUI, config), newTakeoverHost(t, replacementUI, config)
	outgoing.host.SetReplacementHost(func() *subprocess.Host { return replacement.host })
	outgoing.bridge.SetHostAction("newSession", func(_ context.Context, options *extension.NewSessionOptions) (extension.CancelledResult, error) {
		// As interactive mode replaces a Session: the outgoing one leaves the screen and goes stale, then withSession runs.
		outgoing.bridge.ResetExtensionUI()
		outgoing.bridge.SetUIContext(extension.NoopUIContext)
		outgoing.host.Invalidate("")
		return extension.CancelledResult{}, options.WithSession(&extension.ReplacedSessionContext{})
	})
	// The component stays mounted: the command returns only when the test's Hosts shut down.
	outgoing.run("replace")
	select {
	case <-replacementUI.resumed:
	case <-time.After(testbudget.Wait(t) / 4):
		t.Fatal("tui.start() in a withSession callback was answered and the replacement Session's UI stayed stopped")
	}
}
