package things

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ServerFacet builds a Go Chord Facet serving the 18 Things remote contracts and
// p4.things.secret-records on the server host, backed by *World.
//
// Because PiG v0.9.0 chord/next/contracts does not yet have native ticks/tickMapping,
// tick authorization is enforced inside the World methods and mapped onto PiG's
// Grantable + Flags + Admit mechanism.
func ServerFacet(w *World, runner *JobRunner) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		rc, err := DeclareRemoteContracts()
		if err != nil {
			return fmt.Errorf("things: declare remote contracts: %w", err)
		}

		if err := serveDefaultApp(h, rc.DefaultApp, w); err != nil {
			return err
		}
		if err := serveMe(h, rc.Me, w); err != nil {
			return err
		}
		piMe, err := contracts.Remote(PiContractMe, meDeclaration())
		if err != nil {
			return err
		}
		if err := serveMe(h, piMe, w); err != nil {
			return err
		}
		if err := serveMyMarks(h, rc.MyMarks, w); err != nil {
			return err
		}
		if err := servePerson(h, rc.Person, w); err != nil {
			return err
		}
		if err := serveGroup(h, rc.Group, w); err != nil {
			return err
		}
		if err := serveWorkspace(h, rc.Workspace, w, runner); err != nil {
			return err
		}
		if err := serveKindsView(h, w); err != nil {
			return err
		}
		if err := serveThingsList(h, w); err != nil {
			return err
		}
		if err := serveManagedThingsList(h, w); err != nil {
			return err
		}
		if err := serveLinkableList(h, w); err != nil {
			return err
		}
		if err := serveDescendantsList(h, w); err != nil {
			return err
		}
		if err := servePeopleList(h, w); err != nil {
			return err
		}
		if err := servePickerList(h, w); err != nil {
			return err
		}
		if err := serveAgentsPicker(h, w); err != nil {
			return err
		}
		if err := serveArchivedList(h, w); err != nil {
			return err
		}
		if err := serveSelectionList(h, w); err != nil {
			return err
		}
		if err := serveLocate(h, w); err != nil {
			return err
		}
		if err := serveWhoMay(h, w); err != nil {
			return err
		}
		if err := serveSecretRecords(h, w); err != nil {
			return err
		}
		return nil
	})
}

// CallerFromPrincipal maps a Chord Principal JSON object into a Things Caller.
func CallerFromPrincipal(principal data.Principal, w *World) Caller {
	if principal == nil {
		return ServerCaller()
	}
	kind, _ := principal.Value("kind").(string)
	switch kind {
	case "server":
		return ServerCaller()
	case "owner":
		if w != nil {
			return PersonCaller(w.MachineOwner())
		}
		return ServerCaller()
	case "person":
		if p, ok := principal.Value("person").(string); ok && p != "" {
			return PersonCaller(p)
		}
		if w != nil {
			return PersonCaller(w.MachineOwner())
		}
		return ServerCaller()
	case "worker", "agent":
		if s, ok := principal.Value("session").(string); ok && s != "" {
			return AgentCaller(s)
		}
	}
	return ServerCaller()
}

