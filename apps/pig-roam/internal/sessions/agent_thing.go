package sessions

import (
	"context"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ServeAgentThing serves the `p4.sessions.agent` ThingKind remote contract on h:
//   - State: conversations (list), settings (list), model, location
//   - Methods: setModel (checks CheckModel when non-null), moveLocation (checks CheckMove when non-null),
//     setCompaction (no extra check beyond configure tick)
//   - Admission: derives live ticks from World.Answers(workspace, caller)[thing]
//
// Upstream: apps/p4/plugins/sessions/agent-thing.ts:16-48.
func ServeAgentThing(h host.FacetHost, world *things.World, modelChecker ModelOfferChecker) error {
	return h.Serve(
		AgentKind.Contract,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			agentThing := jsonStr(params, "thing")
			workspace := WorkspaceID(jsonStr(params, "workspace"))
			session := SessionID(workspace)
			caller, err := CallerFromPrincipal(principal)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}

			storeRef := self.Get(AgentStore, delta.NewJsonObject(0))
			oneQ, err := refQuery(storeRef, "agents", "one")
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			rowSource := self.LiveQuery(oneQ, delta.JsonObjectOf("agentThing", agentThing), 1)

			convsQ, err := refQuery(storeRef, "conversations", "ofAgentThing")
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			convsSource := self.LiveQuery(convsQ, delta.JsonObjectOf("agentThing", agentThing), 500)
			convsWatch := self.Derive([]any{convsSource}, func(values []any) (delta.JsonValue, error) {
				return listFromLiveQuery(values), nil
			})

			settingsQ, err := refQuery(storeRef, "settings", "ofAgentThing")
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			settingsSource := self.LiveQuery(settingsQ, delta.JsonObjectOf("agentThing", agentThing), 500)
			settingsWatch := self.Derive([]any{settingsSource}, func(values []any) (delta.JsonValue, error) {
				return listFromLiveQuery(values), nil
			})

			modelWatch := self.Derive([]any{rowSource}, func(values []any) (delta.JsonValue, error) {
				rowObj := firstRowFromList(values)
				if rowObj == nil {
					return nil, nil
				}
				return rowObj.Value("model"), nil
			})
			locWatch := self.Derive([]any{rowSource}, func(values []any) (delta.JsonValue, error) {
				rowObj := firstRowFromList(values)
				if rowObj == nil {
					return nil, nil
				}
				return rowObj.Value("location"), nil
			})

			thingName := "Agent"
			if world != nil {
				if ans := world.Answers(string(workspace), things.ServerCaller())[agentThing]; ans != nil && ans.Name != "" {
					thingName = ans.Name
				}
			}

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name":          host.Expose(state.NewConstant(thingName)),
					"conversations": convsWatch,
					"settings":      settingsWatch,
					"model":         modelWatch,
					"location":      locWatch,
				},
				Methods: map[string]contracts.MethodFunction{
					"setModel": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						model := ParseModelChoice(obj.Value("model"))
						if model != nil {
							if err := CheckModel(ctx, modelChecker, session, *model); err != nil {
								return nil, err
							}
						}
						callArgs := cloneJSONObject(obj)
						callArgs.Set("agentThing", agentThing)
						return storeRef.Call("setModel", callArgs, ctx)
					},
					"moveLocation": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						loc := ParseLocation(obj.Value("location"))
						if loc != nil {
							if err := CheckMove(world, session, *loc, caller); err != nil {
								return nil, err
							}
						}
						callArgs := cloneJSONObject(obj)
						callArgs.Set("agentThing", agentThing)
						return storeRef.Call("moveLocation", callArgs, ctx)
					},
					"setCompaction": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						callArgs := cloneJSONObject(obj)
						callArgs.Set("agentThing", agentThing)
						return storeRef.Call("setCompaction", callArgs, ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: admitThingByWorld(world, AgentKind),
		},
	)
}

