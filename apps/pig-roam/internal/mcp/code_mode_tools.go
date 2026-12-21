package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	pigmcp "github.com/Pi-in-Go/PiG/mcp"
)

const (
	maxNamePartChars = 30
	maxSummaryChars  = 250
)

// PendingToolNamespace extends durable.ToolNamespace with Pending so a server
// whose initial tools are still connecting can expose a pending namespace.
// Upstream: @earendil-works/p4/v1/worker (`ToolNamespace`).
type PendingToolNamespace struct {
	durable.ToolNamespace
	Pending bool
}

// CodeModeTool wraps a harness.HarnessTool together with its code-mode
// namespace and optional owning thing id.
// Upstream: @earendil-works/p4/v1/worker/harness (`CodeModeTool`).
type CodeModeTool struct {
	harness.HarnessTool
	Thing     base.ThingId
	Namespace PendingToolNamespace
}

// NamePart sanitizes a server name into a tool-name segment: non-alphanumeric
// runs become `_`, leading/trailing `_` are trimmed, capped at 30 chars, and
// empty falls back to "server".
// Upstream: apps/p4/plugins/mcp/code-mode-tools.ts:25-32.
func NamePart(name string) string {
	part := nonAlnumRunPattern.ReplaceAllString(name, "_")
	part = strings.Trim(part, "_")
	if len(part) > maxNamePartChars {
		part = part[:maxNamePartChars]
		part = strings.TrimSuffix(part, "_")
	}
	if part == "" {
		return "server"
	}
	return part
}

// HashedPart appends a short sha256 hex suffix of seed to plain, lengthening
// by 2 hex chars while present in taken, and inserts the result into taken.
// Upstream: apps/p4/plugins/mcp/code-mode-tools.ts:41-48.
func HashedPart(plain, seed string, taken map[string]bool) string {
	sum := sha256.Sum256([]byte(seed))
	hexHash := hex.EncodeToString(sum[:])
	length := 6
	for taken[plain+"_"+hexHash[:length]] && length+2 <= len(hexHash) {
		length += 2
	}
	part := plain + "_" + hexHash[:length]
	taken[part] = true
	return part
}

// NamespaceOf builds a server's code-mode ToolNamespace (`mcp__<part>`).
// Upstream: apps/p4/plugins/mcp/code-mode-tools.ts:57-71.
func NamespaceOf(part, name, description, instructions string) durable.ToolNamespace {
	summary := pigmcp.McpServerSummary(description, instructions)
	runeCount := utf8.RuneCountInString(summary)
	line := summary
	if runeCount > maxSummaryChars {
		runes := []rune(summary)
		trimmed := strings.TrimRight(string(runes[:maxSummaryChars-1]), " \t\n\r")
		line = trimmed + "…"
	}
	desc := fmt.Sprintf(`The MCP server "%s".`, name)
	if line != "" {
		desc = fmt.Sprintf(`The MCP server "%s": %s`, name, line)
	}
	return durable.ToolNamespace{
		Name:         "mcp__" + part,
		Description:  desc,
		Instructions: instructions,
	}
}

// IsJSONObject reports whether raw is a JSON object (`{...}`), not null or array.
// Upstream: apps/p4/plugins/mcp/code-mode-tools.ts:74-76.
func IsJSONObject(raw json.RawMessage) bool {
	_, ok := objectMembers(raw)
	return ok
}

// ToolShape returns the description, normalized parameters schema, and
// structured output schema for an MCP tool in code mode.
// Upstream: apps/p4/plugins/mcp/code-mode-tools.ts:82-88.
func ToolShape(server string, tool McpTool, schemaRaw json.RawMessage, outputRaw json.RawMessage) (
	description string,
	parameters map[string]any,
	structuredOutputSchema map[string]any,
) {
	description = trimWhitespace(tool.Description)
	if description == "" {
		description = trimWhitespace(tool.Title)
	}
	if description == "" {
		description = fmt.Sprintf("The MCP tool %s of %s.", tool.Name, server)
	}
	norm := pigmcp.NormalizeMcpInputSchema(schemaRaw)
	_ = json.Unmarshal(norm, &parameters)

	var validOutput json.RawMessage
	if IsJSONObject(outputRaw) {
		validOutput = outputRaw
	}
	resSchemaRaw := pigmcp.CreateMcpResultSchema(validOutput)
	_ = json.Unmarshal(resSchemaRaw, &structuredOutputSchema)
	return description, parameters, structuredOutputSchema
}

// AnswerOf converts a server's `tools/call` result into a durable.ToolExecutionResult
// with model-facing output content and `_meta`-stripped structuredOutput.
// Upstream: apps/p4/plugins/mcp/code-mode-tools.ts:91-105.
func AnswerOf(server, tool string, called any) (durable.ToolExecutionResult, error) {
	res, err := decodeCallToolResult(called)
	if err != nil {
		return durable.ToolExecutionResult{}, err
	}
	llmContent := pigmcp.ToMcpModelContent(server, res, pigmcp.McpModelContentOptions{})
	output := make([]ai.ToolResultMessageContent, 0, len(llmContent)+1)
	hasNonEmptyText := false
	for _, block := range llmContent {
		switch block.Type {
		case pigmcp.LLMContentTypeText:
			if trimWhitespace(block.Text) != "" {
				hasNonEmptyText = true
			}
			output = append(output, ai.TextContent{Text: block.Text})
		case pigmcp.LLMContentTypeImage:
			output = append(output, ai.ImageContent{Data: block.Data, MimeType: block.MimeType})
		}
	}
	isErr := res.IsError != nil && *res.IsError
	if isErr && !hasNonEmptyText {
		output = append(output, ai.TextContent{Text: fmt.Sprintf("The MCP tool %s/%s failed.", server, tool)})
	}

	wholeMap := make(map[string]any)
	if len(res.Raw) > 0 {
		_ = json.Unmarshal(res.Raw, &wholeMap)
	} else {
		raw, err := json.Marshal(res)
		if err == nil {
			_ = json.Unmarshal(raw, &wholeMap)
		}
	}
	delete(wholeMap, "_meta")

	return durable.ToolExecutionResult{
		Output:              output,
		IsError:             &isErr,
		StructuredOutput:    wholeMap,
		HasStructuredOutput: true,
	}, nil
}

func decodeCallToolResult(called any) (pigmcp.CallToolResult, error) {
	if r, ok := called.(*pigmcp.CallToolResult); ok && r != nil {
		return *r, nil
	}
	if r, ok := called.(pigmcp.CallToolResult); ok {
		return r, nil
	}
	raw, err := json.Marshal(called)
	if err != nil {
		return pigmcp.CallToolResult{}, err
	}
	var out pigmcp.CallToolResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return pigmcp.CallToolResult{}, err
	}
	out.Raw = raw
	return out, nil
}
