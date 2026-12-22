package subagents

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
)

// Upstream apps/p4/plugins/subagents/contract.web.ts: the subagents plugin's
// component tokens and prop shapes for web facets.

// Component token names exposed by pi.subagents.
var (
	// SubagentsBarToken is `pi.subagents.bar`, the bar above the main conversation's
	// composer while the session has unarchived subagents.
	SubagentsBarToken = PluginID("bar")

	// SubagentTitleToken is `pi.subagents.title`, the breadcrumb title of a
	// session view bound to a subagent's conversation.
	SubagentTitleToken = PluginID("title")
)

// SubagentsBarProps mirrors upstream SubagentsBar component props.
type SubagentsBarProps struct {
	Session base.SessionId `json:"session"`
}

// SubagentTitleProps mirrors upstream SubagentTitle component props.
type SubagentTitleProps struct {
	Session      base.SessionId          `json:"session"`
	Conversation harness.ConversationKey `json:"conversation"`
}
