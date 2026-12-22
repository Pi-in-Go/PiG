package harness

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// Messages for p4.harness (apps/p4/plugins/harness/messages.ts:7).
const (
	MsgWorkEndedKey  = "p4.harness.workEnded"
	MsgWorkEndedText = "This session's work ended: it was archived or removed."
)

// WorkEndedMessage returns the Chord MessageData for workEnded.
func WorkEndedMessage() *contracts.MessageData {
	return &contracts.MessageData{
		Namespace: string(PluginNamespace.Name),
		Key:       "workEnded",
		Params:    []any{},
	}
}

// RunSettings is Durable's HarnessSettings minus extensions selection (apps/p4/plugins/harness/contract.worker.ts:34).
// Each non-nil/non-empty top-level field is owned by the first plugin that sets it.
type RunSettings struct {
	Stream              *durable.ConversationStreamOptions
	Retry               *durableharness.RetryPolicyPatch
	Compaction          *durableharness.CompactionPolicyPatch
	Progress            *durableharness.ProgressPolicyPatch
	ToolExecution       durable.ToolExecutionMode
	SteeringMode        durable.QueueMode
	FollowUpMode        durable.QueueMode
	ContextRetentionMs  *float64
	DocumentRetentionMs *float64
	AfterFailedRun      durable.AfterFailedRun
	RestartLimit        *float64
}

