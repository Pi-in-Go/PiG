package subagents

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"weak"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// host.go defines the typed SubagentHost / Runner interfaces and shared runtime
// abstractions bridging pure subagent logic and PiG-core / sessions / harness
// host capabilities (NDJSON event streaming, AgentKind mutations, topLevel,
// placeOf, and stopConversation).

// ConversationSetting is one conversation's own choices in SessionSettings.
type ConversationSetting struct {
	Name        string               `json:"name,omitempty"`
	Archived    bool                 `json:"archived,omitempty"`
	HasModel    bool                 `json:"hasModel,omitempty"`
	Model       *harness.ModelChoice `json:"model,omitempty"`
	HasLocation bool                 `json:"hasLocation,omitempty"`
	Location    *harness.Location    `json:"location,omitempty"`
	HasTools    bool                 `json:"hasTools,omitempty"`
	Tools       []string             `json:"tools,omitempty"`
	Reply       map[string]any       `json:"reply,omitempty"`
}

// ConversationMap maps conversation keys to their ConversationSetting choices.
type ConversationMap = map[harness.ConversationKey]ConversationSetting

// SettingsState mirrors upstream SessionSettings (`undefined | null | KnownSettings`).
//   - Known == false && Ended == false: settings not loaded yet (`undefined`)
//   - Ended == true: worker has no session / settings withdrawn (`null`)
//   - Known == true: Main and Conversations are populated (`KnownSettings`)
type SettingsState struct {
	Known         bool
	Ended         bool
	Main          harness.ConversationKey
	Conversations ConversationMap
}

// AddAgentRequest is the input to AgentThing.AddAgent.
type AddAgentRequest struct {
	Conversation harness.ConversationKey `json:"conversation"`
	Name         string                  `json:"name"`
	ForkedAt     *durable.EntryId        `json:"forkedAt,omitempty"`
	Model        *harness.ModelChoice    `json:"model,omitempty"`
	HasModel     bool                    `json:"-"`
	Location     *harness.Location       `json:"location,omitempty"`
	HasLocation  bool                    `json:"-"`
	Tools        []string                `json:"tools,omitempty"`
	HasTools     bool                    `json:"-"`
	Reply        map[string]any          `json:"reply,omitempty"`
}

// AgentThing abstracts the session's agent thing A (`AgentKind`) as held by
// the worker and its tools.
type AgentThing interface {
	HasTick(tick string) bool
	AddAgent(ctx context.Context, req AddAgentRequest) error
	SetModel(ctx context.Context, conversation harness.ConversationKey, model *harness.ModelChoice) error
	MoveLocation(ctx context.Context, conversation harness.ConversationKey, location *harness.Location) error
	SetTools(ctx context.Context, conversation harness.ConversationKey, tools []string, hasTools bool) error
	ArchiveAgent(ctx context.Context, conversation harness.ConversationKey, archived bool) error
	Conversations(ctx context.Context) ([]ConversationRow, error)
	ArchivedConversations(ctx context.Context) ([]ConversationRow, error)
}

// SessionObjects holds the session's held things (`objects.agent`, `objects.here`).
type SessionObjects interface {
	Agent() AgentThing
	Here() any
}

// OpenHarness abstracts the worker's open harness (`OpenHarness` in upstream
// worker/harness).
type OpenHarness interface {
	Durable() durableharness.Harness
	Closing() bool
	Ready(ctx context.Context) error
	Location(ctx context.Context, conversation harness.ConversationKey) (*harness.Location, error)
	Objects() SessionObjects
}

// SubagentSources provides the reactive registries and watchables read by the
// subagents tool, carriers, and archive follower.
type SubagentSources struct {
	Settings harness.NativeWatchable[*SettingsState]
	Harness  harness.NativeWatchable[OpenHarness]
	Given    harness.NativeWatchable[SessionObjects]
}

// SubagentStreamEventKind identifies live PiG-core NDJSON subagent events.
type SubagentStreamEventKind string

const (
	EventSubagentStatus    SubagentStreamEventKind = "subagent_status"
	EventSubagentStarted   SubagentStreamEventKind = "subagent_started"
	EventSubagentCompleted SubagentStreamEventKind = "subagent_completed"
)

// SubagentStreamEvent carries a structured subagent lifecycle event for a
// live NDJSON streaming host.
type SubagentStreamEvent struct {
	Kind           SubagentStreamEventKind `json:"kind"`
	ID             string                  `json:"id,omitempty"`
	Agent          string                  `json:"agent,omitempty"`
	ChildSessionID string                  `json:"childSessionId,omitempty"`
	State          string                  `json:"state,omitempty"`
}

