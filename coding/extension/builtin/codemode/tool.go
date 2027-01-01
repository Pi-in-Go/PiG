package codemode

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	sandbox "github.com/Pi-in-Go/PiG/codemode"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/internal/codingagent"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// Options configures the extension.
type Options struct {
	// GetSettings returns the effective settings, read on every use: `codemode.mode` and `codemode.inlineBudget`.
	// Nil means the defaults (mode `on`, the default budget).
	GetSettings func() extension.Settings
	// Mode overrides the `codemode.mode` setting: [ModeOn] or [ModeOnly]. Empty reads the setting.
	//
	// Ports packages/coding-agent/src/extensions/codemode/index.ts (CodemodeExtensionOptions.mode).
	Mode string
	// InlineBudget overrides the `codemode.inlineBudget` setting. Nil reads the setting.
	//
	// Ports packages/coding-agent/src/extensions/codemode/index.ts (CodemodeExtensionOptions.inlineBudget).
	InlineBudget *int
	// GetListedTools returns the direct tools active when the last `codemode` section was written. Mode `only` hides
	// only these, since the section lists no other (a direct MCP server connecting meanwhile, a tool activated during a
	// run). Nil or returning nil hides every active direct tool.
	//
	// Ports packages/coding-agent/src/extensions/codemode/tool.ts (CodemodeToolOptions.getListedTools).
	GetListedTools func() map[string]bool
	// GetPendingNamespaces returns the namespaces whose tools are still coming (`pi.getPendingNamespaces()`).
	// A script may call their tools before they are registered, and its lookups that name one wait for it.
	// Without it, no namespace is pending.
	//
	// Ports packages/coding-agent/src/extensions/codemode/tool.ts (CodemodeToolOptions.getPendingNamespaces).
	GetPendingNamespaces func() []extension.PendingNamespace
	// CacheDir holds wazero's on-disk compilation cache for the sandbox module; empty compiles in memory.
	CacheDir string
	// pig additive (D263).
	// Interpreter runs the sandbox on wazero's interpreter instead of its compiler. Set it only in a
	// host that cannot run generated machine code, such as a macOS app signed with the Hardened Runtime and without the
	// com.apple.security.cs.allow-unsigned-executable-memory entitlement; scripts then run about 50 times slower and unbounded recursion is not a catchable RangeError. See
	// [github.com/Pi-in-Go/PiG/codemode.SandboxOptions].
	Interpreter bool
	// Models declares and serves the `models` namespace of the tool [Definition] (createCodemodeToolDefinition's
	// `models`, false by default). The [Extension] sets it unless DisableModels is set.
	Models bool
	// DisableModels leaves `models` out of the tool [Extension] registers. Upstream's createCodemodeExtension serves it
	// unless its `models` option is false (index.ts `options.models ?? true`).
	DisableModels bool
}

// Mode is how the tool presents tools that are both declared and callable from scripts.
const (
	ModeOn   = "on"
	ModeOnly = "only"
)

func (o Options) mode() string {
	if o.Mode == ModeOn || o.Mode == ModeOnly {
		return o.Mode
	}
	if o.GetSettings != nil {
		if codemode, ok := o.GetSettings()["codemode"].(map[string]any); ok && codemode["mode"] == ModeOnly {
			return ModeOnly
		}
	}
	return ModeOn
}

func (o Options) inlineBudget() *int {
	if o.InlineBudget != nil {
		return o.InlineBudget
	}
	if o.GetSettings != nil {
		if codemode, ok := o.GetSettings()["codemode"].(map[string]any); ok {
			if budget, ok := codemode["inlineBudget"].(float64); ok && !math.IsInf(budget, 0) && !math.IsNaN(budget) && budget >= 0 {
				// A budget beyond the int range still holds every tool section.
				value := int(min(budget, math.MaxInt32))
				return &value
			}
		}
	}
	return nil
}

func (o Options) effectiveInlineBudget() int {
	if budget := o.inlineBudget(); budget != nil {
		return *budget
	}
	return DefaultInlineBudget
}

// promptSnippet and promptGuidelines are upstream's codemodeToolSystemPromptContribution.
const promptSnippet = "Run JavaScript that calls other tools"

var promptGuidelines = []string{"Use codemode to batch independent tool calls (Promise.allSettled), chain them, or filter large output, instead of many separate calls."}

