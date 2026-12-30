// This file ports upstream apps/p4/plugins/tools/plugin.ts: the maker of the
// tools plugin's names ("pi.tools.<short>"), plus the coding tools kind name
// and canonical tool list from contract.ts referenced by agent-tools.ts.
package roamcore

import "slices"

// ToolsPluginName is the tools plugin's namespace ("pi.tools").
const ToolsPluginName = "pi.tools"

// ToolsPlugin is the validated PluginNamespace for pi.tools
// (upstream apps/p4/plugins/tools/plugin.ts:7).
var ToolsPlugin = mustPluginNamespace(ToolsPluginName)

// ToolsPluginID returns "pi.tools.<short>" after validating short.
func ToolsPluginID(short string) (string, error) {
	return ToolsPlugin.ID(short)
}

// CodingToolsKindName is the coding tools thing kind name ("pi.tools.coding").
const CodingToolsKindName = "pi.tools.coding"

// CodingToolName identifies one of the four Durable coding tools.
type CodingToolName string

const (
	CodingToolRead  CodingToolName = "read"
	CodingToolWrite CodingToolName = "write"
	CodingToolEdit  CodingToolName = "edit"
	CodingToolBash  CodingToolName = "bash"
)

// CodingTools lists Durable's coding tools in canonical order.
var CodingTools = []CodingToolName{
	CodingToolRead,
	CodingToolWrite,
	CodingToolEdit,
	CodingToolBash,
}

// IsValidCodingTool reports whether name is one of CodingTools.
func IsValidCodingTool(name CodingToolName) bool {
	return slices.Contains(CodingTools, name)
}
