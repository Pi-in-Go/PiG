package roamharness

import (
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
)

// SubagentTool is the tool every subagent keeps regardless of its allowlist
// (apps/p4/plugins/harness/tool-allowlist.ts:17).
const SubagentTool = "subagent"

// ToolsAllowlist is a subagent conversation's tools allowlist (nil clears the filter).
type ToolsAllowlist = []string

// AllowedToolsResult is the Durable tools filter and codemode selection status computed by AllowedTools
// (apps/p4/plugins/harness/tool-allowlist.ts:28).
type AllowedToolsResult struct {
	Tools    []*durable.ToolRegistration
	Cleared  bool
	Codemode bool
}

// AllowedTools computes Durable's tools filter for allowed over installed (apps/p4/plugins/harness/tool-allowlist.ts:24).
// A nil allowed slice clears the filter (Cleared: true, Tools: nil, Codemode: true).
// A non-nil empty slice leaves only SubagentTool and ReplyTool (and disables codemode).
func AllowedTools(
	allowed ToolsAllowlist,
	installed durable.RegistrySnapshot,
	codemode *durable.Extension,
) AllowedToolsResult {
	if allowed == nil {
		return AllowedToolsResult{Tools: nil, Cleared: true, Codemode: true}
	}
	names := make(map[string]bool, len(allowed))
	for _, name := range allowed {
		names[name] = true
	}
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

	var codemodeExtName string
	if codemode != nil {
		codemodeExtName = codemode.Name
	}

	kept := make([]*durable.ToolRegistration, 0)
	taken := make(map[string]bool)
	for _, rt := range installed.Tools() {
		tool := rt.Tool
		if tool == nil || taken[tool.ToolSchema.Name] {
			continue
		}
		toolName := tool.ToolSchema.Name
		var nsName string
		if ns := namespaces[toolName]; ns != nil {
			nsName = ns.Name
		}
		given := toolName == SubagentTool ||
			toolName == ReplyTool ||
			(names[toolName] && tool.CallableBy(durable.CallerModel)) ||
			(nsName != "" && names[nsName]) ||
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