// ToDurable converts RunSettings into a *durableharness.HarnessSettings.
func (r RunSettings) ToDurable() *durableharness.HarnessSettings {
	return &durableharness.HarnessSettings{
		Stream:              r.Stream,
		Retry:               r.Retry,
		Compaction:          r.Compaction,
		Progress:            r.Progress,
		ToolExecution:       r.ToolExecution,
		SteeringMode:        r.SteeringMode,
		FollowUpMode:        r.FollowUpMode,
		ContextRetentionMs:  r.ContextRetentionMs,
		DocumentRetentionMs: r.DocumentRetentionMs,
		AfterFailedRun:      r.AfterFailedRun,
		RestartLimit:        r.RestartLimit,
	}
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

// WatchHandle is a lightweight stoppable watch subscription for native watchables.
type WatchHandle interface {
	Stop()
}

// NativeWatchable is a live value that can be read and watched.
type NativeWatchable[T any] interface {
	Value() T
	Watch(ctx context.Context, onChange func(T)) (WatchHandle, error)
}

// ThingRef is the agent's live reference to a held thing (apps/p4/plugins/things/contract.worker.ts:60).
type ThingRef interface {
	State() NativeWatchable[RefState]
	Granted() map[string]bool
	Name() string
	Release()
}

// HeldThing is one thing the agent holds (apps/p4/plugins/things/contract.worker.ts:54).
type HeldThing struct {
	Thing      base.ThingId
	Workspace  base.WorkspaceId
	Depth      int
	Kind       base.KindName
	Implements base.KindName
	Ref        ThingRef
	Granted    map[string]bool
}

// Holding is one value of HeldThings: workspace and held things by slot (apps/p4/plugins/harness/contract.worker.ts:44).
type Holding struct {
	Workspace base.WorkspaceId
	Things    map[string][]HeldThing
}

// ConversationSetting is one conversation's own choices in SessionSettings (apps/p4/plugins/harness/contract.worker.ts:78).
type ConversationSetting struct {
	HasModel      bool
	Model         *ModelChoice
	HasCompaction bool
	Compaction    *durable.CompactionSettings
	HasLocation   bool
	Location      *Location
	Archived      bool
}

// SessionSettings is the desired session & per-conversation settings (apps/p4/plugins/harness/contract.worker.ts:74).
type SessionSettings struct {
	Ended         bool
	Model         *ModelChoice
	Location      *Location
	Conversations map[ConversationKey]ConversationSetting
}

// Deadline is the earliest sleep deadline (apps/p4/plugins/harness/contract.worker.ts:99).
type Deadline struct {
	WakeAt *base.EpochMs
}

// SubmitInput is the payload for OpenHarness.Submit (apps/p4/plugins/harness/contract.worker.ts:121).
type SubmitInput struct {
	Text      string
	RequestId string
	Author    InputAuthor
}

// OpenHarness is the session's open harness contributed to SessionHarness (apps/p4/plugins/harness/contract.worker.ts:102).
type OpenHarness interface {
	Durable() durableharness.Harness
	Closing() bool
	Deadline() NativeWatchable[Deadline]
	Location(ctx context.Context, conversation ConversationKey) (*Location, error)
	Submit(ctx context.Context, conversation *ConversationKey, input SubmitInput) (durable.SubmissionId, error)
}

// HarnessTool is a tool registration contributed by a harness part or plugin extension
// (apps/p4/plugins/things/contract.worker.ts:118).
type HarnessTool struct {
	*durable.ToolRegistration
	// Direct offers the tool directly to the model (not deferred behind codemode).
	Direct bool
	// Scope restricts the tool; "main" refuses calls in subagent (task-owned) conversations.
	Scope string
}

// HarnessSession is passed to each kind/interface harness part (apps/p4/plugins/things/contract.worker.ts:102).
type HarnessSession interface {
	Session() base.SessionId
	Workspace() base.WorkspaceId
	Things(kind base.KindName) []HeldThing
	Hold(ctx context.Context, contract *contracts.Contract, params *delta.JsonObject) (*host.Reference, error)
	Location(ctx context.Context, conversation durable.ConversationId) (*Location, error)
}

// SubmissionView is a submission handle without Wait (apps/p4/plugins/things/contract.worker.ts:139).
type SubmissionView interface {
	Id() durable.SubmissionId
	Status(ctx context.Context) (durable.SubmissionRecord, error)
	Abort(ctx context.Context) (durable.SubmissionAbortResult, error)
}

// HarnessEffects is the restricted Durable surface passed to a part's one-time effect
// (apps/p4/plugins/things/contract.worker.ts:138).
type HarnessEffects interface {
	Commit(ctx context.Context, change func(tx durable.Tx) (any, error), options ...durable.CommitOptions) (any, error)
	SnapshotErased(ctx context.Context, token durable.AnyDocToken, args ...any) (durable.JsonObject, error)
	Inspect(ctx context.Context) (durableharness.HarnessInspection, error)
	Submission(ctx context.Context, id durable.SubmissionId) (SubmissionView, error)
	Agent(ctx context.Context, id durable.ConversationId) (durable.Agent, error)
}

// HarnessPart is what a kind or interface part gives the agent (apps/p4/plugins/things/contract.worker.ts:146).
type HarnessPart struct {
	Namespace *durable.ToolNamespace
	Tools     []HarnessTool
	Prompt    []*durable.PromptSection
	Hooks     []durable.HookRegistration
	Tasks     []durable.AnyTask
	Effect    func(ctx context.Context, effects HarnessEffects) error
	Again     func(refresh func()) (stop func())
	Env       func(ctx context.Context, location Location) (env.ExecutionEnv, error)
	Providers []*ai.ModelsProvider
	Ready     func(ctx context.Context) error
}

// KindPart is a kind or interface harness part callback (apps/p4/plugins/things/thing-harness.ts:28).
type KindPart func(things []HeldThing, session HarnessSession) HarnessPart

// ThingHarness is one entry in ThingHarnessParts (apps/p4/plugins/things/thing-harness.ts:21).
type ThingHarness struct {
	Kind base.KindName
	Info things.KindInfo
	Part KindPart
}

// InterfaceHarness is one entry in InterfaceHarnessParts (apps/p4/plugins/things/thing-harness.ts:40).
type InterfaceHarness struct {
	Interface things.InterfaceIdentity
	Part      KindPart
}

// InterfaceSlot returns "<interface>@<plugin>" (apps/p4/plugins/things/thing-harness.ts:57).
func InterfaceSlot(interfaceName, plugin string) string {
	return interfaceName + "@" + plugin
}

// HarnessPluginExtension wraps a Durable extension with optional HarnessTools so direct/scope rules apply.
type HarnessPluginExtension struct {
	Extension *durable.Extension
	Tools     []HarnessTool
}

// HeldThingsState represents the three-state Holding value:
//   - Ready=false, Withdrawn=false: undefined (holding not ready yet)
//   - Withdrawn=true: null (no plugin contributes one)
//   - Ready=true: Value is the *Holding
type HeldThingsState struct {
	Ready     bool
	Withdrawn bool
	Value     *Holding
}

// SessionSettingsState represents the three-state SessionSettings value:
//   - Ready=false, Withdrawn=false: undefined (not ready yet)
//   - Withdrawn=true: null (no plugin contributes one)
//   - Ready=true: Value is the *SessionSettings
type SessionSettingsState struct {
	Ready     bool
	Withdrawn bool
	Value     *SessionSettings
}

// The 5 harness worker registries + 2 things harness-parts worker registries (exact upstream names and v1).
var (
	// HarnessPluginsRegistry is p4.harness.plugins v1 (apps/p4/plugins/harness/contract.worker.ts:28).
	HarnessPluginsRegistry = mustRegistry[[]HarnessPluginExtension, map[string]registries.TableItem[HarnessPluginExtension]]("p4.harness.plugins", 1)

	// HarnessSettingsRegistry is p4.harness.settings v1 (apps/p4/plugins/harness/contract.worker.ts:41).
	HarnessSettingsRegistry = mustRegistry[RunSettings, RunSettings]("p4.harness.settings", 1)

	// HeldThingsRegistry is p4.harness.held v1 (apps/p4/plugins/harness/contract.worker.ts:57).
	HeldThingsRegistry = mustRegistry[*Holding, HeldThingsState]("p4.harness.held", 1)

	// SessionSettingsRegistry is p4.harness.session-settings v1 (apps/p4/plugins/harness/contract.worker.ts:93).
	SessionSettingsRegistry = mustRegistry[*SessionSettings, SessionSettingsState]("p4.harness.session-settings", 1)

	// SessionHarnessRegistry is p4.harness.session v1 (apps/p4/plugins/harness/contract.worker.ts:127).
	SessionHarnessRegistry = mustRegistry[OpenHarness, OpenHarness]("p4.harness.session", 1)

	// ThingHarnessPartsRegistry is p4.things.harness-parts v1 (apps/p4/plugins/things/thing-harness.ts:31).
	ThingHarnessPartsRegistry = mustRegistry[[]ThingHarness, map[string]registries.TableItem[ThingHarness]]("p4.things.harness-parts", 1)

	// InterfaceHarnessPartsRegistry is p4.things.interface-harness-parts v1 (apps/p4/plugins/things/thing-harness.ts:46).
	InterfaceHarnessPartsRegistry = mustRegistry[[]InterfaceHarness, map[string][]registries.TableItem[InterfaceHarness]]("p4.things.interface-harness-parts", 1)
)

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("p4 harness: define registry %q: %v", name, err))
	}
	return r
}

