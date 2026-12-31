package inproc_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/coding/extension/internal/eventsegment"
)

const upstreamDefaultStaleMessage = "This extension ctx is stale after session replacement or reload. Do not use a captured pi or command ctx after ctx.newSession(), ctx.fork(), ctx.switchSession(), or ctx.reload(). For newSession, fork, and switchSession, move post-replacement work into withSession and use the ctx passed to withSession. For reload, do not use the old ctx after await ctx.reload()."

// newFakeExtension produces a minimally-populated Extension state container.
// All maps are non-nil but empty: matches what a loader produces for a
// factory that did nothing (a degenerate but valid extension).
func newFakeExtension(path string) extension.Extension {
	return extension.Extension{
		Path:             path,
		ResolvedPath:     path,
		Handlers:         map[string][]extension.HandlerFn{},
		Tools:            map[string]extension.RegisteredTool{},
		MessageRenderers: map[string]extension.MessageRenderer{},
		Commands:         map[string]extension.RegisteredCommand{},
		Flags:            map[string]extension.ExtensionFlag{},
		Shortcuts:        map[extension.KeyID]extension.ExtensionShortcut{},
	}
}

// TestNewRunner_Empty: a runner with no extensions reports zero of
// everything and is not stale.
// Pi: packages/coding-agent/src/core/extensions/runner.ts:625 (Runner.getExtensionPaths).
func TestNewRunner_Empty(t *testing.T) {
	r := inproc.NewRunner(nil, "/tmp")

	if got := r.ExtensionPaths(); len(got) != 0 {
		t.Errorf("ExtensionPaths() len = %d, want 0", len(got))
	}
	if got := r.Tools(); len(got) != 0 {
		t.Errorf("Tools() len = %d, want 0 (stub)", len(got))
	}
	if got := r.Commands(); len(got) != 0 {
		t.Errorf("Commands() len = %d, want 0 (stub)", len(got))
	}
	if r.IsStale() {
		t.Errorf("fresh runner reports stale")
	}
	if msg := r.StaleMessage(); msg != "" {
		t.Errorf("fresh runner StaleMessage() = %q, want \"\"", msg)
	}
	// CWD verification goes through Context.CWD() (the public API);
	// Runner has no exported CWD getter (Gap #2 cleanup, F/B pass 2 review).
	extCtx := extension.NewContext("/tmp", nil, r.AssertActiveForTest, extension.ContextActions{})
	if got, err := extCtx.CWD(); err != nil || got != "/tmp" {
		t.Errorf("Context.CWD() = (%q, %v), want (\"/tmp\", nil)", got, err)
	}
}

