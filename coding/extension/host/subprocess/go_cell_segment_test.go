package subprocess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/internal/testenv"
)

// A tail that makes host calls must use its own context. A failed tail must
// leave the earlier transform committed and the next callback runnable once.
func TestGoCellSegmentGeneration(t *testing.T) {
	const source = `package ext
import (
	"errors"
	"sync/atomic"
	"github.com/Pi-in-Go/PiG/extensions/sdk"
)
func Extension() *sdk.Extension {
	const name = %q
	e := sdk.New(name)
	var stream atomic.Value
	stream.Store("")
	e.OnEvent("message_update", func(ctx sdk.Context, event map[string]any) (any, error) {
		block := event["message"].(map[string]any)["content"].([]any)[0].(map[string]any)
		stream.Store(block["text"].(string))
		block["text"] = "private"
		return nil, nil
	})
	e.OnEvent("input", func(ctx sdk.Context, event map[string]any) (any, error) {
		text := event["text"].(string)
		if name == "b" {
			if text == "fail:a/v/ab" { return nil, errors.New("middle failed") }
			if text == "x:a//ab" { _, _, err := ctx.Input("cancel", ""); return nil, err }
			if _, err := ctx.GetSessionName(); err != nil { return nil, err }
		}
		return map[string]any{"action":"transform", "text":text+":"+name+"/"+ctx.SessionName()+"/"+stream.Load().(string)}, nil
	})
	return e
}`
	var configs []ExtConfig
	for _, name := range []string{"a", "b", "c"} {
		cfg := sharedGoFactory(t, name)
		if err := os.WriteFile(filepath.Join(cfg.Source, "ext.go"), fmt.Appendf(nil, source, name), 0o644); err != nil {
			t.Fatal(err)
		}
		configs = append(configs, cfg)
	}
	testNativeCellSegment(t, configs)
}

