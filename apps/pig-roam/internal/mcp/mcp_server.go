package mcp

import (
	"context"
	"fmt"
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// McpServerOptions configures ServeMcpServer.
type McpServerOptions struct {
	// World is the Things World where McpServerKind and its making/deleted hooks
	// are registered and where caller ticks/machine rules are checked.
	World *things.World
	// GetHost supplies the live host.Host for World lifecycle hooks (Making / Deleted).
	GetHost func() host.Host
	// OnHost captures the host.Host lazily when an object is activated.
	OnHost func(host.Host)
	// CredentialSignInsContract optionally overrides AuthCredentialSignIns (e.g. if hosted on p4.providers).
	CredentialSignInsContract *contracts.Contract
}

// ServeMcpServer serves McpServerKind on h and registers it on opts.World.
// Upstream: apps/p4/plugins/mcp/mcp-server.ts:34-142.
func ServeMcpServer(h host.FacetHost, opts ...McpServerOptions) error {
	var opt McpServerOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	credSignInsContract := opt.CredentialSignInsContract
	if credSignInsContract == nil {
		credSignInsContract = AuthCredentialSignIns
	}

	if opt.World != nil {
		opt.World.RegisterKind(McpServerKind, &things.KindHookSet{
			Making: func(thingID, workspace string, input any) error {
				hh := resolveHookHost(opt)
				if hh == nil {
					return nil
				}
				ctx := context.Background()
				signInsRef, err := hh.Get(ctx, McpSignIns, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer signInsRef.Release()

				parsedInput := decodeMcpServerInput(input)
				if parsedInput.Source != "" {
					byKind, byVal := extractMakerFromInput(input)
					if byKind != "plugin" {
						return forbiddenError(
							fmt.Sprintf("mcp: only a plugin's server code makes a server signed in through %s", parsedInput.Source),
							Message("sourceFixed"),
						)
					}
					_, err := signInsRef.Call("makeWithSource", delta.JsonObjectOf(
						"server", thingID,
						"transport", transportToJSON(&parsedInput.Transport),
						"source", parsedInput.Source,
						"by", byVal,
					), ctx)
					return err
				}

				caller := extractCallerFromInput(input)
				if err := checkTransport(opt.World, base.WorkspaceId(workspace), parsedInput.Transport, caller); err != nil {
					return err
				}
				_, err = signInsRef.Call("setTransport", delta.JsonObjectOf(
					"server", thingID,
					"transport", transportToJSON(&parsedInput.Transport),
				), ctx)
				return err
			},
			Deleted: func(thingID string) error {
				hh := resolveHookHost(opt)
				if hh == nil {
					return nil
				}
				ctx := context.Background()
				signInsRef, err := hh.Get(ctx, McpSignIns, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer signInsRef.Release()
				_, err = signInsRef.Call("deleted", delta.JsonObjectOf("server", thingID), ctx)
				return err
			},
		})
	}

	admit := func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		parsed, ok := base.ParsePrincipal(principal)
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("mcp: invalid principal"))), nil
		}
		if opt.World == nil || parsed.Kind == "server" {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
				"caller", callerDeltaOf(parsed),
				"name", jsonStr(params, "thing"),
				"granted", []any{"read", "use", "edit"},
			)))), nil
		}
		ws := jsonStr(params, "workspace")
		thingID := jsonStr(params, "thing")
		caller := things.CallerFromPrincipal(principal, opt.World)
		ans := opt.World.Answers(ws, caller)[thingID]
		if ans == nil {
			return host.Expose(state.NewConstant(host.Deny("mcp: thing is not accessible here"))), nil
		}
		granted := make([]any, 0, len(ans.Ticks))
		for _, tick := range ans.Ticks {
			granted = append(granted, tick)
		}
		return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
			"caller", callerDeltaOf(parsed),
			"name", ans.Name,
			"granted", granted,
		)))), nil
	}

	return h.Serve(
		McpServerKind.Contract,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, admitted host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			if opt.OnHost != nil {
				if hh, ok := self.(interface{ Host() host.Host }); ok {
					opt.OnHost(hh.Host())
				}
			}
			thing := jsonStr(params, "thing")
			workspace := base.WorkspaceId(jsonStr(params, "workspace"))
			caller := things.CallerFromPrincipal(principal, opt.World)
			if admitted.Data != nil {
				if c, ok := admitted.Data.Value("caller").(*delta.JsonObject); ok {
					caller = callerFromDelta(c, caller)
				}
			}

			storeRef := self.Get(McpStore, delta.NewJsonObject(0))
			signInsRef := self.Get(McpSignIns, delta.NewJsonObject(0))
			connRef := self.Get(McpConnection, delta.JsonObjectOf("server", thing))
			sourcesReg := self.Registry(base.EraseRegistry(McpSignInSourcesRegistry))

			storedDoc, err := storeRef.Keyed("servers").At(thing)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}

			unsourced := func(ctx context.Context) error {
				val, _, err := storeRef.Keyed("servers").Get(ctx, thing)
				if err != nil {
					return err
				}
				if storedFromJSON(val).Source == "" {
					return nil
				}
				return invalidArgsError(
					fmt.Sprintf("mcp: %s's address and sign-in are its sign-in source's", thing),
					Message("sourceFixed"),
				)
			}

			transportDerived := self.Derive([]any{storedDoc}, func(vals []any) (delta.JsonValue, error) {
				return transportToJSON(storedFromJSON(vals[0]).Transport), nil
			})
			sourceDerived := self.Derive([]any{storedDoc, sourcesReg}, func(vals []any) (delta.JsonValue, error) {
				stored := storedFromJSON(vals[0])
				if stored.Source == "" {
					return nil, nil
				}
				label := Message("sourceGoneLabel")
				if byName, ok := vals[1].(map[string]McpSignInSource); ok {
					if entry, found := byName[stored.Source]; found {
						label = entry.Label
					}
				}
				return delta.JsonObjectOf("label", messageDataToJSON(label)), nil
			})
			signedInDerived := self.Derive([]any{storedDoc}, func(vals []any) (delta.JsonValue, error) {
				return storedFromJSON(vals[0]).Token != "", nil
			})

			statusWatch := forwardMember(self, connRef, "status")
			toolsWatch := forwardMember(self, connRef, "tools")
			inputSchemasWatch := forwardMember(self, connRef, "inputSchemas")
			outputSchemasWatch := forwardMember(self, connRef, "outputSchemas")
			instructionsWatch := forwardMember(self, connRef, "instructions")

			nameVal := thing
			if admitted.Data != nil {
				if n := jsonStr(admitted.Data, "name"); n != "" {
					nameVal = n
				}
			}

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name": host.Expose(state.NewConstant(delta.JsonValue(nameVal))),
				},
				StateBuild: map[string]contracts.StateBuilder{
					"transport":     func() chord.Watchable[delta.JsonValue] { return transportDerived },
					"source":        func() chord.Watchable[delta.JsonValue] { return sourceDerived },
					"signedIn":      func() chord.Watchable[delta.JsonValue] { return signedInDerived },
					"status":        func() chord.Watchable[delta.JsonValue] { return statusWatch },
					"tools":         func() chord.Watchable[delta.JsonValue] { return toolsWatch },
					"inputSchemas":  func() chord.Watchable[delta.JsonValue] { return inputSchemasWatch },
					"outputSchemas": func() chord.Watchable[delta.JsonValue] { return outputSchemasWatch },
					"instructions":  func() chord.Watchable[delta.JsonValue] { return instructionsWatch },
				},
				Methods: map[string]contracts.MethodFunction{
					"setTransport": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						if err := unsourced(ctx); err != nil {
							return nil, err
						}
						obj := args.(*delta.JsonObject)
						transport, ok := transportFromJSON(obj.Value("transport"))
						if !ok || transport == nil {
							return nil, invalidArgsError("mcp: invalid transport")
						}
						if err := checkTransport(opt.World, workspace, *transport, caller); err != nil {
							return nil, err
						}
						_, err := signInsRef.Call("setTransport", delta.JsonObjectOf(
							"server", thing,
							"transport", obj.Value("transport"),
						), ctx)
						return nil, err
					},
					"reconnect": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						_, err := connRef.Call("reconnect", nil, ctx)
						return nil, err
					},
					"startSignIn": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						if err := unsourced(ctx); err != nil {
							return nil, err
						}
						person, err := personOfCaller(caller)
						if err != nil {
							return nil, err
						}
						method := jsonStr(args.(*delta.JsonObject), "method")
						hCtx, ok := ctx.(host.Ctx)
						if !ok {
							return nil, fmt.Errorf("mcp: startSignIn requires host.Ctx")
						}
						signRef, err := hCtx.Get(credSignInsContract, delta.JsonObjectOf("person", person), host.GetOptions{})
						if err != nil {
							return nil, err
						}
						defer signRef.Release()
						startArgs := delta.JsonObjectOf(
							"flow", string(MCPFlow),
							"method", method,
							"thing", thing,
						)
						if origin := BrowserOriginOf(ctx); origin != "" {
							startArgs.Set("browserOrigin", origin)
						}
						return signRef.Call("start", startArgs, ctx)
					},
					"signIn": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						if err := unsourced(ctx); err != nil {
							return nil, err
						}
						person, err := personOfCaller(caller)
						if err != nil {
							return nil, err
						}
						attempt := jsonStr(args.(*delta.JsonObject), "attempt")
						_, err = signInsRef.Call("keep", delta.JsonObjectOf(
							"server", thing,
							"person", person,
							"attempt", attempt,
						), ctx)
						return nil, err
					},
					"signOut": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						if err := unsourced(ctx); err != nil {
							return nil, err
						}
						_, err := signInsRef.Call("drop", delta.JsonObjectOf("server", thing), ctx)
						return nil, err
					},
					"call": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return connRef.Call("call", args, ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admit},
	)
}

