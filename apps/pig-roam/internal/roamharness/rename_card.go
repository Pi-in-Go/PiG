package roamharness

import (
	"encoding/json"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/transcript"
)

// RenameToolName is the `rename` tool's installed name (`p4__things__workspace__rename`)
// (apps/p4/plugins/harness/rename-card.ts:10).
var RenameToolName = AgentTool(WorkspaceKindName, "rename")

// RenameCard returns the transcript ToolCard for the `rename` tool
// (apps/p4/plugins/harness/rename-card.ts:13).
func RenameCard() transcript.ToolCard {
	return transcript.ToolCard{
		Describe: func(call transcript.CardCall) *transcript.Label {
			return &transcript.Label{
				Kind:   "edit",
				Verb:   TranscriptMessage(MsgCardRenamed),
				Object: quotedRenameTarget(call),
			}
		},
		Running: func(call transcript.CardCall) *transcript.Label {
			return &transcript.Label{
				Kind:   "edit",
				Verb:   TranscriptMessage(MsgCardRenaming),
				Object: quotedRenameTarget(call),
			}
		},
		Summary: func(count int) transcript.ToolCardSummary {
			return transcript.ToolCardSummary{
				Message: TranscriptMessage(MsgCardRenamedTimes, count),
				Count:   count,
			}
		},
	}
}

func quotedRenameTarget(call transcript.CardCall) string {
	name, ok := renameCardNameOf(call)
	if !ok {
		return ""
	}
	return "“" + name + "”"
}

func renameCardNameOf(call transcript.CardCall) (string, bool) {
	var args map[string]any
	if call.Args.Kind == transcript.CardArgsObject {
		args = call.Args.Value
	} else {
		if err := json.Unmarshal([]byte(call.Args.Text), &args); err != nil {
			return "", false
		}
	}
	if args == nil {
		return "", false
	}
	name, ok := args["name"].(string)
	return name, ok
}