// inputSchema is upstream's codemodeSchema in TypeBox's key order (type, required, properties; type before description): the order reaches the model's tool declaration and the validation messages.
var inputSchema = json.RawMessage(`{"type":"object","required":["code"],"properties":{"code":{"type":"string","description":"Raw JavaScript source."}}}`)

// describeScriptCall is a declared tool's description followed by how scripts call it and what the call resolves to,
// or ("", false) for a tool that resolves to its text, which the codemode tool's description says is the default.
// The arguments are the tool's declared parameters, so they are not repeated.
//
// Ports packages/coding-agent/src/extensions/codemode/tool.ts (describeScriptCall).
func describeScriptCall(tool extension.AgentTool) (string, bool) {
	output, ok := sandbox.DescribeToolOutput(tool.Name, toDeclaration(tool, nil).OutputSchema)
	if !ok {
		return "", false
	}
	return jsstring.Trim(tool.Description) + "\n\nCodemode: `tools." + sandbox.ToCodemodeIdentifier(tool.Name) + "(args)` resolves to " + output + ".", true
}

// prepareLoadout is how the tool presents tools that are both declared and callable from scripts:
//   - `on`: the descriptions of those that do not resolve to their text say how scripts call them and what the call
//     resolves to; the `codemode` section lists only tools without `direct` exposure.
//   - `only`: requests leave out the declarations of active `direct` tools; the `codemode` section lists them.
func prepareLoadout(loadout extension.ToolLoadout, options Options) *extension.ToolLoadoutChanges {
	mode := options.mode()
	callableNames := map[string]bool{}
	for _, tool := range callableTools(loadout.Callable) {
		callableNames[tool.Name] = true
	}
	var declared []extension.AgentTool
	for _, tool := range loadout.Declared {
		if callableNames[tool.Name] {
			declared = append(declared, tool)
		}
	}
	if mode == ModeOnly {
		var listed map[string]bool
		if options.GetListedTools != nil {
			listed = options.GetListedTools()
		}
		hidden := []string{}
		for _, tool := range declared {
			if loadout.GetExposure(tool.Name) == extension.ToolExposureDirect && (listed == nil || listed[tool.Name]) {
				hidden = append(hidden, tool.Name)
			}
		}
		return &extension.ToolLoadoutChanges{HiddenDeclarations: hidden}
	}
	descriptions := map[string]string{}
	for _, tool := range declared {
		if desc, ok := describeScriptCall(tool); ok {
			descriptions[tool.Name] = desc
		}
	}
	return &extension.ToolLoadoutChanges{Descriptions: descriptions}
}

// directCallError returns the error text when the model directly calls a tool that only
// scripts reach. An active tool is left out: in a sequential batch, a call after the one
// that activated it (tool_search) misses it, and the next turn has it.
//
// upstream: extensions/codemode/tool.ts (directCallError)
func directCallError(name string, loadout extension.ToolLoadout) (string, bool) {
	if slices.ContainsFunc(loadout.Declared, func(t extension.AgentTool) bool { return t.Name == name }) {
		return "", false
	}
	if !slices.ContainsFunc(loadout.Callable, func(t extension.AgentTool) bool { return t.Name == name }) {
		return "", false
	}
	return "Tool " + name + " is not available as a direct tool call: call it from a " + ToolName +
		" script, as `await tools." + sandbox.ToCodemodeIdentifier(name) + "(args)`", true
}