// ServeSessionDefaultsThing serves the `p4.sessions.defaults` ThingKind remote contract on h:
//   - State: defaults (live from DefaultsStore, fallback FirstDefaults)
//   - Methods: set(defaults) -> DefaultsStore.set (guarded by edit tick)
//
// Upstream: apps/p4/plugins/sessions/defaults.ts:131-148.
func ServeSessionDefaultsThing(h host.FacetHost, world *things.World) error {
	return h.Serve(
		SessionDefaultsKind.Contract,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			sd := jsonStr(params, "thing")
			workspace := jsonStr(params, "workspace")
			storeRef := self.Get(DefaultsStore, delta.NewJsonObject(0))
			q, err := refQuery(storeRef, "defaults", "ofSessionDefaults")
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			rowSource := self.LiveQuery(q, delta.JsonObjectOf("sessionDefaults", sd), 1)
			defaultsWatch := self.Derive([]any{rowSource}, func(values []any) (delta.JsonValue, error) {
				rowObj := firstRowFromList(values)
				if rowObj == nil {
					return FirstDefaults.toJSON(), nil
				}
				return rowObj, nil
			})

			thingName := "Defaults"
			if world != nil {
				if ans := world.Answers(workspace, things.ServerCaller())[sd]; ans != nil && ans.Name != "" {
					thingName = ans.Name
				}
			}

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name": host.Expose(state.NewConstant(thingName)),
				},
				StateBuild: map[string]contracts.StateBuilder{
					"defaults": func() chord.Watchable[delta.JsonValue] { return defaultsWatch },
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						return storeRef.Call("set", delta.JsonObjectOf(
							"sessionDefaults", sd,
							"defaults", obj.Value("defaults"),
						), ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: admitThingByWorld(world, SessionDefaultsKind),
		},
	)
}

// admitThingByWorld builds a Chord Admit handler for a ThingKind backed by *things.World.
// It maps the caller's granted ticks on (workspace, thing) to the contract's declared ticks
// (Chord expands each tick's Gives closure automatically).
func admitThingByWorld(world *things.World, kind *things.ThingKind) host.Admit {
	return func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		caller, err := CallerFromPrincipal(principal)
		if err != nil {
			return host.Expose(state.NewConstant(host.Deny("invalid principal"))), nil
		}
		v, _ := contracts.CurrentVersion(kind.Contract)
		if world == nil {
			// Without a World (e.g. isolated unit tests), grant all declared contract ticks to server.
			if caller.Kind == "server" {
				ticks := make([]any, 0)
				if v != nil {
					for _, t := range v.TickNames {
						ticks = append(ticks, t)
					}
				}
				return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
					"caller", callerToJSON(caller),
					"name", "",
					"granted", ticks,
				)))), nil
			}
			return host.Expose(state.NewConstant(host.Deny("sessions: no access"))), nil
		}
		workspace := jsonStr(params, "workspace")
		thingID := jsonStr(params, "thing")
		answers := world.Answers(workspace, caller)
		ans := answers[thingID]
		if ans == nil || ans.Kind != kind.Name {
			return host.Expose(state.NewConstant(host.Deny("things: not given"))), nil
		}
		validTicks := map[string]bool{}
		if v != nil {
			for _, t := range v.TickNames {
				validTicks[t] = true
			}
		}
		seen := map[string]bool{}
		matched := make([]any, 0, len(ans.Ticks))
		for _, t := range ans.Ticks {
			if validTicks[t] && !seen[t] {
				seen[t] = true
				matched = append(matched, t)
			}
		}
		slices.SortFunc(matched, func(a, b any) int {
			sa, sb := a.(string), b.(string)
			if sa < sb {
				return -1
			}
			if sa > sb {
				return 1
			}
			return 0
		})
		return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
			"caller", callerToJSON(caller),
			"name", ans.Name,
			"granted", matched,
		)))), nil
	}
}

func callerToJSON(c things.Caller) *delta.JsonObject {
	switch c.Kind {
	case "person":
		return delta.JsonObjectOf("kind", "person", "person", c.Person)
	case "agent":
		return delta.JsonObjectOf("kind", "agent", "session", c.Session)
	default:
		return delta.JsonObjectOf("kind", "server")
	}
}

func listFromLiveQuery(values []any) delta.JsonValue {
	if len(values) > 0 {
		if obj, ok := values[0].(*delta.JsonObject); ok && obj != nil {
			rows, _ := obj.Value("rows").([]any)
			if rows == nil {
				rows = []any{}
			}
			more, _ := obj.Value("more").(bool)
			return delta.JsonObjectOf("rows", rows, "moreAfter", more)
		}
	}
	return delta.JsonObjectOf("rows", []any{}, "moreAfter", false)
}