// PluginsByName composes HarnessPlugins (apps/p4/plugins/harness/compose.ts:12).
// Duplicate extension names (across plugins or within one contribution) are reported and the first keeps it.
func PluginsByName(
	table registries.RegistryTable[[]HarnessPluginExtension],
	ctx registries.ComposeContext,
) (map[string]registries.TableItem[HarnessPluginExtension], error) {
	byName := make(map[string]registries.TableItem[HarnessPluginExtension])
	for _, entry := range table {
		for _, ext := range entry.Value {
			if ext.Extension == nil {
				continue
			}
			name := ext.Extension.Name
			if taken, exists := byName[name]; exists {
				ctx.Report(registries.RegistryConflict{
					Message: fmt.Sprintf("the extension %q is contributed twice", name),
					Plugins: []string{taken.Plugin, entry.Plugin},
				})
				continue
			}
			byName[name] = registries.TableItem[HarnessPluginExtension]{Value: ext, Plugin: entry.Plugin}
		}
	}
	return byName, nil
}

// ComposeRunSettings composes HarnessSettings with first-owner-per-top-level-field (apps/p4/plugins/harness/compose.ts:37).
func ComposeRunSettings(
	table registries.RegistryTable[RunSettings],
	ctx registries.ComposeContext,
) (RunSettings, error) {
	var out RunSettings
	owners := map[string]string{}
	claim := func(field, plugin string) bool {
		if owner, exists := owners[field]; exists {
			ctx.Report(registries.RegistryConflict{
				Message: fmt.Sprintf("the run setting %q is set twice", field),
				Plugins: []string{owner, plugin},
			})
			return false
		}
		owners[field] = plugin
		return true
	}
	for _, entry := range table {
		v := entry.Value
		if v.Stream != nil && claim("stream", entry.Plugin) {
			out.Stream = v.Stream
		}
		if v.Retry != nil && claim("retry", entry.Plugin) {
			out.Retry = v.Retry
		}
		if v.Compaction != nil && claim("compaction", entry.Plugin) {
			out.Compaction = v.Compaction
		}
		if v.Progress != nil && claim("progress", entry.Plugin) {
			out.Progress = v.Progress
		}
		if v.ToolExecution != "" && claim("toolExecution", entry.Plugin) {
			out.ToolExecution = v.ToolExecution
		}
		if v.SteeringMode != "" && claim("steeringMode", entry.Plugin) {
			out.SteeringMode = v.SteeringMode
		}
		if v.FollowUpMode != "" && claim("followUpMode", entry.Plugin) {
			out.FollowUpMode = v.FollowUpMode
		}
		if v.ContextRetentionMs != nil && claim("contextRetentionMs", entry.Plugin) {
			out.ContextRetentionMs = v.ContextRetentionMs
		}
		if v.DocumentRetentionMs != nil && claim("documentRetentionMs", entry.Plugin) {
			out.DocumentRetentionMs = v.DocumentRetentionMs
		}
		if v.AfterFailedRun != "" && claim("afterFailedRun", entry.Plugin) {
			out.AfterFailedRun = v.AfterFailedRun
		}
		if v.RestartLimit != nil && claim("restartLimit", entry.Plugin) {
			out.RestartLimit = v.RestartLimit
		}
	}
	return out, nil
}

