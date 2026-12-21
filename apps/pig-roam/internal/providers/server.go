package providers

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ServerFacetOptions configures ServeServerFacet.
type ServerFacetOptions struct {
	// World is the Things World used to register ModelProviderV1, all 43 built-in
	// kinds + hooks, and evaluate Gives/presence answers for SessionModels and
	// NewSessionModels. May be nil in isolated unit tests that supply AnswersProvider.
	World *things.World
	// AnswersProvider overrides World.Answers for reactive/custom test setups.
	AnswersProvider func(workspace string, caller things.Caller) map[string]*things.Answer
	// WatchWorld optionally subscribes to World change notifications; returns an unsubscribe func.
	WatchWorld func(onChange func()) func()
	// StoreOptions configures ModelProviderStore timers/clock.
	StoreOptions StoreOptions
	// SignInOptions configures CredentialSignIns timers.
	SignInOptions SignInOptions
}

// ServeServerFacet registers the providers plugin's server-side contracts,
// registries, Thing interface, all 43 built-in Thing kinds + hooks, and
// ModelProviderModels / SessionModels / NewSessionModels on h.
// Upstream: apps/p4/plugins/providers/server.ts.
func ServeServerFacet(h host.FacetHost, self host.FacetSelf, opts ServerFacetOptions) error {
	if err := h.Serve(
		base.EraseRegistry(ModelProviderTypes),
		registries.RegistryProvider[[]ModelProviderType, *OrderedMap[ProviderTypeID, TableItem[ModelProviderType]]]{
			Compose: FirstByKey(func(t ModelProviderType) ProviderTypeID { return t.ProviderType }),
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	if err := h.Serve(
		base.EraseRegistry(ModelDefinitions),
		registries.RegistryProvider[[]ModelDefinitionSource, *OrderedMap[string, TableItem[ModelDefinitionSource]]]{
			Compose: FirstByKey(func(s ModelDefinitionSource) string { return s.Kind }),
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	if err := ServeCredentialFlows(h); err != nil {
		return err
	}
	if err := ServeModelProviderStore(h, opts.StoreOptions); err != nil {
		return err
	}
	if err := ServeCredentialSignIns(h, opts.SignInOptions); err != nil {
		return err
	}
	if err := ServeModelProviderAccount(h); err != nil {
		return err
	}
	if err := serveModelProviderModels(h, opts); err != nil {
		return err
	}
	if err := serveSessionModels(h, opts); err != nil {
		return err
	}

	types := make([]ModelProviderType, 0, len(BuiltInModelProviders))
	flows := make([]CredentialFlow, 0, len(BuiltInModelProviders))
	defs := make([]ModelDefinitionSource, 0, len(BuiltInModelProviders))

	if opts.World != nil {
		opts.World.RegisterInterfaceOwner(ModelProviderV1)
	}

	// Capture runtime host lazily via a shared holder for hooks & device lookup.
	var hostMu sync.RWMutex
	var cachedHost host.Host
	getHost := func() host.Host {
		hostMu.RLock()
		defer hostMu.RUnlock()
		return cachedHost
	}
	setHost := func(hh host.Host) {
		hostMu.Lock()
		cachedHost = hh
		hostMu.Unlock()
	}

	for i, kind := range BuiltInModelProviders {
		bp := BuiltInProviders[i]
		ptype := ProviderTypeOf(bp)
		load := BuiltInLoader(ptype)
		mpt := ModelProviderType{
			ProviderType: ptype,
			Name:         bp.Name,
			Load:         load,
		}
		if err := ServeBuiltInKind(h, kind, mpt, opts.World, setHost); err != nil {
			return err
		}
		types = append(types, mpt)
		flows = append(flows, ModelProviderFlow(
			FlowOf(kind.Name),
			SignInLabels{OAuth: bp.OAuth, APIKey: bp.APIKey},
			load,
			func(ctx context.Context) (string, error) {
				hh := getHost()
				if hh == nil {
					return "", nil
				}
				ref, err := hh.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return "", err
				}
				defer ref.Release()
				v, err := ref.Call("device", delta.NewJsonObject(0), ctx)
				if err != nil {
					return "", err
				}
				s, _ := v.(string)
				return s, nil
			},
		))
		ptCopy := ptype
		defs = append(defs, ModelDefinitionSource{
			Kind: kind.Name,
			Definition: func(ctx context.Context, provider ProviderID, model ModelID) (delta.JsonValue, bool, error) {
				hh := getHost()
				if hh == nil {
					return nil, false, nil
				}
				return AccountDefinition(ctx, hh, ptCopy, provider, model)
			},
		})
	}

	if err := self.Contribute(base.EraseRegistry(ModelProviderTypes), types); err != nil {
		return err
	}
	if err := self.Contribute(base.EraseRegistry(CredentialFlows), flows); err != nil {
		return err
	}
	return self.Contribute(base.EraseRegistry(ModelDefinitions), defs)
}

// ServeBuiltInKind serves one built-in model provider ThingKind on h and
// registers it (with its making/deleted hooks) on world when non-nil.
// Upstream: apps/p4/plugins/providers/model-provider.ts:38-113.
func ServeBuiltInKind(
	h host.FacetHost,
	kind *things.ThingKind,
	mpt ModelProviderType,
	world *things.World,
	onHost func(host.Host),
) error {
	flow := FlowOf(kind.Name)

	var hostMu sync.RWMutex
	var cachedHost host.Host
	captureHost := func(hh host.Host) {
		if hh == nil {
			return
		}
		hostMu.Lock()
		cachedHost = hh
		hostMu.Unlock()
		if onHost != nil {
			onHost(hh)
		}
	}

	if world != nil {
		world.RegisterKind(kind, &things.KindHookSet{
			Making: func(thingID, _ string, input any) error {
				hostMu.RLock()
				hh := cachedHost
				hostMu.RUnlock()
				if hh == nil {
					return nil
				}
				attempt, byPerson := extractMakeAttempt(input)
				if attempt == "" {
					return InvalidArgsError(fmt.Sprintf("providers: a person signs in to %s", flow), Message("noAttempt"))
				}
				ctx := context.Background()
				cred, err := adoptForPerson(ctx, hh, flow, byPerson, AttemptID(attempt))
				if err != nil {
					return err
				}
				storeRef, err := hh.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer storeRef.Release()
				_, err = storeRef.Call("create", delta.JsonObjectOf(
					"provider", thingID,
					"providerType", string(mpt.ProviderType),
					"credential", cred,
				), ctx)
				return err
			},
			Deleted: func(thingID string) error {
				hostMu.RLock()
				hh := cachedHost
				hostMu.RUnlock()
				if hh == nil {
					return nil
				}
				ctx := context.Background()
				storeRef, err := hh.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer storeRef.Release()
				_, err = storeRef.Call("remove", delta.JsonObjectOf("provider", thingID), ctx)
				return err
			},
		})
	}
	admitKind := func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		parsed, ok := base.ParsePrincipal(principal)
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("providers: invalid principal"))), nil
		}
		callerObj := func() *delta.JsonObject {
			switch parsed.Kind {
			case "person":
				return delta.JsonObjectOf("kind", "person", "person", string(parsed.Person))
			case "worker":
				return delta.JsonObjectOf("kind", "agent", "session", string(parsed.Session))
			default:
				return delta.JsonObjectOf("kind", "server")
			}
		}()
		if world == nil || parsed.Kind == "server" {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
				"caller", callerObj,
				"name", mpt.Name,
				"granted", []any{"use", "manage"},
			)))), nil
		}
		var caller things.Caller
		switch parsed.Kind {
		case "person":
			caller = things.PersonCaller(string(parsed.Person))
		case "worker":
			caller = things.AgentCaller(string(parsed.Session))
		default:
			return host.Expose(state.NewConstant(host.Deny("providers: not allowed"))), nil
		}
		workspace := jsonStr(params, "workspace")
		thingID := jsonStr(params, "thing")
		dec := world.AdmitThing(caller, workspace, thingID, kind.Name, 1)
		if !dec.Allowed || dec.Admitted == nil {
			reason := "providers: not allowed"
			if dec.Err != nil {
				reason = dec.Err.Error()
			}
			return host.Expose(state.NewConstant(host.Deny(reason))), nil
		}
		granted := make([]any, 0, 2)
		for _, t := range dec.Admitted.Granted {
			switch t {
			case "use", "manage":
				granted = append(granted, t)
			}
		}
		name := dec.Admitted.Name
		if name == "" {
			name = mpt.Name
		}
		return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
			"caller", callerObj,
			"name", name,
			"granted", granted,
		)))), nil
	}
	return h.Serve(
		kind.Contract,
		host.AdmittedFactory(func(params *delta.JsonObject, principal data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			provider := ProviderID(jsonStr(params, "thing"))
			runtimeReg := self.Registry(base.EraseRegistry(base.ServerRuntimeRegistry))
			if rt, ok := runtimeReg.Value().(*base.ServerRuntime); ok && rt != nil {
				captureHost(rt.Host)
			}
			storeRef := self.Get(ModelProviderStore, delta.NewJsonObject(0))
			accountRef := self.Get(ModelProviderAccount, delta.JsonObjectOf(
				"provider", string(provider),
				"providerType", string(mpt.ProviderType),
			))
			rowQuery := self.LiveQuery(storeRef.Queries("rows")["one"], delta.JsonObjectOf("provider", string(provider)), 1)
			info := self.Derive([]any{rowQuery, accountRef.Member("account")}, func(vals []any) (delta.JsonValue, error) {
				rowObj, _ := vals[0].(*delta.JsonObject)
				accObj, _ := vals[1].(*delta.JsonObject)
				method := string(SignInMethodAPIKey)
				status := string(ProviderStatusSignInAgain)
				if rowObj != nil {
					if rowsArr, _ := rowObj.Value("rows").([]any); len(rowsArr) > 0 {
						if found, _ := rowsArr[0].(*delta.JsonObject); found != nil {
							if m := jsonStr(found, "method"); m != "" {
								method = m
							}
							if s := jsonStr(found, "status"); s != "" {
								status = s
							}
						}
					}
				}
				models := []any{}
				if accObj != nil {
					if infos, ok := accObj.Value("infos").([]any); ok {
						models = infos
					}
				}
				return delta.JsonObjectOf(
					"providerType", string(mpt.ProviderType),
					"providerName", mpt.Name,
					"method", method,
					"status", status,
					"models", models,
				), nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name": host.Expose(state.NewConstant(delta.JsonValue(mpt.Name))),
					"info": info,
				},
				Methods: map[string]contracts.MethodFunction{
					"authorize": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return storeRef.Call("authorize", delta.JsonObjectOf("provider", string(provider)), ctx)
					},
					"signInAgain": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						parsed, ok := base.ParsePrincipal(principal)
						if !ok || parsed.Kind != "person" || parsed.Person == "" {
							return nil, InvalidArgsError(fmt.Sprintf("providers: a person signs in to %s", flow), Message("noAttempt"))
						}
						rt, _ := runtimeReg.Value().(*base.ServerRuntime)
						if rt == nil || rt.Host == nil {
							return nil, InvalidArgsError("providers: server host unavailable")
						}
						attempt := AttemptID(jsonStr(args.(*delta.JsonObject), "attempt"))
						cred, err := adoptForPerson(ctx, rt.Host, flow, string(parsed.Person), attempt)
						if err != nil {
							return nil, err
						}
						_, err = storeRef.Call("replace", delta.JsonObjectOf(
							"provider", string(provider),
							"providerType", string(mpt.ProviderType),
							"credential", cred,
						), ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitKind},
	)
}

func extractMakeAttempt(input any) (attempt string, person string) {
	switch m := input.(type) {
	case map[string]any:
		attempt, _ = m["attempt"].(string)
		person, _ = m["byPerson"].(string)
	case *delta.JsonObject:
		attempt = jsonStr(m, "attempt")
		person = jsonStr(m, "byPerson")
	}
	return attempt, person
}

func adoptForPerson(ctx context.Context, hh host.Host, flow FlowName, person string, attempt AttemptID) (delta.JsonValue, error) {
	if person == "" {
		return nil, InvalidArgsError(fmt.Sprintf("providers: a person signs in to %s", flow), Message("noAttempt"))
	}
	ref, err := hh.Get(ctx, CredentialSignIns, delta.JsonObjectOf("person", person), host.GetOptions{})
	if err != nil {
		return nil, err
	}
	defer ref.Release()
	res, err := ref.Call("adopt", delta.JsonObjectOf("attempt", string(attempt)), ctx)
	if err != nil {
		return nil, err
	}
	found, _ := res.(*delta.JsonObject)
	gotFlow := FlowName(jsonStr(found, "flow"))
	if gotFlow != flow {
		return nil, InvalidArgsError(
			fmt.Sprintf("providers: a %s sign-in can't sign in to %s", gotFlow, flow),
			Message("otherFlow"),
		)
	}
	return found.Value("credential"), nil
}

// serveModelProviderModels serves ModelProviderModels (`p4.providers.model-provider-models` v1).
// Upstream: apps/p4/plugins/providers/model-provider-models.ts:25-70.
func serveModelProviderModels(h host.FacetHost, _ ServerFacetOptions) error {
	return h.Serve(
		ModelProviderModels,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			provider := jsonStr(params, "provider")
			storeRef := self.Get(ModelProviderStore, delta.NewJsonObject(0))
			typesReg := self.Registry(base.EraseRegistry(ModelProviderTypes))
			rowQuery := self.LiveQuery(storeRef.Queries("rows")["one"], delta.JsonObjectOf("provider", provider), 1)

			providerName := self.Derive([]any{rowQuery, typesReg}, func(vals []any) (delta.JsonValue, error) {
				rowObj, _ := vals[0].(*delta.JsonObject)
				offered, _ := vals[1].(*OrderedMap[ProviderTypeID, TableItem[ModelProviderType]])
				if rowObj == nil {
					return "", nil
				}
				rowsArr, _ := rowObj.Value("rows").([]any)
				if len(rowsArr) == 0 {
					return "", nil
				}
				found, _ := rowsArr[0].(*delta.JsonObject)
				ptype := ProviderTypeID(jsonStr(found, "providerType"))
				if item, ok := offered.Get(ptype); ok {
					return item.Value.Name, nil
				}
				return string(ptype), nil
			})

			models := self.Derive([]any{rowQuery, typesReg}, func(vals []any) (delta.JsonValue, error) {
				rowObj, _ := vals[0].(*delta.JsonObject)
				offered, _ := vals[1].(*OrderedMap[ProviderTypeID, TableItem[ModelProviderType]])
				if rowObj == nil || offered == nil {
					return []any{}, nil
				}
				rowsArr, _ := rowObj.Value("rows").([]any)
				if len(rowsArr) == 0 {
					return []any{}, nil
				}
				found, _ := rowsArr[0].(*delta.JsonObject)
				ptype := ProviderTypeID(jsonStr(found, "providerType"))
				item, ok := offered.Get(ptype)
				if !ok {
					return []any{}, nil
				}
				entryCopy := item.Value
				shipped, err := globalShipped.get(&entryCopy)
				if err != nil || shipped == nil {
					return []any{}, nil
				}
				var cutSet map[string]bool
				if rawModels := found.Value("models"); rawModels != nil {
					if arr, ok := rawModels.([]any); ok {
						cutSet = make(map[string]bool, len(arr))
						for _, m := range arr {
							if id, ok := m.(string); ok {
								cutSet[id] = true
							}
						}
					}
				}
				_, infos := shipped.cut(cutSet)
				return infos, nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"providerName": providerName,
					"models":       models,
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitSignedIn},
	)
}

func admitSignedIn(_ *delta.JsonObject, _ data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
	return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
}

// serveSessionModels serves SessionModelSet, NewSessionModelSet, SessionModels,
// and NewSessionModels on h.
// Upstream: apps/p4/plugins/providers/session-models.ts:72-315.
func serveSessionModels(h host.FacetHost, opts ServerFacetOptions) error {
	answersOf := func(workspace string, caller things.Caller) map[string]*things.Answer {
		if opts.AnswersProvider != nil {
			return opts.AnswersProvider(workspace, caller)
		}
		if opts.World != nil {
			return opts.World.Answers(workspace, caller)
		}
		return map[string]*things.Answer{}
	}

	buildProviderSet := func(self host.Self, workspace string, caller things.Caller) contracts.MembersImplementation {
		runtimeReg := self.Registry(base.EraseRegistry(base.ServerRuntimeRegistry))
		pubW := self.Writable(delta.JsonObjectOf(
			"complete", false,
			"providers", []any{},
			"rows", []any{},
			"kinds", delta.NewJsonObject(0),
		))

		var holding *providerHolding
		self.Open(
			func(ctx context.Context) (any, error) {
				rt, _ := runtimeReg.Value().(*base.ServerRuntime)
				var hh host.Host
				if rt != nil {
					hh = rt.Host
				}
				holding = newProviderHolding(hh, pubW, ctx)
				holding.sync(answersOf(workspace, caller))
				var unsub func()
				if opts.WatchWorld != nil {
					unsub = opts.WatchWorld(func() {
						holding.sync(answersOf(workspace, caller))
					})
				}
				return unsub, nil
			},
			func(v any, _ host.NativeCloseReason, _ context.Context) error {
				if unsub, ok := v.(func()); ok && unsub != nil {
					unsub()
				}
				if holding != nil {
					holding.release()
				}
				return nil
			},
		)

		return contracts.MembersImplementation{
			State: map[string]chord.Watchable[delta.JsonValue]{
				"complete": self.Derive([]any{pubW}, func(vals []any) (delta.JsonValue, error) {
					obj, _ := vals[0].(*delta.JsonObject)
					return jsonBool(obj, "complete"), nil
				}),
				"providers": self.Derive([]any{pubW}, func(vals []any) (delta.JsonValue, error) {
					obj, _ := vals[0].(*delta.JsonObject)
					if obj == nil {
						return []any{}, nil
					}
					return obj.Value("providers"), nil
				}),
				"rows": self.Derive([]any{pubW}, func(vals []any) (delta.JsonValue, error) {
					obj, _ := vals[0].(*delta.JsonObject)
					if obj == nil {
						return []any{}, nil
					}
					return obj.Value("rows"), nil
				}),
				"kinds": self.Derive([]any{pubW}, func(vals []any) (delta.JsonValue, error) {
					obj, _ := vals[0].(*delta.JsonObject)
					if obj == nil {
						return delta.NewJsonObject(0), nil
					}
					return obj.Value("kinds"), nil
				}),
			},
		}
	}

	if err := h.Serve(
		SessionModelSet,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			session := jsonStr(params, "session")
			return buildProviderSet(self, session, things.AgentCaller(session)), nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	if err := h.Serve(
		NewSessionModelSet,
		host.LocalFactory(func(params *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			workspace := jsonStr(params, "workspace")
			return buildProviderSet(self, workspace, things.AgentsCaller()), nil
		}),
		host.ServeOptions{},
	); err != nil {
		return err
	}

	admitSession := func(params *delta.JsonObject, principal data.Principal, self host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		session := base.SessionId(jsonStr(params, "session"))
		parsed, ok := base.ParsePrincipal(principal)
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("providers: not let in on this session's agent", Message("notInSession")))), nil
		}
		if parsed.Kind == "server" || (parsed.Kind == "worker" && parsed.Session == session) {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf("granted", []any{"worker"})))), nil
		}
		ref := self.Get(base.SessionAccess, delta.JsonObjectOf(
			"session", string(session),
			"callerKey", string(base.CallerKeyOf(principal)),
		))
		return self.Derive([]any{ref.Member("answer")}, func(vals []any) (delta.JsonValue, error) {
			if len(vals) == 0 || vals[0] == nil || base.DecodeSessionAccessAnswer(vals[0]) == nil {
				return host.Deny("providers: not let in on this session's agent", Message("notInSession")), nil
			}
			return host.Allow(delta.JsonObjectOf("granted", []any{})), nil
		}), nil
	}

	if err := h.Serve(
		SessionModels,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			session := jsonStr(params, "session")
			setRef := self.Get(SessionModelSet, delta.JsonObjectOf("session", session))
			defsReg := self.Registry(base.EraseRegistry(ModelDefinitions))
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"complete": self.Derive([]any{setRef.Member("complete")}, func(vals []any) (delta.JsonValue, error) {
						if len(vals) == 0 {
							return false, nil
						}
						return vals[0], nil
					}),
					"providers": self.Derive([]any{setRef.Member("providers")}, func(vals []any) (delta.JsonValue, error) {
						if len(vals) == 0 {
							return []any{}, nil
						}
						return vals[0], nil
					}),
				},
				Methods: map[string]contracts.MethodFunction{
					"definition": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						provider := ProviderID(jsonStr(obj, "provider"))
						model := ModelID(jsonStr(obj, "model"))
						rowsVal, _ := setRef.Member("rows").Value()
						rowsArr, _ := rowsVal.([]any)
						offered := false
						for _, raw := range rowsArr {
							pr, ok := ProviderRowsFromJSON(raw)
							if !ok || pr.Provider != provider {
								continue
							}
							for _, info := range pr.Models {
								if info.Model == model {
									offered = true
									break
								}
							}
							break
						}
						if !offered {
							return nil, NotOfferedError(provider, model)
						}
						kindsVal, _ := setRef.Member("kinds").Value()
						kindsObj, _ := kindsVal.(*delta.JsonObject)
						kindName := jsonStr(kindsObj, string(provider))
						defsMap, _ := defsReg.Value().(*OrderedMap[string, TableItem[ModelDefinitionSource]])
						src, ok := defsMap.Get(kindName)
						if !ok {
							return nil, NotOfferedError(provider, model)
						}
						found, exists, err := src.Value.Definition(ctx, provider, model)
						if err != nil {
							return nil, err
						}
						if !exists || found == nil {
							return nil, NotOfferedError(provider, model)
						}
						return found, nil
					},
					"list": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						q := jsonStr(obj, "query")
						rowsVal, _ := setRef.Member("rows").Value()
						rowsArr, _ := rowsVal.([]any)
						parsed := make([]ProviderRows, 0, len(rowsArr))
						for _, raw := range rowsArr {
							if pr, ok := ProviderRowsFromJSON(raw); ok {
								parsed = append(parsed, pr)
							}
						}
						matched := Filtered(parsed, q)
						out := make([]any, len(matched))
						for i, pr := range matched {
							out[i] = ProviderRowsToJSON(pr)
						}
						return out, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitSession},
	); err != nil {
		return err
	}

	admitPresent := func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		workspace := jsonStr(params, "workspace")
		parsed, ok := base.ParsePrincipal(principal)
		if ok && parsed.Kind == "server" {
			return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
		}
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("providers: not present in this workspace", Message("notPresent")))), nil
		}
		var caller things.Caller
		switch parsed.Kind {
		case "person":
			caller = things.PersonCaller(string(parsed.Person))
		case "worker":
			caller = things.AgentCaller(string(parsed.Session))
		default:
			return host.Expose(state.NewConstant(host.Deny("providers: not present in this workspace", Message("notPresent")))), nil
		}
		ans := answersOf(workspace, caller)
		if _, present := ans[workspace]; !present {
			return host.Expose(state.NewConstant(host.Deny("providers: not present in this workspace", Message("notPresent")))), nil
		}
		return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
	}

	return h.Serve(
		NewSessionModels,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			workspace := jsonStr(params, "workspace")
			setRef := self.Get(NewSessionModelSet, delta.JsonObjectOf("workspace", workspace))
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"complete": self.Derive([]any{setRef.Member("complete")}, func(vals []any) (delta.JsonValue, error) {
						if len(vals) == 0 {
							return false, nil
						}
						return vals[0], nil
					}),
					"providers": self.Derive([]any{setRef.Member("providers")}, func(vals []any) (delta.JsonValue, error) {
						if len(vals) == 0 {
							return []any{}, nil
						}
						return vals[0], nil
					}),
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitPresent},
	)
}