// Definition is the tool definition of `codemode`, without the registration flag: Extension registers it inactive.
//
// Ports packages/coding-agent/src/extensions/codemode/tool.ts (createCodemodeToolDefinition).
func Definition(options Options) extension.ToolDefinition {
	return extension.ToolDefinition{
		Name:             ToolName,
		Label:            ToolName,
		Description:      describeScripts(options.Models),
		PromptSnippet:    promptSnippet,
		PromptGuidelines: promptGuidelines,
		Parameters:       inputSchema,
		// Scripts must not start other scripts.
		Exposure: extension.ToolExposureModelOnly,
		PrepareLoadout: func(loadout extension.ToolLoadout) *extension.ToolLoadoutChanges {
			return prepareLoadout(loadout, options)
		},
		DirectCallError: directCallError,
		// A script waits for the tools it calls through pending namespaces itself, so nothing has to be registered
		// before it starts.
		ReachesTools: func(json.RawMessage) extension.ToolReach { return extension.ToolReach{} },
		// Capable models write the script as raw text instead of a JSON-escaped string.
		ConstrainedSampling: constrainedSampling(),
		// The sandbox loads on the first call, not at startup.
		Execute: func(ctx context.Context, toolCallID string, params json.RawMessage, onUpdate extension.AgentToolUpdateCallback) (extension.AgentToolResult, error) {
			return Execute(ctx, toolCallID, params, onUpdate, options)
		},
		// upstream: tool.ts createCodemodeToolDefinition spreads codemodeRenderers into the definition.
		RenderCall:   codingagent.CodemodeRenderers.RenderCall,
		RenderResult: codingagent.CodemodeRenderers.RenderResult,
	}
}

func constrainedSampling() json.RawMessage {
	data, _ := json.Marshal(map[string]any{"type": "grammar", "variants": map[string]string{"openai_lark": sandbox.CodemodeSourceGrammar}})
	return data
}

func setPromptSection(options *extension.BuildSystemPromptOptions, name, value string, present bool) {
	if options.Sections == nil {
		if !present {
			return
		}
		options.Sections = &ai.OrderedSections{}
	}
	sections := *options.Sections
	index := slices.IndexFunc(sections, func(section ai.PromptSection) bool { return section.Name == name })
	switch {
	case present && index >= 0:
		sections[index].Value = &value
	case present:
		sections = append(sections, ai.PromptSection{Name: name, Value: &value})
	case index >= 0:
		sections = slices.Delete(sections, index, index+1)
	}
	*options.Sections = sections
}

// CreateCodemodeExtension is the factory of the `builtin:codemode` extension: it registers the tool inactive. Activate it with `--tools`,
// the `defaultTools` setting or `setActiveTools()`. While it is active, every prompt lists the tools and namespaces scripts can call in
// the `codemode` section, as they are when the prompt starts; pi appends the section when it changed. The tool reads `codemode.mode` and
// `codemode.inlineBudget` through the API's GetSettings on every use, unless the options override them (upstream's readMode and readInlineBudget).
//
// Ports packages/coding-agent/src/extensions/codemode/index.ts (createCodemodeExtension).
func CreateCodemodeExtension(options Options) extension.ExtensionFactory {
	return func(pi extension.API) error {
		var listedMu sync.RWMutex
		var listed map[string]bool
		o := options
		o.Models = !o.DisableModels
		o.GetSettings = pi.GetSettings
		o.GetPendingNamespaces = pi.GetPendingNamespaces
		o.GetListedTools = func() map[string]bool {
			listedMu.RLock()
			defer listedMu.RUnlock()
			return listed
		}
		definition := Definition(o)
		inactive := false
		definition.DefaultActive = &inactive
		pi.RegisterTool(definition)
		pi.OnBeforeAgentStart(func(ctx context.Context, _ extension.BeforeAgentStartEvent) (extension.BeforeAgentStartEventResult, error) {
			promptOptions := extension.BeforeAgentStartOptions(ctx)
			if promptOptions == nil {
				return extension.BeforeAgentStartEventResult{}, nil
			}
			// Pending namespaces are snapshotted before tools: a server registers its tools before its pending
			// namespace settles, so a namespace missing from the pending snapshot has its tools in the later
			// tools snapshot.
			pending := pi.GetPendingNamespaces()
			active := map[string]bool{}
			for _, name := range pi.GetActiveTools() {
				active[name] = true
			}
			tools := pi.GetAllTools()
			nextListed := map[string]bool{}
			for _, tool := range tools {
				if tool.Exposure == extension.ToolExposureDirect && active[tool.Name] {
					nextListed[tool.Name] = true
				}
			}
			listedMu.Lock()
			listed = nextListed
			listedMu.Unlock()
			if active[ToolName] {
				section, ok := CreateCodemodeSection(tools, pending, active, o.mode(), o.effectiveInlineBudget())
				setPromptSection(promptOptions, ToolName, section, ok)
			} else {
				setPromptSection(promptOptions, ToolName, "", false)
			}
			return extension.BeforeAgentStartEventResult{}, nil
		})
		return nil
	}
}
