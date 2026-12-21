package subagents

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// Upstream apps/p4/plugins/subagents/orphans.ts: aborts live Anchor tasks
// whose owned conversation has no subagent entry in settings (e.g. a spawn
// cut off by a crash between Durable creation and A's registration).

const orphanScanPage = 50

var liveAnchorStatuses = []durable.TaskStatus{
	durable.TaskRunning,
	durable.TaskCompleting,
}

// EndOrphans aborts every live Anchor in d whose owned conversation has no
// named subagent in settings.
func EndOrphans(ctx context.Context, d durableharness.Harness, settings *SettingsState) error {
	if d == nil || settings == nil || !settings.Known {
		return nil
	}
	for _, status := range liveAnchorStatuses {
		if err := endOrphansIn(ctx, d, settings, status); err != nil {
			return err
		}
	}
	return nil
}

func endOrphansIn(ctx context.Context, d durableharness.Harness, settings *SettingsState, status durable.TaskStatus) error {
	var cursor durable.Cursor
	kind := Anchor.Definition.Name
	for {
		type pageResult struct {
			orphans []durable.TaskId
			next    *durable.Cursor
		}
		res, err := durable.Commit(ctx, d, func(tx durable.Tx) (pageResult, error) {
			st := status
			anchors, err := tx.ScanTasks(durable.TaskQuery{
				Kind:   &kind,
				Status: &st,
			}, orphanScanPage, cursor)
			if err != nil {
				return pageResult{}, err
			}
			var orphans []durable.TaskId
			for _, anchor := range anchors.Items {
				id := anchor.Id
				convs, err := tx.ScanConversations(durable.ConversationQuery{
					OwnerTaskId: &id,
				}, 1, nil)
				if err != nil {
					return pageResult{}, err
				}
				if len(convs.Items) == 0 {
					orphans = append(orphans, id)
					continue
				}
				key := harness.ConversationKeyOf(convs.Items[0].Id)
				if own, ok := settings.Conversations[key]; !ok || own.Name == "" {
					orphans = append(orphans, id)
				}
			}
			return pageResult{orphans: orphans, next: anchors.Next}, nil
		})
		if err != nil {
			return err
		}
		for _, anchorID := range res.orphans {
			if _, err := d.AbortTask(ctx, anchorID); err != nil {
				return err
			}
		}
		if res.next == nil {
			return nil
		}
		cursor = *res.next
	}
}