// TestNewRunner_PreservesExtensionPaths: loaded extensions surface in
// ExtensionPaths in load order.
func TestNewRunner_PreservesExtensionPaths(t *testing.T) {
	exts := []extension.Extension{
		newFakeExtension("/ext/a"),
		newFakeExtension("/ext/b"),
		newFakeExtension("/ext/c"),
	}
	r := inproc.NewRunner(exts, ".")

	got := r.ExtensionPaths()
	want := []string{"/ext/a", "/ext/b", "/ext/c"}
	if len(got) != len(want) {
		t.Fatalf("ExtensionPaths() len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("ExtensionPaths()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestNewRunner_ExtensionNamesUsesManifestNames(t *testing.T) {
	exts := []extension.Extension{
		{Name: "subagent", Path: "/tmp/pig-build/subagent-abc123", ResolvedPath: "/tmp/pig-build/subagent-abc123"},
		{Name: "context-info", Path: "/tmp/pig-build/context-info-def456", ResolvedPath: "/tmp/pig-build/context-info-def456"},
	}
	r := inproc.NewRunner(exts, ".")

	got := r.ExtensionNames()
	want := []string{"subagent", "context-info"}
	if !slices.Equal(got, want) {
		t.Fatalf("ExtensionNames() = %v, want %v", got, want)
	}
}

// TestInvalidate_SetsStaleWithCustomMessage: the message passed to
// Invalidate is what StaleMessage returns.
func TestInvalidate_SetsStaleWithCustomMessage(t *testing.T) {
	r := inproc.NewRunner(nil, ".")
	r.Invalidate("session replaced by user")

	if !r.IsStale() {
		t.Errorf("after Invalidate, IsStale() = false; want true")
	}
	if got, want := r.StaleMessage(), "session replaced by user"; got != want {
		t.Errorf("StaleMessage() = %q, want %q", got, want)
	}
}

// TestInvalidate_DefaultMessageMatchesUpstreamVerbatim: passing "" uses
// the upstream default. The exact string is user-visible and any drift
// would be a fidelity gap.
//
// upstream: runner.ts:461 default parameter value.
func TestInvalidate_DefaultMessageMatchesUpstreamVerbatim(t *testing.T) {
	r := inproc.NewRunner(nil, ".")
	r.Invalidate("")

	const upstreamLiteral = upstreamDefaultStaleMessage
	if got := r.StaleMessage(); got != upstreamLiteral {
		t.Errorf("default stale message:\n  got:  %q\n  want: %q (upstream runner.ts:461)", got, upstreamLiteral)
	}
}

// TestInvalidate_FirstWins: the first message wins; subsequent calls
// with different messages are no-ops. Mirrors upstream
// `if (!this.staleMessage)` (runner.ts:462).
func TestInvalidate_FirstWins(t *testing.T) {
	r := inproc.NewRunner(nil, ".")
	r.Invalidate("first")
	r.Invalidate("second")
	r.Invalidate("third")

	if got, want := r.StaleMessage(), "first"; got != want {
		t.Errorf("StaleMessage() after multiple Invalidate = %q, want %q (first-wins)", got, want)
	}
}

// TestInvalidate_FirstWinsConcurrent: under racing goroutines, exactly
// one message wins (whichever called Invalidate first). The point is
// not which one: it's that there's no torn state.
func TestInvalidate_FirstWinsConcurrent(t *testing.T) {
	r := inproc.NewRunner(nil, ".")
	const N = 50
	messages := make([]string, N)
	for i := range N {
		messages[i] = "msg-" + string(rune('a'+(i%26)))
	}

	var wg sync.WaitGroup
	for _, m := range messages {
		wg.Go(func() { r.Invalidate(m) })
	}
	wg.Wait()

	got := r.StaleMessage()
	found := slices.Contains(messages, got)
	if !found {
		t.Errorf("StaleMessage() = %q, want one of the racing inputs", got)
	}
	if !r.IsStale() {
		t.Errorf("IsStale() = false after concurrent Invalidate")
	}
}

// staleCWDError invalidates a runner with message and returns the error a
// session_start handler gets from its ctx.CWD(): an invalidated runner still
// delivers the event (upstream emit, runner.ts:988-1017) and the ctx getter
// reports the stale runner (runner.ts:809-888).
func staleCWDError(t *testing.T, message string) error {
	t.Helper()
	var cwdErr error
	delivered := false
	ext := newFakeExtension("/ext/a")
	ext.Handlers["session_start"] = []extension.HandlerFn{func(args ...any) (any, error) {
		delivered = true
		ctx, _ := args[1].(context.Context)
		if extCtx := extension.FromContext(ctx); extCtx != nil {
			_, cwdErr = extCtx.CWD()
		}
		return nil, nil
	}}
	r := inproc.NewRunner([]extension.Extension{ext}, ".")
	r.Invalidate(message)
	if _, err := r.Emit(context.Background(), extension.SessionStartEvent{Type: "session_start"}); err != nil {
		t.Fatalf("Emit on an invalidated runner: %v", err)
	}
	if !delivered {
		t.Fatal("Emit on an invalidated runner did not deliver the event")
	}
	return cwdErr
}

// TestEmit_OnStaleReturnsErrStaleContext: any ctx getter or action that calls
// assertActive must return an error that matches ErrStaleContext via
// errors.Is. The handler's ctx.CWD() is the canonical example.
//
// **Cross-package gate (Gap #1, F/B pass 2 fix).** This test deliberately
// matches against `extension.ErrStaleContext` (the canonical sentinel
// from the parent package) rather than any in-package alias. Prior to
// the F/B pass 2 cleanup, a duplicate `inproc.ErrStaleContext` shadowed
// the canonical one, causing `errors.Is(err, extension.ErrStaleContext)`
// to silently return false for inproc errors: a compat break invisible
// to in-package tests. There is now exactly one ErrStaleContext
// (defined in coding/extension/errors.go); this test locks that property.
//
// upstream: runner.ts:688-692 (private assertActive throws Error(staleMessage))
func TestEmit_OnStaleReturnsErrStaleContext(t *testing.T) {
	err := staleCWDError(t, "test reason")
	if err == nil {
		t.Fatalf("stale ctx.CWD(): got nil err; want *StaleError")
	}
	if !errors.Is(err, extension.ErrStaleContext) {
		t.Errorf("Emit on stale: err = %v; want errors.Is(_, ErrStaleContext)", err)
	}

	// The message should ride along on the concrete StaleError.
	var se *inproc.StaleError
	if !errors.As(err, &se) {
		t.Fatalf("Emit on stale: err type = %T; want errors.As to *StaleError", err)
	}
	if se.Message != "test reason" {
		t.Errorf("StaleError.Message = %q, want %q", se.Message, "test reason")
	}
}

// TestEmit_OnFreshNoHandlersReturnsNilNil verifies that an active runner with no
// matching handlers returns no result and no error.
func TestEmit_OnFreshNoHandlersReturnsNilNil(t *testing.T) {
	r := inproc.NewRunner([]extension.Extension{newFakeExtension("/ext/a")}, ".")

	got, err := r.Emit(context.Background(), extension.SessionStartEvent{Type: "session_start"})
	if err != nil {
		t.Errorf("Emit on fresh runner: err = %v; want nil", err)
	}
	if got != nil {
		t.Errorf("Emit on fresh runner: got = %v; want nil (no handlers)", got)
	}
	if got != nil {
		t.Errorf("Emit on fresh runner: got = %v; want nil (no handlers)", got)
	}
}

// TestStubSurfaces_AllReturnEmpty verifies that a missing registration returns
// the documented zero value.
func TestStubSurfaces_AllReturnEmpty(t *testing.T) {
	r := inproc.NewRunner([]extension.Extension{newFakeExtension("/ext/a")}, ".")

	if got := r.MessageRenderer("nonexistent"); got != nil {
		t.Errorf("MessageRenderer(nonexistent) should return nil on miss")
	}
}

// TestStaleError_MatchesCanonicalSentinelOnly verifies that stale runner errors
// use extension.ErrStaleContext across package boundaries and preserve the
// invalidation message.
func TestStaleError_MatchesCanonicalSentinelOnly(t *testing.T) {
	err := staleCWDError(t, "custom reason")
	if err == nil {
		t.Fatal("want non-nil err on stale runner")
	}
	if !errors.Is(err, extension.ErrStaleContext) {
		t.Errorf("errors.Is(err, extension.ErrStaleContext) = false; cross-package sentinel match broken")
	}

	// Verify the concrete error message.
	var se *inproc.StaleError
	if !errors.As(err, &se) {
		t.Fatalf("errors.As to *StaleError failed: %v", err)
	}
	if got := se.Error(); got != "custom reason" {
		t.Errorf("(*StaleError).Error() with non-empty Message = %q, want %q", got, "custom reason")
	}

	// An empty message uses the upstream default.
	empty := &inproc.StaleError{}
	const upstreamDefault = upstreamDefaultStaleMessage
	if got := empty.Error(); got != upstreamDefault {
		t.Errorf("(*StaleError{}).Error() = %q, want upstream default %q", got, upstreamDefault)
	}

	// Sentinel matching does not depend on Message.
	if !errors.Is(empty, extension.ErrStaleContext) {
		t.Error("empty *StaleError does not match extension.ErrStaleContext via errors.Is")
	}
}

// TestEmitBoundary_FallsBackToResolvedPathOnEmptyPath verifies that EmitBoundary
// reports Extension.ResolvedPath in ExtensionError when Extension.Path is empty,
// for both legacy Handlers and registered handlerState entries.
func TestEmitBoundary_FallsBackToResolvedPathOnEmptyPath(t *testing.T) {
	const resolved = "/resolved/boundary-ext.ts"
	for _, tc := range []struct {
		name     string
		buildExt func(handler extension.HandlerFn) extension.Extension
	}{
		{
			name: "legacy_handlers",
			buildExt: func(handler extension.HandlerFn) extension.Extension {
				ext := newFakeExtension("")
				ext.ResolvedPath = resolved
				ext.Handlers["turn_end"] = []extension.HandlerFn{handler}
				return ext
			},
		},
		{
			name: "registered_handler_state",
			buildExt: func(handler extension.HandlerFn) extension.Extension {
				ext := newFakeExtension("")
				ext.ResolvedPath = resolved
				ext.AddEventHandler("turn_end", 1, handler)
				return ext
			},
		},
	} {
		t.Run(tc.name+"/handler_error", func(t *testing.T) {
			ext := tc.buildExt(func(...any) (any, error) {
				return nil, errors.New("boundary boom")
			})
			r := inproc.NewRunner([]extension.Extension{ext}, t.TempDir())
			var got []*extension.ExtensionError
			r.AddErrorListener(func(err *extension.ExtensionError) {
				got = append(got, err)
			})
			_, err := r.EmitBoundary(
				context.Background(),
				extension.TurnEndEvent{
					Type:          "turn_end",
					BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted},
				},
				func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
					return extension.BoundaryContextPreview{}, nil
				},
			)
			if err != nil {
				t.Fatalf("EmitBoundary returned unexpected error: %v", err)
			}
			if len(got) != 1 {
				t.Fatalf("error listener called %d times, want 1", len(got))
			}
			if got[0].ExtensionPath != resolved {
				t.Errorf("ExtensionError.ExtensionPath = %q, want %q", got[0].ExtensionPath, resolved)
			}
			if got[0].Event != "turn_end" {
				t.Errorf("ExtensionError.Event = %q, want %q", got[0].Event, "turn_end")
			}
		})

		t.Run(tc.name+"/invalid_draft", func(t *testing.T) {
			ext := tc.buildExt(func(...any) (any, error) {
				drafts := []extension.SessionBoundaryDraft{{Type: "custom", CustomType: "bad"}}
				return extension.BoundaryResult{Entries: &drafts}, nil
			})
			r := inproc.NewRunner([]extension.Extension{ext}, t.TempDir())
			var got []*extension.ExtensionError
			r.AddErrorListener(func(err *extension.ExtensionError) {
				got = append(got, err)
			})
			res, err := r.EmitBoundary(
				context.Background(),
				extension.TurnEndEvent{
					Type:          "turn_end",
					BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted},
				},
				func(drafts []extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
					if len(drafts) > 0 {
						return extension.BoundaryContextPreview{}, errors.New("rejected draft")
					}
					return extension.BoundaryContextPreview{}, nil
				},
			)
			if err != nil {
				t.Fatalf("EmitBoundary returned unexpected error: %v", err)
			}
			if res.Valid {
				t.Errorf("BoundaryDispatchResult.Valid = true, want false")
			}
			if len(got) != 1 {
				t.Fatalf("error listener called %d times, want 1", len(got))
			}
			if got[0].ExtensionPath != resolved {
				t.Errorf("ExtensionError.ExtensionPath = %q, want %q", got[0].ExtensionPath, resolved)
			}
		})
	}
}

