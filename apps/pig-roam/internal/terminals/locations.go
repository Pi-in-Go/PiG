package terminals

// Where a session's conversations work, as a terminal opens there: read from the
// session's agent thing (its conversations as the worker reported them, each
// with its location; the session's own location for a conversation not
// reported yet) as the caller, who is present in the session.
// Ports apps/p4/plugins/terminals/locations.ts.

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// SessionLocations holds where a session's conversations work now.
type SessionLocations struct {
	Main          *harness.ConversationKey
	Conversations map[harness.ConversationKey]*harness.Location
	Session       *harness.Location
}

// SessionLocationsReader reads SessionLocations for a session as a principal.
type SessionLocationsReader interface {
	SessionLocations(ctx context.Context, session base.SessionId, principal data.Principal) (SessionLocations, error)
}

// LocationOf returns where conversation (or the main one when nil) works: its
// reported location if present, else the session's own location.
func LocationOf(locations SessionLocations, conversation *harness.ConversationKey) *harness.Location {
	key := locations.Main
	if conversation != nil {
		key = conversation
	}
	if key != nil && locations.Conversations != nil {
		if loc, ok := locations.Conversations[*key]; ok {
			return loc
		}
	}
	return locations.Session
}

// WorksOn reports whether a conversation of the session (or the session itself) works on machine.
func WorksOn(locations SessionLocations, machine harness.MachineId) bool {
	if locations.Session != nil && locations.Session.Machine == machine {
		return true
	}
	for _, loc := range locations.Conversations {
		if loc != nil && loc.Machine == machine {
			return true
		}
	}
	return false
}

// NotLetInError returns the refusal of a caller the session's agent thing doesn't let in.
func NotLetInError(session base.SessionId) error {
	return data.Forbidden(
		fmt.Sprintf("terminals: the caller is not let in on session %s's agents", session),
		messageToJSON(Message("notWorkedOn")),
	)
}

// ChordSessionLocations reads SessionLocations over a Chord *host.Host via base.SessionAccess
// and sessions.AgentKind.Contract.
type ChordSessionLocations struct {
	Host host.Host
}

// SessionLocations resolves where session's conversations work as principal.
func (r ChordSessionLocations) SessionLocations(ctx context.Context, session base.SessionId, principal data.Principal) (SessionLocations, error) {
	if r.Host == nil {
		return SessionLocations{}, NotLetInError(session)
	}
	res, err := r.Host.Root(func(c host.Ctx) (any, error) {
		callerKey := string(base.CallerKeyOf(principal))
		accessRef, err := c.Get(base.SessionAccess, delta.JsonObjectOf(
			"session", string(session),
			"callerKey", callerKey,
		), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		defer accessRef.Release()

		ansVal, err := waitMemberDefined(c, accessRef.Member("answer"))
		if err != nil {
			return nil, err
		}
		ans := base.DecodeSessionAccessAnswer(ansVal)
		if ans == nil {
			return nil, NotLetInError(session)
		}

		agentRef, err := c.Get(sessions.AgentKind.Contract, delta.JsonObjectOf(
			"workspace", string(session),
			"thing", ans.AgentThing,
		), host.GetOptions{})
		if err != nil {
			return nil, err
		}
		defer agentRef.Release()

		convsVal, err := waitMemberDefined(c, agentRef.Member("conversations"))
		if err != nil {
			return nil, err
		}
		ownVal, err := waitMemberDefined(c, agentRef.Member("location"))
		if err != nil {
			return nil, err
		}
		var mainKey *harness.ConversationKey
		if mainMem := agentRef.Member("main"); mainMem != nil {
			if mv, err := mainMem.Value(); err == nil {
				if s, ok := mv.(string); ok && s != "" {
					k := harness.ConversationKey(s)
					mainKey = &k
				}
			}
		}

		convs := make(map[harness.ConversationKey]*harness.Location)
		for _, row := range decodeConversationRows(convsVal) {
			convs[row.Conversation] = row.Location
		}
		return SessionLocations{
			Main:          mainKey,
			Conversations: convs,
			Session:       decodeLocationPtr(ownVal),
		}, nil
	}, ctx, host.RootOptions{Principal: principal})
	if err != nil {
		return SessionLocations{}, err
	}
	return res.(SessionLocations), nil
}

func waitMemberDefined(ctx context.Context, mem *host.ReferenceMember) (delta.JsonValue, error) {
	if mem == nil {
		return nil, nil
	}
	if v, err := mem.Value(); err == nil && v != nil {
		return v, nil
	}
	wh, err := mem.Watch(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _, _ = wh.Stop() }()
	if v := wh.Value(); v != nil {
		return v, nil
	}
	ch := make(chan delta.JsonValue, 1)
	if !chord.StartUnlessEnded(func() {
		wh.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
			if call.Value != nil {
				select {
				case ch <- call.Value:
				default:
				}
			}
			return nil
		})
	}) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, chord.ErrWatchStopped
	}
	select {
	case v := <-ch:
		return v, nil
	case <-wh.Closed():
		if v := wh.Value(); v != nil {
			return v, nil
		}
		return nil, ctx.Err()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type conversationLocationRow struct {
	Conversation harness.ConversationKey `json:"conversation"`
	Location     *harness.Location       `json:"location"`
}

func decodeConversationRows(val delta.JsonValue) []conversationLocationRow {
	if val == nil {
		return nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil
	}
	var wrap struct {
		Rows []conversationLocationRow `json:"rows"`
	}
	if err := json.Unmarshal(raw, &wrap); err == nil && wrap.Rows != nil {
		return wrap.Rows
	}
	var rows []conversationLocationRow
	if err := json.Unmarshal(raw, &rows); err == nil {
		return rows
	}
	return nil
}

func decodeLocationPtr(val delta.JsonValue) *harness.Location {
	if val == nil {
		return nil
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil
	}
	var loc harness.Location
	if err := json.Unmarshal(raw, &loc); err != nil || loc.Machine == "" {
		return nil
	}
	return &loc
}
