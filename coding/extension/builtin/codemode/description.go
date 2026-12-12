// Package codemode is the built-in `codemode` extension: the tool that lets the model write JavaScript that calls
// other tools. The script runs in the sandbox of package codemode (docs/specs/builtin-codemode-tool-search.md).
//
// Scripts use `tools`, `api()`, `ALL_TOOLS`, `text()`, `image()`, `exit()`, `store()`/`load()`, `console.*`, and
// `return <value>`, may start with a `// @options:` line, and reach the model catalog, classifiers, and image models
// through `models.*`. Results start with a "Script completed" or "Script failed" header.
//
// Scripts can call the agent loop's nested tools: active `direct` tools and every `codemode` or `deferred` tool. Nested
// calls run through the agent loop's tool pipeline (`ToolContext.ExecuteTool`), so validation, `tool_call` and
// `tool_result` hooks, and permission checks apply exactly as for direct calls. Only the script's output reaches the
// model; nested results do not.
//
// Ports packages/coding-agent/src/extensions/codemode/{tool,execute,renderer,index}.ts.
package codemode

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	sandbox "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/internal/codingagent"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// ToolName is the name of the tool.
const ToolName = "codemode"

// DefaultInlineBudget is the default token budget for tool declarations in the `codemode` section, in estimated tokens.
// upstream: packages/coding-agent/src/core/settings-defaults.ts:SETTINGS_DEFAULTS
const DefaultInlineBudget = 0

// DocsPath is the reference for scripts: globals, tool results, `store()`, the `models` API, and limits. It is the
// codemode page of the documentation bundle PiG materializes under its config root, the directory the system prompt's
// docs section names.
//
// Ports packages/coding-agent/src/extensions/codemode/tool.ts (CODEMODE_DOCS_PATH).
func DocsPath() string {
	// pig additive (D22): Pi names the docs of its installed package; PiG names its materialized documentation bundle.
	// pig additive (D92): the literal "docs" is pigdocs.SubDir, so a Binary that strips docs does not link pigdocs.
	path, _ := codingagent.PigDocsFile("codemode.md")
	return path
}

// docsCitation formats sentence, which holds one %s, with DocsPath, or is empty when the process strips the docs bundle
// and never writes the page.
// pig additive (D92): no text points at a docs page a docs strip never writes.
func docsCitation(sentence string) string {
	path, ok := codingagent.PigDocsFile("codemode.md")
	if !ok {
		return ""
	}
	return fmt.Sprintf(sentence, path)
}

// textOutputSchema is what a script sees of a tool without an output schema: its text output.
var textOutputSchema = json.RawMessage(`{"type":"string"}`)

// toDeclaration is what a script sees of a tool: its description followed by its prompt guidelines, which the system
// prompt only has for declared tools. Tools without an output schema resolve to their text output.
//
// Ports packages/coding-agent/src/extensions/codemode/tool.ts (toCodemodeDeclaration).
func toDeclaration(tool extension.AgentTool, guidelines []string) sandbox.Tool {
	return buildDeclaration(tool.Name, tool.Description, tool.Parameters, tool.OutputSchema, guidelines)
}

func buildDeclaration(name, desc string, parameters, outputSchema json.RawMessage, guidelines []string) sandbox.Tool {
	output := outputSchema
	if len(output) == 0 {
		output = textOutputSchema
	}
	var bullets []string
	for _, guideline := range guidelines {
		if trimmed := jsstring.Trim(guideline); trimmed != "" {
			bullets = append(bullets, "- "+trimmed)
		}
	}
	description := desc
	if len(bullets) > 0 {
		description = jsstring.Trim(desc) + "\n\n" + strings.Join(bullets, "\n")
	}
	return sandbox.Tool{Name: name, Description: description, InputSchema: parameters, OutputSchema: output}
}

// callableTools are the tools a script may call: every given tool except the codemode tool itself.
func callableTools(tools []extension.AgentTool) []extension.AgentTool {
	return slices.DeleteFunc(slices.Clone(tools), func(tool extension.AgentTool) bool { return tool.Name == ToolName })
}

// CreateCodemodeSection returns the `codemode` prompt section: the namespaces of the tools scripts can call, one line
// each, and the names of the other tools, with declarations within `budget` (estimated tokens). It lists the tools
// without `direct` exposure; with mode `only` also the active `direct` tools, with their declarations whatever the
// budget, since requests leave those out. Deferred tools are not named, but their namespaces are listed. Listed tools
// carry their prompt guidelines, which the system prompt only has for declared tools. Listing by exposure, not by the
// active set, keeps the section unchanged when `tool_search` loads a tool.
//
// Ports packages/coding-agent/src/extensions/codemode/tool.ts (createCodemodeSection).
func CreateCodemodeSection(tools []extension.ToolInfo, pending []extension.PendingNamespace, active map[string]bool, mode string, budget int) (string, bool) {
	hidden := func(tool extension.ToolInfo) bool {
		return mode == ModeOnly && tool.Exposure == extension.ToolExposureDirect && active[tool.Name]
	}
	var listed []extension.ToolInfo
	for _, tool := range tools {
		if tool.Exposure == extension.ToolExposureCodemode || tool.Exposure == extension.ToolExposureDeferred || hidden(tool) {
			listed = append(listed, tool)
		}
	}
	nsIndex := map[string]int{}
	var namespaces []sandbox.DiscoveryNamespace
	var catalogTools []sandbox.DiscoveryTool
	inline := map[string]bool{}
	for _, tool := range listed {
		if tool.Namespace != nil {
			ns := sandbox.DiscoveryNamespace{
				Name:         tool.Namespace.Name,
				Description:  tool.Namespace.Description,
				Instructions: tool.Namespace.Instructions,
				Aliases:      tool.Namespace.Aliases,
			}
			if idx, exists := nsIndex[tool.Namespace.Name]; exists {
				namespaces[idx] = ns
			} else {
				nsIndex[tool.Namespace.Name] = len(namespaces)
				namespaces = append(namespaces, ns)
			}
		}
		if hidden(tool) {
			inline[tool.Name] = true
		}
		if tool.Exposure != extension.ToolExposureDeferred {
			decl := buildDeclaration(tool.Name, tool.Description, tool.Parameters, tool.OutputSchema, tool.PromptGuidelines)
			nsName := ""
			if tool.Namespace != nil {
				nsName = tool.Namespace.Name
			}
			catalogTools = append(catalogTools, sandbox.DiscoveryTool{
				Name:         decl.Name,
				Description:  decl.Description,
				InputSchema:  decl.InputSchema,
				OutputSchema: decl.OutputSchema,
				Namespace:    nsName,
			})
		}
	}
	for _, entry := range pending {
		if idx, exists := nsIndex[entry.Namespace.Name]; exists {
			namespaces[idx].Pending = true
		} else {
			nsIndex[entry.Namespace.Name] = len(namespaces)
			namespaces = append(namespaces, sandbox.DiscoveryNamespace{
				Name:         entry.Namespace.Name,
				Description:  entry.Namespace.Description,
				Instructions: entry.Namespace.Instructions,
				Aliases:      entry.Namespace.Aliases,
				Pending:      true,
			})
		}
	}
	return sandbox.CodemodeSection(sandbox.DiscoveryCatalog{Tools: catalogTools, Namespaces: namespaces}, budget, inline)
}
