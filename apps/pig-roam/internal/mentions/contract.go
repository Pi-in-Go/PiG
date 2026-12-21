// Package mentions ports upstream apps/p4/plugins/mentions (non-UI core,
// contracts, worker expansion, ranking, tokenization, and mention sources).
package mentions

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// PluginName is the mentions plugin's name prefix ("p4.mentions").
// Upstream: apps/p4/plugins/mentions/plugin.ts:7.
const PluginName = "p4.mentions"

// PluginNamespace is the validated PluginNamespace for p4.mentions.
var PluginNamespace = mustPluginNamespace(PluginName)

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}

// PluginID builds a "p4.mentions.<short>" identifier.
func PluginID(short string) string {
	id, err := PluginNamespace.ID(short)
	if err != nil {
		panic(err)
	}
	return id
}

// TypeNameMax is the longest mention type name in characters (contract.ts:40).
const TypeNameMax = 200

// LabelMax is the longest label a mention may have (contract.ts:89).
const LabelMax = 4096

// MentionsMax is the maximum mentions one message or check request carries (contract.ts:106).
const MentionsMax = 100

// MentionTypeName is a mention type's name: <plugin>.<short> or a kind's name.
type MentionTypeName string

// MentionTypeNameSchema is the Chord schema for MentionTypeName.
var MentionTypeNameSchema = contracts.Str(contracts.Min(1), contracts.Max(TypeNameMax))

// MentionType declares a mention type's name and subject validation schema (contract.ts:50).
type MentionType struct {
	Name    MentionTypeName
	Subject contracts.Schema
	// Validate optionally performs Go-level validation on decoded subjects beyond schema checks.
	Validate func(subject delta.JsonValue) error
}

// DefineMentionType declares a mention type with name and subject schema,
// panicking if name is empty or exceeds TypeNameMax (contract.ts:59).
func DefineMentionType(name string, subject contracts.Schema, validate ...func(delta.JsonValue) error) MentionType {
	if len(name) == 0 || len(name) > TypeNameMax {
		preview := name
		if len(preview) > 50 {
			preview = preview[:50]
		}
		panic(fmt.Sprintf("mentions: mention type %q must have 1 to %d characters", preview, TypeNameMax))
	}
	var fn func(delta.JsonValue) error
	if len(validate) > 0 {
		fn = validate[0]
	}
	return MentionType{
		Name:     MentionTypeName(name),
		Subject:  subject,
		Validate: fn,
	}
}

// CheckSubject validates subject against mt's schema and optional validator.
func (mt MentionType) CheckSubject(subject delta.JsonValue) error {
	if mt.Subject.Node != nil {
		snap, err := contracts.SnapshotSchema(mt.Subject, string(mt.Name))
		if err != nil {
			return err
		}
		ctx := context.Background()
		val, err := data.ValidatorFor(snap, ctx)
		if err != nil {
			return err
		}
		if err := data.Check(val, subject, data.ReasonArgs, ctx); err != nil {
			return err
		}
	}
	if mt.Validate != nil {
		return mt.Validate(subject)
	}
	return nil
}

// MentionScope is a place a source looks in (contract.ts:73).
type MentionScope struct {
	Workspace base.WorkspaceId  `json:"workspace"`
	Location  *harness.Location `json:"location,omitempty"`
}

// MentionWhere describes where a source looks and where a chip shows (contract.ts:79).
type MentionWhere struct {
	Workspace    base.WorkspaceId        `json:"workspace"`
	Session      base.SessionId          `json:"session,omitempty"`
	Conversation harness.ConversationKey `json:"conversation,omitempty"`
}

// MentionPart is a mention as a send carries it (contract.ts:95).
type MentionPart struct {
	Kind    string          `json:"kind"` // always "mention"
	Type    MentionTypeName `json:"type"`
	Subject delta.JsonValue `json:"subject"`
	Label   string          `json:"label"`
}

// MentionPartSchema is the Chord schema for MentionPart.
var MentionPartSchema = contracts.Obj(
	contracts.Prop("kind", contracts.Lit("mention")),
	contracts.Prop("type", MentionTypeNameSchema),
	contracts.Prop("subject", contracts.Unknown()),
	contracts.Prop("label", contracts.Str(contracts.Min(1), contracts.Max(LabelMax))),
)

