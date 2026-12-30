package roamharness

import (
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

// InputAuthorKind discriminates InputAuthor (apps/p4/plugins/harness/contract.ts:106).
type InputAuthorKind string

const (
	InputAuthorPerson       InputAuthorKind = "person"
	InputAuthorAgent        InputAuthorKind = "agent"
	InputAuthorSubagent     InputAuthorKind = "subagent"
	InputAuthorConversation InputAuthorKind = "conversation"
)

// SubagentOutcome is how a subagent report's run ended (apps/p4/plugins/harness/contract.ts:113).
type SubagentOutcome string

const (
	SubagentOutcomeAnswered SubagentOutcome = "answered"
	SubagentOutcomeFailed   SubagentOutcome = "failed"
	SubagentOutcomeStopped  SubagentOutcome = "stopped"
)

// InputAuthor identifies who sent an input (apps/p4/plugins/harness/contract.ts:106-119).
type InputAuthor struct {
	Kind         InputAuthorKind         `json:"kind"`
	Person       base.PersonId           `json:"person,omitempty"`
	Session      base.SessionId          `json:"session,omitempty"`
	Conversation harness.ConversationKey `json:"conversation,omitempty"`
	Name         string                  `json:"name"`
	Outcome      SubagentOutcome         `json:"outcome,omitempty"`
	Main         bool                    `json:"main,omitempty"`
}

// SenderText returns the <sender .../> block the model reads first, with fixed attribute order per kind
// and XML attribute escaping (apps/p4/plugins/harness/own.ts:11).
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
	case InputAuthorConversation:
		return senderBlock([][2]string{
			{"kind", "conversation"},
			{"conversation", string(author.Conversation)},
			{"name", author.Name},
		})
	default:
		return senderBlock([][2]string{
			{"kind", string(author.Kind)},
			{"name", author.Name},
		})
	}
}

func senderBlock(attrs [][2]string) string {
	var b strings.Builder
	b.WriteString("<sender ")
	for i, kv := range attrs {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(kv[0])
		b.WriteString(`="`)
		b.WriteString(escapeAttribute(kv[1]))
		b.WriteByte('"')
	}
	b.WriteString("/>")
	return b.String()
}

func escapeAttribute(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

// InputAuthorOf extracts the InputAuthor from an input entry (kind == harness.INPUT_ENTRY),
// returning (zero, false) for any other entry or missing author.
func InputAuthorOf(kind string, data any) (InputAuthor, bool) {
	if kind != harness.INPUT_ENTRY || data == nil {
		return InputAuthor{}, false
	}
	switch d := data.(type) {
	case InputAuthor:
		return d, true
	case map[string]any:
		raw, ok := d["author"]
		if !ok || raw == nil {
			return InputAuthor{}, false
		}
		return parseAuthorValue(raw)
	case *delta.JsonObject:
		if d == nil {
			return InputAuthor{}, false
		}
		raw, ok := d.Get("author")
		if !ok || raw == nil {
			return InputAuthor{}, false
		}
		return parseAuthorValue(raw)
	default:
		return harnessAuthorToP4(kind, data)
	}
}

func parseAuthorValue(raw any) (InputAuthor, bool) {
	if a, ok := raw.(InputAuthor); ok {
		return a, true
	}
	if a, ok := raw.(harness.InputAuthor); ok {
		return InputAuthor{
			Kind:         InputAuthorKind(a.Kind),
			Person:       a.Person,
			Session:      a.Session,
			Conversation: a.Conversation,
			Name:         a.Name,
			Outcome:      SubagentOutcome(a.Outcome),
		}, true
	}
	switch m := raw.(type) {
	case map[string]any:
		return authorFromGetter(func(k string) any { return m[k] })
	case *delta.JsonObject:
		if m == nil {
			return InputAuthor{}, false
		}
		return authorFromGetter(func(k string) any { return m.Value(k) })
	default:
		return InputAuthor{}, false
	}
}

func authorFromGetter(get func(string) any) (InputAuthor, bool) {
	kindStr, _ := get("kind").(string)
	if kindStr == "" {
		return InputAuthor{}, false
	}
	nameStr, _ := get("name").(string)
	author := InputAuthor{
		Kind: InputAuthorKind(kindStr),
		Name: nameStr,
	}
	switch author.Kind {
	case InputAuthorPerson:
		p, _ := get("person").(string)
		author.Person = base.PersonId(p)
	case InputAuthorAgent:
		s, _ := get("session").(string)
		author.Session = base.SessionId(s)
	case InputAuthorSubagent:
		c, _ := get("conversation").(string)
		o, _ := get("outcome").(string)
		author.Conversation = harness.ConversationKey(c)
		author.Outcome = SubagentOutcome(o)
	case InputAuthorConversation:
		c, _ := get("conversation").(string)
		mainFlag, _ := get("main").(bool)
		author.Conversation = harness.ConversationKey(c)
		author.Main = mainFlag
	}
	return author, true
}

func harnessAuthorToP4(kind string, data any) (InputAuthor, bool) {
	a, ok := harness.InputAuthorOf(kind, data)
	if !ok {
		return InputAuthor{}, false
	}
	return InputAuthor{
		Kind:         InputAuthorKind(a.Kind),
		Person:       a.Person,
		Session:      a.Session,
		Conversation: a.Conversation,
		Name:         a.Name,
		Outcome:      SubagentOutcome(a.Outcome),
	}, true
}