type fakeLoopGroupOwner struct {
	group   any
	barrier func(context.Context)
}

func (f *fakeLoopGroupOwner) EventLoopGroup() any { return f.group }

func (f *fakeLoopGroupOwner) EventLoopBarrier(ctx context.Context) {
	if f.barrier != nil {
		f.barrier(ctx)
	}
}

func newGroupedLoopExtension(path string, owner *fakeLoopGroupOwner, turn func(context.Context) error) extension.Extension {
	ext := newFakeExtension(path)
	ext.EventLoopTurn = turn
	eventsegment.Register(&ext, "tool_call", eventsegment.Step{
		Handler: func(...any) (any, error) { return nil, nil },
		Route:   &eventsegment.Route{Owner: owner, Stream: 1, HandlerID: 1},
	})
	return ext
}

// TestAwaitEventLoopTurns_CoalescesGroupAndOrdersBarrierAfterTurn verifies that
// packed group members registered via the internal eventsegment route owner take
// one loop turn together and fence remaining members after the turn effect settles.
func TestAwaitEventLoopTurns_CoalescesGroupAndOrdersBarrierAfterTurn(t *testing.T) {
	groupKey := new(int)
	var (
		turnApplied  atomic.Bool
		turnCalls    atomic.Int32
		barrierCalls atomic.Int32
		fenced       [3]atomic.Bool
		sawApplied   [3]atomic.Bool
	)

	exts := make([]extension.Extension, 3)
	for i := range exts {
		idx := i
		owner := &fakeLoopGroupOwner{
			group: groupKey,
			barrier: func(context.Context) {
				barrierCalls.Add(1)
				sawApplied[idx].Store(turnApplied.Load())
				fenced[idx].Store(true)
			},
		}
		exts[i] = newGroupedLoopExtension("/ext/group-"+string(rune('a'+idx)), owner, func(context.Context) error {
			turnCalls.Add(1)
			turnApplied.Store(true)
			return nil
		})
	}

	r := inproc.NewRunner(exts, t.TempDir())
	r.AwaitEventLoopTurns(context.Background(), "tool_call")

	if !turnApplied.Load() {
		t.Fatal("lead turn effect was not applied")
	}
	if fenced[0].Load() {
		t.Error("lead member should not run barrier after taking turn")
	}
	for _, idx := range []int{1, 2} {
		if !fenced[idx].Load() {
			t.Errorf("member %d barrier did not run", idx)
		}
		if !sawApplied[idx].Load() {
			t.Errorf("member %d barrier ran before lead turn effect was visible", idx)
		}
	}
	// Supporting IPC/bookkeeping evidence.
	if got := turnCalls.Load(); got != 1 {
		t.Errorf("group EventLoopTurn calls = %d, want 1", got)
	}
	if got := barrierCalls.Load(); got != 2 {
		t.Errorf("group EventLoopBarrier calls = %d, want 2", got)
	}
}

