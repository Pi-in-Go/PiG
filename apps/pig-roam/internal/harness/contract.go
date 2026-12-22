package harness

import (
	"fmt"
	"regexp"
	"strconv"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/durable"
)

// PluginNamespace is the maker of the harness plugin's names (apps/p4/plugins/harness/plugin.ts:7).
var PluginNamespace = mustPluginNamespace("p4.harness")

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

func mustPluginID(ns base.PluginNamespace, short string) string {
	id, err := ns.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// Branded IDs referenced by harness contracts.
type (
	// MachineId is a machine thing's id (apps/p4/plugins/environments/contract.ts:32).
	MachineId = base.ThingId
	// ProviderId is a model provider thing's id.
	ProviderId = base.ThingId
	// ModelId is a model's id within its provider.
	ModelId string
	// ConversationKey is Durable's ConversationId as decimal text (apps/p4/plugins/harness/contract.ts:31).
	ConversationKey string
)

var conversationKeyPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

// ConversationKeySchema is the Chord schema for ConversationKey (apps/p4/plugins/harness/contract.ts:25).
var ConversationKeySchema = contracts.Str(contracts.Max(20), contracts.Pattern(`^[1-9][0-9]*$`))

// IsValidConversationKey reports whether s matches ConversationKey (1..20 chars, ^[1-9][0-9]*$).
func IsValidConversationKey(s string) bool {
	return len(s) >= 1 && len(s) <= 20 && conversationKeyPattern.MatchString(s)
}

// ConversationKeyOf returns the decimal ConversationKey for Durable's ConversationId (apps/p4/plugins/harness/contract.ts:34).
func ConversationKeyOf(id durable.ConversationId) ConversationKey {
	return ConversationKey(strconv.FormatInt(int64(id), 10))
}

// ConversationIDOf converts a ConversationKey back to Durable's ConversationId (apps/p4/plugins/harness/contract.ts:39).
func ConversationIDOf(key ConversationKey) (durable.ConversationId, error) {
	if !IsValidConversationKey(string(key)) {
		return 0, fmt.Errorf("harness: invalid conversation key %q", key)
	}
	n, err := strconv.ParseInt(string(key), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("harness: invalid conversation key %q", key)
	}
	return durable.ConversationId(n), nil
}

// MAIN_CONVERSATION is the session's main conversation: Durable's root (always 1) (apps/p4/plugins/harness/contract.ts:45).
const MAIN_CONVERSATION ConversationKey = "1"

// Location is where a conversation works: a machine and a full folder path (apps/p4/plugins/harness/contract.ts:51).
type Location struct {
	Machine MachineId       `json:"machine"`
	Folder  base.FolderPath `json:"folder"`
}

// LocationSchema is the Chord schema for Location.
var LocationSchema = contracts.Obj(
	contracts.Prop("machine", contracts.Str(contracts.Min(1), contracts.Max(200))),
	contracts.Prop("folder", base.MachinePathSchema),
)

// Validate checks that Location has a non-empty Machine (1..200) and an absolute FolderPath.
func (l Location) Validate() error {
	if len(l.Machine) < 1 || len(l.Machine) > 200 {
		return fmt.Errorf("harness: invalid location machine %q", l.Machine)
	}
	if !base.IsValidFolderPath(string(l.Folder)) {
		return fmt.Errorf("harness: invalid location folder %q", l.Folder)
	}
	return nil
}

// ThinkingLevel is how hard the model thinks (Durable's 7 levels, apps/p4/plugins/harness/contract.ts:57).
type ThinkingLevel string

const (
	ThinkingOff     ThinkingLevel = "off"
	ThinkingMinimal ThinkingLevel = "minimal"
	ThinkingLow     ThinkingLevel = "low"
	ThinkingMedium  ThinkingLevel = "medium"
	ThinkingHigh    ThinkingLevel = "high"
	ThinkingXHigh   ThinkingLevel = "xhigh"
	ThinkingMax     ThinkingLevel = "max"
)

// THINKING_LEVELS is the ordered list of all 7 thinking levels (apps/p4/plugins/harness/contract.ts:57).
var THINKING_LEVELS = []ThinkingLevel{
	ThinkingOff,
	ThinkingMinimal,
	ThinkingLow,
	ThinkingMedium,
	ThinkingHigh,
	ThinkingXHigh,
	ThinkingMax,
}

// ThinkingLevelSchema is the Chord schema for ThinkingLevel.
var ThinkingLevelSchema = contracts.OneOf("off", "minimal", "low", "medium", "high", "xhigh", "max")

// IsValidThinkingLevel reports whether level is one of THINKING_LEVELS.
func IsValidThinkingLevel(level ThinkingLevel) bool {
	for _, l := range THINKING_LEVELS {
		if l == level {
			return true
		}
	}
	return false
}

// ModelChoice is a provider, model id, and thinking level (apps/p4/plugins/harness/contract.ts:66).
type ModelChoice struct {
	Provider ProviderId    `json:"provider"`
	Model    ModelId       `json:"model"`
	Thinking ThinkingLevel `json:"thinking"`
}

// ModelChoiceSchema is the Chord schema for ModelChoice.
var ModelChoiceSchema = contracts.Obj(
	contracts.Prop("provider", contracts.Str(contracts.Max(200))),
	contracts.Prop("model", contracts.Str(contracts.Max(200))),
	contracts.Prop("thinking", ThinkingLevelSchema),
)

// Validate checks ModelChoice bounds and thinking level.
func (m ModelChoice) Validate() error {
	if len(m.Provider) > 200 {
		return fmt.Errorf("harness: provider id too long")
	}
	if len(m.Model) > 200 {
		return fmt.Errorf("harness: model id too long")
	}
	if !IsValidThinkingLevel(m.Thinking) {
		return fmt.Errorf("harness: invalid thinking level %q", m.Thinking)
	}
	return nil
}

// INPUT_ENTRY is the entry kind of every input the harness places (apps/p4/plugins/harness/contract.ts:79).
const INPUT_ENTRY = "p4.harness.input"

// InputAuthorKind discriminates InputAuthor.
type InputAuthorKind string

const (
	InputAuthorPerson   InputAuthorKind = "person"
	InputAuthorAgent    InputAuthorKind = "agent"
	InputAuthorSubagent InputAuthorKind = "subagent"
)

// SubagentOutcome is the outcome of a subagent report.
type SubagentOutcome string

const (
	SubagentOutcomeAnswered SubagentOutcome = "answered"
	SubagentOutcomeFailed   SubagentOutcome = "failed"
)

// InputAuthor identifies who sent an input (apps/p4/plugins/harness/contract.ts:87).
type InputAuthor struct {
	Kind         InputAuthorKind `json:"kind"`
	Person       base.PersonId   `json:"person,omitempty"`
	Session      base.SessionId  `json:"session,omitempty"`
	Conversation ConversationKey `json:"conversation,omitempty"`
	Name         string          `json:"name"`
	Outcome      SubagentOutcome `json:"outcome,omitempty"`
}

// InputAuthorSchema is the Chord schema for InputAuthor.
var InputAuthorSchema = contracts.Union([]contracts.Schema{
	contracts.Obj(
		contracts.Prop("kind", contracts.Lit("person")),
		contracts.Prop("person", contracts.Str()),
		contracts.Prop("name", contracts.Str()),
	),
	contracts.Obj(
		contracts.Prop("kind", contracts.Lit("agent")),
		contracts.Prop("session", contracts.Str()),
		contracts.Prop("name", contracts.Str()),
	),
	contracts.Obj(
		contracts.Prop("kind", contracts.Lit("subagent")),
		contracts.Prop("conversation", ConversationKeySchema),
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("outcome", contracts.OneOf("answered", "failed")),
	),
})

// InputData is an input entry's data payload (apps/p4/plugins/harness/contract.ts:97).
type InputData struct {
	Author InputAuthor `json:"author"`
}

// InputDraft builds a Durable input SubmissionDraft with the sender block first and INPUT_ENTRY metadata
// (apps/p4/plugins/harness/contract.ts:103).
func InputDraft(author InputAuthor, text string) durable.SubmissionDraft {
	dataMap := map[string]any{
		"author": authorToMap(author),
	}
	return durable.SubmissionDraft{
		Type: durable.SubmissionTypeInput,
		Content: ai.UserContentBlocks{
			ai.TextContent{Text: SenderText(author)},
			ai.TextContent{Text: text},
		},
		InputEntry: &durable.InputEntry{
			Kind: INPUT_ENTRY,
			Data: dataMap,
		},
	}
}

func authorToMap(a InputAuthor) map[string]any {
	switch a.Kind {
	case InputAuthorPerson:
		return map[string]any{
			"kind":   string(a.Kind),
			"person": string(a.Person),
			"name":   a.Name,
		}
	case InputAuthorAgent:
		return map[string]any{
			"kind":    string(a.Kind),
			"session": string(a.Session),
			"name":    a.Name,
		}
	case InputAuthorSubagent:
		return map[string]any{
			"kind":         string(a.Kind),
			"conversation": string(a.Conversation),
			"name":         a.Name,
			"outcome":      string(a.Outcome),
		}
	default:
		return map[string]any{"kind": string(a.Kind), "name": a.Name}
	}
}

// SenderText returns the <sender .../> block the model reads first, with fixed attribute order per kind
// and XML attribute escaping (apps/p4/plugins/harness/contract.ts:123).
func SenderText(author InputAuthor) string {
	switch author.Kind {
	case InputAuthorPerson:
		return senderBlock([][2]string{
			{"kind", "person"},
			{"person", string(author.Person)},
			{"name", author.Name},
		})
	case InputAuthorAgent:
		return senderBlock([][2]string{
			{"kind", "agent"},
			{"session", string(author.Session)},
			{"name", author.Name},
		})
	case InputAuthorSubagent:
		return senderBlock([][2]string{
			{"kind", "subagent"},
			{"conversation", string(author.Conversation)},
			{"name", author.Name},
			{"outcome", string(author.Outcome)},
		})
	default:
		return senderBlock([][2]string{
			{"kind", string(author.Kind)},
			{"name", author.Name},
		})
	}
}

func senderBlock(attrs [][2]string) string {
	out := "<sender "
	for i, kv := range attrs {
		if i > 0 {
			out += " "
		}
		out += kv[0] + `="` + escapeAttribute(kv[1]) + `"`
	}
	return out + "/>"
}

func escapeAttribute(value string) string {
	var b []byte
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '&':
			b = append(b, "&amp;"...)
		case '"':
			b = append(b, "&quot;"...)
		case '<':
			b = append(b, "&lt;"...)
		case '>':
			b = append(b, "&gt;"...)
		default:
			b = append(b, value[i])
		}
	}
	return string(b)
}