// Runner / SubagentHost abstracts the live PiG-core NDJSON subagent event
// hooks and unported sessions/harness runtime services.
type Runner interface {
	TopLevel(ctx context.Context, api durable.ToolExecutionApi) (bool, error)
	ResolvePlace(ctx context.Context, here any, input any, current *harness.Location) (*harness.Location, error)
	StopConversation(ctx context.Context, open OpenHarness, conversation harness.ConversationKey) error
	ReportError(ctx context.Context, message string, err error)
	EmitEvent(ctx context.Context, event SubagentStreamEvent)
}

// SubagentHost is an alias for Runner.
type SubagentHost = Runner

// DefaultTopLevel implements upstream `topLevel(api, context)` by checking
// whether the calling conversation has no owner task.
func DefaultTopLevel(ctx context.Context, api durable.ToolExecutionApi) (bool, error) {
	if api == nil {
		return false, fmt.Errorf("subagents: nil ToolExecutionApi")
	}
	res, err := api.Commit(ctx, func(tx durable.Tx) (any, error) {
		return tx.Conversation(api.ConversationId())
	})
	if err != nil {
		return false, err
	}
	rec, _ := res.(*durable.ConversationRecord)
	return rec != nil && rec.Owner == nil, nil
}

// DefaultStopConversation implements upstream `stopConversation` (`sessions/stop.ts`):
// increments `p4.sessions.stops` (`StopsDoc`) and then aborts the Durable conversation.
func DefaultStopConversation(ctx context.Context, open OpenHarness, conversation harness.ConversationKey) error {
	if open == nil || open.Durable() == nil {
		return fmt.Errorf("subagents: open harness unavailable")
	}
	id, err := harness.ConversationIDOf(conversation)
	if err != nil {
		return err
	}
	if _, err := durable.Commit(ctx, open.Durable(), func(tx durable.Tx) (struct{}, error) {
		draft, err := durable.TxDoc(tx, StopsDoc, id)
		if err != nil {
			return struct{}{}, err
		}
		var count float64
		if v, ok := draft.Get("count").(float64); ok {
			count = v
		}
		if err := draft.Set("count", count+1); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, nil
	}); err != nil {
		return err
	}
	conv, err := open.Durable().Conversation(ctx, id)
	if err != nil {
		return err
	}
	if conv == nil {
		return fmt.Errorf("subagents: conversation %s not found", conversation)
	}
	_, err = conv.Abort(ctx, nil)
	return err
}

// WaitUntil blocks until watchable w satisfies pred, or returns an error when
// ctx is cancelled.
func WaitUntil[T any](ctx context.Context, w harness.NativeWatchable[T], pred func(T) bool) (T, error) {
	if w == nil {
		var zero T
		return zero, fmt.Errorf("subagents: watchable is nil")
	}
	cur := w.Value()
	if pred(cur) {
		return cur, nil
	}
	ch := make(chan T, 1)
	handle, err := w.Watch(ctx, func(v T) {
		if pred(v) {
			select {
			case ch <- v:
			default:
			}
		}
	})
	if err != nil {
		var zero T
		return zero, err
	}
	defer handle.Stop()

	// Re-check after Watch in case value changed before Watch registered.
	cur = w.Value()
	if pred(cur) {
		return cur, nil
	}
	select {
	case v := <-ch:
		return v, nil
	case <-ctx.Done():
		var zero T
		return zero, context.Cause(ctx)
	}
}

// registryCache memoizes the name->ConversationKey index per ConversationMap
// instance using weak pointers, mirroring upstream's WeakMap (`registries` in tool.ts).
var (
	registryCacheMu sync.Mutex
	registryCache   = map[weak.Pointer[ConversationMap]]map[string]harness.ConversationKey{}
)

// RegistryOf builds (or returns the cached) name -> ConversationKey index for
// settings.Conversations. An unarchived subagent takes precedence over an
// archived one with the same name.
func RegistryOf(settings *SettingsState) map[string]harness.ConversationKey {
	if settings == nil || settings.Conversations == nil {
		return map[string]harness.ConversationKey{}
	}
	return registryForMap(&settings.Conversations)
}

func registryForMap(m *ConversationMap) map[string]harness.ConversationKey {
	wp := weak.Make(m)
	registryCacheMu.Lock()
	if cached, ok := registryCache[wp]; ok {
		registryCacheMu.Unlock()
		return cached
	}
	registryCacheMu.Unlock()

	byName := make(map[string]harness.ConversationKey)
	for key, own := range *m {
		if own.Name == "" {
			continue
		}
		if !own.Archived {
			byName[own.Name] = key
		} else if _, exists := byName[own.Name]; !exists {
			byName[own.Name] = key
		}
	}

	registryCacheMu.Lock()
	if cached, ok := registryCache[wp]; ok {
		registryCacheMu.Unlock()
		return cached
	}
	registryCache[wp] = byName
	registryCacheMu.Unlock()
	runtime.AddCleanup(m, func(key weak.Pointer[ConversationMap]) {
		registryCacheMu.Lock()
		delete(registryCache, key)
		registryCacheMu.Unlock()
	}, wp)
	return byName
}
