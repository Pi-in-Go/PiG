// Package transcript ports the non-UI contract and logic of apps/p4/plugins/transcript/contract.web.ts:
// component/registry/context token names, message-chip and composer part shapes, sender/quote/side-part types,
// and pure helpers for side parts and plugin registry collection.
//
// Tool-card contract types (CardCall, ToolCard, ArrivedCall, ResultPlacement, etc.) are omitted here because they
// live with the cards implementation.
package transcript

import (
	"slices"
)

// Plugin and token names declared by contract.web.ts.
const (
	TranscriptPluginID = "pi.transcript"

	ComponentTranscript      = "transcript"
	ComponentSessionComposer = "session-composer"
	ComponentAttachDrop      = "attach-drop"
	ComponentComposer        = "composer"
	ComponentSenderLine      = "sender-line"

	RegistryEntryRenderers = "entry-renderers"
	RegistrySessionParts   = "session-parts"
	RegistryComposerParts  = "composer-parts"

	SidePartSteps           = "steps"
	ContextSessionSide      = "pi.transcript.session-side"
	ContextOpenConversation = "pi.transcript.open-conversation"

	// PartyMentionName is the built-in party mention type name (pi.mentions.party).
	PartyMentionName = "pi.mentions.party"

	// MentionsMax is the maximum number of mentions a message or check carries.
	MentionsMax = 100

	// MentionLabelMax is the maximum character length of a mention label.
	MentionLabelMax = 4096
)

// Location is where a conversation or scope works: a machine ID and folder path.
type Location struct {
	Machine string
	Folder  string
}

// ScopeLocationKind distinguishes the three states of MentionScope.Location in TypeScript:
// omitted (default workspace settings), explicit null (this device's home), or an explicit Location.
type ScopeLocationKind uint8

const (
	ScopeLocationDefault ScopeLocationKind = iota
	ScopeLocationHome
	ScopeLocationPlace
)

// ScopeLocation models TypeScript's `Location | null | undefined`.
type ScopeLocation struct {
	Kind  ScopeLocationKind
	Place Location
}

// ScopeLocationOmitted returns an omitted location (undefined in TS).
func ScopeLocationOmitted() ScopeLocation {
	return ScopeLocation{Kind: ScopeLocationDefault}
}

// ScopeLocationNull returns an explicit home/null location (null in TS).
func ScopeLocationNull() ScopeLocation {
	return ScopeLocation{Kind: ScopeLocationHome}
}

// ScopeLocationAt returns a concrete machine/folder location.
func ScopeLocationAt(loc Location) ScopeLocation {
	return ScopeLocation{Kind: ScopeLocationPlace, Place: loc}
}

// MentionScope is a place a completion source looks in: a workspace and an optional location.
type MentionScope struct {
	Workspace string
	Location  ScopeLocation
}

// MentionWhere describes where a composer writes or a chip opens.
type MentionWhere struct {
	Workspace    string
	Session      string
	Conversation string
}

// MentionAvailability reports whether an agent may read a mention ("readable" or "unavailable").
type MentionAvailability string

const (
	MentionReadable    MentionAvailability = "readable"
	MentionUnavailable MentionAvailability = "unavailable"
)

// MentionPart is a mention carried by a sent message.
type MentionPart struct {
	Kind    string // "mention"
	Type    string
	Subject any
	Label   string
}

// WhenBusy specifies how a sent message reaches a working agent.
type WhenBusy string

const (
	WhenBusySteer    WhenBusy = "steer"
	WhenBusyFollowUp WhenBusy = "followUp"
)

// SendPart is one element of a sent message: either plain text or a MentionPart.
type SendPart struct {
	IsMention bool
	Text      string
	Mention   MentionPart
}

// ThinkingLevel represents Durable's model thinking effort levels.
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

// ThinkingLevels lists the thinking levels in upstream order.
var ThinkingLevels = []ThinkingLevel{
	ThinkingOff,
	ThinkingMinimal,
	ThinkingLow,
	ThinkingMedium,
	ThinkingHigh,
	ThinkingXHigh,
	ThinkingMax,
}