// TestAwaitEventLoopTurns_SeparatedGroupMembersNotSkipped verifies that group
// members separated by standalone, non-loop, or other-group extensions are all
// serviced without skipping any member.
func TestAwaitEventLoopTurns_SeparatedGroupMembersNotSkipped(t *testing.T) {
	groupA := new(int)
	groupB := new(int)

	var (
		groupATurns    atomic.Int32
		groupATurnDone atomic.Bool
		groupAFenced   atomic.Bool
		groupASawTurn  atomic.Bool
		standaloneDone atomic.Bool
		groupBDone     atomic.Bool
	)

	extA1 := newGroupedLoopExtension("/ext/a1", &fakeLoopGroupOwner{
		group: groupA,
		barrier: func(context.Context) {
			t.Error("lead member a1 should not run barrier when its turn succeeds")
		},
	}, func(context.Context) error {
		groupATurns.Add(1)
		groupATurnDone.Store(true)
		return nil
	})

	extStandalone := newFakeExtension("/ext/standalone")
	extStandalone.AddEventHandler("tool_call", 1, func(...any) (any, error) { return nil, nil })
	extStandalone.EventLoopTurn = func(context.Context) error {
		standaloneDone.Store(true)
		return nil
	}

	extInproc := newFakeExtension("/ext/inproc")
	extInproc.AddEventHandler("tool_call", 1, func(...any) (any, error) { return nil, nil })

	extB1 := newGroupedLoopExtension("/ext/b1", &fakeLoopGroupOwner{group: groupB}, func(context.Context) error {
		groupBDone.Store(true)
		return nil
	})

	extA2 := newGroupedLoopExtension("/ext/a2", &fakeLoopGroupOwner{
		group: groupA,
		barrier: func(context.Context) {
			groupASawTurn.Store(groupATurnDone.Load())
			groupAFenced.Store(true)
		},
	}, func(context.Context) error {
		groupATurns.Add(1)
		return nil
	})

	r := inproc.NewRunner([]extension.Extension{extA1, extStandalone, extInproc, extB1, extA2}, t.TempDir())
	r.AwaitEventLoopTurns(context.Background(), "tool_call")

	if !groupATurnDone.Load() || !groupAFenced.Load() || !groupASawTurn.Load() {
		t.Errorf("groupA effects incomplete: turnDone=%t fenced=%t sawTurn=%t", groupATurnDone.Load(), groupAFenced.Load(), groupASawTurn.Load())
	}
	if !standaloneDone.Load() {
		t.Error("standalone extension EventLoopTurn was skipped")
	}
	if !groupBDone.Load() {
		t.Error("groupB extension EventLoopTurn was skipped")
	}
	if got := groupATurns.Load(); got != 1 {
		t.Errorf("groupA EventLoopTurn calls = %d, want 1", got)
	}
}

