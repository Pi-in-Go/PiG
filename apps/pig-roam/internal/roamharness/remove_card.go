package roamharness

import (
	"encoding/json"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
)

// RemoveToolName is the `remove` tool's installed name (`p4__things__workspace__remove`)
// (apps/p4/plugins/harness/remove-card.ts:11).
var RemoveToolName = AgentTool(WorkspaceKindName, "remove")

// RemovedDetails is a `remove` call's details: the name read before removal, and
// whether it removed a "thing" or a "workspace" (apps/p4/plugins/harness/remove-card.ts:14).
type RemovedDetails struct {
	Name    string `json:"name"`
	Removed string `json:"removed"` // "thing" | "workspace"
}

// RemoveCard returns the transcript ToolCard for the `remove` tool
// (apps/p4/plugins/harness/remove-card.ts:17).
func RemoveCard() transcript.ToolCard {
	return transcript.ToolCard{
		Describe: func(call transcript.CardCall) *transcript.Label {
			key := MsgCardRemovedThing
			if removeCardPlaceOf(call) {
				key = MsgCardRemovedPlace
			}
			return &transcript.Label{
				Kind: "edit",
				Verb: TranscriptMessage(key),
			}
		},
		Running: func(_ transcript.CardCall) *transcript.Label {
			return &transcript.Label{
				Kind: "edit",
				Verb: TranscriptMessage(MsgCardRemoving),
			}
		},
		Summary: func(count int) transcript.ToolCardSummary {
			return transcript.ToolCardSummary{
				Message: TranscriptMessage(MsgCardRemovedTimes, count),
				Count:   count,
			}
		},
	}
}

func removeCardPlaceOf(call transcript.CardCall) bool {
	if call.Args.Kind == transcript.CardArgsObject {
		v, ok := call.Args.Value["thing"]
		return !ok || v == nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(call.Args.Text), &m); err == nil {
		v, ok := m["thing"]
		return !ok || v == nil
	}
	return !strings.HasPrefix(call.Args.Text, `{"thing"`)
}
