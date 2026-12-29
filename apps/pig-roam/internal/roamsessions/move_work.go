package roamsessions

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// Where a session's work moves: a move of the main conversation is the
// session's too (its default, which new conversations start from); a
// subagent's conversation (or any non-main conversation) moves alone.
// Upstream: apps/p4/plugins/sessions/move-work.ts.

// ConfigureMover is what a move writes through: the agent thing narrowed to
// Configure, exposing its current main conversation and MoveLocation.
// Upstream: apps/p4/plugins/sessions/move-work.ts (`Configure`).
type ConfigureMover interface {
	Main() (ConversationKey, bool)
	MoveLocation(ctx context.Context, conversation *ConversationKey, location *Location) error
}

// MoveWork moves conversation's work to location; when conversation is the
// agent thing's current main conversation, it moves the session's default with
// it first (passing conversation == nil), then moves conversation itself.
// Upstream: apps/p4/plugins/sessions/move-work.ts (`moveWork`).
func MoveWork(
	ctx context.Context,
	configure ConfigureMover,
	conversation ConversationKey,
	location *Location,
) error {
	if configure == nil {
		return invalidArgs("sessions: nil configure mover")
	}
	if main, ok := configure.Main(); ok && conversation == main {
		if err := configure.MoveLocation(ctx, nil, location); err != nil {
			return err
		}
	}
	conv := conversation
	return configure.MoveLocation(ctx, &conv, location)
}

// MoveWorkRef moves conversation's work through a Chord *host.Reference to an
// agent thing whose `main` state member holds the main ConversationKey (or null)
// and whose `moveLocation` method accepts `{ conversation?, location }`.
func MoveWorkRef(
	ctx context.Context,
	agentRef *host.Reference,
	conversation ConversationKey,
	location *Location,
) error {
	if agentRef == nil {
		return invalidArgs("sessions: nil agent reference")
	}
	return MoveWork(ctx, refConfigureMover{ref: agentRef}, conversation, location)
}

type refConfigureMover struct {
	ref *host.Reference
}

func (m refConfigureMover) Main() (ConversationKey, bool) {
	mem := m.ref.Member("main")
	if mem == nil {
		return "", false
	}
	v, err := mem.Value()
	if err != nil {
		return "", false
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return "", false
	}
	return ConversationKey(s), true
}

func (m refConfigureMover) MoveLocation(ctx context.Context, conversation *ConversationKey, location *Location) error {
	args := delta.JsonObjectOf("location", sessions.LocationToJSON(location))
	if conversation != nil {
		args.Set("conversation", string(*conversation))
	}
	_, err := m.ref.Call("moveLocation", args, ctx)
	return err
}
