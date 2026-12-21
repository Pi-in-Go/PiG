package notes

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// NotebookRef is a session worker's held reference to one notebook, exposing live
// tick checks and the NotesKind methods the agent tools invoke.
// Upstream: HeldThing<typeof NotesKind> in apps/p4/plugins/notes/worker.ts:25.
type NotebookRef interface {
	ThingID() string
	Name() string
	// HasTick checks live whether the held reference currently grants tick ("read" or "write").
	HasTick(tick string) bool
	Page(ctx context.Context, after *string) (NotesPage, error)
	Add(ctx context.Context, text string) (string, error)
	Edit(ctx context.Context, noteID, text string) error
	Remove(ctx context.Context, noteID string) error
	SetOrder(ctx context.Context, order NotesOrder) error
}

// NamespaceInfo describes a tool harness code-mode namespace.
type NamespaceInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ToolResult is the structured + text output of a notes agent tool.
type ToolResult struct {
	Text             string `json:"text"`
	StructuredOutput any    `json:"structuredOutput"`
}

// AgentTool describes one worker agent tool contributed by the notes plugin.
type AgentTool struct {
	Name        string
	Description string
	Replay      string // "safe" for read-only tools, "" for mutating tools
	Execute     func(ctx context.Context, params map[string]any) (ToolResult, error)
}

// HarnessPart is the notes kind's worker harness contribution in namespace "notes".
// Upstream: apps/p4/plugins/notes/worker.ts:28-39.
type HarnessPart struct {
	Namespace NamespaceInfo
	Tools     []AgentTool
}

// BuildHarnessPart constructs the notes plugin's worker harness tools for the
// notebooks currently held by the agent:
//   - notes_list when len(held) > 0
//   - notes_read when at least one held notebook grants "read"
//   - notes_write when at least one held notebook grants "write"
//
// Upstream: apps/p4/plugins/notes/worker.ts:27-134.
func BuildHarnessPart(held []NotebookRef) HarnessPart {
	var readable, writable []NotebookRef
	for _, nb := range held {
		if nb.HasTick(TickRead) {
			readable = append(readable, nb)
		}
		if nb.HasTick(TickWrite) {
			writable = append(writable, nb)
		}
	}
	var tools []AgentTool
	if len(held) > 0 {
		tools = append(tools, notesListTool(held))
	}
	if len(readable) > 0 {
		tools = append(tools, notesReadTool(readable))
	}
	if len(writable) > 0 {
		tools = append(tools, notesWriteTool(writable))
	}
	return HarnessPart{
		Namespace: NamespaceInfo{
			Name:        "notes",
			Description: "Notebooks: lists of notes everyone here sees.",
		},
		Tools: tools,
	}
}

// NotesListEntry is one row returned by notes_list.
type NotesListEntry struct {
	Notebook string `json:"notebook"`
	Name     string `json:"name"`
	Read     bool   `json:"read"`
	Write    bool   `json:"write"`
}

// notesListTool builds the `notes_list` agent tool (apps/p4/plugins/notes/worker.ts:44-61).
func notesListTool(things []NotebookRef) AgentTool {
	return AgentTool{
		Name:        "notes_list",
		Description: "Lists your notebooks: each one's id (`notebook`: what the other notes tools take), `name`, and whether you may `read` and `write` it.",
		Replay:      "safe",
		Execute: func(_ context.Context, _ map[string]any) (ToolResult, error) {
			rows := make([]NotesListEntry, len(things))
			for i, nb := range things {
				rows[i] = NotesListEntry{
					Notebook: nb.ThingID(),
					Name:     nb.Name(),
					Read:     nb.HasTick(TickRead),
					Write:    nb.HasTick(TickWrite),
				}
			}
			raw, err := json.Marshal(rows)
			if err != nil {
				return ToolResult{}, err
			}
			return ToolResult{Text: string(raw), StructuredOutput: rows}, nil
		},
	}
}

