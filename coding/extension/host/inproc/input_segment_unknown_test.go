package inproc

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/internal/eventsegment"
)

// TestEmitInput_UnknownSegmentContinuesTrailingExtensions verifies that an
// unconfirmed segmented "input" failure (e.g. process crash while ctx is active)
// records errors for every offered handler in the segment, skips replaying the
// remaining offered handlers, and still dispatches unrelated trailing
// extensions — matching EmitBeforeAgentStart and EmitBoundary.
func TestEmitInput_UnknownSegmentContinuesTrailingExtensions(t *testing.T) {
	var offeredSecondRan atomic.Int32
	var trailingSaw string

	extA := extension.Extension{Path: "/ext/cell-a"}
	eventsegment.Register(&extA, "input", eventsegment.Step{
		Route: &eventsegment.Route{Owner: "cell-a", Connection: "conn-1", Stream: 1, HandlerID: 0},
		Handler: func(args ...any) (any, error) {
			cursor := args[2].(*eventsegment.Cursor)
			cursor.Unknown = true
			cursor.Offered = 2
			return nil, errors.New("cell crashed")
		},
	})

	extB := extension.Extension{Path: "/ext/cell-b"}
	eventsegment.Register(&extB, "input", eventsegment.Step{
		Route: &eventsegment.Route{Owner: "cell-b", Connection: "conn-1", Stream: 2, HandlerID: 0},
		Handler: func(args ...any) (any, error) {
			offeredSecondRan.Add(1)
			return nil, nil
		},
	})

	extTrailing := extension.Extension{
		Path: "/ext/trailing",
		Handlers: map[string][]extension.HandlerFn{
			"input": {func(args ...any) (any, error) {
				ev := args[0].(extension.InputEvent)
				trailingSaw = ev.Text
				return extension.InputEventResultTransform{Text: ev.Text + ":trailing"}, nil
			}},
		},
	}

	r := NewRunner([]extension.Extension{extA, extB, extTrailing}, ".")
	var errorPaths []string
	r.AddErrorListener(func(e *extension.ExtensionError) {
		errorPaths = append(errorPaths, e.ExtensionPath)
	})

	got, err := r.EmitInput(context.Background(), "hello", nil, "interactive", "")
	if err != nil {
		t.Fatalf("EmitInput err = %v, want nil when ctx is not cancelled", err)
	}
	if offeredSecondRan.Load() != 0 {
		t.Fatalf("second offered segment member ran %d times, want 0", offeredSecondRan.Load())
	}
	if !slices.Equal(errorPaths, []string{"/ext/cell-a", "/ext/cell-b"}) {
		t.Fatalf("recorded error paths = %v, want [/ext/cell-a /ext/cell-b]", errorPaths)
	}
	if trailingSaw != "hello" {
		t.Fatalf("trailing extension saw %q, want %q", trailingSaw, "hello")
	}
	tr, ok := got.(extension.InputEventResultTransform)
	if !ok || tr.Text != "hello:trailing" {
		t.Fatalf("EmitInput result = %#v, want Transform(hello:trailing)", got)
	}
}

// TestEmitInput_UnknownSegmentCancelledContextStops verifies that when the
// caller cancels ctx during an unconfirmed segmented "input" dispatch,
// EmitInput stops immediately and returns ctx.Err() without running trailing
// extensions.
func TestEmitInput_UnknownSegmentCancelledContextStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var trailingRan atomic.Int32

	extA := extension.Extension{Path: "/ext/cell-a"}
	eventsegment.Register(&extA, "input", eventsegment.Step{
		Route: &eventsegment.Route{Owner: "cell-a", Connection: "conn-1", Stream: 1, HandlerID: 0},
		Handler: func(args ...any) (any, error) {
			cursor := args[2].(*eventsegment.Cursor)
			cursor.Unknown = true
			cursor.Offered = 2
			cancel()
			return nil, context.Canceled
		},
	})

	extB := extension.Extension{Path: "/ext/cell-b"}
	eventsegment.Register(&extB, "input", eventsegment.Step{
		Route: &eventsegment.Route{Owner: "cell-b", Connection: "conn-1", Stream: 2, HandlerID: 0},
		Handler: func(args ...any) (any, error) {
			return nil, nil
		},
	})

	extTrailing := extension.Extension{
		Path: "/ext/trailing",
		Handlers: map[string][]extension.HandlerFn{
			"input": {func(args ...any) (any, error) {
				trailingRan.Add(1)
				return extension.InputEventResultContinue{}, nil
			}},
		},
	}

	r := NewRunner([]extension.Extension{extA, extB, extTrailing}, ".")
	_, err := r.EmitInput(ctx, "hello", nil, "interactive", "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("EmitInput err = %v, want context.Canceled", err)
	}
	if trailingRan.Load() != 0 {
		t.Fatalf("trailing extension ran %d times after context cancellation, want 0", trailingRan.Load())
	}
}