func testNativeCellSegment(t *testing.T, configs []ExtConfig) {
	t.Helper()
	baseline := testenv.BaselineGoroutines()
	t.Cleanup(func() { baseline.RequireEnded(t, goroutineGrace) })
	root, config := t.TempDir(), t.TempDir()
	registry := NewCellRegistry()
	t.Cleanup(registry.Close)
	h := NewHostWithConfigRoot(root, config)
	h.ShareCells(registry)
	t.Cleanup(func() { h.Shutdown("test done") })
	var session atomic.Value
	session.Store("initial")
	bridge := NewUIBridge(func() {})
	dialog := &segmentDialog{UIContext: extension.NoopUIContext, entered: make(chan context.Context, 1)}
	bridge.SetUIContext(dialog)
	bridge.SetActions(&HostCallbacks{GetSessionID: func() string { return "same" }, GetSessionName: func() string { return session.Load().(string) }})
	h.SetUIBridge(bridge)
	var frames, updates atomic.Int32
	h.SetOutboundObserver(func(_ string, frame []byte) {
		var env Envelope
		if err := json.Unmarshal(frame, &env); err != nil {
			t.Error(err)
			return
		}
		if req := env.Request; req != nil && (req.Event == "input" || req.Event == "message_update") {
			frames.Add(1)
		}
		if env.Notify != nil && env.Notify.Method == "state_update" {
			updates.Add(1)
		}
	})
	loadShared(t, h, configs)
	original := memberShare(t, h, "a")
	for _, level := range []string{"v", ""} {
		if level == "" {
			if _, err := h.Reload(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if original == nil || original.mux == nil || memberShare(t, h, "c") != original {
			t.Fatal("expected one retained multiplexed process")
		}
		runner := inproc.NewRunner(h.Extensions(), root)
		var failed []string
		runner.AddErrorListener(func(e *extension.ExtensionError) { failed = append(failed, e.Error) })
		// A member joins a segment only once its runtime has handled ready, which the load does not wait for. Until then its handlers get an ordinary request, so the exact counts below start after one input reached every member in one request.
		for deadline := time.Now().Add(30 * time.Second); ; {
			frames.Store(0)
			if _, err := runner.EmitInput(t.Context(), "ready", nil, "rpc", ""); err != nil {
				t.Fatal(err)
			}
			if frames.Load() == 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("one input still takes %d requests", frames.Load())
			}
		}
		session.Store(level)
		frames.Store(0)
		updates.Store(0)
		check := func(text, want string) {
			t.Helper()
			got, err := runner.EmitInput(t.Context(), text, nil, "rpc", "")
			result, ok := got.(extension.InputEventResultTransform)
			if err != nil || !ok || result.Text != want {
				t.Fatalf("got %#v, %v; want %q; errors: %v", got, err, want, failed)
			}
		}
		// A retained process must not carry the last generation's message into this factory.
		check("new", "new:a/"+level+"/:b/"+level+"/:c/"+level+"/")
		for _, text := range []string{"a", "ab"} {
			msg := ai.AssistantMessage{API: "openai-completions", Model: "m", Provider: "p", Content: []ai.AssistantContentBlock{ai.TextContent{Text: text}}}
			event := assistantEvent(msg, func(p *ai.AssistantMessage) any {
				return ai.TextDeltaEvent{ContentIndex: 0, Delta: text[len(text)-1:], Partial: p}
			})
			if _, err := runner.Emit(t.Context(), event); err != nil {
				t.Fatal(err)
			}
		}
		check("ok", "ok:a/"+level+"/ab:b/"+level+"/ab:c/"+level+"/ab")
		if frames.Load() != 4 || updates.Load() != 1 || len(failed) != 0 {
			t.Fatalf("two updates and two inputs after rename: %d requests, %d state publications, errors %v", frames.Load(), updates.Load(), failed)
		}
		if level == "v" {
			check("fail", "fail:a/v/ab:c/v/ab")
			if !slices.Equal(failed, []string{"middle failed"}) {
				t.Fatalf("failed member: %v", failed)
			}
		}
	}
	// Two live admissions have independent handler state and cancellation
	// even when they use the same member names and request counters.
	peer := NewHostWithConfigRoot(root, config)
	peer.ShareCells(registry)
	t.Cleanup(func() { peer.Shutdown("test done") })
	other := NewUIBridge(func() {})
	other.SetActions(&HostCallbacks{GetSessionID: func() string { return "peer" }, GetSessionName: func() string { return "other" }})
	peer.SetUIBridge(other)
	loadShared(t, peer, configs)
	if memberShare(t, peer, "a") != original {
		t.Fatal("second host did not join the retained process")
	}
	assertSegmentDialogCancellation(t, dialog, h.Extensions(), root)
	result, err := inproc.NewRunner(peer.Extensions(), root).EmitInput(t.Context(), "peer", nil, "rpc", "")
	if transformed, ok := result.(extension.InputEventResultTransform); err != nil || !ok || transformed.Text != "peer:a/other/:b/other/:c/other/" {
		t.Fatalf("other admission after cancellation: %#v, %v", result, err)
	}
}

type segmentDialog struct {
	extension.UIContext
	entered chan context.Context
}

func (d *segmentDialog) Input(ctx context.Context, _, _ string, _ extension.ExtensionUIDialogOptions) (string, error) {
	d.entered <- ctx
	<-ctx.Done()
	return "", ctx.Err()
}

func assertSegmentDialogCancellation(t *testing.T, dialog *segmentDialog, loaded []extension.Extension, root string) {
	t.Helper()
	called := make(chan struct{}, 1)
	native := extension.Extension{Path: "native"}
	native.AddEventHandler("input", 1, func(...any) (any, error) { called <- struct{}{}; return nil, nil })
	runner := inproc.NewRunner(append(loaded, native), root)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runner.EmitInput(ctx, "x", nil, "interactive", "")
		done <- err
	}()
	select {
	case input := <-dialog.entered:
		if input.Err() != nil {
			t.Fatal("dialog started without a live request")
		}
		cancel()
		select {
		case <-input.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("cancellation did not reach the member's host call")
		}
	case err := <-done:
		t.Fatalf("dispatch returned before the dialog: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("dispatch error %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("dispatch did not return after dialog cancellation")
	}
	if len(called) != 0 {
		t.Fatal("dispatch continued past the unconfirmed segment")
	}
}
