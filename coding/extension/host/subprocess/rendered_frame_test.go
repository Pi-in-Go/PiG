package subprocess_test

import (
	"bytes"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
	"github.com/MichaelKinsy/PiG/tui"
)

type renderedFrameFakeUI struct {
	extension.UIContext
}

func TestRenderedFrameStreamSubscribesReceivesAndUnsubscribes(t *testing.T) {
	var (
		mu      sync.Mutex
		frames  []sdk.RenderedFrame
		frameCh = make(chan sdk.RenderedFrame, 8)
		unsubFn func()
		subErr  error
	)

	recServe := func(conn net.Conn) error {
		defer func() { _ = conn.Close() }()
		return sdk.ServeFactory(conn, func() *sdk.Extension {
			ext := sdk.New("recorder")
			ext.Command("start-rec", "subscribe to rendered frames", func(ctx sdk.Context, _ string) error {
				unsubFn, subErr = ctx.OnRenderedFrame(func(frame sdk.RenderedFrame) {
					mu.Lock()
					frames = append(frames, frame)
					mu.Unlock()
					select {
					case frameCh <- frame:
					default:
					}
				})
				return subErr
			})
			ext.Command("stop-rec", "unsubscribe from rendered frames", func(_ sdk.Context, _ string) error {
				if unsubFn != nil {
					unsubFn()
				}
				return nil
			})
			return ext
		})
	}

	subprocess.SetFusedResolver(unregisterTestFusedResolver{serves: map[string]func(net.Conn) error{
		"recorder": recServe,
	}})
	t.Cleanup(func() { subprocess.SetFusedResolver(nil) })

	host := subprocess.NewHost(t.TempDir())
	t.Cleanup(func() { host.Shutdown("test") })
	bridge := subprocess.NewUIBridge(nil)
	bridge.SetUIContext(renderedFrameFakeUI{UIContext: extension.NoopUIContext})
	host.SetUIBridge(bridge)

	var out bytes.Buffer
	screen := tui.NewWithOutput(&out, 40, 10)
	text := tui.NewText("hello frame 1")
	screen.Add(text)

	// Wire the bridge's subscription observer directly to the TUI renderer,
	// mirroring InteractiveMode.attachSubprocess.
	var activeTransitions []bool
	bridge.SetRenderedFrameSubObserver(func(active bool) {
		activeTransitions = append(activeTransitions, active)
		if active {
			screen.SetOnRenderedFrame(bridge.BroadcastRenderedFrame)
		} else {
			screen.SetOnRenderedFrame(nil)
		}
	})

	exts, errs := host.LoadAll(t.Context(), []subprocess.ExtConfig{
		{Name: "recorder", Path: "builtin:recorder", Enabled: true},
	})
	if len(errs) != 0 {
		t.Fatalf("host.LoadAll: %v", errs)
	}
	runner := inproc.NewRunner(exts, t.TempDir(), host.Runtime())
	t.Cleanup(func() { runner.Invalidate("") })

	runCmd := func(name string) {
		t.Helper()
		for _, cmd := range runner.Commands() {
			if cmd.Name == name {
				if err := cmd.Handler(context.Background(), ""); err != nil {
					t.Fatalf("command %s: %v", name, err)
				}
				return
			}
		}
		t.Fatalf("command %s not found", name)
	}

	// Render before subscribing: no frames delivered.
	screen.Render()
	if len(frameCh) != 0 {
		t.Fatalf("received frame before subscribing")
	}

	// Subscribe and render a new frame.
	runCmd("start-rec")
	text.SetText("hello frame 2")
	screen.Render()

	select {
	case got := <-frameCh:
		if got.Width != 40 || got.Height != 10 {
			t.Errorf("frame size = %dx%d, want 40x10", got.Width, got.Height)
		}
		joined := strings.Join(got.Lines, "\n")
		if !strings.Contains(joined, "hello frame 2") {
			t.Errorf("frame lines missing %q: %q", "hello frame 2", joined)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for rendered frame")
	}

	// Unsubscribe and render again: no further frames delivered, observer transitioned back to false.
	runCmd("stop-rec")
	text.SetText("hello frame 3")
	screen.Render()
	time.Sleep(50 * time.Millisecond)

	mu.Lock()
	count := len(frames)
	mu.Unlock()
	if count != 1 {
		t.Errorf("received %d frames after unsubscribe, want 1", count)
	}
	if len(activeTransitions) < 3 || activeTransitions[0] != false || activeTransitions[1] != true || activeTransitions[2] != false {
		t.Errorf("activeTransitions = %v, want [false true false]", activeTransitions)
	}
}
