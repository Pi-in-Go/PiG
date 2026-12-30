package roamsessions

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// `AgentThings` served: what a session's agent party is given in its session,
// for that session's worker only, each thing once with its kind, the interface
// its kind implements, and its depth, nearest last (by depth desc, then thing
// id asc), excluding the session's own workspace entry. Followed live from
// `Gives`, so a role change, a hiding, or a new thing reaches the worker at once.
// Upstream: apps/p4/plugins/sessions/agent-things.ts.

// GivesContract is the local contract `p4.things.gives` v1 matching upstream
// `@earendil-works/p4/v1/server` `Gives`: params `{ workspace, callerKey }`,
// member `answers` mapping id -> `{ kind, implements, depth, ... }`.
var GivesContract = mustLocalContract(things.LocalGives, contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("callerKey", contracts.Str()),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("answers", contracts.Map(contracts.Unknown())),
	},
})

// NearestLast orders two GivenThing items farthest first, nearest last
// (descending Depth), breaking ties by ascending Thing ID.
// Upstream: apps/p4/plugins/sessions/agent-things.ts (`nearestLast`).
func NearestLast(a, b GivenThing) int {
	if a.Depth != b.Depth {
		return b.Depth - a.Depth
	}
	if a.Thing < b.Thing {
		return -1
	}
	if a.Thing > b.Thing {
		return 1
	}
	return 0
}

// GivenThingsFromAnswers converts a World.Answers map for session into the
// sorted []GivenThing list, skipping session's own workspace entry and nil
// answers.
func GivenThingsFromAnswers(session SessionID, answers map[string]*things.Answer) []GivenThing {
	out := make([]GivenThing, 0, len(answers))
	for id, ans := range answers {
		if id == string(session) || ans == nil {
			continue
		}
		out = append(out, GivenThing{
			Thing:      ThingID(id),
			Kind:       ans.Kind,
			Implements: ans.Implements,
			Depth:      ans.Depth,
		})
	}
	slices.SortFunc(out, NearestLast)
	return out
}

// GivenThingsFromJSON converts a Chord Gives `answers` *delta.JsonObject for
// session into the sorted []GivenThing list, skipping session's own workspace
// entry.
func GivenThingsFromJSON(session SessionID, given *delta.JsonObject) []GivenThing {
	if given == nil {
		return []GivenThing{}
	}
	keys := given.Keys()
	out := make([]GivenThing, 0, len(keys))
	for _, id := range keys {
		// The session's own answer is its workspace ticks: no thing.
		if id == string(session) {
			continue
		}
		ansObj, ok := given.Value(id).(*delta.JsonObject)
		if !ok || ansObj == nil {
			continue
		}
		out = append(out, GivenThing{
			Thing:      ThingID(id),
			Kind:       jsonStr(ansObj, "kind"),
			Implements: jsonStr(ansObj, "implements"),
			Depth:      int(jsonInt64(ansObj, "depth")),
		})
	}
	slices.SortFunc(out, NearestLast)
	return out
}

func givenThingsToJSON(items []GivenThing) []any {
	arr := make([]any, len(items))
	for i, g := range items {
		arr[i] = g.toJSON()
	}
	return arr
}

// AdmitAgentThings enforces AgentThings admission: only the session's own worker.
func AdmitAgentThings(session SessionID, principal data.Principal) delta.JsonValue {
	parsed, ok := base.ParsePrincipal(principal)
	if ok && parsed.Kind == "worker" && parsed.Session == session {
		return host.Allow(delta.NewJsonObject(0))
	}
	return host.Deny("sessions: a session's own worker only")
}

// ServeAgentThings serves `AgentThings` (`pi.sessions.agent-things`) on h,
// following `gives` live (defaults to GivesContract when gives is nil).
// Upstream: apps/p4/plugins/sessions/agent-things.ts (`serveAgentThings`).
func ServeAgentThings(h host.FacetHost, gives *contracts.Contract) error {
	if gives == nil {
		gives = GivesContract
	}
	return h.Serve(
		AgentThings,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			givesRef := self.Get(gives, delta.JsonObjectOf(
				"workspace", string(session),
				"callerKey", string(base.CallerKeyOf(principal)),
			))
			answers := givesRef.Member("answers")
			derived := self.Derive([]any{answers}, func(values []any) (delta.JsonValue, error) {
				var givenObj *delta.JsonObject
				if len(values) > 0 {
					givenObj, _ = values[0].(*delta.JsonObject)
				}
				return givenThingsToJSON(GivenThingsFromJSON(session, givenObj)), nil
			})
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"things": derived,
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				session := SessionID(jsonStr(params, "session"))
				return host.Expose(state.NewConstant(AdmitAgentThings(session, principal))), nil
			},
		},
	)
}