// notesReadTool builds the `notes_read` agent tool (apps/p4/plugins/notes/worker.ts:65-80).
func notesReadTool(things []NotebookRef) AgentTool {
	return AgentTool{
		Name:        "notes_read",
		Description: "Reads a page of a notebook's notes in its order (`notebook` from notes_list). `next` goes into `after` for the next page; without `next` there are no more.",
		Replay:      "safe",
		Execute: func(ctx context.Context, params map[string]any) (ToolResult, error) {
			notebook, _ := params["notebook"].(string)
			nb, err := findNotebook(things, notebook, TickRead)
			if err != nil {
				return ToolResult{}, err
			}
			// Re-check live tick via withTicks semantics.
			if !nb.HasTick(TickRead) {
				return ToolResult{}, data.Forbidden(fmt.Sprintf("notes: you may not read %s", notebook))
			}
			var after *string
			if raw, ok := params["after"].(string); ok {
				after = &raw
			}
			page, err := nb.Page(ctx, after)
			if err != nil {
				return ToolResult{}, err
			}
			raw, err := json.Marshal(page)
			if err != nil {
				return ToolResult{}, err
			}
			return ToolResult{Text: string(raw), StructuredOutput: page}, nil
		},
	}
}

// NotesWriteResult is the structured output of notes_write.
type NotesWriteResult struct {
	Note string `json:"note,omitempty"`
}

// notesWriteTool builds the `notes_write` agent tool (apps/p4/plugins/notes/worker.ts:92-122).
func notesWriteTool(things []NotebookRef) AgentTool {
	return AgentTool{
		Name: "notes_write",
		Description: `Changes a notebook you may write (` + "`notebook`" + ` from notes_list): ` +
			"`change`" + ` is ` + "`{ kind: \"add\", text }`" + `, ` +
			"`{ kind: \"edit\", note, text }`" + ` (` + "`note`" + ` from notes_read), ` +
			"`{ kind: \"remove\", note }`" + ` or ` +
			"`{ kind: \"order\", order }`" + ` (` + "`newest`" + ` or ` + "`oldest`" + `). Answers ` + "`{ note }`" + ` for an added note, else ` + "`{}`" + `.`,
		Execute: func(ctx context.Context, params map[string]any) (ToolResult, error) {
			notebook, _ := params["notebook"].(string)
			nb, err := findNotebook(things, notebook, TickWrite)
			if err != nil {
				return ToolResult{}, err
			}
			// Re-check live tick via withTicks semantics.
			if !nb.HasTick(TickWrite) {
				return ToolResult{}, data.Forbidden(fmt.Sprintf("notes: you may not write %s", notebook))
			}
			change, ok := params["change"].(map[string]any)
			if !ok || change == nil {
				return ToolResult{}, data.Invalid("args", "notes: change must be an object")
			}
			kind, _ := change["kind"].(string)
			var result NotesWriteResult
			switch kind {
			case "add":
				text, _ := change["text"].(string)
				noteID, err := nb.Add(ctx, text)
				if err != nil {
					return ToolResult{}, err
				}
				result.Note = noteID
			case "edit":
				noteID, _ := change["note"].(string)
				text, _ := change["text"].(string)
				if err := nb.Edit(ctx, noteID, text); err != nil {
					return ToolResult{}, err
				}
			case "remove":
				noteID, _ := change["note"].(string)
				if err := nb.Remove(ctx, noteID); err != nil {
					return ToolResult{}, err
				}
			case "order":
				orderStr, _ := change["order"].(string)
				if err := nb.SetOrder(ctx, NotesOrder(orderStr)); err != nil {
					return ToolResult{}, err
				}
			default:
				return ToolResult{}, data.Invalid("args", fmt.Sprintf("notes: unknown change kind %q", kind))
			}
			raw, err := json.Marshal(result)
			if err != nil {
				return ToolResult{}, err
			}
			return ToolResult{Text: string(raw), StructuredOutput: result}, nil
		},
	}
}

func findNotebook(things []NotebookRef, notebook, may string) (NotebookRef, error) {
	for _, nb := range things {
		if nb.ThingID() == notebook {
			return nb, nil
		}
	}
	quoted, _ := json.Marshal(notebook)
	return nil, data.Invalid("args", fmt.Sprintf("notes: you have no notebook %s you may %s (see notes_list)", string(quoted), may))
}