func jsonObjField(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func jsonObjBool(obj *delta.JsonObject, key string) bool {
	if obj == nil {
		return false
	}
	b, _ := obj.Value(key).(bool)
	return b
}

func toJSONValue(v any) delta.JsonValue {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	jv, err := delta.DecodeJson(b)
	if err != nil {
		return nil
	}
	return jv
}

// constantOf is a value that stays as it is, in the form the plugin host reads a state member in.
func constantOf(value any) chord.Watchable[delta.JsonValue] {
	return host.Expose(state.NewConstant(value))
}

func allowAll(granted ...string) chord.Watchable[delta.JsonValue] {
	arr := make([]delta.JsonValue, len(granted))
	for i, g := range granted {
		arr[i] = g
	}
	return constantOf(host.Allow(delta.JsonObjectOf("granted", arr)))
}

func runJobsAsync(ctx context.Context, runner *JobRunner) {
	if runner == nil {
		return
	}
	_ = runner.RunPending(ctx)
}

func serveDefaultApp(h host.FacetHost, c *contracts.Contract, w *World) error {
	return h.Serve(
		c,
		host.AdmittedFactory(func(_ *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			app, err := w.DefaultApp(caller)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			var appVal delta.JsonValue
			if app != "" {
				appVal = app
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"app": constantOf(appVal),
				},
				Methods: map[string]contracts.MethodFunction{
					"setApp": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						if err := w.SetDefaultApp(caller, jsonObjField(obj, "app")); err != nil {
							return nil, err
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(_ *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				caller := CallerFromPrincipal(principal, w)
				if caller.Kind == "agent" {
					return constantOf(host.Deny("things: default app is for persons only", Message(MsgNotGiven))), nil
				}
				return allowAll("set"), nil
			},
		},
	)
}

func serveMe(h host.FacetHost, c *contracts.Contract, w *World) error {
	return h.Serve(
		c,
		host.RemoteFactory(func(_ *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			me, err := meOf(w, principal)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"me": constantOf(me)},
			}, nil
		}),
		host.ServeOptions{},
	)
}

// meOf is who principal is now, every field of its kind named. A person whose row is gone has their sign-in's name and
// is no owner; their sign-ins end with them.
func meOf(w *World, principal data.Principal) (delta.JsonValue, error) {
	caller := CallerFromPrincipal(principal, w)
	info, err := w.Me(caller)
	switch {
	case caller.Kind == "person" && err != nil:
		name, _ := principal.Value("name").(string)
		return delta.JsonObjectOf("kind", "person", "person", caller.Person, "name", name, "owner", false), nil
	case err != nil:
		return nil, err
	case info.Kind == "person":
		return delta.JsonObjectOf("kind", "person", "person", info.Person, "name", info.Name, "owner", info.Owner), nil
	default:
		return delta.JsonObjectOf("kind", "agent", "session", info.Session), nil
	}
}

func serveMyMarks(h host.FacetHost, c *contracts.Contract, w *World) error {
	return h.Serve(
		c,
		host.RemoteFactory(func(_ *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						ws := jsonObjField(obj, "workspace")
						row := jsonObjField(obj, "row")
						mark := jsonObjField(obj, "mark")
						val := anyFromJSONValue(obj.Value("value"))
						if err := w.SetMark(caller, ws, row, mark, val); err != nil {
							return nil, err
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func servePerson(h host.FacetHost, c *contracts.Contract, w *World) error {
	return h.Serve(
		c,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			personID := jsonObjField(params, "person")
			info, err := w.PersonDetails(caller, personID)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"info": constantOf(toJSONValue(info)),
				},
				Methods: map[string]contracts.MethodFunction{
					"renamePerson": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						if err := w.RenamePerson(caller, personID, jsonObjField(obj, "name")); err != nil {
							return nil, err
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				caller := CallerFromPrincipal(principal, w)
				personID := jsonObjField(params, "person")
				if _, err := w.PersonDetails(caller, personID); err != nil {
					return constantOf(host.Deny(err.Error(), Message(MsgNotGiven))), nil
				}
				if caller.Kind == "person" && caller.Person == personID {
					return allowAll("rename"), nil
				}
				return allowAll(), nil
			},
		},
	)
}

func serveGroup(h host.FacetHost, c *contracts.Contract, w *World) error {
	return h.Serve(
		c,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			groupID := jsonObjField(params, "group")
			w.mu.RLock()
			g := w.groups[groupID]
			w.mu.RUnlock()
			if g == nil || w.GroupAccess(groupID, caller) == "none" {
				return contracts.MembersImplementation{}, Denied("things: group not accessible", Message(MsgNotGiven))
			}
			info := map[string]any{
				"group": g.Group,
				"name":  g.Name,
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"info": constantOf(toJSONValue(info)),
				},
				Methods: map[string]contracts.MethodFunction{
					"addMember": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.AddGroupMember(caller, groupID, jsonObjField(obj, "person"), ManualSource())
					},
					"removeMember": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.RemoveGroupMember(caller, groupID, jsonObjField(obj, "person"))
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				caller := CallerFromPrincipal(principal, w)
				groupID := jsonObjField(params, "group")
				access := w.GroupAccess(groupID, caller)
				if access == "none" {
					return constantOf(host.Deny("things: group not accessible", Message(MsgNotGiven))), nil
				}
				if access == "change" {
					return allowAll("change"), nil
				}
				return allowAll(), nil
			},
		},
	)
}

func serveWorkspace(h host.FacetHost, c *contracts.Contract, w *World, runner *JobRunner) error {
	allTicks := []string{
		TickPresent, TickMake, TickLink, TickHide, TickRename, TickManagePeople, TickManageTicks,
	}
	return h.Serve(
		c,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			info, err := w.WorkspaceInfo(caller, wsID)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			makes := []string{}
			if ans := w.Answers(wsID, caller)[wsID]; ans != nil && len(ans.Makes) > 0 {
				makes = ans.Makes
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"info": constantOf(toJSONValue(info)),
				},
				StateBuild: map[string]contracts.StateBuilder{
					"makes": func() chord.Watchable[delta.JsonValue] { return constantOf(toJSONValue(makes)) },
				},
				Methods: map[string]contracts.MethodFunction{
					"makeThing": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						id, err := w.MakeThing(caller, wsID, jsonObjField(obj, "kind"), jsonObjField(obj, "name"), nil, Without{}, false)
						if err != nil {
							return nil, err
						}
						runJobsAsync(ctx, runner)
						return delta.JsonObjectOf("thing", id), nil
					},
					"makeWorkspace": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						id, err := w.MakeWorkspace(caller, wsID, jsonObjField(obj, "kind"), jsonObjField(obj, "name"), nil, Without{})
						if err != nil {
							return nil, err
						}
						runJobsAsync(ctx, runner)
						return delta.JsonObjectOf("workspace", id), nil
					},
					"linkThing": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.LinkThing(caller, wsID, jsonObjField(obj, "thing"), Without{})
					},
					"unlinkThing": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						res, err := w.UnlinkThing(caller, wsID, jsonObjField(obj, "thing"), "")
						if err != nil {
							return nil, err
						}
						runJobsAsync(ctx, runner)
						return delta.JsonObjectOf("kind", res), nil
					},
					"moveThing": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.MoveThing(caller, wsID, jsonObjField(obj, "from"), jsonObjField(obj, "thing"), Without{})
					},
					"archiveWorkspace": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						archived, err := w.ArchiveWorkspace(caller, wsID, jsonObjField(obj, "workspace"), jsonObjBool(obj, "archived"))
						if err != nil {
							return nil, err
						}
						return delta.JsonObjectOf("archived", archived), nil
					},
					"removeWorkspace": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						if err := w.RemoveWorkspace(caller, wsID, jsonObjField(obj, "workspace")); err != nil {
							return nil, err
						}
						runJobsAsync(ctx, runner)
						return nil, nil
					},
					"moveWorkspace": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						uses, err := w.MoveWorkspace(caller, wsID, jsonObjField(obj, "workspace"), jsonObjField(obj, "to"))
						if err != nil {
							return nil, err
						}
						return delta.JsonObjectOf("members", uses.Members, "ticks", uses.Ticks, "invites", uses.Invites), nil
					},
					"hideThing": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.HideThing(caller, wsID, jsonObjField(obj, "thing"), jsonObjBool(obj, "shown"))
					},
					"setShowsThings": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.SetShowsThings(caller, wsID, jsonObjBool(obj, "shown"))
					},
					"renameThing": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.RenameThing(caller, wsID, jsonObjField(obj, "thing"), jsonObjField(obj, "name"))
					},
					"setView": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.SetView(caller, wsID, jsonObjField(obj, "thing"), jsonObjField(obj, "view"))
					},
					"renameWorkspace": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.RenameWorkspace(caller, wsID, jsonObjField(obj, "workspace"), jsonObjField(obj, "name"))
					},
					"setWorkspaceView": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.SetWorkspaceView(caller, wsID, jsonObjField(obj, "workspace"), jsonObjField(obj, "view"))
					},
					"putIn": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.PutIn(caller, wsID, PartyOf(jsonObjField(obj, "partyKey")), ManualSource())
					},
					"takeOut": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.TakeOut(caller, wsID, PartyOf(jsonObjField(obj, "partyKey")))
					},
					"hideParty": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.HideParty(caller, wsID, PartyOf(jsonObjField(obj, "partyKey")), jsonObjBool(obj, "shown"))
					},
					"setShowsPeople": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.SetShowsPeople(caller, wsID, jsonObjBool(obj, "shown"))
					},
					"makeGroup": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						gid, err := w.MakeGroup(caller, wsID, jsonObjField(obj, "name"))
						if err != nil {
							return nil, err
						}
						return gid, nil
					},
					"invite": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						url, err := w.CreateInvite(caller, InviteArgs{
							Workspace: wsID,
							Role:      jsonObjField(obj, "role"),
							Note:      jsonObjField(obj, "note"),
						})
						if err != nil {
							return nil, err
						}
						return delta.JsonObjectOf("url", url), nil
					},
					"setTick": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						val := jsonObjField(obj, "value")
						var gives *bool
						switch val {
						case "given", "":
							b := true
							gives = &b
						case "withheld":
							b := false
							gives = &b
						case "none":
							gives = nil
						}
						return nil, w.SetTick(caller, TickInput{
							Workspace: wsID,
							Thing:     jsonObjField(obj, "thing"),
							Party:     PartyOf(jsonObjField(obj, "partyKey")),
							Tick:      jsonObjField(obj, "tick"),
							Gives:     gives,
						})
					},
					"putGuestsBack": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						return nil, w.PutGuestsBack(caller, wsID)
					},
				},
			}, nil
		}),
		host.ServeOptions{
			Admit: func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
				caller := CallerFromPrincipal(principal, w)
				wsID := jsonObjField(params, "workspace")
				if wsID == "" {
					wsID = w.Pi()
				}
				if !w.OnPath(wsID, caller) {
					return constantOf(host.Deny("things: workspace not available", Message(MsgNotGiven))), nil
				}
				return allowAll(allTicks...), nil
			},
		},
	)
}

