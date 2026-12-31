package roamharness

import (
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
)

// SubagentTool is the legacy subagent tool name exposed in harness metadata.
const SubagentTool = "subagent"

// keptSubagentTools are the subagent messaging tools a subagent with any non-empty
// allowlist keeps (apps/roam/plugins/harness/tool-allowlist.ts:21).
var keptSubagentTools = map[string]bool{
	"pi__subagents__tools__send":   true,
	"pi__subagents__tools__answer": true,
	"pi__subagents__tools__list":   true,
}

// ToolsAllowlist is a subagent conversation's tools allowlist (nil clears the filter).
type ToolsAllowlist = []string

// AllowedToolsResult is the Durable tools filter and codemode selection status computed by AllowedTools
// (apps/roam/plugins/harness/tool-allowlist.ts:28).
type AllowedToolsResult struct {
	Tools    []*durable.ToolRegistration
	Cleared  bool
	Codemode bool
}

// AllowedTools computes Durable's tools filter for allowed over installed (apps/roam/plugins/harness/tool-allowlist.ts:28-77).
// Main-only tools (Scope="main") are always excluded.
// A nil allowed slice returns every non-main-only installed tool deduplicated by name (Cleared: true, Codemode: true).
// A non-nil empty slice leaves only ReplyTool and disables codemode.
// A non-empty slice additionally keeps installed subagent send/answer/list tools (enabling codemode when present),
// grants direct tools only by exact name, and grants non-direct namespaced tools only by namespace name.
func AllowedTools(
	allowed ToolsAllowlist,
	installed durable.RegistrySnapshot,
	codemode *durable.Extension,
) AllowedToolsResult {
	if installed == nil {
		return AllowedToolsResult{
			Tools:    []*durable.ToolRegistration{},
			Cleared:  allowed == nil,
			Codemode: allowed == nil,
		}
	}
	if allowed == nil {
		kept := make([]*durable.ToolRegistration, 0)
		taken := make(map[string]bool)
		for _, rt := range installed.Tools() {
			tool := rt.Tool
			if tool == nil || taken[tool.ToolSchema.Name] || MainOnlyTool(tool) {
				continue
			}
			taken[tool.ToolSchema.Name] = true
			kept = append(kept, tool)
		}
		return AllowedToolsResult{Tools: kept, Cleared: true, Codemode: true}
	}
	names := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		names[name] = true
	}
	messages := len(allowed) > 0
	namespaces := durablecodemode.NamespacesOf(installed.Installed())
	withCodemode := names[durablecodemode.ToolName]
	if !withCodemode {
		for _, ns := range namespaces {
			if ns != nil && names[ns.Name] {
				withCodemode = true
				break
			}
		}
	}
	if !withCodemode && messages {
		for _, rt := range installed.Tools() {
			if rt.Tool != nil && keptSubagentTools[rt.Tool.ToolSchema.Name] {
				withCodemode = true
				break
			}
		}
	}

	var codemodeExtName string
	if codemode != nil {
		codemodeExtName = codemode.Name
	}

	kept := make([]*durable.ToolRegistration, 0)
	taken := make(map[string]bool)
	for _, rt := range installed.Tools() {
		tool := rt.Tool
		if tool == nil || taken[tool.ToolSchema.Name] || MainOnlyTool(tool) {
			continue
		}
		toolName := tool.ToolSchema.Name
		direct := tool.CallableBy(durable.CallerModel)
		var nsName string
		if ns := namespaces[toolName]; ns != nil {
			nsName = ns.Name
		}
		given := toolName == ReplyTool ||
			(messages && keptSubagentTools[toolName]) ||
			(names[toolName] && direct) ||
			(nsName != "" && names[nsName] && !direct) ||
			(withCodemode && ((codemodeExtName != "" && rt.Extension != nil && rt.Extension.Name == codemodeExtName) || toolName == durablecodemode.ToolName))
		if !given {
			continue
		}
		taken[toolName] = true
		kept = append(kept, tool)
	}
	return AllowedToolsResult{
		Tools:    kept,
		Cleared:  false,
		Codemode: withCodemode,
	}
}
