package extensionconformance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
	codingagent "github.com/Pi-in-Go/PiG/internal/codingagent"
	"github.com/Pi-in-Go/PiG/internal/testbudget"
)

// editorComponentExtension shows Pi's own ExtensionEditorComponent in ctx.ui.custom.
const editorComponentExtension = `
import { ExtensionEditorComponent } from "@earendil-works/pi-coding-agent";
export default function (pi) {
  pi.registerCommand("notes", { handler: async (_args, ctx) => {
    const text = await ctx.ui.custom((tui, _theme, keybindings, done) =>
      new ExtensionEditorComponent(tui, keybindings, "Notes", "draft", done, () => done("cancelled"), undefined, "my-editor --wait"));
    ctx.ui.notify("submitted " + text + " pid " + process.pid);
  } });
}
`

type editorAnswer struct {
	content *string
	failure string
}

// editorUI is the interactive UI of a host whose external editor the test answers when it likes.
type editorUI struct {
	*takeoverUI
	mounted chan *editorOverlay
	asked   chan [2]string
	answer  chan editorAnswer
}

// editorOverlay is one mounted custom component: where the host's input goes and what it last drew.
type editorOverlay struct {
	*controllableOverlay
	input extension.RemoteOverlayHost
	lines chan []string
}

func (o *editorOverlay) UpdateLines(lines []string) {
	select {
	case <-o.lines:
	default:
	}
	o.lines <- lines
}

func (u *editorUI) RunRemoteOverlay(_ extension.RemoteOverlayOptions, input extension.RemoteOverlayHost, onHandle func(extension.RemoteOverlayHandle)) (any, bool) {
	overlay := &editorOverlay{controllableOverlay: &controllableOverlay{changed: make(chan struct{}, 1), closed: make(chan struct{})}, input: input, lines: make(chan []string, 1)}
	onHandle(overlay)
	u.mounted <- overlay
	<-overlay.closed
	return overlay.result, true
}

func (u *editorUI) RunExternalEditor(ctx context.Context, command, content string) (*string, string, error) {
	u.asked <- [2]string{command, content}
	select {
	case answer := <-u.answer:
		return answer.content, answer.failure, nil
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
}

// Pi's ExtensionEditorComponent opens the external editor with a ui.custom TUI, whose process has no terminal for it: the host runs it. The process lives on, what
// was typed while the host had not yet taken the terminal follows the edit in order, and the next key arrives. Without the host route the component ends the
// process: stopForExternalEditor reads tui.children, which a ui.custom TUI does not have.
func TestNodeTerminalExternalEditorOfAComponent(t *testing.T) {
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
			write := func(command, source string) subprocess.ExtConfig {
				path := filepath.Join(dir, command+".mjs")
				if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
					t.Fatal(err)
				}
				return subprocess.ExtConfig{Name: command, Source: path, Enabled: true}
			}
			configs := []subprocess.ExtConfig{write("notes", editorComponentExtension)}
			if packed {
				configs = append(configs, write("sibling", `export default function () {}`))
			}
			ui := &editorUI{
				takeoverUI: &takeoverUI{recordingUI: newRecordingUI(&[]string{}, &[]string{})},
				mounted:    make(chan *editorOverlay, 2),
				asked:      make(chan [2]string, 2),
				answer:     make(chan editorAnswer),
			}
			h := newTakeoverHost(t, ui.takeoverUI, configs...)
			h.bridge.SetUIContext(ui)
			keybindings := codingagent.DefaultKeybindingsManager().ExtensionKeybindingTable()
			h.bridge.SetKeybindingsFunc(func() any { return keybindings })

			// mount runs the command and returns its component once it has drawn.
			mount := func() (*editorOverlay, <-chan error) {
				t.Helper()
				done := h.run("notes")
				select {
				case overlay := <-ui.mounted:
					return overlay, done
				case err := <-done:
					t.Fatalf("the command ended before its component was mounted: %v; notified %q", err, ui.Recorded())
				case <-h.ctx.Done():
					t.Fatalf("no component was mounted; notified %q", ui.Recorded())
				}
				return nil, nil
			}
			overlay, done := mount()
			var last []string // the newest frame taken; a later shows may find its text there already
			shows := func(want string) {
				t.Helper()
				ctx := testbudget.Context(t)
				for !strings.Contains(strings.Join(last, "\n"), want) {
					select {
					case last = <-overlay.lines:
					case <-ctx.Done():
						t.Fatalf("the component never showed %q, last drew %q; notified %q", want, last, ui.Recorded())
					}
				}
			}
			keys := func(all ...string) {
				for _, key := range all {
					overlay.input.OnInput(key)
				}
			}
			const ctrlG, enter = "\x07", "\r"
			open := func(content string) {
				t.Helper()
				keys(ctrlG)
				select {
				case got := <-ui.asked:
					if want := [2]string{"my-editor --wait", content}; got != want {
						t.Fatalf("the host was asked for %q, want %q", got, want)
					}
				case <-h.ctx.Done():
					t.Fatalf("the host was not asked for its editor; notified %q", ui.Recorded())
				}
			}
			finish := func(answer editorAnswer) {
				t.Helper()
				select {
				case ui.answer <- answer:
				case <-h.ctx.Done():
					t.Fatal("the editor call is gone")
				}
			}

			shows("draft")
			open("draft")
			keys("a", "b")
			edited := "edited "
			finish(editorAnswer{content: &edited})
			keys("c")
			shows("edited abc")

			// A failed editor leaves the text and says so.
			open("edited abc")
			keys("d")
			finish(editorAnswer{failure: "External editor exited with code 3; prompt unchanged"})
			shows("External editor exited with code 3")
			shows("edited abcd")

			// An editor key among the held ones holds what follows it until that edit returns.
			open("edited abcd")
			keys("e", ctrlG, "f")
			finish(editorAnswer{})
			select {
			case got := <-ui.asked:
				if got[1] != "edited abcde" {
					t.Fatalf("the second edit got %q", got[1])
				}
			case <-h.ctx.Done():
				t.Fatal("the held editor key opened nothing")
			}
			second := "second "
			finish(editorAnswer{content: &second})
			shows("second f")

			keys(enter)
			h.finished(done)
			first := h.notified("submitted second f pid ")

			// The same process serves the next component.
			overlay, done = mount()
			keys("!", enter)
			h.finished(done)
			if next := h.notified("submitted draft! pid "); strings.TrimPrefix(next, "submitted draft! pid ") != strings.TrimPrefix(first, "submitted second f pid ") {
				t.Fatalf("the extension process changed: %q then %q", first, next)
			}
		})
	}
}