// InputAuthorOf returns who sent the input recorded by entry (kind == INPUT_ENTRY), or (zero, false) otherwise
// (apps/p4/plugins/harness/contract.ts:161).
func InputAuthorOf(kind string, data any) (InputAuthor, bool) {
	if kind != INPUT_ENTRY || data == nil {
		return InputAuthor{}, false
	}
	switch d := data.(type) {
	case InputData:
		return d.Author, true
	case *InputData:
		if d == nil {
			return InputAuthor{}, false
		}
		return d.Author, true
	case map[string]any:
		raw, ok := d["author"]
		if !ok || raw == nil {
			return InputAuthor{}, false
		}
		if a, ok := raw.(InputAuthor); ok {
			return a, true
		}
		m, ok := raw.(map[string]any)
		if !ok {
			return InputAuthor{}, false
		}
		author := InputAuthor{
			Kind: InputAuthorKind(asString(m["kind"])),
			Name: asString(m["name"]),
		}
		switch author.Kind {
		case InputAuthorPerson:
			author.Person = base.PersonId(asString(m["person"]))
		case InputAuthorAgent:
			author.Session = base.SessionId(asString(m["session"]))
		case InputAuthorSubagent:
			author.Conversation = ConversationKey(asString(m["conversation"]))
			author.Outcome = SubagentOutcome(asString(m["outcome"]))
		}
		return author, true
	default:
		return InputAuthor{}, false
	}
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

// SaidParts returns the parts of a user message after the leading sender block (apps/p4/plugins/harness/contract.ts:172).
func SaidParts[P any](parts []P) []P {
	if len(parts) <= 1 {
		return []P{}
	}
	return parts[1:]
}
