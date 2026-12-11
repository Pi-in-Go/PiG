// Ports packages/durable/src/codemode/describe.ts.

package codemode

import (
	"encoding/json"
	"slices"
	"strings"

	cm "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/internal/jsstring/localecompare"
)

// DefaultInlineBudget is the default token budget of the tool declarations in the `codemode` section: none, so the
// section lists namespaces and tool names, and scripts look up APIs with `api()`.
const DefaultInlineBudget = 0

const textOutputSchema = `{"type":"string"}`

// Description is the code mode tool's description: the script environment and its globals, the same for every
// conversation.
func Description(models bool) string {
	if models {
		return cm.CodemodeDescription + "\n\n" + ModelsDescription
	}
	return cm.CodemodeDescription
}

// declarationOf is what a script sees of a tool: its declaration. Tools without an output schema resolve to their text
// output.
func declarationOf(tool *durable.ToolRegistration) (cm.Tool, error) {
	input, err := tool.ParametersJSON()
	if err != nil {
		return cm.Tool{}, err
	}
	output := json.RawMessage(textOutputSchema)
	if tool.StructuredOutputSchema != nil {
		//portlint:allow mapkeyorder StructuredOutputSchema is a Go map with no recorded member order; renderToolSample sorts property names, and sorted members are how a Go-authored schema stringifies (ai.ToolSchema.ParametersJSON)
		if output, err = json.Marshal(tool.StructuredOutputSchema); err != nil {
			return cm.Tool{}, err
		}
	}
	return cm.Tool{Name: tool.Name, Description: tool.Description, InputSchema: input, OutputSchema: output}, nil
}

// sampleOf is `toolSample` of a tool: its description and TypeScript declaration.
func sampleOf(tool *durable.ToolRegistration) (string, error) {
	declaration, err := declarationOf(tool)
	if err != nil {
		return "", err
	}
	return cm.RenderToolSample(declaration, cm.ToolRenderOptions{}), nil
}

// DiscoveryCatalog is what `api()` and the other discovery globals answer from for `agent`: the tools its scripts can
// call, each in its extension's namespace, and the namespaces its extensions declare. A subagent tool can hand a child
// `codemode.Discover(DiscoveryCatalog(agent), codemode.DiscoveryGlobalAPI, namespaces)` so it starts with the APIs its
// task needs.
//
// Ports packages/durable/src/codemode/describe.ts (discoveryCatalog).
func DiscoveryCatalog(agent durable.Agent) (cm.DiscoveryCatalog, error) {
	toolNamespaces := NamespacesOf(agent.Extensions)
	var tools []cm.DiscoveryTool
	for _, tool := range agent.Callable {
		if strings.HasPrefix(tool.Name, InternalPrefix) {
			continue
		}
		decl, err := declarationOf(tool)
		if err != nil {
			return cm.DiscoveryCatalog{}, err
		}
		nsName := ""
		if ns := toolNamespaces[tool.Name]; ns != nil {
			nsName = ns.Name
		}
		tools = append(tools, cm.DiscoveryTool{
			Name:         decl.Name,
			Description:  decl.Description,
			InputSchema:  decl.InputSchema,
			OutputSchema: decl.OutputSchema,
			Namespace:    nsName,
		})
	}
	declared := declaredNamespaces(agent.Extensions)
	namespaces := make([]cm.DiscoveryNamespace, len(declared))
	for i, ns := range declared {
		namespaces[i] = cm.DiscoveryNamespace{
			Name:         ns.Name,
			Description:  ns.Description,
			Instructions: ns.Instructions,
		}
	}
	return cm.DiscoveryCatalog{Tools: tools, Namespaces: namespaces}, nil
}

// NamespacesOf is the namespace of each tool the extensions bring, by tool name: its own `Namespace`, else its extension's.
// A tool several extensions name belongs to the first one's (with none when it and the first declare none).
func NamespacesOf(extensions []*durable.Extension) map[string]*durable.ToolNamespace {
	namespaces := map[string]*durable.ToolNamespace{}
	seen := map[string]bool{}
	for _, extension := range extensions {
		for _, tool := range extension.Tools {
			if seen[tool.Name] {
				continue
			}
			seen[tool.Name] = true
			namespace := tool.Namespace
			if namespace == nil {
				namespace = extension.Namespace
			}
			if namespace != nil {
				namespaces[tool.Name] = namespace
			}
		}
	}
	return namespaces
}

// declaredNamespaces are the namespaces the extensions declare, theirs and their tools' own, by name (the first declaration
// of a name wins), sorted by name.
func declaredNamespaces(extensions []*durable.Extension) []*durable.ToolNamespace {
	byName := map[string]bool{}
	var declared []*durable.ToolNamespace
	declare := func(namespace *durable.ToolNamespace) {
		if namespace != nil && !byName[namespace.Name] {
			byName[namespace.Name] = true
			declared = append(declared, namespace)
		}
	}
	for _, extension := range extensions {
		declare(extension.Namespace)
		for _, tool := range extension.Tools {
			declare(tool.Namespace)
		}
	}
	slices.SortStableFunc(declared, func(a, b *durable.ToolNamespace) int { return localecompare.Compare(a.Name, b.Name) })
	return declared
}

// Section is the `codemode` section: what the `offered` tools (offered to the model, callable by scripts too) resolve to
// in scripts when that is not their text (see `codemode.OfferedToolsLine`); then the names of the `tools` scripts can
// call that have no namespace, then every namespace the selected `extensions` declare, by name, one line each with its
// description, and tool declarations as far as `budget` allows (see `codemode.CodemodeSection`). The text changes only
// with the namespaces and the tools. Nil without any of them.
func Section(tools []*durable.ToolRegistration, extensions []*durable.Extension, budget int, offered ...*durable.ToolRegistration) (*string, error) {
	offeredTools := make([]cm.DiscoveryTool, len(offered))
	for i, tool := range offered {
		decl, err := declarationOf(tool)
		if err != nil {
			return nil, err
		}
		offeredTools[i] = cm.DiscoveryTool{
			Name:         decl.Name,
			Description:  decl.Description,
			InputSchema:  decl.InputSchema,
			OutputSchema: decl.OutputSchema,
		}
	}
	toolNamespaces := NamespacesOf(extensions)
	catalogTools := make([]cm.DiscoveryTool, len(tools))
	for i, tool := range tools {
		decl, err := declarationOf(tool)
		if err != nil {
			return nil, err
		}
		nsName := ""
		if ns := toolNamespaces[tool.Name]; ns != nil {
			nsName = ns.Name
		}
		catalogTools[i] = cm.DiscoveryTool{
			Name:         decl.Name,
			Description:  decl.Description,
			InputSchema:  decl.InputSchema,
			OutputSchema: decl.OutputSchema,
			Namespace:    nsName,
		}
	}
	declared := declaredNamespaces(extensions)
	namespaces := make([]cm.DiscoveryNamespace, len(declared))
	for i, ns := range declared {
		namespaces[i] = cm.DiscoveryNamespace{
			Name:         ns.Name,
			Description:  ns.Description,
			Instructions: ns.Instructions,
		}
	}
	var parts []string
	if line, ok := cm.OfferedToolsLine(offeredTools); ok {
		parts = append(parts, line)
	}
	if section, ok := cm.CodemodeSection(cm.DiscoveryCatalog{Tools: catalogTools, Namespaces: namespaces}, budget, nil); ok {
		parts = append(parts, section)
	}
	if len(parts) == 0 {
		return nil, nil
	}
	text := strings.Join(parts, "\n")
	return &text, nil
}
