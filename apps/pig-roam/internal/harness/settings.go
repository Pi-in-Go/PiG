package harness

import (
	"context"
	"errors"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// errSuperseded aborts a Follow commit when settings or models changed mid-reconcile
// (apps/p4/plugins/harness/settings.ts:50).
var errSuperseded = errors.New("superseded: the settings or the models changed during the follow")

// SettingsSources provides live SessionSettings, composed Models, and open Durable Harness
// (apps/p4/plugins/harness/settings.ts:34).
type SettingsSources struct {
	Settings func() SessionSettingsState
	Models   func() durable.Models
	Durable  func() durableharness.Harness
}

type settingsPair struct {
	settings  *SessionSettings
	withdrawn bool
	models    durable.Models
}

// ConversationSettings reconciles SessionSettings into Durable AgentDoc via conversationCreated
// and atomic supersede-checked Follow commits, and resolves hierarchical conversation locations
// (apps/p4/plugins/harness/settings.ts:56).
type ConversationSettings struct {
	sources SettingsSources

	mu      sync.Mutex
	waiting map[durable.ConversationId]ModelChoice
	hasDone bool
	done    settingsPair
	round   *Completion
}

// NewConversationSettings constructs a ConversationSettings reconciler.
func NewConversationSettings(sources SettingsSources) *ConversationSettings {
	return &ConversationSettings{
		sources: sources,
		waiting: make(map[durable.ConversationId]ModelChoice),
		round:   NewCompletion(),
	}
}

// Created is Durable's ConversationCreated hook (apps/p4/plugins/harness/settings.ts:78).
// A new top-level conversation (no owner, no parent) receives the session's model if offered;
// otherwise non-root conversations remember the model in waiting until models offer it.
func (cs *ConversationSettings) Created(tx durable.Tx, record durable.ConversationRecord) error {
	if record.Owner != nil || record.Parent != nil {
		return nil
	}
	st := cs.sources.Settings()
	if !st.Ready || st.Value == nil || st.Value.Model == nil {
		return nil
	}
	model := *st.Value.Model
	models := cs.sources.Models()
	if cs.offered(model, models) {
		return durableharness.Configure(tx, record.Id, agentChangeOf(model))
	}
	if record.Id != durable.ROOT_CONVERSATION_ID {
		cs.mu.Lock()
		cs.waiting[record.Id] = model
		cs.mu.Unlock()
	}
	return nil
}

// Follow reconciles Durable's conversation agents to match current SessionSettings and Models
// in a single atomic commit with supersede detection (apps/p4/plugins/harness/settings.ts:98).
func (cs *ConversationSettings) Follow(ctx context.Context) error {
	st := cs.sources.Settings()
	if !st.Ready && !st.Withdrawn {
		return nil
	}
	from := settingsPair{
		settings:  st.Value,
		withdrawn: st.Withdrawn,
		models:    cs.sources.Models(),
	}

	cs.mu.Lock()
	waitingSnapshot := make([]struct {
		id     durable.ConversationId
		choice ModelChoice
	}, 0, len(cs.waiting))
	for id, choice := range cs.waiting {
		waitingSnapshot = append(waitingSnapshot, struct {
			id     durable.ConversationId
			choice ModelChoice
		}{id: id, choice: choice})
	}
	cs.mu.Unlock()

	var conversations map[ConversationKey]ConversationSetting
	if from.settings != nil {
		conversations = from.settings.Conversations
	}

	_, err := cs.sources.Durable().Commit(ctx, func(tx durable.Tx) (any, error) {
		type pendingChange struct {
			id     durable.ConversationId
			change durableharness.AgentChange
		}
		var changes []pendingChange

		for key, own := range conversations {
			id, parseErr := ConversationIDOf(key)
			if parseErr != nil {
				continue
			}
			ch, ok := cs.wanted(own, from.models)
			if !ok {
				continue
			}
			rec, convErr := tx.Conversation(id)
			if convErr != nil {
				return nil, convErr
			}
			if rec != nil {
				changes = append(changes, pendingChange{id: id, change: ch})
			}
		}

		if from.settings != nil && from.settings.Model != nil {
			rootModel := *from.settings.Model
			if _, hasOwn := ownModelChoice(conversations, durable.ROOT_CONVERSATION_ID); !hasOwn &&
				cs.offered(rootModel, from.models) {
				noModel, nmErr := withoutModel(tx, durable.ROOT_CONVERSATION_ID)
				if nmErr != nil {
					return nil, nmErr
				}
				if noModel {
					changes = append(changes, pendingChange{
						id:     durable.ROOT_CONVERSATION_ID,
						change: agentChangeOf(rootModel),
					})
				}
			}
		}

		for _, w := range waitingSnapshot {
			if _, hasOwn := ownModelChoice(conversations, w.id); !hasOwn && cs.offered(w.choice, from.models) {
				noModel, nmErr := withoutModel(tx, w.id)
				if nmErr != nil {
					return nil, nmErr
				}
				if noModel {
					changes = append(changes, pendingChange{
						id:     w.id,
						change: agentChangeOf(w.choice),
					})
				}
			}
		}

		for _, pc := range changes {
			if cfgErr := durableharness.Configure(tx, pc.id, pc.change); cfgErr != nil {
				return nil, cfgErr
			}
		}

		// Supersede check at end of commit before publishing.
		nowSt := cs.sources.Settings()
		if nowSt.Value != from.settings || nowSt.Withdrawn != from.withdrawn || cs.sources.Models() != from.models {
			return nil, errSuperseded
		}
		return nil, nil
	})
	if err != nil {
		if errors.Is(err, errSuperseded) {
			return nil
		}
		return err
	}

	cs.mu.Lock()
	for _, w := range waitingSnapshot {
		if _, hasOwn := ownModelChoice(conversations, w.id); hasOwn || cs.offered(w.choice, from.models) {
			delete(cs.waiting, w.id)
		}
	}
	cs.hasDone = true
	cs.done = from
	oldRound := cs.round
	cs.round = NewCompletion()
	cs.mu.Unlock()
	oldRound.Complete()
	return nil
}

// Applied blocks until a Follow commit has settled with the current settings and models
// (apps/p4/plugins/harness/settings.ts:174).
func (cs *ConversationSettings) Applied(ctx context.Context) error {
	for {
		cs.mu.Lock()
		if cs.upToDateLocked() {
			cs.mu.Unlock()
			return nil
		}
		round := cs.round
		cs.mu.Unlock()
		if err := round.Wait(ctx); err != nil {
			return err
		}
	}
}

// Location resolves where conversation works: its own location, else its owner conversation's,
// else the session's location (apps/p4/plugins/harness/settings.ts:182).
func (cs *ConversationSettings) Location(ctx context.Context, conversation durable.ConversationId) (*Location, error) {
	st := cs.sources.Settings()
	if st.Ready && st.Value != nil {
		if own, ok := st.Value.Conversations[ConversationKeyOf(conversation)]; ok && own.HasLocation {
			if own.Location == nil {
				return nil, nil
			}
			cp := *own.Location
			return &cp, nil
		}
	}
	if conversation != durable.ROOT_CONVERSATION_ID && cs.sources.Durable() != nil {
		recVal, err := cs.sources.Durable().Commit(ctx, func(tx durable.Tx) (any, error) {
			return tx.Conversation(conversation)
		})
		if err != nil {
			return nil, err
		}
		if rec, ok := recVal.(*durable.ConversationRecord); ok && rec != nil && rec.Owner != nil {
			return cs.Location(ctx, rec.Owner.ConversationId)
		}
	}
	if st.Ready && st.Value != nil && st.Value.Location != nil {
		cp := *st.Value.Location
		return &cp, nil
	}
	return nil, nil
}

func (cs *ConversationSettings) wanted(own ConversationSetting, models durable.Models) (durableharness.AgentChange, bool) {
	var ch durableharness.AgentChange
	hasAny := false
	if own.HasModel && own.Model != nil && cs.offered(*own.Model, models) {
		ch = agentChangeOf(*own.Model)
		hasAny = true
	}
	if own.HasCompaction {
		if own.Compaction == nil {
			ch.Compaction = durableharness.Cleared[durable.CompactionSettings]()
		} else {
			ch.Compaction = durableharness.SetTo(*own.Compaction)
		}
		hasAny = true
	}
	return ch, hasAny
}

func (cs *ConversationSettings) upToDateLocked() bool {
	if !cs.hasDone {
		return false
	}
	st := cs.sources.Settings()
	return st.Value == cs.done.settings && st.Withdrawn == cs.done.withdrawn && cs.sources.Models() == cs.done.models
}

func (cs *ConversationSettings) offered(choice ModelChoice, models durable.Models) bool {
	if models == nil {
		return false
	}
	return models.GetModel(string(choice.Provider), string(choice.Model)) != nil
}

func agentChangeOf(choice ModelChoice) durableharness.AgentChange {
	return durableharness.AgentChange{
		Model: durableharness.SetTo(durable.ModelRef{
			Provider: string(choice.Provider),
			ModelId:  string(choice.Model),
		}),
		ThinkingLevel: durableharness.SetTo(ai.ModelThinkingLevel(choice.Thinking)),
	}
}

func withoutModel(tx durable.Tx, conversation durable.ConversationId) (bool, error) {
	rec, err := tx.Conversation(conversation)
	if err != nil || rec == nil {
		return false, err
	}
	draft, err := durable.TxDoc[durableharness.AgentState](tx, durableharness.AgentDoc, conversation)
	if err != nil {
		return false, err
	}
	return draft.Get("model") == nil, nil
}

func ownModelChoice(conversations map[ConversationKey]ConversationSetting, id durable.ConversationId) (ModelChoice, bool) {
	if conversations == nil {
		return ModelChoice{}, false
	}
	own, ok := conversations[ConversationKeyOf(id)]
	if !ok || !own.HasModel || own.Model == nil {
		return ModelChoice{}, false
	}
	return *own.Model, true
}
