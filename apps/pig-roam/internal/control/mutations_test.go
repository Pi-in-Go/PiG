package control

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Ports apps/p4/plugins/control/test/mutations.ts: verifies all 9 control-plugin
// behavioral invariants so any regression breaks an explicit rule check.

func TestControlMutations(t *testing.T) {
	t.Run("restart_refused_without_supervisor_owner_and_agents", func(t *testing.T) {
		w, session, _ := setupSessionWorld(t)
		fb := newFakeBaseRuntime(false)
		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))
		if err := po.Restart(); err == nil {
			t.Fatal("owner restart without supervisor must be refused")
		} else if _, ok := data.IsChordErrorCode(err, data.CodeUnavailable); !ok {
			t.Fatalf("owner restart err = %v, want unavailable", err)
		}

		ap := NewAgentPluginsObject(func() ServerControl { return fb }, NewThingsWorkGate(func() *things.World { return w }), 1000)
		if err := ap.Restart(context.Background(), session); err == nil {
			t.Fatal("agent restart without supervisor must be refused")
		} else if _, ok := data.IsChordErrorCode(err, data.CodeUnavailable); !ok {
			t.Fatalf("agent restart err = %v, want unavailable", err)
		}
		if fb.restarts.Load() != 0 {
			t.Fatalf("expected 0 restarts, got %d", fb.restarts.Load())
		}
	})

	t.Run("restart_restarts_supervised_server", func(t *testing.T) {
		fb := newFakeBaseRuntime(true)
		done := make(chan struct{})
		var once sync.Once
		fb.onRestart = func() { once.Do(func() { close(done) }) }
		po := NewPluginsObject(func() ServerControl { return fb }, nil)
		if err := po.Restart(); err != nil {
			t.Fatalf("supervised restart failed: %v", err)
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("supervised restart did not invoke runtime.Restart")
		}
	})

	t.Run("version_1_is_served_and_binds", func(t *testing.T) {
		w := openTempThingsWorld(t)
		fb := newFakeBaseRuntime(false)
		po := NewPluginsObject(func() ServerControl { return fb }, ThingsOwnerGate(func() *things.World { return w }))
		owner := base.P4Principal{Kind: "person", Person: base.PersonId(w.MachineOwner())}
		h, err := po.Open(owner, 1)
		if err != nil {
			t.Fatalf("version 1 open failed: %v", err)
		}
		h.Release()
	})

	t.Run("supervised_matches_runtime", func(t *testing.T) {
		poFalse := NewPluginsObject(func() ServerControl { return newFakeBaseRuntime(false) }, nil)
		poTrue := NewPluginsObject(func() ServerControl { return newFakeBaseRuntime(true) }, nil)
		if poFalse.Supervised() || !poTrue.Supervised() {
			t.Fatalf("Supervised = (%v, %v), want (false, true)", poFalse.Supervised(), poTrue.Supervised())
		}
	})

	t.Run("agents_apply_and_restart_require_work_on_this_device", func(t *testing.T) {
		w, session, devID := setupSessionWorld(t)
		if err := w.HideThing(things.PersonCaller(w.MachineOwner()), string(session), string(devID), false); err != nil {
			t.Fatal(err)
		}
		fb := newFakeBaseRuntime(true)
		ap := NewAgentPluginsObject(func() ServerControl { return fb }, NewThingsWorkGate(func() *things.World { return w }), 1000)
		if _, err := ap.Apply(context.Background(), session); err == nil {
			t.Fatal("expected Apply without Work to be refused")
		}
		if err := ap.Restart(context.Background(), session); err == nil {
			t.Fatal("expected Restart without Work to be refused")
		}
	})

	t.Run("failed_apply_is_agents_error_result_with_record", func(t *testing.T) {
		w, session, _ := setupSessionWorld(t)
		ctrl := &fakeAgentServerControl{
			applyFn: func(_ context.Context) (ApplyOutcome, error) {
				return ApplyOutcome{
					Record: base.ApplyRecord{
						Seq:        5,
						Stopped:    &base.ApplyStopped{Step: "server", Lines: []string{"boom"}},
						Comparison: base.BaseComparison{Kind: "compared"},
					},
				}, nil
			},
		}
		ap := NewAgentPluginsObject(func() ServerControl { return ctrl }, NewThingsWorkGate(func() *things.World { return w }), 1000)
		ext := BuildExtension(session, DirectAgentPluginsScope(ap))
		res, err := findTool(*ext.Extension, ApplyTool).Execute(context.Background(), map[string]any{}, newFakeToolAPI(nil))
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError == nil || !*res.IsError {
			t.Fatal("expected IsError=true on stopped/failed apply")
		}
		if ans := res.StructuredOutput.(ApplyToolAnswer); ans.Record == nil || ans.Record.Seq != 5 {
			t.Fatalf("expected record on failed apply, got %+v", ans)
		}
	})

	t.Run("replaced_control_object_is_non_error_replaced", func(t *testing.T) {
		ext := BuildExtension("s1", releasedScope{})
		res, err := findTool(*ext.Extension, ApplyTool).Execute(context.Background(), map[string]any{}, newFakeToolAPI(nil))
		if err != nil {
			t.Fatalf("expected replaced answer, got err=%v", err)
		}
		if res.IsError != nil && *res.IsError {
			t.Fatal("replaced apply must not be an error result")
		}
		if ans := res.StructuredOutput.(ApplyToolAnswer); ans.Kind != ApplyToolKindReplaced {
			t.Fatalf("expected kind=replaced, got %+v", ans)
		}
	})

	t.Run("restart_waits_after_asking_and_rerun_does_not_restart_again", func(t *testing.T) {
		w, session, _ := setupSessionWorld(t)
		restarted := make(chan struct{})
		var once sync.Once
		ctrl := &fakeAgentServerControl{
			supervised: true,
			onRestart:  func() { once.Do(func() { close(restarted) }) },
		}
		gate := NewThingsWorkGate(func() *things.World { return w })
		scope := &swappableAgentScope{current: NewAgentPluginsObject(func() ServerControl { return ctrl }, gate, 100)}
		ext := BuildExtension(session, scope, WorkerOptions{RestartWait: 80 * time.Millisecond})
		tr := findTool(*ext.Extension, RestartTool)
		api := newFakeToolAPI(nil)

		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-restarted
			cancel()
		}()
		_, err := tr.Execute(ctx, map[string]any{}, api)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("first restart must wait until worker closes, got err=%v", err)
		}

		scope.mu.Lock()
		scope.current = NewAgentPluginsObject(func() ServerControl { return ctrl }, gate, 200)
		scope.mu.Unlock()
		res, err := tr.Execute(context.Background(), map[string]any{}, api)
		if err != nil {
			t.Fatalf("rerun failed: %v", err)
		}
		if ctrl.restarts.Load() != 1 {
			t.Fatalf("expected 1 total restart, got %d", ctrl.restarts.Load())
		}
		if ans := res.StructuredOutput.(RestartToolAnswer); !ans.Restarted {
			t.Fatalf("expected restarted=true")
		}
		if !strings.Contains(RestartedText, "restarted") {
			t.Fatal("unexpected RestartedText")
		}
	})
}