func resolveHookHost(opt McpServerOptions) host.Host {
	if opt.GetHost != nil {
		return opt.GetHost()
	}
	return nil
}

func personOfCaller(caller things.Caller) (roamauth.PersonID, error) {
	if caller.Kind != "person" || caller.Person == "" {
		return "", invalidArgsError("mcp: only a person signs in at an MCP server")
	}
	return caller.Person, nil
}

func checkTransport(world *things.World, workspace base.WorkspaceId, transport McpTransport, caller things.Caller) error {
	if transport.Kind == "http" {
		if isValidHTTPURL(transport.URL) {
			return nil
		}
		return invalidArgsError("mcp: the server's address is no web address", Message("missingUrl"))
	}
	if caller.Kind == "server" {
		return nil
	}
	if world == nil {
		return nil
	}
	device := world.OneThingID(environments.ThisDevice.Name)
	var answer *environments.MachineAnswer
	if device != "" {
		answer = environments.MachineAnswerOf(world, workspace, base.ThingId(device), caller)
	}
	if environments.MachineAvailable(caller, answer) {
		return nil
	}
	return forbiddenError(
		"mcp: a stdio server runs a program on This device, which the caller may not use here",
		Message("stdioNeedsDevice"),
	)
}

func callerDeltaOf(p base.P4Principal) *delta.JsonObject {
	switch p.Kind {
	case "person":
		return delta.JsonObjectOf("kind", "person", "person", string(p.Person))
	case "worker":
		return delta.JsonObjectOf("kind", "agent", "session", string(p.Session))
	default:
		return delta.JsonObjectOf("kind", "server")
	}
}

