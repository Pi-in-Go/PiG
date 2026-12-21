package mentions

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Web-contract and source registry types ported from:
// - apps/p4/plugins/mentions/contract.web.ts
// - apps/p4/plugins/mentions/own.web.ts

// SourcePurpose distinguishes composer insertion from command-palette opening.
type SourcePurpose string

const (
	PurposeInsert SourcePurpose = "insert"
	PurposeOpen   SourcePurpose = "open"
)

// SourceItem is one candidate a mention source found (contract.web.ts:108).
type SourceItem struct {
	Key          string          `json:"key"`
	Subject      delta.JsonValue `json:"subject"`
	Label        string          `json:"label"`
	Hint         string          `json:"hint,omitempty"`
	Icon         string          `json:"icon,omitempty"`
	Score        float64         `json:"score"`
	ContinueWith string          `json:"continueWith,omitempty"`
	Typed        string          `json:"typed,omitempty"`
}

// Found is what a source found for Query (contract.web.ts:99).
type Found struct {
	Query string       `json:"query"`
	Items []SourceItem `json:"items"`
	Done  bool         `json:"done"`
	Step  bool         `json:"step,omitempty"`
	Error string       `json:"error,omitempty"`
}

// MentionChip is a mention as the composer holds it in drafts (contract.web.ts:165).
type MentionChip struct {
	Kind    string          `json:"kind"` // always "mention"
	ID      string          `json:"id"`
	Label   string          `json:"label"`
	Type    MentionTypeName `json:"type"`
	Subject delta.JsonValue `json:"subject"`
}

// MentionChipSchema is the Chord schema for MentionChip.
var MentionChipSchema = contracts.Obj(
	contracts.Prop("kind", contracts.Lit("mention")),
	contracts.Prop("id", contracts.Str()),
	contracts.Prop("label", contracts.Str(contracts.Min(1), contracts.Max(LabelMax))),
	contracts.Prop("type", MentionTypeNameSchema),
	contracts.Prop("subject", contracts.Unknown()),
)

// Target describes a navigation target opened when clicking a sent mention.
type Target struct {
	Kind      string           `json:"kind"`
	Workspace base.WorkspaceId `json:"workspace,omitempty"`
	Thing     base.ThingId     `json:"thing,omitempty"`
	Person    base.PersonId    `json:"person,omitempty"`
	Machine   base.ThingId     `json:"machine,omitempty"`
	Path      string           `json:"path,omitempty"`
}

// OpenAt describes where a click on a mention navigates (contract.web.ts:181).
type OpenAt struct {
	Kind   string  `json:"kind"` // "target" or "side"
	Target *Target `json:"target,omitempty"`
	Pane   string  `json:"pane,omitempty"`
}

// MentionGroup controls suggestion group ordering (contract.web.ts:189).
type MentionGroup string

const (
	GroupPeople MentionGroup = "people"
	GroupThings MentionGroup = "things"
	GroupOwn    MentionGroup = "own"
)

// PathRead resolves an answer-written path to a mention subject, or nil if absent (contract.web.ts:75).
type PathRead func(ctx context.Context, path string) (delta.JsonValue, error)

// SourceFunc queries a mention source for candidates in scope.
type SourceFunc func(ctx context.Context, query string, where MentionWhere, scope MentionScope, base bool, purpose SourcePurpose) (Found, error)

// MentionTypePage describes a mention type's page/source capabilities (contract.web.ts:34).
type MentionTypePage struct {
	Title    contracts.MessageData
	Icon     string
	Search   SourceFunc
	Open     func(subject delta.JsonValue, label string, where MentionWhere) *OpenAt
	Describe func(subject delta.JsonValue) contracts.MessageData
	Scope    func(subject delta.JsonValue, label string, where MentionWhere) *MentionScope
}

// MentionTypeEntry pairs a MentionType with its page configuration and group (contract.web.ts:192).
type MentionTypeEntry struct {
	Plugin string
	Type   MentionType
	Page   MentionTypePage
	Group  MentionGroup
}

// DuplicateReport records a conflicting mention type registration by a second plugin.
type DuplicateReport struct {
	TypeName MentionTypeName
	Winner   string
	Conflict string
	Message  string
}

// MentionTypeRegistry holds registered mention types and their sources, preserving plugin order
// where the first plugin registering a type name wins (web.tsx:19, own.web.ts:12).
type MentionTypeRegistry struct {
	entries []MentionTypeEntry
	byName  map[MentionTypeName]MentionTypeEntry
	reports []DuplicateReport
}

// NewMentionTypeRegistry creates an empty MentionTypeRegistry.
func NewMentionTypeRegistry() *MentionTypeRegistry {
	return &MentionTypeRegistry{
		byName: make(map[MentionTypeName]MentionTypeEntry),
	}
}

// Register adds a mention type in GroupOwn (contract.web.ts:205).
func (r *MentionTypeRegistry) Register(plugin string, typ MentionType, page MentionTypePage) {
	r.RegisterInGroup(plugin, typ, page, GroupOwn)
}

// RegisterInGroup adds a mention type in the specified group (own.web.ts:12).
// If the type name is already registered, the first plugin wins and the conflict is recorded.
func (r *MentionTypeRegistry) RegisterInGroup(plugin string, typ MentionType, page MentionTypePage, group MentionGroup) {
	if existing, exists := r.byName[typ.Name]; exists {
		r.reports = append(r.reports, DuplicateReport{
			TypeName: typ.Name,
			Winner:   existing.Plugin,
			Conflict: plugin,
			Message:  fmt.Sprintf("duplicate mention type %q from plugin %q (kept %q)", typ.Name, plugin, existing.Plugin),
		})
		return
	}
	entry := MentionTypeEntry{
		Plugin: plugin,
		Type:   typ,
		Page:   page,
		Group:  group,
	}
	r.byName[typ.Name] = entry
	r.entries = append(r.entries, entry)
}

// Get returns the registered entry for name, if present.
func (r *MentionTypeRegistry) Get(name MentionTypeName) (MentionTypeEntry, bool) {
	e, ok := r.byName[name]
	return e, ok
}

// Entries returns all registered mention types ordered by group (people, things, own),
// preserving registration order within each group.
func (r *MentionTypeRegistry) Entries() []MentionTypeEntry {
	var people, thingsGroup, own []MentionTypeEntry
	for _, e := range r.entries {
		switch e.Group {
		case GroupPeople:
			people = append(people, e)
		case GroupThings:
			thingsGroup = append(thingsGroup, e)
		default:
			own = append(own, e)
		}
	}
	out := make([]MentionTypeEntry, 0, len(r.entries))
	out = append(out, people...)
	out = append(out, thingsGroup...)
	out = append(out, own...)
	return out
}

// Reports returns any duplicate-registration conflict reports.
func (r *MentionTypeRegistry) Reports() []DuplicateReport {
	out := make([]DuplicateReport, len(r.reports))
	copy(out, r.reports)
	return out
}
