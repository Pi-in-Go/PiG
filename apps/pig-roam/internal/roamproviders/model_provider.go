package roamproviders

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ModelProviderType describes a built-in pi-ai provider served by a kind.
type ModelProviderType struct {
	ProviderType ProviderTypeID
	Name         string
	Load         func() (*ai.ModelsProvider, error)
}

// ModelDefinitionSource resolves a single model definition for a Thing kind.
type ModelDefinitionSource struct {
	Kind       string
	Definition func(ctx context.Context, provider ProviderID, model ModelID) (delta.JsonValue, bool, error)
}

// ModelDefinitions is the server registry `pi.providers.model-definitions` v1.
var ModelDefinitions = mustRegistry[[]ModelDefinitionSource, *providers.OrderedMap[string, providers.TableItem[ModelDefinitionSource]]](
	PluginID("model-definitions"), 1,
)

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("roamproviders: define registry %s: %v", name, err))
	}
	return r
}

// BuiltInKindOptions configures ServeBuiltInKind.
type BuiltInKindOptions struct {
	OnHost func(host.Host)
}

// SourceInfo converts a stored LoginSource and live notFollowed variable list
// into the public LoginSourceInfo state exposed on every built-in kind.
// Upstream: apps/p4/plugins/providers/model-provider.ts:82-85.
func SourceInfo(source roamauth.LoginSource, notFollowed []string) LoginSourceInfo {
	if source.Kind == "env" {
		return LoginSourceInfo{
			Kind:     "env",
			Variable: source.Variable,
			Followed: !slices.Contains(notFollowed, source.Variable),
		}
	}
	return LoginSourceInfo{Kind: "stored"}
}

func loginSourceInfoToJSON(info LoginSourceInfo) *delta.JsonObject {
	if info.Kind == "env" {
		return delta.JsonObjectOf(
			"kind", "env",
			"variable", info.Variable,
			"followed", info.Followed,
		)
	}
	return delta.JsonObjectOf("kind", "stored")
}

