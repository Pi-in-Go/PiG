package subagents

// Upstream apps/p4/plugins/subagents/names.ts: the `subagent` tool's names
// shared by the worker and the page.

const (
	// SubagentTool is the tool's name: every conversation's, and every subagent
	// keeps it whatever its allowlist (harness/tool-allowlist.ts).
	SubagentTool = "subagent"

	// MainName is the main agent's name in the tool's calls: no subagent takes it.
	MainName = "main"

	// ReplyTool is the harness's one-shot reply tool (harness/reply.ts): its
	// result's details carry `{ reply }`.
	ReplyTool = "reply"
)
