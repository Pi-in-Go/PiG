// Package tools ports upstream apps/p4/plugins/tools/ (backend):
// CodingToolsKind (p4.tools.coding), its server registration, and the worker
// coding-part binding Durable's createCodingTools with live tick enforcement.
package tools

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
	durabletools "github.com/Pi-in-Go/PiG/durable/tools"
)

// PluginNamespace is the maker of the tools plugin's names (apps/p4/plugins/tools/plugin.ts).
var PluginNamespace = mustPluginNamespace("p4.tools")

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

func mustPluginID(ns base.PluginNamespace, short string) string {
	id, err := ns.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// Tools messages (apps/p4/plugins/tools/messages.ts:7).
const (
	MsgKindTitleKey  = "p4.tools.kindTitle"
	MsgKindTitleText = "Coding tools"
	MsgTickReadKey   = "p4.tools.tickRead"
	MsgTickReadText  = "Read files"
	MsgTickWriteKey  = "p4.tools.tickWrite"
	MsgTickWriteText = "Write files"
	MsgTickEditKey   = "p4.tools.tickEdit"
	MsgTickEditText  = "Edit files"
	MsgTickBashKey   = "p4.tools.tickBash"
	MsgTickBashText  = "Run commands (can also change files)"
)

func msgData(key, _ string) *contracts.MessageData {
	return &contracts.MessageData{Namespace: string(PluginNamespace.Name), Key: key, Params: []any{}}
}

// CodingToolsKind is p4.tools.coding (version 1, makers:"plugin", stacking:"nearest",
// a people's "view" tick and agents-only ticks read/write/edit/bash, defaultTicks all 5) (apps/p4/plugins/tools/contract.ts:16).
var CodingToolsKind = mustCodingToolsKind()

func mustCodingToolsKind() *things.ThingKind {
	view := things.Message(things.MsgTickPresent)
	k, err := things.DefineThing(mustPluginID(PluginNamespace, "coding"), things.ThingDeclaration{
		Version:  1,
		Makers:   things.MakersPlugin,
		Stacking: things.StackingNearest,
		Ticks: map[string]things.TickDeclaration{
			"view":  {Label: &view, For: things.TickForPeople},
			"read":  {Label: msgData(MsgTickReadKey, MsgTickReadText), For: things.TickForAgents},
			"write": {Label: msgData(MsgTickWriteKey, MsgTickWriteText), For: things.TickForAgents},
			"edit":  {Label: msgData(MsgTickEditKey, MsgTickEditText), For: things.TickForAgents},
			"bash":  {Label: msgData(MsgTickBashKey, MsgTickBashText), For: things.TickForAgents},
		},
		DefaultTicks: things.DefaultTicks{
			Everyone: []string{"view"},
			Agents:   []string{"read", "write", "edit", "bash"},
		},
		One: &things.OneThingDeclaration{Name: "Coding tools", Input: map[string]any{}},
	})
	if err != nil {
		panic(fmt.Sprintf("p4 tools: define CodingToolsKind: %v", err))
	}
	return k
}

// RegisterServer registers CodingToolsKind with a Things World (apps/p4/plugins/tools/server.ts:10).
func RegisterServer(world *things.World) error {
	world.RegisterKind(CodingToolsKind)
	return nil
}

// CodingPart returns the worker ThingHarness entry for CodingToolsKind (apps/p4/plugins/tools/worker.ts:34).
// It binds Durable's CreateCodingTools({Images}) filtered by the nearest held CodingToolsKind's published
// granted ticks as direct tools, with per-call live tick enforcement.
func CodingPart(images durabletools.ImageProcessor) harness.ThingHarness {
	return harness.ThingHarness{
		Kind: base.KindName(CodingToolsKind.Name),
		Info: CodingToolsKind.Info,
		Part: func(held []harness.HeldThing, _ harness.HarnessSession) harness.HarnessPart {
			if len(held) == 0 {
				return harness.HarnessPart{}
			}
			// Nearest stacking: last element is nearest (apps/p4/plugins/tools/worker.ts:37).
			nearest := held[len(held)-1]
			return harness.HarnessPart{
				Tools: CodingToolsFor(nearest, images),
			}
		},
	}
}

// CodingToolsFor builds the direct HarnessTools for a held CodingToolsKind thing with live tick checks
// (apps/p4/plugins/tools/worker.ts:47).
func CodingToolsFor(held harness.HeldThing, images durabletools.ImageProcessor) []harness.HarnessTool {
	var opts *durabletools.ReadToolOptions
	if images != nil {
		opts = &durabletools.ReadToolOptions{Images: images}
	}
	ext := durabletools.CreateCodingTools(opts)
	var out []harness.HarnessTool
	for _, tool := range ext.Tools {
		if !held.Granted[tool.ToolSchema.Name] {
			continue
		}
		orig := *tool
		origExec := orig.Execute
		toolName := orig.ToolSchema.Name
		ref := held.Ref

		orig.Execute = func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			if ref == nil {
				return durable.ToolExecutionResult{}, data.Forbidden(
					fmt.Sprintf("tools: %s is no longer given here (its tick was taken back)", toolName),
				)
			}
			stateWatch := ref.State()
			if stateWatch != nil && stateWatch.Value().Kind == harness.RefStateLoading {
				if err := waitSettled(ctx, stateWatch); err != nil {
					return durable.ToolExecutionResult{}, err
				}
			}
			if stateWatch == nil || stateWatch.Value().Kind != harness.RefStateLive || !ref.Granted()[toolName] {
				return durable.ToolExecutionResult{}, data.Forbidden(
					fmt.Sprintf("tools: %s is no longer given here (its tick was taken back)", toolName),
				)
			}
			return origExec(ctx, args, api)
		}

		out = append(out, harness.HarnessTool{
			ToolRegistration: &orig,
			Direct:           true,
		})
	}
	return out
}

// waitSettled waits until state leaves loading; returns ctx's cause only if ctx was cancelled
// (apps/p4/plugins/tools/worker.ts:75).
func waitSettled(ctx context.Context, state harness.NativeWatchable[harness.RefState]) error {
	if state.Value().Kind != harness.RefStateLoading {
		return nil
	}
	done := make(chan struct{})
	h, err := state.Watch(ctx, func(st harness.RefState) {
		if st.Kind != harness.RefStateLoading {
			select {
			case <-done:
			default:
				close(done)
			}
		}
	})
	if err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return nil
	}
	defer h.Stop()
	if state.Value().Kind != harness.RefStateLoading {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
