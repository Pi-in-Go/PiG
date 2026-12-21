// Ports packages/durable/src/tool-search/tool-search.ts and packages/durable/src/tool-search/index.ts.

// Package toolsearch is the `tool_search` tool, a copy of the coding agent's: the model searches the deferred tools it is not
// offered yet, and the matches are loaded with the addTools control, so the next request offers them. Loading writes the
// conversation's modelTools (its add), so loaded tools stay offered on that branch, also after a compaction.
package toolsearch

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/harness"
	"github.com/Pi-in-Go/PiG/internal/jsstring"
	"github.com/Pi-in-Go/PiG/internal/toolcatalog"
)

// ToolName is the name of the tool_search tool.
const ToolName = "tool_search"

// DefaultLimit is the number of tools tool_search loads at most when the model gives no limit.
const DefaultLimit = 8

// description is fixed, so it does not change while deferred tools are registered, for example as MCP servers connect.
const description = "# Tool discovery\n\nSearches over deferred tool metadata with BM25 and exposes matching tools for the next model call.\n\nSome of the tools, such as tools of MCP servers, may not have been provided to you upfront, and you should use this tool (`" + ToolName + "`) to search for the required tools. For MCP tool discovery, always use `" + ToolName + "`."

const parameters = `{"type":"object","properties":{"query":{"type":"string","description":"Search query for deferred tools."},"limit":{"type":"number","description":"Maximum number of tools to return. Defaults to 8."}},"required":["query"]}`

// Details are the details of a tool_search result: the tools it loaded.
type Details struct {
	Loaded []string `json:"loaded"`
}

// firstLine is the first line of a trimmed description.
func firstLine(text string) string {
	line, _, _ := strings.Cut(jsstring.Trim(text), "\n")
	return strings.TrimSuffix(line, "\r")
}

// CreateTool creates the tool_search tool.
func CreateTool() *durable.ToolRegistration {
	encoded, err := json.Marshal(struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	}{ToolName, description, json.RawMessage(parameters)})
	if err != nil {
		panic(err)
	}
	var schema ai.ToolSchema
	//portlint:allow jsonclone builds the tool schema once at tool construction
	if err := json.Unmarshal(encoded, &schema); err != nil { //perf:ok builds the tool schema once at tool construction
		panic(err)
	}
	return harness.DefineTool(durable.ToolRegistration{
		ToolSchema: schema,
		// Searching changes what the model is offered; scripts have their own searchTools().
		Callers: []durable.ToolCaller{durable.CallerModel},
		Replay:  durable.ReplaySafe,
		Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			input, err := durable.FromJsonValue[struct {
				Query string   `json:"query"`
				Limit *float64 `json:"limit"`
			}](args)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			if jsstring.Trim(input.Query) == "" {
				return durable.ToolExecutionResult{}, errors.New("query must not be empty")
			}
			limit := float64(DefaultLimit)
			if input.Limit != nil {
				limit = *input.Limit
			}
			if limit != math.Trunc(limit) || limit <= 0 {
				return durable.ToolExecutionResult{}, errors.New("limit must be a positive integer")
			}
			agent, err := api.Agent(ctx)
			if err != nil {
				return durable.ToolExecutionResult{}, err
			}
			candidates := agent.Deferred
			tools := make([]toolcatalog.DiscoveryTool, len(candidates))
			for i, tool := range candidates {
				params, err := tool.ParametersJSON()
				if err != nil {
					return durable.ToolExecutionResult{}, err
				}
				tools[i] = toolcatalog.DiscoveryTool{
					Name:        tool.Name,
					Description: tool.Description,
					InputSchema: params,
				}
			}
			//portlint:allow numbers limit is a positive integer decoded from JSON, so finite; SearchCatalog's slice keeps every document past MaxInt32
			found := toolcatalog.SearchCatalog(toolcatalog.DiscoveryCatalog{Tools: tools}, input.Query, int(min(limit, math.MaxInt32)), nil)
			loaded := make([]string, len(found))
			for i, tool := range found {
				loaded[i] = tool.Name
			}
			text := "No matching tools found."
			if len(loaded) > 0 {
				plural := "s"
				if len(loaded) == 1 {
					plural = ""
				}
				lines := make([]string, len(loaded))
				for i, name := range loaded {
					described := ""
					if index := slices.IndexFunc(candidates, func(tool *durable.ToolRegistration) bool { return tool.Name == name }); index >= 0 {
						described = candidates[index].Description
					}
					lines[i] = "- " + name + ": " + firstLine(described)
				}
				text = "Loaded " + strconv.Itoa(len(loaded)) + " tool" + plural + ". They are available from your next call:\n" + strings.Join(lines, "\n")
			}
			names := make([]any, len(loaded))
			for i, name := range loaded {
				names[i] = name
			}
			result := durable.ToolExecutionResult{
				Output:     []ai.ToolResultMessageContent{ai.TextContent{Text: text}},
				Details:    map[string]any{"loaded": names},
				HasDetails: true,
			}
			if len(loaded) > 0 {
				result.Control = &durable.ToolControl{AddTools: loaded}
			}
			return result, nil
		},
	})
}

// CreateExtension creates the tool_search extension: install it and select it where the model should find deferred tools.
func CreateExtension() *durable.Extension {
	return &durable.Extension{Name: "tool-search", Tools: []*durable.ToolRegistration{CreateTool()}}
}
