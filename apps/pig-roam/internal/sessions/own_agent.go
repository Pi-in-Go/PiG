package sessions

import (
	"context"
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

// AdmitOwnAgent enforces OwnAgent's admission rule:
//   - only the worker principal matching `session`
//   - and only while `session` is live in World (archived/removed -> denied with workEnded)
//
// Upstream: apps/p4/plugins/sessions/own-agent.ts:64-74.
func AdmitOwnAgent(world *things.World, session SessionID, principal data.Principal) delta.JsonValue {
	parsed, ok := base.ParsePrincipal(principal)
	if !ok || parsed.Kind != "worker" || parsed.Session != session {
		return host.Deny("sessions: a session's own worker only")
	}
	if world != nil {
		answers := world.Answers(string(session), things.ServerCaller())
		if answers[string(session)] == nil {
			return host.Deny("sessions: this session's work ended", Msg("workEnded"))
		}
	}
	return host.Allow(delta.NewJsonObject(0))
}

// ServeOwnAgent serves `OwnAgent` (`p4.sessions.own-agent`) on h.
// Upstream: apps/p4/plugins/sessions/own-agent.ts:27-52.
func ServeOwnAgent(h host.FacetHost, world *things.World) error {
	return h.Serve(
		OwnAgent,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			storeRef := self.Get(AgentStore, delta.NewJsonObject(0))
			factsRef := self.Get(FactsPublisher, delta.NewJsonObject(0))

			ofSessQ, err := refQuery(storeRef, "agents", "ofSession")
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			rowSource := self.LiveQuery(ofSessQ, delta.JsonObjectOf("session", string(session)), 1)

			settingsWatch := self.Derive([]any{rowSource}, func(values []any) (delta.JsonValue, error) {
				rowObj := firstRowFromList(values)
				if rowObj == nil {
					return nil, nil
				}
				return delta.JsonObjectOf(
					"model", rowObj.Value("model"),
					"location", rowObj.Value("location"),
				), nil
			})

			agentThingWatch := self.Derive([]any{rowSource}, func(values []any) (delta.JsonValue, error) {
				rowObj := firstRowFromList(values)
				if rowObj == nil {
					return delta.JsonObjectOf("agentThing", NoAgentThing), nil
				}
				return delta.JsonObjectOf("agentThing", jsonStr(rowObj, "agentThing")), nil
			})

			settingsQ, err := refQuery(storeRef, "settings", "ofAgentThing")
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			choicesHandle := self.List("choices", []host.ListSource{{Query: settingsQ, Args: agentThingWatch}}, host.ListOptions{First: 500})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"settings": settingsWatch,
					"choices":  choicesHandle.Value(),
				},
				Methods: map[string]contracts.MethodFunction{
					"report": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						incarnation := incarnationFromContext(ctx)
						if incarnation == "" {
							if p, ok := base.ParsePrincipal(principal); ok && p.Kind == "worker" {
								incarnation = string(p.Session)
							}
						}
						ans, err := storeRef.Call("report", delta.JsonObjectOf(
							"session", string(session),
							"incarnation", incarnation,
							"report", args,
						), ctx)
						if err != nil {
							return nil, err
						}
						if ansObj, ok := ans.(*delta.JsonObject); ok && ansObj != nil && jsonStr(ansObj, "kind") == "applied" {
							_, _ = factsRef.Call("publish", delta.JsonObjectOf("session", string(session)), ctx)
						}
						return ans, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				session := SessionID(jsonStr(params, "session"))
				return host.Expose(state.NewConstant(AdmitOwnAgent(world, session, principal))), nil
			},
		},
	)
}

// GivenThingsOf computes the sorted list of GivenThing for session's agent party:
// farthest first, nearest last (descending depth, then ascending thing ID).
//
// Upstream: apps/p4/plugins/sessions/agent-things.ts:18-45.
func GivenThingsOf(world *things.World, session SessionID) []GivenThing {
	if world == nil {
		return nil
	}
	answers := world.Answers(string(session), things.AgentCaller(string(session)))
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
	slices.SortFunc(out, func(a, b GivenThing) int {
		if a.Depth != b.Depth {
			return b.Depth - a.Depth // farthest first, nearest last
		}
		if a.Thing < b.Thing {
			return -1
		}
		if a.Thing > b.Thing {
			return 1
		}
		return 0
	})
	return out
}

// ServeAgentThings serves `AgentThings` (`p4.sessions.agent-things`) on h,
// admitted only to the session's own worker.
//
// Upstream: apps/p4/plugins/sessions/agent-things.ts:12-40.
func ServeAgentThings(h host.FacetHost, world *things.World) error {
	return h.Serve(
		AgentThings,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			session := SessionID(jsonStr(params, "session"))
			items := GivenThingsOf(world, session)
			arr := make([]any, len(items))
			for i, g := range items {
				arr[i] = g.toJSON()
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"things": host.Expose(state.NewConstant(arr)),
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				session := SessionID(jsonStr(params, "session"))
				parsed, ok := base.ParsePrincipal(principal)
				if ok && parsed.Kind == "worker" && parsed.Session == session {
					return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
				}
				return host.Expose(state.NewConstant(host.Deny("sessions: a session's own worker only"))), nil
			},
		},
	)
}

func firstRowFromList(values []any) *delta.JsonObject {
	if len(values) == 0 {
		return nil
	}
	obj, ok := values[0].(*delta.JsonObject)
	if !ok || obj == nil {
		return nil
	}
	rows, ok := obj.Value("rows").([]any)
	if !ok || len(rows) == 0 {
		return nil
	}
	first, _ := rows[0].(*delta.JsonObject)
	return first
}