func serveKindsView(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractKinds, contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{},
		HostAddress: serverHostAddress,
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("kinds", contracts.Map(contracts.Unknown())),
			contracts.StateEntry("workspaceKinds", contracts.Map(contracts.Unknown())),
			contracts.StateEntry("interfaces", contracts.Map(contracts.Unknown())),
		},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			snap := w.KindsView()
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"kinds":          constantOf(toJSONValue(snap.Kinds)),
					"workspaceKinds": constantOf(toJSONValue(snap.WorkspaceKinds)),
					"interfaces":     constantOf(toJSONValue(snap.Interfaces)),
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveThingsList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractThingsList, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("kind", contracts.Str()),
			contracts.Prop("from", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			rows, err := w.ThingsList(caller, wsID, jsonObjField(params, "kind"), jsonObjField(params, "from"))
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveManagedThingsList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractManagedThingsList, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("kind", contracts.Str()),
			contracts.Prop("from", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			rows, err := w.ManagedThingsList(caller, wsID)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveLinkableList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractLinkableList, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("kind", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			rows, err := w.LinkableList(caller, wsID, jsonObjField(params, "kind"))
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveDescendantsList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractDescendantsList, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("kinds", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			rows, err := w.DescendantsList(caller, wsID, jsonObjField(params, "kinds"))
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func servePeopleList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractPeopleList, contracts.RemoteDeclaration{
		Version:     3,
		Params:      contracts.Params{contracts.Prop("workspace", contracts.Str())},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			rows, err := w.PeopleList(caller, wsID)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func servePickerList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractPickerList, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("purpose", contracts.OneOf("people", "inviteGroup")),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			rows, err := w.PickerList(caller, wsID, jsonObjField(params, "purpose"))
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveAgentsPicker(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractAgentsPicker, contracts.RemoteDeclaration{
		Version:     1,
		Params:      contracts.Params{contracts.Prop("workspace", contracts.Str())},
		HostAddress: serverHostAddress,
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("agents", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
		},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"agents": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						q := jsonObjField(obj, "query")
						var after *PickCursor
						if rawAfter, ok := obj.Value("after").(*delta.JsonObject); ok && rawAfter != nil {
							after = &PickCursor{
								Workspace: jsonObjField(rawAfter, "workspace"),
								Sort:      jsonObjField(rawAfter, "sort"),
								TouchedAt: asInt64(anyFromJSONValue(rawAfter.Value("touchedAt"))),
							}
						}
						page, err := w.AgentsPickerPage(caller, wsID, q, after, DefaultPageSize)
						if err != nil {
							return nil, err
						}
						return toJSONValue(page), nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveArchivedList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractArchivedList, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("screen", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
		Methods:     []contracts.RemoteMethodEntry{contracts.Meth("more", contracts.NewMethod(contracts.Nul(), contracts.Nul()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			limit := DefaultPageSize
			rows, _, err := w.ArchivedList(caller, wsID, limit)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
				Methods: map[string]contracts.MethodFunction{
					"more": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						limit += DefaultPageSize
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveSelectionList(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractSelectionList, contracts.RemoteDeclaration{
		Version: 2,
		Params: contracts.Params{
			contracts.Prop("screen", contracts.Str()),
			contracts.Prop("selection", contracts.Str()),
			contracts.Prop("workspace", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("list", contracts.Arr(contracts.Unknown()))},
		Methods:     []contracts.RemoteMethodEntry{contracts.Meth("more", contracts.NewMethod(contracts.Nul(), contracts.Nul()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			selName := jsonObjField(params, "selection")
			limit := DefaultPageSize
			rows, _, err := w.SelectionListPaged(caller, wsID, selName, limit)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"list": constantOf(toJSONValue(rows))},
				Methods: map[string]contracts.MethodFunction{
					"more": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						limit += DefaultPageSize
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveLocate(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractLocate, contracts.RemoteDeclaration{
		Version: 3,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("thing", contracts.Str()),
			contracts.Prop("person", contracts.Str()),
			contracts.Prop("group", contracts.Str()),
			contracts.Prop("under", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State:       []contracts.RemoteStateEntry{contracts.StateEntry("located", contracts.Unknown())},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			ans := w.Locate(caller, wsID, jsonObjField(params, "thing"), jsonObjField(params, "person"), jsonObjField(params, "group"), jsonObjField(params, "under"))
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{"located": constantOf(toJSONValue(ans))},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveWhoMay(h host.FacetHost, w *World) error {
	c, err := contracts.Remote(ContractWhoMay, contracts.RemoteDeclaration{
		Version: 1,
		Params: contracts.Params{
			contracts.Prop("workspace", contracts.Str()),
			contracts.Prop("thing", contracts.Str()),
			contracts.Prop("screen", contracts.Str()),
		},
		HostAddress: serverHostAddress,
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("ticks", contracts.Arr(contracts.Unknown())),
			contracts.StateEntry("lines", contracts.Arr(contracts.Unknown())),
		},
		Methods: []contracts.RemoteMethodEntry{contracts.Meth("more", contracts.NewMethod(contracts.Nul(), contracts.Nul()))},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.RemoteFactory(func(params *delta.JsonObject, principal data.Principal, _ host.Self) (contracts.MembersImplementation, error) {
			caller := CallerFromPrincipal(principal, w)
			wsID := jsonObjField(params, "workspace")
			if wsID == "" {
				wsID = w.Pi()
			}
			thingID := jsonObjField(params, "thing")
			limit := DefaultPageSize
			cols, lines, _, err := w.WhoMayPaged(caller, wsID, thingID, limit)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"ticks": constantOf(toJSONValue(cols)),
					"lines": constantOf(toJSONValue(lines)),
				},
				Methods: map[string]contracts.MethodFunction{
					"more": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						limit += DefaultPageSize
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveSecretRecords(h host.FacetHost, w *World) error {
	c, err := contracts.Local(LocalSecretRecords, contracts.LocalDeclaration{
		Version: 4,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("beginWrites", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("checkOwner", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("reserve", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("commit", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("claimPending", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("settlePending", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("cancelPending", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("isBound", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
			contracts.Mem("remove", contracts.NewMethod(contracts.Unknown(), contracts.Unknown())),
		},
	})
	if err != nil {
		return err
	}
	return h.Serve(
		c,
		host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"beginWrites": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.ClaimSecretWriter(jsonObjField(obj, "writer"))
					},
					"checkOwner": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						thingID := jsonObjField(obj, "thing")
						w.mu.RLock()
						_, ok := w.things[thingID]
						w.mu.RUnlock()
						return ok, nil
					},
					"reserve": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						err := w.ReserveSecret(
							jsonObjField(obj, "writer"),
							jsonObjField(obj, "tokenHash"),
							jsonObjField(obj, "thing"),
							jsonObjField(obj, "vault"),
							jsonObjField(obj, "reference"),
							jsonObjField(obj, "revision"),
						)
						return nil, err
					},
					"commit": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						return nil, w.CommitSecret(jsonObjField(obj, "writer"), jsonObjField(obj, "tokenHash"))
					},
					"claimPending": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						return []delta.JsonValue{}, nil
					},
					"settlePending": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						return nil, nil
					},
					"cancelPending": func(_ delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						return nil, nil
					},
					"isBound": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						th := jsonObjField(obj, "tokenHash")
						row, err := w.db.Get(`SELECT 1 FROM "p4.things.secrets" WHERE "tokenHash" = ?`, th)
						if err != nil {
							return false, err
						}
						return row != nil, nil
					},
					"remove": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						th := jsonObjField(obj, "tokenHash")
						return nil, w.db.Run(`DELETE FROM "p4.things.secrets" WHERE "tokenHash" = ?`, th)
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}
