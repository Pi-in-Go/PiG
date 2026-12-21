package mentions

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Worker-contract types ported from apps/p4/plugins/mentions/contract.worker.ts.

// ToolsAt is where a conversation's tools run and their execution environment (contract.worker.ts:49).
type ToolsAt struct {
	Location harness.Location
	Env      env.ExecutionEnv
}

// SessionObjects exposes the session's workspace info to mention expanders.
type SessionObjects interface {
	SessionWorkspace() base.WorkspaceId
}

// ExpandAt provides the session/conversation environment context to mention expanders (contract.worker.ts:41).
type ExpandAt struct {
	Objects      SessionObjects
	Conversation harness.ConversationKey
	Tools        func(ctx context.Context) (*ToolsAt, error)
	EnvAt        func(ctx context.Context, location harness.Location) (env.ExecutionEnv, error)
}

// Availability reports whether the agent may read a mention subject now (contract.worker.ts:52).
type Availability struct {
	Kind MentionAvailability // "readable" or "unavailable"
}

// Budget bounds one mention's expansion (contract.worker.ts:55).
type Budget struct {
	Bytes  int `json:"bytes"`
	Lines  int `json:"lines"`
	Images int `json:"images"`
}

// Attribute is a key/value pair written onto a <mention ...> block.
type Attribute struct {
	Name  string
	Value string
}

// ExpandedKind discriminates Expanded results.
type ExpandedKind string

const (
	ExpandedOK          ExpandedKind = "expanded"
	ExpandedUnavailable ExpandedKind = "unavailable"
	ExpandedFailed      ExpandedKind = "failed"
)

// Expanded is the output of a mention type worker's Expand method (contract.worker.ts:63).
type Expanded struct {
	Kind       ExpandedKind
	Attributes []Attribute
	Content    []ContentBlock
	Cut        string
	Reason     string
}

// MentionTypeWorker implements availability checking and expansion for one mention type (contract.worker.ts:83).
type MentionTypeWorker interface {
	Available(ctx context.Context, subject delta.JsonValue, at ExpandAt) (Availability, error)
	Expand(ctx context.Context, subject delta.JsonValue, at ExpandAt, budget Budget) (Expanded, error)
}

// MentionExpanderEntry pairs a MentionType with its worker implementation (contract.worker.ts:94).
type MentionExpanderEntry struct {
	Plugin string
	Type   MentionType
	Worker MentionTypeWorker
}

// MentionExpanderRegistry collects mention expanders by type name (first plugin wins).
type MentionExpanderRegistry struct {
	entries map[MentionTypeName]MentionExpanderEntry
	order   []MentionTypeName
	reports []DuplicateReport
}

// NewMentionExpanderRegistry creates an empty MentionExpanderRegistry.
func NewMentionExpanderRegistry() *MentionExpanderRegistry {
	return &MentionExpanderRegistry{
		entries: make(map[MentionTypeName]MentionExpanderEntry),
	}
}

// Register adds a mention expander; if already registered, first wins and conflict is recorded.
func (r *MentionExpanderRegistry) Register(plugin string, typ MentionType, worker MentionTypeWorker) {
	if existing, exists := r.entries[typ.Name]; exists {
		r.reports = append(r.reports, DuplicateReport{
			TypeName: typ.Name,
			Winner:   existing.Plugin,
			Conflict: plugin,
			Message:  fmt.Sprintf("duplicate mention expander %q from plugin %q (kept %q)", typ.Name, plugin, existing.Plugin),
		})
		return
	}
	r.entries[typ.Name] = MentionExpanderEntry{
		Plugin: plugin,
		Type:   typ,
		Worker: worker,
	}
	r.order = append(r.order, typ.Name)
}

// Get looks up a registered expander by type name.
func (r *MentionExpanderRegistry) Get(name MentionTypeName) (MentionExpanderEntry, bool) {
	e, ok := r.entries[name]
	return e, ok
}

// Reports returns any duplicate-registration conflict reports.
func (r *MentionExpanderRegistry) Reports() []DuplicateReport {
	out := make([]DuplicateReport, len(r.reports))
	copy(out, r.reports)
	return out
}

// Said is a send's text and its placed mentions (contract.worker.ts:116).
type Said struct {
	Text     string
	Mentions []PlacedMention
}

// SlashRewrite transforms a send starting with "/" before mentions expand (contract.worker.ts:123).
type SlashRewrite func(ctx context.Context, said Said, at ExpandAt) (*Said, error)

// ExpansionContract is the local Chord contract `p4.mentions.expansion` v2 (contract.worker.ts:138).
var ExpansionContract = mustExpansionContract()

func mustExpansionContract() *contracts.Contract {
	placedSchema := contracts.Obj(
		contracts.Prop("type", MentionTypeNameSchema),
		contracts.Prop("subject", contracts.Unknown()),
		contracts.Prop("label", contracts.Str()),
		contracts.Prop("at", contracts.Int(contracts.Min(0))),
		contracts.Prop("end", contracts.Int(contracts.Min(0))),
	)
	outcomeSchema := contracts.OneOf("expanded", "cut", "unavailable", "failed", "over")
	expandedMentionSchema := contracts.Obj(
		contracts.Prop("mention", contracts.Obj(
			contracts.Prop("type", MentionTypeNameSchema),
			contracts.Prop("subject", contracts.Unknown()),
			contracts.Prop("label", contracts.Str()),
			contracts.Prop("at", contracts.Int(contracts.Min(0))),
			contracts.Prop("end", contracts.Int(contracts.Min(0))),
			contracts.Prop("outcome", outcomeSchema),
		)),
		contracts.Prop("content", contracts.Arr(contracts.Union([]contracts.Schema{
			contracts.Obj(contracts.Prop("type", contracts.Lit("text")), contracts.Prop("text", contracts.Str())),
			contracts.Obj(
				contracts.Prop("type", contracts.Lit("image")),
				contracts.Prop("data", contracts.Str()),
				contracts.Prop("mimeType", contracts.Str()),
			),
		}))),
	)
	c, err := contracts.Local(PluginID("expansion"), contracts.LocalDeclaration{
		Version: 2,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("expand", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("conversation", harness.ConversationKeySchema),
					contracts.Prop("text", contracts.Str()),
					contracts.Prop("mentions", contracts.Arr(placedSchema, contracts.Max(MentionsMax))),
					contracts.Prop("deadline", contracts.Int()),
				),
				contracts.Obj(
					contracts.Prop("text", contracts.Str()),
					contracts.Prop("mentions", contracts.Arr(expandedMentionSchema)),
				),
			)),
		},
	})
	if err != nil {
		panic(fmt.Sprintf("mentions: define ExpansionContract: %v", err))
	}
	return c
}