type heldProviderModels struct {
	ref    *host.Reference
	cancel context.CancelFunc
	name   *string
	models []ModelInfo
	hasM   bool
}

// providerHolding tracks the model providers with Use tick (nearest last, ties by id),
// holds each provider's ModelProviderModels, and publishes monotonically.
// Upstream: apps/p4/plugins/providers/session-models.ts:155-269.
type providerHolding struct {
	host host.Host
	out  state.Writable[any]
	ctx  context.Context

	mu        sync.Mutex
	providers []ProviderID
	kinds     map[ProviderID]string
	synced    bool
	held      map[ProviderID]*heldProviderModels
	ended     bool
}

func newProviderHolding(hh host.Host, out state.Writable[any], ctx context.Context) *providerHolding {
	return &providerHolding{
		host:  hh,
		out:   out,
		ctx:   ctx,
		kinds: make(map[ProviderID]string),
		held:  make(map[ProviderID]*heldProviderModels),
	}
}

func (ph *providerHolding) sync(answers map[string]*things.Answer) {
	ph.mu.Lock()
	defer ph.mu.Unlock()
	if ph.ended {
		return
	}
	ph.synced = true

	type candidate struct {
		id    ProviderID
		kind  string
		depth int
	}
	var list []candidate
	for thingID, ans := range answers {
		if ans == nil {
			continue
		}
		if ans.Implements != ModelProviderV1.Name {
			continue
		}
		if !slices.Contains(ans.Ticks, "use") {
			continue
		}
		list = append(list, candidate{id: ProviderID(thingID), kind: ans.Kind, depth: ans.Depth})
	}
	// Nearest last (descending depth), ties broken by provider ID ascending.
	slices.SortFunc(list, func(a, b candidate) int {
		if a.depth != b.depth {
			return b.depth - a.depth
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})

	ph.providers = make([]ProviderID, len(list))
	ph.kinds = make(map[ProviderID]string, len(list))
	wanted := make(map[ProviderID]bool, len(list))
	for i, c := range list {
		ph.providers[i] = c.id
		ph.kinds[c.id] = c.kind
		wanted[c.id] = true
	}

	for id, hpm := range ph.held {
		if wanted[id] {
			continue
		}
		hpm.cancel()
		if hpm.ref != nil {
			hpm.ref.Release()
		}
		delete(ph.held, id)
	}
	for _, id := range ph.providers {
		if _, ok := ph.held[id]; !ok {
			ph.held[id] = ph.holdLocked(id)
		}
	}
	ph.publishLocked()
}

func (ph *providerHolding) holdLocked(provider ProviderID) *heldProviderModels {
	hctx, cancel := context.WithCancel(ph.ctx)
	hpm := &heldProviderModels{cancel: cancel}
	if ph.host == nil {
		return hpm
	}
	go func() {
		ref, err := ph.host.Get(hctx, ModelProviderModels, delta.JsonObjectOf("provider", string(provider)), host.GetOptions{})
		if err != nil {
			return
		}
		ph.mu.Lock()
		if ph.ended || ph.held[provider] != hpm {
			ph.mu.Unlock()
			ref.Release()
			return
		}
		hpm.ref = ref
		ph.mu.Unlock()

		// Watch providerName and models.
		go ph.watchMember(hctx, ref.Member("providerName"), func(v delta.JsonValue) {
			s, _ := v.(string)
			ph.mu.Lock()
			if !ph.ended && ph.held[provider] == hpm {
				hpm.name = &s
				ph.publishLocked()
			}
			ph.mu.Unlock()
		})
		go ph.watchMember(hctx, ref.Member("models"), func(v delta.JsonValue) {
			arr, _ := v.([]any)
			models := make([]ModelInfo, 0, len(arr))
			for _, item := range arr {
				if info, ok := ModelInfoFromJSON(item); ok {
					models = append(models, info)
				}
			}
			ph.mu.Lock()
			if !ph.ended && ph.held[provider] == hpm {
				hpm.models = models
				hpm.hasM = true
				ph.publishLocked()
			}
			ph.mu.Unlock()
		})
	}()
	return hpm
}

func (ph *providerHolding) watchMember(ctx context.Context, member *host.ReferenceMember, onVal func(delta.JsonValue)) {
	w, err := member.Watch(ctx)
	if err != nil {
		return
	}
	defer func() { _, _ = w.Stop() }()
	if ctx.Err() != nil {
		return
	}
	onVal(w.Value())
	if !chord.StartUnlessEnded(func() {
		w.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
			if call.Kind == chord.WatchCallValue {
				onVal(call.Value)
			}
			return nil
		})
	}) {
		return
	}
	<-ctx.Done()
}