func callerFromDelta(obj *delta.JsonObject, fallback things.Caller) things.Caller {
	if obj == nil {
		return fallback
	}
	switch jsonStr(obj, "kind") {
	case "person":
		if p := jsonStr(obj, "person"); p != "" {
			return things.PersonCaller(p)
		}
	case "agent":
		if s := jsonStr(obj, "session"); s != "" {
			return things.AgentCaller(s)
		}
	case "server":
		return things.ServerCaller()
	}
	return fallback
}

func decodeMcpServerInput(raw any) McpServerInput {
	switch v := raw.(type) {
	case McpServerInput:
		return v
	case *McpServerInput:
		if v != nil {
			return *v
		}
	case *delta.JsonObject:
		if v != nil {
			t, _ := transportFromJSON(v.Value("transport"))
			var out McpServerInput
			if t != nil {
				out.Transport = *t
			}
			out.Source = jsonStr(v, "source")
			return out
		}
	case map[string]any:
		var out McpServerInput
		if tRaw, ok := v["transport"]; ok {
			if t, ok := transportFromJSON(goToDelta(tRaw)); ok && t != nil {
				out.Transport = *t
			}
		}
		if s, ok := v["source"].(string); ok {
			out.Source = s
		}
		return out
	}
	return McpServerInput{}
}

func extractMakerFromInput(raw any) (kind string, plugin string) {
	if obj, ok := raw.(*delta.JsonObject); ok && obj != nil {
		if byObj, ok := obj.Value("by").(*delta.JsonObject); ok && byObj != nil {
			return jsonStr(byObj, "kind"), jsonStr(byObj, "plugin")
		}
		if p := jsonStr(obj, "byPlugin"); p != "" {
			return "plugin", p
		}
		return "", ""
	}
	m, _ := raw.(map[string]any)
	if m == nil {
		return "", ""
	}
	if byMap, ok := m["by"].(map[string]any); ok && byMap != nil {
		k, _ := byMap["kind"].(string)
		p, _ := byMap["plugin"].(string)
		return k, p
	}
	if p, ok := m["byPlugin"].(string); ok && p != "" {
		return "plugin", p
	}
	return "", ""
}

func extractCallerFromInput(raw any) things.Caller {
	if obj, ok := raw.(*delta.JsonObject); ok && obj != nil {
		if p := jsonStr(obj, "byPerson"); p != "" {
			return things.PersonCaller(p)
		}
		if byObj, ok := obj.Value("by").(*delta.JsonObject); ok && byObj != nil {
			if jsonStr(byObj, "kind") == "person" {
				if p := jsonStr(byObj, "person"); p != "" {
					return things.PersonCaller(p)
				}
			}
		}
		return things.ServerCaller()
	}
	m, _ := raw.(map[string]any)
	if m == nil {
		return things.ServerCaller()
	}
	if p, ok := m["byPerson"].(string); ok && p != "" {
		return things.PersonCaller(p)
	}
	byMap, _ := m["by"].(map[string]any)
	if byMap == nil {
		if caller, ok := m["caller"].(things.Caller); ok {
			return caller
		}
		return things.ServerCaller()
	}
	kind, _ := byMap["kind"].(string)
	switch kind {
	case "person":
		if p, ok := byMap["person"].(string); ok && p != "" {
			return things.PersonCaller(p)
		}
	case "agent":
		if s, ok := byMap["session"].(string); ok && s != "" {
			return things.AgentCaller(s)
		}
	case "server", "plugin":
		return things.ServerCaller()
	}
	return things.ServerCaller()
}

var _ = slices.Contains[[]string, string]