// CheckedMention is one item in Mentions.check args (contract.ts:109).
type CheckedMention struct {
	Type    MentionTypeName `json:"type"`
	Subject delta.JsonValue `json:"subject"`
}

// CheckedMentionSchema is the Chord schema for CheckedMention.
var CheckedMentionSchema = contracts.Obj(
	contracts.Prop("type", MentionTypeNameSchema),
	contracts.Prop("subject", contracts.Unknown()),
)

// MentionAvailability reports whether the agent may read a mention now (contract.ts:112).
type MentionAvailability string

const (
	AvailabilityReadable    MentionAvailability = "readable"
	AvailabilityUnavailable MentionAvailability = "unavailable"
)

// MentionAvailabilitySchema is the Chord schema for MentionAvailability.
var MentionAvailabilitySchema = contracts.OneOf("readable", "unavailable")

// PartySubject names a person or the session's own agent (contract.ts:141).
type PartySubject struct {
	Kind    string         `json:"kind"`              // "person" or "agent"
	Person  base.PersonId  `json:"person,omitempty"`  // when Kind == "person"
	Session base.SessionId `json:"session,omitempty"` // when Kind == "agent"
}

// PartySubjectSchema is the Chord schema for PartySubject.
var PartySubjectSchema = contracts.Union([]contracts.Schema{
	contracts.Obj(
		contracts.Prop("kind", contracts.Lit("person")),
		contracts.Prop("person", contracts.Str(contracts.Min(1))),
	),
	contracts.Obj(
		contracts.Prop("kind", contracts.Lit("agent")),
		contracts.Prop("session", contracts.Str(contracts.Min(1))),
	),
})

// PartyMention is the plugin's own mention type for people and agents (contract.ts:150).
var PartyMention = DefineMentionType(PluginID("party"), PartySubjectSchema)

// WorkspaceSubject names a workspace by id (contract.ts:153).
type WorkspaceSubject struct {
	Workspace base.WorkspaceId `json:"workspace"`
}

// WorkspaceSubjectSchema is the Chord schema for WorkspaceSubject.
var WorkspaceSubjectSchema = contracts.Obj(
	contracts.Prop("workspace", contracts.Str(contracts.Min(1))),
)

// WorkspaceMention is the plugin's own mention type for workspaces (contract.ts:162).
var WorkspaceMention = DefineMentionType(PluginID("workspace"), WorkspaceSubjectSchema)

// ThingSubject names a thing and the workspace it was mentioned from (thing-subject.ts:7).
type ThingSubject struct {
	Workspace base.WorkspaceId `json:"workspace"`
	Thing     base.ThingId     `json:"thing"`
}

// ThingSubjectSchema is the Chord schema for ThingSubject.
var ThingSubjectSchema = contracts.Obj(
	contracts.Prop("workspace", contracts.Str(contracts.Min(1))),
	contracts.Prop("thing", contracts.Str(contracts.Min(1))),
)

// MentionsContract is the remote Chord contract `p4.mentions.mentions` v1 (contract.ts:123).
var MentionsContract = mustMentionsContract()

func mustMentionsContract() *contracts.Contract {
	admission := contracts.Obj()
	c, err := contracts.Remote(PluginID("mentions"), contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("session", contracts.Str(contracts.Min(1))),
			contracts.Prop("conversation", harness.ConversationKeySchema),
		},
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			sess, _ := params.Value("session").(string)
			return base.SessionAddress(base.SessionId(sess)), nil
		},
		Admission: &admission,
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("check", contracts.NewMethod(
				contracts.Obj(contracts.Prop("mentions", contracts.Arr(CheckedMentionSchema, contracts.Max(MentionsMax)))),
				contracts.Arr(MentionAvailabilitySchema),
			)),
		},
		Ticks: []contracts.TickEntry{
			contracts.Tick("send", contracts.TickDeclaration{Gives: []string{"check"}}),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("mentions: define MentionsContract: %v", err))
	}
	return c
}