// TestAwaitEventLoopTurns_LeadErrorFallsBackAndCancellationStops verifies that
// a failing lead member falls back to the next member in the group without
// skipping remaining barriers, while context cancellation stops retrying and fencing.
func TestAwaitEventLoopTurns_LeadErrorFallsBackAndCancellationStops(t *testing.T) {
	t.Run("lead_error_fallback", func(t *testing.T) {
		groupKey := new(int)
		var (
			lead2Applied atomic.Bool
			m0Barrier    atomic.Bool
			m2Barrier    atomic.Bool
			m2SawLead2   atomic.Bool
			turnCalls    atomic.Int32
		)

		ext0 := newGroupedLoopExtension("/ext/m0", &fakeLoopGroupOwner{
			group:   groupKey,
			barrier: func(context.Context) { m0Barrier.Store(true) },
		}, func(context.Context) error {
			turnCalls.Add(1)
			return errors.New("m0 connection failed")
		})
		ext1 := newGroupedLoopExtension("/ext/m1", &fakeLoopGroupOwner{
			group:   groupKey,
			barrier: func(context.Context) { t.Error("winning lead m1 should not run barrier") },
		}, func(context.Context) error {
			turnCalls.Add(1)
			lead2Applied.Store(true)
			return nil
		})
		ext2 := newGroupedLoopExtension("/ext/m2", &fakeLoopGroupOwner{
			group: groupKey,
			barrier: func(context.Context) {
				m2SawLead2.Store(lead2Applied.Load())
				m2Barrier.Store(true)
			},
		}, func(context.Context) error {
			turnCalls.Add(1)
			return nil
		})

		r := inproc.NewRunner([]extension.Extension{ext0, ext1, ext2}, t.TempDir())
		r.AwaitEventLoopTurns(context.Background(), "tool_call")

		if !lead2Applied.Load() {
			t.Fatal("fallback lead m1 turn did not run")
		}
		if !m0Barrier.Load() || !m2Barrier.Load() || !m2SawLead2.Load() {
			t.Errorf("barriers incomplete: m0=%t m2=%t m2SawLead2=%t", m0Barrier.Load(), m2Barrier.Load(), m2SawLead2.Load())
		}
		if got := turnCalls.Load(); got != 2 {
			t.Errorf("EventLoopTurn calls = %d, want 2 (m0 failed, m1 succeeded)", got)
		}
	})

	t.Run("cancellation_stops_retry_and_barriers", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		groupKey := new(int)
		var (
			m1TurnCalled atomic.Bool
			barrierCalls atomic.Int32
		)

		ext0 := newGroupedLoopExtension("/ext/m0", &fakeLoopGroupOwner{
			group:   groupKey,
			barrier: func(context.Context) { barrierCalls.Add(1) },
		}, func(context.Context) error {
			cancel()
			return ctx.Err()
		})
		ext1 := newGroupedLoopExtension("/ext/m1", &fakeLoopGroupOwner{
			group:   groupKey,
			barrier: func(context.Context) { barrierCalls.Add(1) },
		}, func(context.Context) error {
			m1TurnCalled.Store(true)
			return nil
		})

		r := inproc.NewRunner([]extension.Extension{ext0, ext1}, t.TempDir())
		r.AwaitEventLoopTurns(ctx, "tool_call")

		if m1TurnCalled.Load() {
			t.Error("m1 EventLoopTurn should not be retried after context cancellation")
		}
		if got := barrierCalls.Load(); got != 0 {
			t.Errorf("barrier calls after cancellation = %d, want 0", got)
		}
	})
}

