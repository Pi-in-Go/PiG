package roamsessions

import "slices"

// A session's agent thing on the page: its kind's last row living right here
// (rows come nearest last), held once per page with the members a session's
// views read (`settings`, `conversations`), and its main conversation (`main`,
// absent until answered).
// Upstream: apps/p4/plugins/sessions/session-agent.ts.

// SessionAgentFollow lists the extra agent-thing members followed on the page.
// Upstream: apps/p4/plugins/sessions/session-agent.ts (`FOLLOW`).
var SessionAgentFollow = []string{"settings", "conversations"}

// ThingListingRow is one row of a workspace's things listing for AgentKind.
// From is nil when the thing lives right in this workspace (not inherited from
// an ancestor).
type ThingListingRow struct {
	Thing ThingID
	From  *WorkspaceID
}

// ThingsListState is the loading/ready state of useThings(session, { kind: AgentKind }).
type ThingsListState struct {
	Ready bool
	Rows  []ThingListingRow
}

// SessionAgentTarget describes the hold parameters for a session's agent thing.
type SessionAgentTarget struct {
	Workspace SessionID
	Thing     ThingID
	Follow    []string
}

// ResolveSessionAgent returns the hold target for session's own agent thing:
// the last row of listed (rows come nearest last) only when listed is Ready and
// that row lives right in session (`From == nil`). Returns (nil, false) while
// loading, when empty, or when the nearest row is inherited from above.
// Upstream: apps/p4/plugins/sessions/session-agent.ts (`useSessionAgent`).
func ResolveSessionAgent(session SessionID, listed ThingsListState) (*SessionAgentTarget, bool) {
	if !listed.Ready || len(listed.Rows) == 0 {
		return nil, false
	}
	nearest := listed.Rows[len(listed.Rows)-1]
	if nearest.From != nil {
		return nil, false
	}
	return &SessionAgentTarget{
		Workspace: session,
		Thing:     nearest.Thing,
		Follow:    slices.Clone(SessionAgentFollow),
	}, true
}

// MainConversationOf returns the main conversation key answered by the session's
// agent thing, or ("", false) until it is answered.
// Upstream: apps/p4/plugins/sessions/session-agent.ts (`useMainConversation`).
func MainConversationOf(main *ConversationKey) (ConversationKey, bool) {
	if main == nil || *main == "" {
		return "", false
	}
	return *main, true
}
