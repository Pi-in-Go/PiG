package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

type fakeThingRef struct {
	state   *harness.Writable[harness.RefState]
	granted map[string]bool
	name    string
}

func (f *fakeThingRef) State() harness.NativeWatchable[harness.RefState] { return f.state }
func (f *fakeThingRef) Granted() map[string]bool                         { return f.granted }
func (f *fakeThingRef) Name() string                                     { return f.name }
func (f *fakeThingRef) Release()                                         {}

// Ports apps/p4/plugins/tools/test/contract.test.ts and worker.test.ts
func TestCodingToolsKindAndLiveTickEnforcement(t *testing.T) {
	if CodingToolsKind.Name != "p4.tools.coding" {
		t.Fatalf("CodingToolsKind.Name = %q", CodingToolsKind.Name)
	}
	if CodingToolsKind.Info.Makers != things.MakersPlugin || CodingToolsKind.Info.Stacking != things.StackingNearest {
		t.Fatalf("unexpected CodingToolsKind info: %+v", CodingToolsKind.Info)
	}
	if len(CodingToolsKind.Info.DefaultTicks.Agents) != 4 {
		t.Fatalf("expected 4 default agent ticks, got %v", CodingToolsKind.Info.DefaultTicks.Agents)
	}

	// Nearest stacking: last held thing wins; only granted ticks are offered as direct tools.
	ref := &fakeThingRef{
		state:   harness.NewWritable(harness.RefState{Kind: harness.RefStateLive}),
		granted: map[string]bool{"read": true, "bash": true},
		name:    "Coding tools",
	}
	part := CodingPart(nil)
	hp := part.Part([]harness.HeldThing{
		{Thing: "far", Granted: map[string]bool{"read": true, "write": true, "edit": true, "bash": true}, Ref: ref},
		{Thing: "near", Granted: map[string]bool{"read": true, "bash": true}, Ref: ref},
	}, nil)

	if len(hp.Tools) != 2 {
		t.Fatalf("expected 2 tools from nearest held thing, got %d", len(hp.Tools))
	}
	for _, tool := range hp.Tools {
		if !tool.Direct {
			t.Fatalf("expected coding tool %s to be Direct", tool.ToolSchema.Name)
		}
	}

	// Revoke "read" tick live -> Execute must refuse with forbidden.
	ref.granted = map[string]bool{"bash": true}
	var readTool harness.HarnessTool
	for _, tool := range hp.Tools {
		if tool.ToolSchema.Name == "read" {
			readTool = tool
		}
	}
	_, err := readTool.Execute(context.Background(), map[string]any{"path": "/etc/hosts"}, nil)
	chordErr, ok := data.IsChordError(err)
	if !ok || chordErr.Code != data.CodeForbidden || !strings.Contains(chordErr.Message, "tick was taken back") {
		t.Fatalf("expected forbidden tick-revoked error, got %v", err)
	}

	// Loading state waits until settled; settling to failed refuses with forbidden.
	ref.granted = map[string]bool{"read": true}
	ref.state.Set(harness.RefState{Kind: harness.RefStateLoading})
	go func() {
		ref.state.Set(harness.RefState{Kind: harness.RefStateFailed})
	}()
	_, err = readTool.Execute(context.Background(), map[string]any{"path": "/etc/hosts"}, nil)
	chordErr, ok = data.IsChordError(err)
	if !ok || chordErr.Code != data.CodeForbidden {
		t.Fatalf("expected forbidden when ref settles to failed, got %v", err)
	}
}