// TestEmitBoundary_SeparatedRoutedMembersAndHandlerErrorsNotSkipped verifies
// that routed handlers separated by a non-routed handler all execute in
// registration order, even when earlier handlers return errors.
func TestEmitBoundary_SeparatedRoutedMembersAndHandlerErrorsNotSkipped(t *testing.T) {
	var order []string
	var reported []string

	ext1 := newFakeExtension("/ext/routed-1")
	eventsegment.Register(&ext1, "turn_end", eventsegment.Step{
		Handler: func(args ...any) (any, error) {
			order = append(order, "routed-1")
			if len(args) > 2 {
				t.Error("routed-1 should not receive segment cursor when followed by non-routed handler")
			}
			return nil, errors.New("routed-1 failed")
		},
		Route: &eventsegment.Route{Owner: "cell", Stream: 1, HandlerID: 1},
	})

	extPlain := newFakeExtension("/ext/plain")
	extPlain.AddEventHandler("turn_end", 1, func(...any) (any, error) {
		order = append(order, "plain")
		return nil, errors.New("plain failed")
	})

	ext2 := newFakeExtension("/ext/routed-2")
	eventsegment.Register(&ext2, "turn_end", eventsegment.Step{
		Handler: func(...any) (any, error) {
			order = append(order, "routed-2")
			drafts := []extension.SessionBoundaryDraft{{Type: "custom", CustomType: "kept"}}
			return extension.BoundaryResult{Entries: &drafts}, nil
		},
		Route: &eventsegment.Route{Owner: "cell", Stream: 2, HandlerID: 2},
	})

	r := inproc.NewRunner([]extension.Extension{ext1, extPlain, ext2}, t.TempDir())
	r.AddErrorListener(func(err *extension.ExtensionError) {
		reported = append(reported, err.ExtensionPath)
	})
	res, err := r.EmitBoundary(
		context.Background(),
		extension.TurnEndEvent{
			Type:          "turn_end",
			BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted},
		},
		func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
			return extension.BoundaryContextPreview{}, nil
		},
	)
	if err != nil {
		t.Fatalf("EmitBoundary returned unexpected error: %v", err)
	}
	if !slices.Equal(order, []string{"routed-1", "plain", "routed-2"}) {
		t.Errorf("execution order = %v, want [routed-1 plain routed-2]", order)
	}
	if !slices.Equal(reported, []string{"/ext/routed-1", "/ext/plain"}) {
		t.Errorf("reported error paths = %v, want [/ext/routed-1 /ext/plain]", reported)
	}
	if !res.Valid || len(res.Entries) != 1 || res.Entries[0].CustomType != "kept" {
		t.Errorf("final boundary result = %+v, want valid with kept entry from routed-2", res)
	}
}
