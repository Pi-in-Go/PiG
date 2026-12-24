package subagents

import (
	"context"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// Upstream apps/p4/plugins/subagents/worker.ts: the subagents plugin on a
// session's worker:
//   - contributes the tasks extension (`pi.subagents.tasks`: Anchor + Carrier)
//     to HarnessPlugins in every conversation,
//   - provides the `subagent` tool when the nearest held SubagentToolsKind
//     grants `use`,
//   - runs the archive follower (stopping any active run of a newly archived
//     subagent once, re-arming if restored),
//   - sweeps orphaned Anchor tasks via EndOrphans when the harness opens.

// WorkerPluginID is the worker contribution id (`pi.subagents.subagents`).
var WorkerPluginID = PluginID("subagents")

// TasksExtensionName is the durable extension name (`pi.subagents.tasks`).
var TasksExtensionName = PluginID("tasks")

// SubagentWorker wires the worker-side lifecycle of the subagents plugin over
// SubagentSources and Runner.
type SubagentWorker struct {
	sources     SubagentSources
	host        Runner
	carrierTask CarrierTask

	mu      sync.Mutex
	stopped map[harness.ConversationKey]bool
}

// NewSubagentWorker constructs a SubagentWorker.
func NewSubagentWorker(sources SubagentSources, host Runner) *SubagentWorker {
	return &SubagentWorker{
		sources:     sources,
		host:        host,
		carrierTask: NewCarrierTask(sources, host),
		stopped:     make(map[harness.ConversationKey]bool),
	}
}

// CarrierTask returns the worker's Carrier task definition.
func (w *SubagentWorker) CarrierTask() CarrierTask {
	return w.carrierTask
}

// Extension returns the Durable extension (`pi.subagents.tasks`) carrying
// Anchor and Carrier for installation in HarnessPlugins.
func (w *SubagentWorker) Extension() harness.HarnessPluginExtension {
	return harness.HarnessPluginExtension{
		Extension: &durable.Extension{
			Name:  TasksExtensionName,
			Tasks: []durable.AnyTask{Anchor.Erased(), w.carrierTask.Erased()},
		},
	}
}

// ToolPart returns the tools and recording effect for held SubagentToolsKind
// things and SessionObjects, respecting override (`nearest = last`) and the
// `use` tick.
func (w *SubagentWorker) ToolPart(
	held []harness.HeldThing,
	objects SessionObjects,
	onGiven func(SessionObjects),
) ([]harness.HarnessTool, func()) {
	effect := func() {
		if onGiven != nil {
			onGiven(objects)
		}
	}
	if len(held) == 0 {
		return nil, effect
	}
	nearest := held[len(held)-1]
	if !nearest.Granted[TickUse] && (nearest.Ref == nil || !nearest.Ref.Granted()[TickUse]) {
		return nil, effect
	}
	return []harness.HarnessTool{
		NewSubagentTool(objects, w.sources, w.carrierTask, w.host),
	}, effect
}

// FollowSettings handles a settings update against open: newly archived
// subagents with an active run (`pi.live.run != nil`) are stopped once via
// StopConversation; unarchived subagents are cleared from `stopped` so a
// later archive stops them again.
func (w *SubagentWorker) FollowSettings(ctx context.Context, open OpenHarness, now *SettingsState) error {
	if open == nil || open.Closing() || now == nil || !now.Known {
		return nil
	}
	w.mu.Lock()
	for key := range w.stopped {
		if !now.Conversations[key].Archived {
			delete(w.stopped, key)
		}
	}
	w.mu.Unlock()

	for key, own := range now.Conversations {
		if !own.Archived || open.Closing() {
			continue
		}
		id, err := harness.ConversationIDOf(key)
		if err != nil {
			continue
		}
		w.mu.Lock()
		if w.stopped[key] {
			w.mu.Unlock()
			continue
		}
		w.stopped[key] = true
		w.mu.Unlock()

		live, err := durable.Snapshot(ctx, open.Durable(), durableharness.LiveDoc, id)
		// A restore may have arrived during this snapshot or a preceding stop.
		archived := true
		if w.sources.Settings != nil {
			latest := w.sources.Settings.Value()
			archived = latest != nil && latest.Known && latest.Conversations[key].Archived
		}
		if err == nil && archived && !open.Closing() && live != nil && live.Run != nil {
			err = w.stopConversation(ctx, open, key)
		}
		if err != nil || !archived {
			w.mu.Lock()
			delete(w.stopped, key)
			w.mu.Unlock()
			if err != nil && !open.Closing() {
				return err
			}
		}
	}
	return nil
}

// OnHarnessOpen resets per-worker archive-stop tracking, applies FollowSettings
// to the current settings, waits until settings are resolved (if known), and
// runs EndOrphans.
func (w *SubagentWorker) OnHarnessOpen(ctx context.Context, open OpenHarness) error {
	if open == nil {
		return nil
	}
	w.mu.Lock()
	clear(w.stopped)
	w.mu.Unlock()

	if w.sources.Settings != nil {
		known, err := WaitUntil(ctx, w.sources.Settings, func(now *SettingsState) bool {
			return now != nil && (now.Known || now.Ended)
		})
		if err != nil {
			return err
		}
		if known != nil && known.Known && !open.Closing() {
			if err := w.FollowSettings(ctx, open, known); err != nil {
				return err
			}
			if !open.Closing() {
				return EndOrphans(ctx, open.Durable(), known)
			}
		}
	}
	return nil
}

func (w *SubagentWorker) stopConversation(ctx context.Context, open OpenHarness, key harness.ConversationKey) error {
	if w.host != nil {
		return w.host.StopConversation(ctx, open, key)
	}
	return DefaultStopConversation(ctx, open, key)
}
