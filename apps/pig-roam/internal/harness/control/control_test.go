package control

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Ports apps/p4/plugins/control/test/contract.test.ts, answer.test.ts, plugins-object.test.ts
func TestControlPluginStateApplyAnswerAndCommands(t *testing.T) {
	// pluginState precedence: needs_install > failed[+changedSince] > changed > loaded
	marks := base.PluginMarks{
		Install: []base.PluginPath{"p-install"},
		Dirty:   []base.PluginPath{"p-install", "p-failed-dirty", "p-changed"},
	}
	failing := FailingPlugins([]base.HostFailures{
		{
			Host: base.RunningHost{Kind: "server"},
			Failed: []base.FailedPlugin{
				{Plugin: "p-install", Lines: []string{"err"}},
				{Plugin: "p-failed-dirty", Lines: []string{"err"}},
				{Plugin: "p-failed-clean", Lines: []string{"err"}},
			},
		},
	})
	if st := ComputePluginState("p-install", marks, failing); st.Kind != PluginStateNeedsInstall {
		t.Fatalf("p-install = %+v, want needs_install", st)
	}
	if st := ComputePluginState("p-failed-dirty", marks, failing); st.Kind != PluginStateFailed || !st.ChangedSince {
		t.Fatalf("p-failed-dirty = %+v, want failed+changedSince", st)
	}
	if st := ComputePluginState("p-failed-clean", marks, failing); st.Kind != PluginStateFailed || st.ChangedSince {
		t.Fatalf("p-failed-clean = %+v, want failed without changedSince", st)
	}
	if st := ComputePluginState("p-changed", marks, failing); st.Kind != PluginStateChanged {
		t.Fatalf("p-changed = %+v, want changed", st)
	}
	if st := ComputePluginState("p-loaded", marks, failing); st.Kind != PluginStateLoaded {
		t.Fatalf("p-loaded = %+v, want loaded", st)
	}

	// applyAnswer formatting
	rec := base.ApplyRecord{
		Seq:       3,
		AppliedAt: 1000,
		Steps: []base.ApplyStepRecord{
			{
				Name: "server",
				Hosts: []base.AppliedHost{
					{Kind: "reloaded", Host: "server", Failed: []base.FailedPlugin{}},
					{Kind: "reloaded", Host: "s1", Failed: []base.FailedPlugin{{Plugin: "bad", Lines: []string{"boom"}}}},
					{Kind: "stopped", Host: "s2"},
					{Kind: "failed", Host: "s3", Lines: []string{"crashed"}},
				},
			},
		},
		Stopped:       &base.ApplyStopped{Step: "web", Lines: []string{"build failed"}},
		RestartNeeded: []string{"server/main.go"},
		Comparison: base.BaseComparison{
			Kind:   "not_compared",
			Failed: []base.BaseComparisonFailure{{Base: base.BaseWeb, Error: "missing dir"}},
		},
	}
	ans := ApplyAnswer(rec)
	wantLines := []string{
		"server  server  reloaded",
		"server  s1  failed: bad",
		"    boom",
		"server  s2  stopped",
		"server  s3  failed",
		"    crashed",
		"stopped at its web step",
		"    build failed",
		"restart needed: server/main.go (pig-roam restart applies it)",
		"base not compared: web: missing dir",
	}
	if !slices.Equal(ans.Lines, wantLines) {
		t.Fatalf("ApplyAnswer lines =\n%#v\nwant\n%#v", ans.Lines, wantLines)
	}

	// ServerCommands: stop & apply
	var stopped atomic.Bool
	var recordedBases atomic.Bool
	rt := &base.ServerRuntime{
		Stop: func() { stopped.Store(true) },
		Apply: func(context.Context) (base.ApplyResult, error) {
			return base.ApplyResult{Record: rec}, nil
		},
		Plugins: base.PluginsView{
			RecordBases: func() { recordedBases.Store(true) },
		},
	}
	stopCmd := StopCommand(func() *base.ServerRuntime { return rt })
	res, err := stopCmd.Run(context.Background())
	if err != nil || res != "stopping" || !stopped.Load() {
		t.Fatalf("stop command = (%v, %v, stopped=%v)", res, err, stopped.Load())
	}

	applyCmd := ApplyCommand(func() *base.ServerRuntime { return rt })
	applyRes, err := applyCmd.Run(context.Background())
	if err != nil || applyRes == nil {
		t.Fatalf("apply command = (%v, %v)", applyRes, err)
	}

	// PluginsObject: owner-only admission & lazy RecordBases on live.
	po := NewPluginsObject(func() *base.ServerRuntime { return rt }, nil)
	if err := po.Admit(base.P4Principal{Kind: "worker", Session: "s1"}); err == nil {
		t.Fatal("expected worker principal to be denied")
	} else if ce, ok := data.IsChordError(err); !ok || ce.Code != data.CodeForbidden {
		t.Fatalf("expected forbidden, got %v", err)
	}
	po.OnLive()
	if !recordedBases.Load() {
		t.Fatal("expected RecordBases to be called on live")
	}
	seq, err := po.Apply(context.Background())
	if err != nil || seq != 3 {
		t.Fatalf("PluginsObject.Apply = (%d, %v)", seq, err)
	}
}
