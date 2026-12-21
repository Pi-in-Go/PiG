package subagents

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
)

// Upstream apps/p4/plugins/subagents/agents.ts: a session's subagents from
// its agent thing A (its settings and conversations lists): each subagent is
// a conversation A reports whose settings row has a `name`, sorted with running
// ones first and then by lastActivityAt newest first.

// ConversationRow is one conversation as the session's agent thing reports it.
type ConversationRow = sessions.ConversationInfo

// SettingRow is one conversation's own choices on the session's agent thing.
type SettingRow struct {
	Conversation harness.ConversationKey `json:"conversation"`
	Name         string                  `json:"name,omitempty"`
	ForkedAt     *int64                  `json:"forkedAt,omitempty"`
	Model        *harness.ModelChoice    `json:"model,omitempty"`
	HasModel     bool                    `json:"-"`
	Location     *harness.Location       `json:"location,omitempty"`
	HasLocation  bool                    `json:"-"`
	Tools        []string                `json:"tools,omitempty"`
	HasTools     bool                    `json:"-"`
	Reply        map[string]any          `json:"reply,omitempty"`
	Archived     bool                    `json:"archived,omitempty"`
}

// Subagent pairs a subagent's name and settings row with its conversation row.
type Subagent struct {
	Name string
	Own  SettingRow
	Row  ConversationRow
}

// Agents holds the computed subagents view for a session.
type Agents struct {
	Main      harness.ConversationKey
	MainRow   *ConversationRow
	Subagents []Subagent
	Named     map[harness.ConversationKey]SettingRow
}

// ComputeAgents derives the subagents view from the agent thing's main
// conversation, settings rows, and live conversation rows (upstream useAgents).
func ComputeAgents(
	main harness.ConversationKey,
	settings []SettingRow,
	conversations []ConversationRow,
) Agents {
	named := make(map[harness.ConversationKey]SettingRow)
	for _, row := range settings {
		if row.Name != "" {
			named[row.Conversation] = row
		}
	}

	var mainRow *ConversationRow
	subagents := make([]Subagent, 0, len(conversations))
	for i := range conversations {
		row := conversations[i]
		key := harness.ConversationKey(row.Conversation)
		if key == main && mainRow == nil {
			cp := row
			mainRow = &cp
		}
		if own, ok := named[key]; ok {
			subagents = append(subagents, Subagent{
				Name: own.Name,
				Own:  own,
				Row:  row,
			})
		}
	}
	slices.SortStableFunc(subagents, ByWork)

	return Agents{
		Main:      main,
		MainRow:   mainRow,
		Subagents: subagents,
		Named:     named,
	}
}

// ByWork orders subagents with busy ones first, then by LastActivityAt descending.
func ByWork(a, b Subagent) int {
	aBusy := 0
	if a.Row.Run.Kind == "busy" {
		aBusy = 1
	}
	bBusy := 0
	if b.Row.Run.Kind == "busy" {
		bBusy = 1
	}
	if aBusy != bBusy {
		return bBusy - aBusy
	}
	if b.Row.LastActivityAt > a.Row.LastActivityAt {
		return 1
	}
	if b.Row.LastActivityAt < a.Row.LastActivityAt {
		return -1
	}
	return 0
}

// EpochMs re-exports base.EpochMs for convenience.
type EpochMs = base.EpochMs
