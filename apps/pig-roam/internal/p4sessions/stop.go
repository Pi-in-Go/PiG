package p4sessions

import (
	"context"

	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// A Stop of a conversation as p4 makes it: counted in the conversation's
// `StopsDoc` first, then Durable's abort. Durable records no stop on the inputs
// a stop ends, so counting each stop before aborting lets observers report each
// stop once, however many inputs it ended.
// Upstream: apps/p4/plugins/sessions/stop.ts.

// StopsState is the persisted state of StopsDoc: how many times p4 stopped a conversation.
type StopsState struct {
	Count int `json:"count"`
}

// StopsDoc tracks how many times p4 stopped a conversation (each a commit
// before its abort). A fork starts with count 0.
// Upstream: apps/p4/plugins/sessions/stop.ts (`StopsDoc`).
var StopsDoc = durable.DefineDoc(durable.DocDefinition[StopsState]{
	CommonDocDefinition: durable.CommonDocDefinition[StopsState]{
		Kind:    PluginID("stops"),
		Version: 1,
		Initial: func() StopsState { return StopsState{Count: 0} },
		// One number, rewritten whole.
		CheckpointWhen: func(_ StopsState, _ []durable.Op, _ durable.CheckpointInfo) bool { return true },
	},
	DocumentSemantics: durable.DocumentSemantics{
		Scope:   durable.ScopeConversation,
		History: durable.HistoryLatest,
		Fork:    durable.ForkInitial,
	},
})

// StoppableConversation is the minimal conversation surface needed by StopConversation.
type StoppableConversation interface {
	Abort(ctx context.Context) error
}

// StopHarness is the minimal harness surface needed by StopConversation:
// a Durable-like commit incrementing StopsDoc and a conversation lookup.
type StopHarness interface {
	IncrementStops(ctx context.Context, id durable.ConversationId) error
	Conversation(ctx context.Context, id durable.ConversationId) (StoppableConversation, error)
}

// StopConversation stops conversation of open's session: counts the stop in
// StopsDoc first, then aborts the conversation.
// Upstream: apps/p4/plugins/sessions/stop.ts (`stopConversation`).
func StopConversation(ctx context.Context, open StopHarness, conversation ConversationKey) error {
	if open == nil {
		return invalidArgs("sessions: nil stop harness")
	}
	id, err := ConversationIDOf(conversation)
	if err != nil {
		return invalidArgs(err.Error())
	}
	if err := open.IncrementStops(ctx, id); err != nil {
		return err
	}
	conv, err := open.Conversation(ctx, id)
	if err != nil {
		return err
	}
	if conv == nil {
		return invalidArgs("sessions: conversation not found", Message("noConversation"))
	}
	return conv.Abort(ctx)
}

// StopDurableConversation stops conversation on a live Durable harness: commits
// StopsDoc count++ for that conversation, then calls conversation.Abort(ctx).
// Upstream: apps/p4/plugins/sessions/stop.ts (`stopConversation`).
func StopDurableConversation(ctx context.Context, d durableharness.Harness, conversation ConversationKey) error {
	if d == nil {
		return invalidArgs("sessions: nil durable harness")
	}
	return StopConversation(ctx, durableStopAdapter{d: d}, conversation)
}

type durableStopAdapter struct {
	d durableharness.Harness
}

func (a durableStopAdapter) IncrementStops(ctx context.Context, id durable.ConversationId) error {
	_, err := a.d.Commit(ctx, func(tx durable.Tx) (any, error) {
		doc, err := durable.TxDoc(tx, StopsDoc, id)
		if err != nil {
			return nil, err
		}
		cur, err := durable.DecodeDoc[StopsState](doc.Snapshot())
		if err != nil {
			return nil, err
		}
		doc.Set("count", cur.Count+1)
		return nil, nil
	})
	return err
}

func (a durableStopAdapter) Conversation(ctx context.Context, id durable.ConversationId) (StoppableConversation, error) {
	conv, err := a.d.Conversation(ctx, id)
	if err != nil || conv == nil {
		return nil, err
	}
	return durableConvAbort{conv: conv}, nil
}

type durableConvAbort struct {
	conv durableharness.Conversation
}

func (c durableConvAbort) Abort(ctx context.Context) error {
	_, err := c.conv.Abort(ctx, nil)
	return err
}
