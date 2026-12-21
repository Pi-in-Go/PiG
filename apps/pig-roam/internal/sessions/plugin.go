// Package sessions ports upstream apps/p4/plugins/sessions (server and worker
// sides): the p4.sessions.agent and p4.sessions.defaults ThingKinds, the
// p4.sessions.session WorkspaceKind with SessionSummary and ReadAt mark, the
// p4.sessions.agents / settings / conversations / defaults Chord tables,
// AgentStore, DefaultsStore, FactsPublisher, SessionOf, SessionAccess,
// OwnAgent, AgentThings, SessionStart, AgentConversation, FollowedConversation,
// image-as-reference view mapping + header-only image dimension decoding,
// ThingReferences (p4.sessions.choices), start-pass + sweepGone, and the
// worker-side Subagents registry, holding, settings follower, and reporter.
package sessions

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// PluginName is the sessions plugin's name prefix (`p4.sessions`), matching
// upstream apps/p4/plugins/sessions/plugin.ts:7.
const PluginName = "p4.sessions"

// PluginID builds a `p4.sessions.<short>` identifier, matching upstream
// `sessionsPlugin.id(short)` (apps/p4/plugins/sessions/plugin.ts:7).
func PluginID(short string) string {
	return PluginName + "." + short
}

// Branded ID aliases matching upstream apps/p4/plugins/sessions/contract.ts and apps/p4/plugins/harness/contract.ts.
type (
	AgentThingID      = string
	SessionDefaultsID = string
	ConversationKey   string
	MachineID         = base.ThingId
	ProviderID        = base.ThingId
	ModelID           string
	ThinkingLevel     string
	SessionID         = base.SessionId
	ThingID           = base.ThingId
	WorkspaceID       = base.WorkspaceId
	EpochMs           = base.EpochMs
	FolderPath        = base.FolderPath
	ViewID            = base.ViewId
)

// MainConversation is the main conversation's key (upstream MAIN_CONVERSATION = "1").
const MainConversation ConversationKey = "1"

// NoTime is the zero epoch ms sentinel (upstream NO_TIME = 0).
const NoTime EpochMs = base.NoTime

// NoAgentThing is the empty agent thing ID sentinel (upstream NO_AGENT_THING = "").
const NoAgentThing AgentThingID = ""

var conversationKeyRegex = regexp.MustCompile(`^[1-9][0-9]*$`)

// ConversationIDOf converts a decimal ConversationKey to Durable's ConversationId.
func ConversationIDOf(key ConversationKey) (durable.ConversationId, error) {
	if len(key) < 1 || len(key) > 20 || !conversationKeyRegex.MatchString(string(key)) {
		return 0, fmt.Errorf("sessions: invalid conversation key %q", key)
	}
	n, err := strconv.ParseInt(string(key), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("sessions: invalid conversation key %q", key)
	}
	return durable.ConversationId(n), nil
}

// ModelChoice is a model provider + model ID + thinking level (upstream ModelChoice).
type ModelChoice struct {
	Provider ProviderID    `json:"provider"`
	Model    ModelID       `json:"model"`
	Thinking ThinkingLevel `json:"thinking"`
}

// Location is a machine ID + POSIX folder path (upstream Location).
type Location struct {
	Machine MachineID  `json:"machine"`
	Folder  FolderPath `json:"folder"`
}

// InputAuthor identifies who submitted an input (upstream apps/p4/plugins/harness/contract.ts).
type InputAuthor struct {
	Kind   string        `json:"kind"` // "person" | "agent" | "plugin"
	Person base.PersonId `json:"person,omitempty"`
	Name   string        `json:"name,omitempty"`
}

// SubmitInput is the payload for OpenHarness.Submit.
type SubmitInput struct {
	Text      string
	RequestId string
	Author    InputAuthor
}

// RefStateKind mirrors Chord reference states on a worker.
type RefStateKind string

const (
	RefStateLoading RefStateKind = "loading"
	RefStateLive    RefStateKind = "live"
	RefStateFailed  RefStateKind = "failed"
	RefStateEnded   RefStateKind = "ended"
)

// RefState is the current state of a held reference.
type RefState struct {
	Kind RefStateKind
}

// WatchHandle is a lightweight stoppable watch subscription.
type WatchHandle interface {
	Stop()
}

// NativeWatchable is a live value that can be read and watched.
type NativeWatchable[T any] interface {
	Value() T
	Watch(ctx context.Context, onChange func(T)) (WatchHandle, error)
}

