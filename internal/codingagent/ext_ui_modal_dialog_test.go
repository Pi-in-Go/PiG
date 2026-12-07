// SPDX-License-Identifier: MIT

package codingagent

import (
	"strings"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/extensions/sdk/frontend"
	"github.com/MichaelKinsy/PiG/tui"
	"github.com/MichaelKinsy/PiG/tui/widthx"
)

type greedyKeyFrontendSession struct {
	fakeFrontendSession
	overlayCh chan frontend.Overlay
	sawInput  []string
}

func (s *greedyKeyFrontendSession) Apply(frame frontend.Frame) error {
	for _, op := range frame.Ops {
		if op.Region == frontend.RegionOverlay && op.Kind == frontend.Insert {
			if ov, ok := op.Node.(frontend.Overlay); ok {
				select {
				case s.overlayCh <- ov:
				default:
				}
			}
		}
	}
	return s.fakeFrontendSession.Apply(frame)
}

func (s *greedyKeyFrontendSession) HandleInput(data string) bool {
	s.sawInput = append(s.sawInput, data)
	return true // greedily swallows every key it is offered
}

// TestHostModalDialogBypassesFrontendKeyInterception verifies that
// ExtUIContext.ShowDialog mounts a capturing overlay with the requested
// backdrop, routes scroll and dismiss keys directly to the host modal without
// letting a greedy frontend HandleInput swallow them, and unmounts cleanly.
func TestHostModalDialogBypassesFrontendKeyInterception(t *testing.T) {
	sess := &greedyKeyFrontendSession{overlayCh: make(chan frontend.Overlay, 1)}
	surf := tui.NewTuiSurfaceWithSize(sess, 80, 24, nil)
	doc := tui.NewContainer()
	dock := tui.NewContainer()
	surf.SetLayout(doc, dock)
	surf.Start()

	m := &InteractiveMode{
		tuiInst:       surf,
		surface:       surf,
		chatContainer: doc,
		uiTaskCh:      make(chan func(), 16),
	}
	stopMain := make(chan struct{})
	defer close(stopMain)
	go func() {
		for {
			select {
			case fn := <-m.uiTaskCh:
				fn()
			case <-stopMain:
				return
			}
		}
	}()

	ui := &ExtUIContext{m: m}
	done := make(chan extension.ModalDialogResponse, 1)
	go func() {
		resp, err := ui.ShowDialog(t.Context(), extension.ModalDialogRequest{
			Title:    "Help",
			Lines:    []string{"line 1", "line 2", "line 3"},
			Backdrop: "dim",
		})
		if err != nil {
			t.Errorf("ShowDialog: %v", err)
		}
		done <- resp
	}()

	var ov frontend.Overlay
	select {
	case ov = <-sess.overlayCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for ShowDialog overlay")
	}
	if ov.Backdrop != frontend.OverlayBackdropDim || ov.NonCapturing {
		t.Fatalf("overlay = %+v, want backdrop=dim capturing", ov)
	}
	joined := widthx.StripAnsi(strings.Join(ov.Lines, "\n"))
	if !strings.Contains(joined, "Help") || !strings.Contains(joined, "line 1") {
		t.Fatalf("overlay lines missing title/body:\n%s", joined)
	}

	// Send scroll + dismiss keys through dispatchInputChunk; greedy frontend must NOT intercept them.
	m.runOnMain(t.Context(), func() {
		_ = m.dispatchInputChunk(t.Context(), "j", nil)
		_ = m.dispatchInputChunk(t.Context(), "\x1b", nil)
	})

	resp := <-done
	if !resp.Dismissed {
		t.Fatalf("ShowDialog response = %+v, want Dismissed=true", resp)
	}
	if len(sess.sawInput) != 0 {
		t.Fatalf("frontend HandleInput intercepted modal keys: %q", sess.sawInput)
	}
}
