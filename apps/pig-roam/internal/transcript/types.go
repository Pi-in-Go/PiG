// Package transcript ports the non-UI logic of apps/p4/plugins/transcript: entry parsing, row building (committed rows
// and the live tail), content readers, detail levels, and the small stores and helpers the transcript view reads.
//
// Upstream's "@earendil-works/p4/v1/web" types (EntryRecord, TranscriptItem, AssistantMessage) are modelled here as
// plain Go values. Where upstream compares by object identity (the row cache, the call cache) Go compares pointers.
package transcript

import "math"

// JSONObject is upstream's JsonObject: a decoded JSON object.
type JSONObject = map[string]any

// InputEntryKind is the harness's input entry kind (INPUT_ENTRY, harness/contract.ts).
const InputEntryKind = "p4.harness.input"

// Durable's built-in entry kinds the rows know.
const (
	KindUser       = "pi.user"
	KindAssistant  = "pi.assistant"
	KindToolResult = "pi.tool-result"
	KindCompaction = "pi.compaction"
	KindReset      = "pi.reset"
	KindSystem     = "pi.system"
)

// EntryRecord is a committed entry as the page holds it: an id, a kind, the kind's data, and the model messages
// (the first one is the entry's own message). Model is nil when the entry has none.
type EntryRecord struct {
	ID int64
	// Head is the first kept entry id of a head marker (upstream `head`); 0 when none (ids start at 1).
	Head  int64
	Kind  string
	Data  any
	Model []JSONObject
}

// First returns the entry's first model message, or nil.
func (e *EntryRecord) First() JSONObject {
	if e == nil || len(e.Model) == 0 {
		return nil
	}
	return e.Model[0]
}

// TranscriptItem is one item the page holds: `earlier` (entries to load above), `gap` (a gap after entry `After`),
// or `entry`.
type TranscriptItem struct {
	Kind  string // "earlier" | "gap" | "entry"
	Entry *EntryRecord
	After int64
	Value any
}

// Item kinds.
const (
	ItemEarlier = "earlier"
	ItemGap     = "gap"
	ItemEntry   = "entry"
)

// Part is one content part of an assistant message: text, thinking, or a tool call.
type Part struct {
	Type      string // "text" | "thinking" | "toolCall"
	Text      string
	Thinking  string
	ID        string
	Name      string
	Arguments JSONObject
}

// AssistantMessage is an answer as pi-ai writes it, as far as rows read it.
type AssistantMessage struct {
	Timestamp  float64
	StopReason string
	Content    []Part
}

// ParseAssistant reads an assistant message from its decoded JSON form (nil when `m` is nil).
func ParseAssistant(m JSONObject) *AssistantMessage {
	if m == nil {
		return nil
	}
	out := &AssistantMessage{Timestamp: Num(m["timestamp"]), StopReason: Str(m["stopReason"])}
	switch content := m["content"].(type) {
	case []any:
		for _, raw := range content {
			if p, ok := raw.(map[string]any); ok {
				out.Content = append(out.Content, parsePart(p))
			}
		}
	case []JSONObject:
		for _, p := range content {
			out.Content = append(out.Content, parsePart(p))
		}
	}
	return out
}

func parsePart(p JSONObject) Part {
	args, _ := p["arguments"].(map[string]any)
	return Part{
		Type:      Str(p["type"]),
		Text:      Str(p["text"]),
		Thinking:  Str(p["thinking"]),
		ID:        Str(p["id"]),
		Name:      Str(p["name"]),
		Arguments: args,
	}
}

// AssistantOf is the entry's first model message as an answer, or nil.
func AssistantOf(e *EntryRecord) *AssistantMessage { return ParseAssistant(e.First()) }

// InputAuthorKind is who sent an input.
type InputAuthorKind string

// The kinds of input authors.
const (
	AuthorPerson   InputAuthorKind = "person"
	AuthorAgent    InputAuthorKind = "agent"
	AuthorSubagent InputAuthorKind = "subagent"
)

// InputAuthor is who sent an input entry (harness/contract.ts InputAuthor).
type InputAuthor struct {
	Kind         InputAuthorKind
	Name         string
	Person       string
	Session      string
	Conversation string
	Outcome      string
}

// InputAuthorOf is the author of an input entry (kind, data), nil for any other entry or one without an author
// (a trust boundary: stored data may lack it).
func InputAuthorOf(kind string, data any) *InputAuthor {
	if kind != InputEntryKind {
		return nil
	}
	d, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	m, ok := d["author"].(map[string]any)
	if !ok {
		return nil
	}
	return &InputAuthor{
		Kind:         InputAuthorKind(Str(m["kind"])),
		Name:         Str(m["name"]),
		Person:       Str(m["person"]),
		Session:      Str(m["session"]),
		Conversation: Str(m["conversation"]),
		Outcome:      Str(m["outcome"]),
	}
}

// Str is `v` as a string, "" when it isn't one.
func Str(v any) string {
	s, _ := v.(string)
	return s
}

// Num is `v` as a number (any Go numeric), 0 when it isn't one.
func Num(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case int32:
		return float64(n)
	case uint64:
		return float64(n)
	}
	return 0
}

// IsNumber reports whether `v` is a finite Go number.
func IsNumber(v any) bool {
	switch n := v.(type) {
	case float64:
		return !math.IsNaN(n) && !math.IsInf(n, 0)
	case float32, int, int64, int32, uint64:
		return true
	}
	return false
}