// ModelChoice identifies a provider, model, and thinking level.
type ModelChoice struct {
	Provider string
	Model    string
	Thinking ThinkingLevel
}

// ComposerChipKind names the four kinds of chips in a composer message.
type ComposerChipKind string

const (
	ChipMention ComposerChipKind = "mention"
	ChipPaste   ComposerChipKind = "paste"
	ChipQuote   ComposerChipKind = "quote"
	ChipUpload  ComposerChipKind = "upload"
)

// ComposerChip models MessageChip / UploadChip from chips.tsx and MentionChip from mentions/contract.web.ts.
type ComposerChip struct {
	Kind    ComposerChipKind
	ID      string
	Label   string
	Type    string // set for mention chips
	Subject any    // set for mention chips
	Text    string // set for paste and quote chips
}

// ComposerMessageSegment is one element of a composer value: either text or a chip.
type ComposerMessageSegment struct {
	IsChip bool
	Text   string
	Chip   ComposerChip
}

// TextSegment returns a plain text segment.
func TextSegment(text string) ComposerMessageSegment {
	return ComposerMessageSegment{Text: text}
}

// ChipSegment returns a chip segment.
func ChipSegment(chip ComposerChip) ComposerMessageSegment {
	return ComposerMessageSegment{IsChip: true, Chip: chip}
}

// ComposerMessage is an ordered list of text and chip segments (upstream Message / ComposerValue<MessageChip>).
type ComposerMessage []ComposerMessageSegment

// ComposerDraft is the snapshot held by a ComposerDraftStore.
type ComposerDraft struct {
	Value   ComposerMessage
	Unsaved bool
	Failure string
}

// ComposerDraftStore is the minimal draft store interface needed by pure composer logic (chip_scopes, uploads).
type ComposerDraftStore interface {
	Read() ComposerDraft
	Subscribe(changed func()) func()
	Edit(value ComposerMessage)
}

// ComposerSegment is one segment inserted by a composer button: text or a mention chip (contract.web.ts ComposerSegment).
type ComposerSegment struct {
	IsMention bool
	Text      string
	Chip      ComposerChip
}

// QuoteKind identifies the two kinds of quotes passed to ComposerHandle.quote.
type QuoteKind string

const (
	QuoteText   QuoteKind = "text"
	QuoteAnswer QuoteKind = "answer"
)

// Quote is what a placing view quotes into the composer (contract.web.ts Quote).
type Quote struct {
	Kind     QuoteKind
	Key      string
	Markdown string
}

// MessageSenderKind identifies who sent a non-reader message.
type MessageSenderKind string

const (
	SenderPerson   MessageSenderKind = "person"
	SenderSubagent MessageSenderKind = "subagent"
	SenderAgent    MessageSenderKind = "agent"
)

// SubagentOutcome describes how a subagent's reported run ended.
type SubagentOutcome string

const (
	SubagentOutcomeNone     SubagentOutcome = ""
	SubagentOutcomeAnswered SubagentOutcome = "answered"
	SubagentOutcomeFailed   SubagentOutcome = "failed"
	SubagentOutcomeStopped  SubagentOutcome = "stopped"
)

// MessageSender models contract.web.ts MessageSender.
type MessageSender struct {
	Kind         MessageSenderKind
	Name         string
	HasName      bool
	Conversation string
	Outcome      SubagentOutcome
	Title        string
	HasTitle     bool
}

// TranscriptProps holds the non-UI contract properties for a Transcript view.
type TranscriptProps struct {
	Session      string
	Conversation string
	HasConv      bool
	OnShown      func(answeredAt int64)
	OnQuote      func(quote Quote)
	OnPickModel  func()
}

// SessionComposerProps holds the non-UI contract properties for a SessionComposer.
type SessionComposerProps struct {
	Session      string
	Conversation string
}