// MentionOutcome describes how a mention's expansion went (harness/contract.ts:146).
type MentionOutcome string

const (
	OutcomeExpanded    MentionOutcome = "expanded"
	OutcomeCut         MentionOutcome = "cut"
	OutcomeUnavailable MentionOutcome = "unavailable"
	OutcomeFailed      MentionOutcome = "failed"
	OutcomeOver        MentionOutcome = "over"
)

// PlacedMention is a send's mention as expansion takes it (harness/contract.ts:137).
type PlacedMention struct {
	Type    MentionTypeName `json:"type"`
	Subject delta.JsonValue `json:"subject"`
	Label   string          `json:"label"`
	At      int             `json:"at"`
	End     int             `json:"end"`
}

// SentMention is a mention stored in an input entry (harness/contract.ts:153).
type SentMention struct {
	Type    MentionTypeName `json:"type"`
	Subject delta.JsonValue `json:"subject"`
	Label   string          `json:"label"`
	At      int             `json:"at"`
	End     int             `json:"end"`
	Blocks  int             `json:"blocks"`
	Outcome MentionOutcome  `json:"outcome"`
}

// ContentBlock represents a text or image content block in an expanded mention.
type ContentBlock struct {
	Type     string `json:"type"`               // "text" or "image"
	Text     string `json:"text,omitempty"`     // when Type == "text"
	Data     string `json:"data,omitempty"`     // base64 when Type == "image"
	MimeType string `json:"mimeType,omitempty"` // when Type == "image"
}

// TextBlock creates a text ContentBlock.
func TextBlock(text string) ContentBlock {
	return ContentBlock{Type: "text", Text: text}
}

// ImageBlock creates an image ContentBlock.
func ImageBlock(data, mimeType string) ContentBlock {
	return ContentBlock{Type: "image", Data: data, MimeType: mimeType}
}

// ExpandedMention is a mention paired with its expansion blocks (harness/contract.ts:165).
type ExpandedMention struct {
	Mention PlacedMentionWithOutcome `json:"mention"`
	Content []ContentBlock           `json:"content"`
}

// PlacedMentionWithOutcome is PlacedMention with its expansion Outcome.
type PlacedMentionWithOutcome struct {
	Type    MentionTypeName `json:"type"`
	Subject delta.JsonValue `json:"subject"`
	Label   string          `json:"label"`
	At      int             `json:"at"`
	End     int             `json:"end"`
	Outcome MentionOutcome  `json:"outcome"`
}

// ExpandedInput is the expansion result returned by Expansion.expand (harness/contract.ts:179).
type ExpandedInput struct {
	Text     string            `json:"text"`
	Mentions []ExpandedMention `json:"mentions"`
}

// AgentKind converts a declared name to agent form: "." -> "__", "-" -> "_"
// (apps/p4/src/api/v1/shared/agent-names.ts:12).
func AgentKind(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, ".", "__"), "-", "_")
}

// AgentTool converts a declared name and verb to agent tool form:
// "<AgentKind(name)>__<verb with '-' as '_'>" (agent-names.ts:33).
func AgentTool(name, verb string) string {
	return AgentKind(name) + "__" + strings.ReplaceAll(verb, "-", "_")
}

var (
	agentPartRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`)
	agentFormRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*(?:__[a-z][a-z0-9]*(?:_[a-z0-9]+)*)+$`)
)

// KindOfAgent converts an agent form back to its declared dotted kebab-case name.
func KindOfAgent(form string) (base.KindName, bool) {
	if !agentFormRe.MatchString(form) {
		return "", false
	}
	return base.KindName(strings.ReplaceAll(strings.ReplaceAll(form, "__", "."), "_", "-")), true
}

// ToolOfAgent splits an agent tool name back into declared name and kebab-case verb.
func ToolOfAgent(tool string) (name, verb string, ok bool) {
	at := strings.LastIndex(tool, "__")
	if at < 0 {
		return "", "", false
	}
	k, kok := KindOfAgent(tool[:at])
	v := tool[at+2:]
	if !kok || !agentPartRe.MatchString(v) {
		return "", "", false
	}
	return string(k), strings.ReplaceAll(v, "_", "-"), true
}