// ThingRef is the agent's live reference to a held thing.
type ThingRef interface {
	State() NativeWatchable[RefState]
	Granted() map[string]bool
	Name() string
	Release()
}

// HeldThing is one thing the agent holds (upstream apps/p4/plugins/things/contract.worker.ts:54).
type HeldThing struct {
	Thing      base.ThingId
	Workspace  base.WorkspaceId
	Depth      int
	Kind       base.KindName
	Implements base.KindName
	Ref        ThingRef
	Granted    map[string]bool
}

// Holding is one value of HeldThings: workspace and held things by slot.
type Holding struct {
	Workspace base.WorkspaceId
	Things    map[string][]HeldThing
}

// CompactionPolicy holds Durable's compaction policy fields (upstream contract.ts:62).
type CompactionPolicy struct {
	Enabled          *bool `json:"enabled,omitempty"`
	ReserveTokens    *int  `json:"reserveTokens,omitempty"`
	KeepRecentTokens *int  `json:"keepRecentTokens,omitempty"`
	BackgroundTokens *int  `json:"backgroundTokens,omitempty"`
}

// CompactionSettings holds a conversation's compaction policy + per-model overrides (upstream contract.ts:73).
type CompactionSettings struct {
	CompactionPolicy
	ModelOverrides map[string]CompactionPolicy `json:"modelOverrides,omitempty"`
}

// WorkerConversationSetting is one conversation's own choices in SessionSettings.
type WorkerConversationSetting struct {
	HasModel      bool
	Model         *ModelChoice
	HasCompaction bool
	Compaction    *CompactionSettings
	HasLocation   bool
	Location      *Location
	Archived      bool
}

// WorkerSessionSettings is the desired session & per-conversation settings published to SessionSettings.
type WorkerSessionSettings struct {
	Ended         bool
	Model         *ModelChoice
	Location      *Location
	Conversations map[ConversationKey]WorkerConversationSetting
}

// Deadline is the earliest sleep deadline.
type Deadline struct {
	WakeAt *base.EpochMs
}

// OpenHarness is the session's open harness contributed to `p4.harness.session`.
type OpenHarness interface {
	Durable() durableharness.Harness
	Closing() bool
	Deadline() NativeWatchable[Deadline]
	Location(ctx context.Context, conversation ConversationKey) (*Location, error)
	Submit(ctx context.Context, conversation *ConversationKey, input SubmitInput) (durable.SubmissionId, error)
}

// SessionHarnessRegistry is the worker registry `p4.harness.session` v1.
var SessionHarnessRegistry = mustSessionHarnessRegistry()

func mustSessionHarnessRegistry() registries.Registry[OpenHarness, OpenHarness] {
	r, err := registries.DefineRegistry[OpenHarness, OpenHarness](
		"p4.harness.session",
		registries.DefineRegistryOptions{Version: 1},
	)
	if err != nil {
		panic(fmt.Sprintf("sessions: define SessionHarnessRegistry: %v", err))
	}
	return r
}

// Messages holds the sessions plugin's message keys (upstream apps/p4/plugins/sessions/messages.ts).
var Messages = map[string]string{
	"plugin":            "Sessions",
	"agentTitle":        "Agent",
	"defaultsTitle":     "Session defaults",
	"sessionTitle":      "Session",
	"fixedLine":         "Part of this session: it can't be removed, moved or linked elsewhere.",
	"tickRead":          "Read",
	"tickSend":          "Send",
	"tickStop":          "Stop",
	"tickConfigure":     "Configure",
	"tickUse":           "Use",
	"tickEdit":          "Edit",
	"noConversation":    "This conversation is not one of this session's.",
	"modelNotOffered":   "This model is not offered to this session.",
	"notFullPath":       "The folder must be a full path.",
	"workEnded":         "This session's work ended: it was archived or removed.",
	"next":              "Next",
	"save":              "Save",
	"model":             "Model",
	"noModel":           "No model",
	"location":          "Where new sessions work",
	"ownFolder":         "A folder of its own on this device",
	"folder":            "Folder",
	"folderPlaceholder": "/home/you/project",
	"fullPath":          "A full path, such as /work or C:\\work.",
	"shared":            "People from above see new sessions",
	"markFailed":        "Failed",
	"markUnread":        "Unread",
	"markWorking":       "Working",
	"choiceLocation":    "Location",
	"choiceModel":       "Model",
	"choiceDefaults":    "Session defaults",
	"mayNotConfigure":   "You may not configure this session's agents.",
}

// Msg constructs a contracts.MessageData under the p4.sessions namespace.
func Msg(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}