// ServeBuiltInKind serves built-in model provider kind `kind` of pi-ai's
// provider `ptype` (its sign-in flow is named as the kind) and registers
// making/deleted hooks on `world` when non-nil.
// Upstream: apps/p4/plugins/providers/model-provider.ts:28-108.
func ServeBuiltInKind(
	h host.FacetHost,
	kind *things.ThingKind,
	ptype ModelProviderType,
	world *things.World,
	opts ...BuiltInKindOptions,
) error {
	flow := roamauth.FlowOf(kind.Name)
	var opt BuiltInKindOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	var hostMu sync.RWMutex
	var cachedHost host.Host
	captureHost := func(hh host.Host) {
		if hh == nil {
			return
		}
		hostMu.Lock()
		cachedHost = hh
		hostMu.Unlock()
		if opt.OnHost != nil {
			opt.OnHost(hh)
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
				if byPerson == "" || attempt == "" {
					return InvalidArgsError(fmt.Sprintf("providers: a person signs in to %s", flow), Message("noAttempt"))
				}
				ctx := context.Background()
				storeRef, err := hh.Get(ctx, ModelProviderStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer storeRef.Release()
				_, err = storeRef.Call("create", delta.JsonObjectOf(
					"provider", thingID,
					"providerType", string(ptype.ProviderType),
					"person", byPerson,
					"flow", string(flow),
					"attempt", attempt,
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
		callerObj := principalCallerJSON(parsed)
		if world == nil || parsed.Kind == "server" {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
				"caller", callerObj,
				"name", ptype.Name,
				"granted", []any{"read", "use", "manage"},
			)))), nil
		}
		caller, ok := thingsCallerFromPrincipal(parsed)
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("providers: not allowed"))), nil
		}
		workspace := jsonStr(params, "workspace")
		thingID := jsonStr(params, "thing")
		dec := world.AdmitThing(caller, workspace, thingID, kind.Name, 2)
		if !dec.Allowed || dec.Admitted == nil {
			reason := "providers: not allowed"
			if dec.Err != nil {
				reason = dec.Err.Error()
			}
			return host.Expose(state.NewConstant(host.Deny(reason))), nil
		}
		granted := make([]any, 0, 3)
		for _, t := range dec.Admitted.Granted {
			switch t {
			case "read", "use", "manage":
				granted = append(granted, t)
			}
		}
		name := dec.Admitted.Name
		if name == "" {
			name = ptype.Name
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
				"providerType", string(ptype.ProviderType),
			))
			rowQuery := self.LiveQuery(storeRef.Queries("rows")["one"], delta.JsonObjectOf("provider", string(provider)), 1)

			info := self.Derive([]any{rowQuery, accountRef.Member("account")}, func(vals []any) (delta.JsonValue, error) {
				found := firstRowObj(vals[0])
				accObj, _ := vals[1].(*delta.JsonObject)
				method := string(SignInMethodAPIKey)
				status := string(ProviderStatusSignInAgain)
				if found != nil {
					if m := jsonStr(found, "method"); m != "" {
						method = m
					}
					if s := jsonStr(found, "status"); s != "" {
						status = s
					}
				}
				models := []any{}
				if accObj != nil {
					if infos, ok := accObj.Value("infos").([]any); ok {
						models = infos
					}
				}
				return delta.JsonObjectOf(
					"providerType", string(ptype.ProviderType),
					"providerName", ptype.Name,
					"method", method,
					"status", status,
					"models", models,
				), nil
			})

			source := self.Derive([]any{rowQuery, storeRef.Member("notFollowed")}, func(vals []any) (delta.JsonValue, error) {
				found := firstRowObj(vals[0])
				src := roamauth.LoginSource{Kind: "stored"}
				if found != nil {
					if srcObj, ok := found.Value("source").(*delta.JsonObject); ok && srcObj != nil {
						if k := jsonStr(srcObj, "kind"); k != "" {
							src.Kind = k
							src.Variable = jsonStr(srcObj, "variable")
						}
					}
				}
				var notFollowed []string
				if nfArr, ok := vals[1].([]any); ok {
					for _, raw := range nfArr {
						if s, ok := raw.(string); ok {
							notFollowed = append(notFollowed, s)
						}
					}
				}
				return loginSourceInfoToJSON(SourceInfo(src, notFollowed)), nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name":   host.Expose(state.NewConstant(delta.JsonValue(ptype.Name))),
					"info":   info,
					"source": source,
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
						obj, _ := args.(*delta.JsonObject)
						attempt := jsonStr(obj, "attempt")
						_, err := storeRef.Call("replace", delta.JsonObjectOf(
							"provider", string(provider),
							"providerType", string(ptype.ProviderType),
							"person", string(parsed.Person),
							"flow", string(flow),
							"attempt", attempt,
						), ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitKind},
	)
}

func firstRowObj(v any) *delta.JsonObject {
	rowObj, _ := v.(*delta.JsonObject)
	if rowObj == nil {
		return nil
	}
	rowsArr, _ := rowObj.Value("rows").([]any)
	if len(rowsArr) == 0 {
		return nil
	}
	found, _ := rowsArr[0].(*delta.JsonObject)
	return found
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

func principalCallerJSON(parsed base.P4Principal) *delta.JsonObject {
	switch parsed.Kind {
	case "person":
		return delta.JsonObjectOf("kind", "person", "person", string(parsed.Person))
	case "worker":
		return delta.JsonObjectOf("kind", "agent", "session", string(parsed.Session))
	default:
		return delta.JsonObjectOf("kind", "server")
	}
}

func thingsCallerFromPrincipal(parsed base.P4Principal) (things.Caller, bool) {
	switch parsed.Kind {
	case "person":
		return things.PersonCaller(string(parsed.Person)), true
	case "worker":
		return things.AgentCaller(string(parsed.Session)), true
	default:
		return things.Caller{}, false
	}
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}
