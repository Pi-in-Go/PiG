package mcp

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
)

// ToolEntry is one MCP tool before final collision-disambiguating naming.
// Upstream: apps/p4/plugins/mcp/file-tools.ts:21-25.
type ToolEntry struct {
	Part string
	Tool string
	Make func(name string) CodeModeTool
}

// FileTools is the current set of code-mode tool entries and pending namespaces
// for `mcp.json` servers running in a session.
// Upstream: apps/p4/plugins/mcp/file-tools.ts:28.
type FileTools struct {
	Entries []ToolEntry
	Pending []PendingToolNamespace
}

// ComputeFileTools builds ToolEntries and PendingToolNamespaces for files' runs,
// choosing server name parts beside taken (mutating taken with allocated parts).
// Upstream: apps/p4/plugins/mcp/file-tools.ts:34-60.
func ComputeFileTools(files *FileServers, taken map[string]bool) FileTools {
	groups := make(map[string][]PlacedRun)
	var groupOrder []string

	for _, placed := range files.Runs() {
		if placed.Run.Listing() == nil && !placed.Run.Starting() {
			continue
		}
		plain := NamePart(placed.Run.Server.Name)
		if _, exists := groups[plain]; !exists {
			groupOrder = append(groupOrder, plain)
		}
		groups[plain] = append(groups[plain], placed)
	}

	// Claim every available plain part first so no hash collides with another server's plain part.
	var plains []string
	for _, plain := range groupOrder {
		if !taken[plain] {
			plains = append(plains, plain)
		}
	}
	parts := make(map[string]string, len(groupOrder))
	for _, plain := range plains {
		parts[plain] = plain
		taken[plain] = true
	}
	for _, plain := range groupOrder {
		if _, has := parts[plain]; !has {
			parts[plain] = HashedPart(plain, "file:"+plain, taken)
		}
	}

	var entries []ToolEntry
	var pending []PendingToolNamespace
	for _, plain := range groupOrder {
		placed := groups[plain]
		var listed []PlacedRun
		for _, pr := range placed {
			if pr.Run.Listing() != nil {
				listed = append(listed, pr)
			}
		}
		part := parts[plain]
		if len(listed) > 0 {
			entries = append(entries, groupFileEntries(files, plain, part, listed)...)
		} else {
			srv := placed[0].Run.Server
			pending = append(pending, PendingToolNamespace{
				ToolNamespace: NamespaceOf(part, srv.Name, srv.Description, ""),
				Pending:       true,
			})
		}
	}
	return FileTools{Entries: entries, Pending: pending}
}

func groupFileEntries(files *FileServers, plain, part string, placed []PlacedRun) []ToolEntry {
	first := placed[0].Run
	firstListing := first.Listing()
	instructions := ""
	if firstListing != nil {
		instructions = firstListing.Instructions
	}
	ns := PendingToolNamespace{
		ToolNamespace: NamespaceOf(part, first.Server.Name, first.Server.Description, instructions),
	}

	var declaredOrder []string
	declared := make(map[string]ListedTool)
	for _, pr := range placed {
		l := pr.Run.Listing()
		if l == nil {
			continue
		}
		for _, t := range l.Tools {
			if _, exists := declared[t.Name]; !exists {
				declared[t.Name] = t
				declaredOrder = append(declaredOrder, t.Name)
			}
		}
	}

	entries := make([]ToolEntry, 0, len(declaredOrder))
	serverName := first.Server.Name
	for _, tName := range declaredOrder {
		tool := declared[tName]
		if !IsJSONObject(tool.InputSchema) {
			continue
		}
		desc, params, outSchema := ToolShape(serverName, tool.McpTool, tool.InputSchema, tool.OutputSchema)
		entries = append(entries, ToolEntry{
			Part: part,
			Tool: tool.Name,
			Make: func(finalName string) CodeModeTool {
				reg := &durable.ToolRegistration{
					ToolSchema: ai.ToolSchema{
						Name:        finalName,
						Description: desc,
						Parameters:  params,
					},
					StructuredOutputSchema: outSchema,
					Execute: func(ctx context.Context, args any, api durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
						h := files.Harness()
						var loc *harness.Location
						var err error
						if h != nil && api != nil {
							loc, err = h.Location(ctx, harness.ConversationKeyOf(api.ConversationId()))
							if err != nil {
								loc = nil
							}
						}
						var run *FileServerRun
						if loc != nil {
							run = runOfPart(files, *loc, plain)
						}
						if loc == nil || run == nil {
							suffix := ""
							if loc != nil {
								suffix = fmt.Sprintf(" (%s)", loc.Folder)
							}
							return durable.ToolExecutionResult{}, forbiddenError(
								fmt.Sprintf(`mcp: the MCP server "%s" of mcp.json does not run where this conversation works%s`, serverName, suffix),
							)
						}
						if run.Starting() {
							if err := run.Settled(ctx); err != nil {
								return durable.ToolExecutionResult{}, err
							}
						}
						listedNow := false
						if curListing := run.Listing(); curListing != nil {
							for _, listed := range curListing.Tools {
								if listed.Name == tool.Name {
									listedNow = true
									break
								}
							}
						}
						if !listedNow {
							return durable.ToolExecutionResult{}, forbiddenError(
								fmt.Sprintf(`mcp: the MCP server "%s" no longer lists the tool %s`, serverName, tool.Name),
							)
						}
						callArgs, _ := args.(map[string]any)
						called, err := run.Call(ctx, tool.Name, callArgs)
						if err != nil {
							return durable.ToolExecutionResult{}, err
						}
						return AnswerOf(run.Server.Name, tool.Name, called)
					},
				}
				return CodeModeTool{
					HarnessTool: harness.HarnessTool{
						ToolRegistration: reg,
						Direct:           false,
					},
					Namespace: ns,
				}
			},
		})
	}
	return entries
}

func runOfPart(files *FileServers, location harness.Location, plain string) *FileServerRun {
	for _, run := range files.RunsAt(location) {
		if NamePart(run.Server.Name) == plain {
			return run
		}
	}
	return nil
}