// ComposerNotice is an event notice displayed above the composer field.
type ComposerNotice struct {
	Text    string
	OnClose func()
}

// ComposerStateBanner is a persistent state warning displayed above the composer field.
type ComposerStateBanner struct {
	Text string
	Live bool
}

// ComposerSending holds an externally started send on a draft.
type ComposerSending struct {
	Parts []SendPart
}

// ComposerProps holds the non-UI configuration fields for a Composer.
type ComposerProps struct {
	Draft       string
	Where       MentionWhere
	Location    ScopeLocation
	Slots       []string
	Placeholder string
	Notice      *ComposerNotice
	State       *ComposerStateBanner
	Sending     *ComposerSending
}

// ComposerHandle represents the imperative actions on a placed Composer.
type ComposerHandle struct {
	Quote  func(quote Quote)
	Attach func(files []AttachFile)
}

// SessionComposerHandle extends ComposerHandle with model picker activation.
type SessionComposerHandle struct {
	ComposerHandle
	PickModel func()
}

// SideOpenOptions configures focus behavior when opening a side view (default Focus: true).
type SideOpenOptions struct {
	Focus *bool
}

// FocusOrDefault returns true unless Focus is explicitly false.
func (o SideOpenOptions) FocusOrDefault() bool {
	if o.Focus == nil {
		return true
	}
	return *o.Focus
}

// SessionSide opens side entries or things in a session area.
type SessionSide interface {
	OpenPart(part string, value any, options SideOpenOptions)
	OpenThing(thing string, options SideOpenOptions)
}

// AttachResultKind names the outcome of an attachment upload.
type AttachResultKind string

const (
	AttachLanded AttachResultKind = "landed"
	AttachFailed AttachResultKind = "failed"
)

// AttachResult is the outcome returned by Attach.Upload.
type AttachResult struct {
	Kind    AttachResultKind
	Mention MentionPart
	Why     string
}

// AttachFile is the minimal non-browser representation of a File for uploads.
type AttachFile struct {
	Name string
	Size int64
	Data []byte
	Path string
}

// TextItem is a plain-text completion suggestion (contract.web.ts TextItem).
type TextItem struct {
	Key    string
	Label  string
	Hint   string
	Score  float64
	Insert string
}

// TextFound is a completion report from a plain-text source.
type TextFound struct {
	Query string
	Items []TextItem
	Done  bool
}

// EntryRendererEntry maps an entry kind to a renderer registration (contract.web.ts EntryRendererEntry).
type EntryRendererEntry struct {
	Kind string
	Name string
}

// PluginContribution pairs a plugin name with a contributed value for deterministic collection.
type PluginContribution[T any] struct {
	Plugin string
	Value  T
}

// RegistryDuplicate records a rejected duplicate registration key and the plugins involved.
type RegistryDuplicate struct {
	Key         string
	Winner      string
	DuplicateBy string
	Reason      string
}

// CollectFirstByKey orders contributions by plugin name and keeps the first item per key,
// reporting duplicates (matching contract.web.ts's "first by plugin name wins; a second is reported" rule).
func CollectFirstByKey[T any](items []PluginContribution[T], keyOf func(T) string) ([]PluginContribution[T], []RegistryDuplicate) {
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b PluginContribution[T]) int {
		if a.Plugin < b.Plugin {
			return -1
		}
		if a.Plugin > b.Plugin {
			return 1
		}
		return 0
	})
	seen := make(map[string]string, len(sorted))
	kept := make([]PluginContribution[T], 0, len(sorted))
	var dups []RegistryDuplicate
	for _, item := range sorted {
		key := keyOf(item.Value)
		if winner, exists := seen[key]; exists {
			dups = append(dups, RegistryDuplicate{
				Key:         key,
				Winner:      winner,
				DuplicateBy: item.Plugin,
				Reason:      "duplicate key",
			})
			continue
		}
		seen[key] = item.Plugin
		kept = append(kept, item)
	}
	return kept, dups
}
