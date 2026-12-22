//go:build !pig_strip_node_extensions

package subprocess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
)

func loadSegmentMembers(t *testing.T, h *Host, root string, sources ...string) []extension.Extension {
	t.Helper()
	nodeCellRequireNode(t)
	t.Cleanup(func() { h.Shutdown("test done") })
	configs := make([]ExtConfig, len(sources))
	for i, source := range sources {
		name := fmt.Sprintf("member-%d", i)
		path := filepath.Join(root, name+".mjs")
		write(t, path, source)
		configs[i] = ExtConfig{Name: name, Source: path, Enabled: true, SupervisorConfig: SupervisorConfig{MaxCrashes: 1}}
	}
	loaded, errs := h.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != len(configs) {
		t.Fatalf("loaded %d extensions: %v", len(loaded), errs)
	}
	return loaded
}

func TestCellSegmentInputSnapshotAndFailure(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	loaded := loadSegmentMembers(t, h, root,
		`export default pi => {
  pi.on('input', async (e, ctx) => {
    ctx.leak = e.leak = true;
    await Promise.resolve();
    return {action:'transform',text:e.text+'a',images:[{type:'image',data:'new',mimeType:'image/png',private:1}]};
  });
  pi.on('input', (e,ctx) => {
    if (ctx.leak || e.leak || e.images[0].private || e.images[0].data !== 'new') throw Error('leak');
    e.images[0].data = 'changed';
    return {toJSON(key) { if (key !== 'result') throw Error('key'); return {action:'transform',text:e.text+'b'}; }};
  });
}`,
		`export default pi => {
  let first = true;
  pi.on('input', async (e,ctx) => {
    await new Promise(resolve => setImmediate(resolve));
    if (ctx.leak || e.leak || e.images[0].data !== 'new' || e.streamingBehavior !== 'steer') throw Error('wrong input');
    if (first) {
      first = false;
      off();
      pi.on('input', ev => ({action:'transform',text:ev.text+'new'}));
      throw Error('member failed');
    }
    return {action:'transform',text:e.text+'c',images:[]};
  });
  const off = pi.on('input', e => ({action:'transform',text:e.text+'old'}));
}`,
		`export default pi => pi.on('input', e => ({action:'transform', text:e.text+':' + (e.images?.[0]?.data ?? 'empty')}));`)
	runner := inproc.NewRunner(loaded, root)
	var failures []extension.ExtensionError
	runner.AddErrorListener(func(err *extension.ExtensionError) { failures = append(failures, *err) })
	for i, want := range []string{"xabold:new", "xabcnew:empty"} {
		got, err := runner.EmitInput(t.Context(), "x", []extension.ImageContent{{Data: "original", MimeType: "image/jpeg"}}, "interactive", "steer")
		result, ok := got.(extension.InputEventResultTransform)
		if err != nil || !ok || result.Text != want || result.Images == nil || (i == 0 && (len(result.Images) != 1 || result.Images[0].Data != "new")) || (i == 1 && len(result.Images) != 0) {
			t.Fatalf("dispatch %d: result %#v, err %v, failures %+v", i, got, err, failures)
		}
	}
	if len(failures) != 1 || failures[0].ExtensionPath != loaded[1].Path || failures[0].Error != "member failed" || !strings.Contains(failures[0].Stack, "member-1.mjs") {
		t.Fatalf("failure ownership: %+v", failures)
	}
}

func TestCellSegmentMessageUpdateReplicas(t *testing.T) {
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	var mu sync.Mutex
	var frames []string
	h.SetOutboundObserver(func(name string, raw []byte) {
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Error(err)
			return
		}
		if req := env.Request; req != nil && req.Event == "message_update" {
			kind := "whole"
			if req.Stream != nil {
				kind = "keyframe"
				if req.Stream.Base != 0 {
					kind = "delta"
				}
			}
			mu.Lock()
			frames = append(frames, name+":"+kind)
			mu.Unlock()
		}
	})
	const source = `import {appendFileSync} from 'node:fs';
export default pi => pi.on('message_update', async e => {
  const name = %q;
  await Promise.resolve();
  const text = e.message.content[0].text;
  const partial = e.assistantMessageEvent.partial.content[0].text;
  appendFileSync(new URL('./effects',import.meta.url), name+':'+text+':'+partial+':'+(e.note ?? '-')+'\n');
  e.message.content[0].text = 'poison';
  if (name === 'b' && text === 'abc') { e.note = 'edited'; throw Error('edit and throw'); }
});`
	loaded := loadSegmentMembers(t, h, root, fmt.Sprintf(source, "a"), fmt.Sprintf(source, "b"), fmt.Sprintf(source, "c"))
	runner := inproc.NewRunner(loaded, root)
	var failures []string
	runner.AddErrorListener(func(err *extension.ExtensionError) { failures = append(failures, err.Error) })
	var want strings.Builder
	for _, text := range []string{"a", "ab", "abc", "abcd"} {
		message := ai.AssistantMessage{API: "openai-completions", Provider: "p", Model: "m", Timestamp: 1700000000000, StopReason: ai.StopReasonStop, Content: []ai.AssistantContentBlock{ai.TextContent{Text: text}}}
		event := assistantEvent(message, func(p *ai.AssistantMessage) any {
			return ai.TextDeltaEvent{ContentIndex: 0, Delta: text[len(text)-1:], Partial: p}
		})
		if _, err := runner.Emit(t.Context(), event); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"a", "b", "c"} {
			note := "-"
			if text == "abc" && name == "c" {
				note = "edited"
			}
			fmt.Fprintf(&want, "%s:%s:%s:%s\n", name, text, text, note)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "effects"))
	if err != nil || string(data) != want.String() || !slices.Equal(failures, []string{"edit and throw"}) {
		t.Fatalf("deliveries %q, err %v, failures %v", data, err, failures)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(frames, []string{"member-0:keyframe", "member-0:delta", "member-0:delta", "member-2:whole", "member-0:keyframe"}) {
		t.Fatalf("message stream frames: %v", frames)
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

const segmentDialogSource = `export default pi => pi.on('input', async (e,ctx) => { await ctx.ui.input(e.text); });`
const segmentTransformSource = `export default pi => pi.on('input', e => ({action:'transform',text:e.text+'a'}));`

func TestCellSegmentCancelReachesMemberDialog(t *testing.T) {
	testSegmentDialogCancellation(t, segmentTransformSource, segmentDialogSource)
}

func TestCellSegmentCancelReachesLeaderDialog(t *testing.T) {
	testSegmentDialogCancellation(t, segmentDialogSource, segmentTransformSource)
}

func testSegmentDialogCancellation(t *testing.T, first, second string) {
	t.Helper()
	checkNodeCellGoroutinesOnCleanup(t)
	root := t.TempDir()
	h := NewHostWithConfigRoot(root, t.TempDir())
	dialog := &segmentDialog{UIContext: extension.NoopUIContext, entered: make(chan context.Context, 1)}
	bridge := NewUIBridge(nil)
	bridge.SetUIContext(dialog)
	h.SetUIBridge(bridge)
	loaded := loadSegmentMembers(t, h, root, first, second)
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