func (ph *providerHolding) readyLocked(id ProviderID) bool {
	hpm := ph.held[id]
	return hpm != nil && hpm.name != nil && hpm.hasM
}

func (ph *providerHolding) publishLocked() {
	if ph.ended {
		return
	}
	before, _ := ph.out.Value().(*delta.JsonObject)
	var beforeProviders map[ProviderID]bool
	if before != nil {
		if arr, ok := before.Value("providers").([]any); ok {
			beforeProviders = make(map[ProviderID]bool, len(arr))
			for _, p := range arr {
				if s, ok := p.(string); ok {
					beforeProviders[ProviderID(s)] = true
				}
			}
		}
	}
	pending := !ph.synced
	if !pending {
		for _, id := range ph.providers {
			if !ph.readyLocked(id) {
				pending = true
				break
			}
		}
	}
	outProviders := make([]any, 0, len(ph.providers))
	outRows := make([]any, 0, len(ph.providers))
	for _, id := range ph.providers {
		if (pending && !beforeProviders[id]) || !ph.readyLocked(id) {
			continue
		}
		hpm := ph.held[id]
		outProviders = append(outProviders, string(id))
		outRows = append(outRows, ProviderRowsToJSON(ProviderRows{
			Provider:     id,
			ProviderName: *hpm.name,
			Models:       hpm.models,
		}))
	}
	kindsObj := delta.NewJsonObject(len(ph.kinds))
	for id, k := range ph.kinds {
		kindsObj.Set(string(id), k)
	}
	_ = ph.out.Set(delta.JsonObjectOf(
		"complete", !pending,
		"providers", outProviders,
		"rows", outRows,
		"kinds", kindsObj,
	))
}

func (ph *providerHolding) release() {
	ph.mu.Lock()
	defer ph.mu.Unlock()
	ph.ended = true
	for _, hpm := range ph.held {
		hpm.cancel()
		if hpm.ref != nil {
			hpm.ref.Release()
		}
	}
	clear(ph.held)
}