// ComposeHeldThings composes HeldThings via onlyContribution (apps/p4/plugins/harness/compose.ts:60).
func ComposeHeldThings(
	table registries.RegistryTable[*Holding],
	ctx registries.ComposeContext,
) (HeldThingsState, error) {
	if len(table) == 0 {
		return HeldThingsState{Withdrawn: true}, nil
	}
	if len(table) > 1 {
		plugins := make([]string, len(table))
		for i, entry := range table {
			plugins[i] = entry.Plugin
		}
		ctx.Report(registries.RegistryConflict{
			Message: "only one plugin gives this",
			Plugins: plugins,
		})
	}
	first := table[0].Value
	if first == nil {
		return HeldThingsState{Ready: false, Withdrawn: false}, nil
	}
	return HeldThingsState{Ready: true, Value: first}, nil
}

// ComposeSessionSettings composes SessionSettings via onlyContribution (apps/p4/plugins/harness/compose.ts:60).
func ComposeSessionSettings(
	table registries.RegistryTable[*SessionSettings],
	ctx registries.ComposeContext,
) (SessionSettingsState, error) {
	if len(table) == 0 {
		return SessionSettingsState{Withdrawn: true}, nil
	}
	if len(table) > 1 {
		plugins := make([]string, len(table))
		for i, entry := range table {
			plugins[i] = entry.Plugin
		}
		ctx.Report(registries.RegistryConflict{
			Message: "only one plugin gives this",
			Plugins: plugins,
		})
	}
	first := table[0].Value
	if first == nil {
		return SessionSettingsState{Ready: false, Withdrawn: false}, nil
	}
	return SessionSettingsState{Ready: true, Value: first}, nil
}

// ComposeThingHarnessParts composes p4.things.harness-parts (first by plugin name wins a kind).
func ComposeThingHarnessParts(
	table registries.RegistryTable[[]ThingHarness],
	ctx registries.ComposeContext,
) (map[string]registries.TableItem[ThingHarness], error) {
	byKind := make(map[string]registries.TableItem[ThingHarness])
	for _, entry := range table {
		for _, th := range entry.Value {
			key := string(th.Kind)
			if taken, exists := byKind[key]; exists {
				ctx.Report(registries.RegistryConflict{
					Message: fmt.Sprintf("the thing harness %q is contributed twice", key),
					Plugins: []string{taken.Plugin, entry.Plugin},
				})
				continue
			}
			byKind[key] = registries.TableItem[ThingHarness]{Value: th, Plugin: entry.Plugin}
		}
	}
	return byKind, nil
}

// ComposeInterfaceHarnessParts composes p4.things.interface-harness-parts (one per plugin & interface, all applied).
func ComposeInterfaceHarnessParts(
	table registries.RegistryTable[[]InterfaceHarness],
	ctx registries.ComposeContext,
) (map[string][]registries.TableItem[InterfaceHarness], error) {
	byIface := make(map[string][]registries.TableItem[InterfaceHarness])
	for _, entry := range table {
		seenInPlugin := map[string]bool{}
		for _, ih := range entry.Value {
			name := ih.Interface.Name
			if seenInPlugin[name] {
				ctx.Report(registries.RegistryConflict{
					Message: fmt.Sprintf("the interface harness %q is contributed twice by %s", name, entry.Plugin),
					Plugins: []string{entry.Plugin, entry.Plugin},
				})
				continue
			}
			seenInPlugin[name] = true
			byIface[name] = append(byIface[name], registries.TableItem[InterfaceHarness]{Value: ih, Plugin: entry.Plugin})
		}
	}
	return byIface, nil
}

// CloneHeldThingsMap creates a shallow copy of a Holding.Things map.
func CloneHeldThingsMap(in map[string][]HeldThing) map[string][]HeldThing {
	if in == nil {
		return map[string][]HeldThing{}
	}
	out := make(map[string][]HeldThing, len(in))
	for k, v := range in {
		out[k] = slices.Clone(v)
	}
	return out
}

// CloneGranted clones a granted-tick set.
func CloneGranted(g map[string]bool) map[string]bool {
	if g == nil {
		return map[string]bool{}
	}
	return maps.Clone(g)
}
