package sessions

import (
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// SessionOf is the local contract `p4.sessions.session-of` v1
// (upstream apps/p4/plugins/sessions/session-access.ts:21).
// Maps SessionId -> AgentThingId ("" when not a session workspace or no agent thing row yet).
var SessionOf = mustLocalContract(PluginID("session-of"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("session", SessionIDSchema),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("agentThing", AgentThingIDSchema),
	},
})

// MayAsk enforces the SessionAccess trust boundary (upstream session-access.ts:74-85):
//   - server: may ask about anyone
//   - person: may ask only about themselves (callerKey == CallerKeyOf(principal))
//   - worker: may ask only about callers in its own session
func MayAsk(principal data.Principal, session SessionID, callerKey base.CallerKey) error {
	parsed, ok := base.ParsePrincipal(principal)
	if !ok {
		return forbiddenErr("sessions: invalid principal")
	}
	switch parsed.Kind {
	case "server":
		return nil
	case "person":
		if parsed.Person != "" && callerKey == base.CallerKeyOf(principal) {
			return nil
		}
		return forbiddenErr("sessions: a person asks only about themselves")
	case "worker":
		if parsed.Session != "" && parsed.Session == session {
			return nil
		}
		return forbiddenErr("sessions: a session's worker asks only about its own session")
	default:
		return forbiddenErr("sessions: invalid principal")
	}
}

// ComputeSessionAccess evaluates SessionAccess(session, callerKey) against World and the
// resolved agentThingID ("" if none). Returns nil when session is not live (archived or removed),
// has no depth-0 AgentKind thing, or grants caller nothing on it.
//
// Upstream: apps/p4/plugins/sessions/session-access.ts:56-64.
func ComputeSessionAccess(world *things.World, session SessionID, agentThingID AgentThingID, callerKey base.CallerKey) *base.SessionAccessAnswer {
	if world == nil || agentThingID == NoAgentThing {
		return nil
	}
	caller, err := things.CallerOfKey(string(callerKey))
	if err != nil {
		return nil
	}
	// Check that the session workspace is live and of SessionWorkspace kind.
	info, err := world.WorkspaceInfo(things.ServerCaller(), string(session))
	if err != nil || info == nil || !info.Present || info.Kind != SessionWorkspace.Name {
		return nil
	}
	answers := world.Answers(string(session), caller)
	found := answers[agentThingID]
	if found == nil || found.Kind != AgentKind.Name || found.Depth != 0 {
		return nil
	}
	return &base.SessionAccessAnswer{
		AgentThing: agentThingID,
		Ticks:      slices.Clone(found.Ticks),
	}
}

// FindSessionAgentThing looks up the fixed depth-0 AgentKind thing ID in session via World.
func FindSessionAgentThing(world *things.World, session SessionID) AgentThingID {
	if world == nil {
		return NoAgentThing
	}
	info, err := world.WorkspaceInfo(things.ServerCaller(), string(session))
	if err != nil || info == nil || !info.Present || info.Kind != SessionWorkspace.Name {
		return NoAgentThing
	}
	rows, err := world.ThingsList(things.ServerCaller(), string(session), AgentKind.Name, "here")
	if err != nil || len(rows) == 0 {
		return NoAgentThing
	}
	return rows[0].Thing
}

// MakeSessionAccessChecker returns a function suitable for `runtime.Options.SessionAccess`
// that checks whether `principal` has live access to `session` via ComputeSessionAccess.
func MakeSessionAccessChecker(world *things.World) func(principal data.Principal, session base.SessionId) bool {
	return func(principal data.Principal, session base.SessionId) bool {
		if world == nil {
			return false
		}
		agentThing := FindSessionAgentThing(world, session)
		if agentThing == NoAgentThing {
			return false
		}
		ans := ComputeSessionAccess(world, session, agentThing, base.CallerKeyOf(principal))
		return ans != nil
	}
}

// ServeSessionAccess serves `SessionOf` (`p4.sessions.session-of`) and `base.SessionAccess`
// (`p4.session-access`) on h.
//
// Upstream: apps/p4/plugins/sessions/session-access.ts:34-67.
func ServeSessionAccess(h host.FacetHost, world *things.World) error {
	if err := h.Serve(
		SessionOf,
		host.LocalFactory(func(params *delta.JsonObject, plain host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			storeRef := plain.Get(AgentStore, delta.NewJsonObject(0))
			q, err := refQuery(storeRef, "agents", "ofSession")
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			rowSource := plain.LiveQuery(q, delta.JsonObjectOf("session", string(session)), 1)
			agentThing := plain.Derive([]any{rowSource}, func(values []any) (delta.JsonValue, error) {
				if world != nil {
					info, err := world.WorkspaceInfo(things.ServerCaller(), string(session))
					if err != nil || info == nil || !info.Present || info.Kind != SessionWorkspace.Name {
						return NoAgentThing, nil
					}
				}
				if len(values) > 0 {
					if obj, ok := values[0].(*delta.JsonObject); ok && obj != nil {
						if rows, ok := obj.Value("rows").([]any); ok && len(rows) > 0 {
							if first, ok := rows[0].(*delta.JsonObject); ok && first != nil {
								return jsonStr(first, "agentThing"), nil
							}
						}
					}
				}
				return NoAgentThing, nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"agentThing": agentThing,
				},
			}, nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	return h.Serve(
		base.SessionAccess,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, plain host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			callerKey := base.CallerKey(jsonStr(params, "callerKey"))
			if err := MayAsk(principal, session, callerKey); err != nil {
				return contracts.MembersImplementation{}, err
			}
			soRef := plain.Get(SessionOf, delta.JsonObjectOf("session", string(session)))
			atMember := soRef.Member("agentThing")
			answer := plain.Derive([]any{atMember}, func(values []any) (delta.JsonValue, error) {
				var atID AgentThingID
				if len(values) > 0 {
					atID, _ = values[0].(string)
				}
				if atID == NoAgentThing {
					return nil, nil
				}
				ans := ComputeSessionAccess(world, session, atID, callerKey)
				return base.EncodeSessionAccessAnswer(ans), nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"answer": answer,
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// ServerCallerFromPrincipal converts a Chord data.Principal to a things.Caller.
func CallerFromPrincipal(principal data.Principal) (things.Caller, error) {
	parsed, ok := base.ParsePrincipal(principal)
	if !ok {
		return things.Caller{}, fmt.Errorf("sessions: invalid principal")
	}
	switch parsed.Kind {
	case "server":
		return things.ServerCaller(), nil
	case "person":
		return things.PersonCaller(string(parsed.Person)), nil
	case "worker":
		return things.AgentCaller(string(parsed.Session)), nil
	default:
		return things.Caller{}, fmt.Errorf("sessions: unknown principal kind %q", parsed.Kind)
	}
}
