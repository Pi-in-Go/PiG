package roamsignin

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

const minePageSize = 50

// MySignIn is one row of MySignIns.list (never exposing Subject or Principal).
// Upstream: apps/p4/plugins/sign-in/contract.ts:35-46.
type MySignIn = signin.MySignIn

// MySignIns is the remote contract `pi.sign-in.mine` v1.
// Upstream: apps/p4/plugins/sign-in/contract.ts:54-65.
var MySignIns = mustRemoteContract(PluginID("mine"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{},
	HostAddress: serverHostAddress,
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("list", contracts.ListOf(signin.MySignInSchema)),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("more", contracts.NewMethod()),
		contracts.Meth("revoke", contracts.NewMethod(
			contracts.Obj(contracts.Prop("signIn", contracts.Str())),
			contracts.Bool(),
		)),
	},
})

func serverHostAddress(_ *delta.JsonObject) (contracts.Address, error) {
	return base.ServerAddress(), nil
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roamsignin: declare remote contract %s: %v", name, err))
	}
	return c
}

// ShownMySignIn maps a SignInRow to a MySignIn row (stripping Subject and Principal)
// and resolving its provider's live title from `providers` (omitted when absent).
// Upstream: apps/p4/plugins/sign-in/mine.ts:37-41.
func ShownMySignIn(row signin.SignInRow, providers map[string]signin.SignInProvider) MySignIn {
	out := MySignIn{
		SignIn:     row.SignIn,
		Provider:   row.Provider,
		Label:      row.Label,
		Kind:       row.Kind,
		CreatedAt:  row.CreatedAt,
		LastUsedAt: row.LastUsedAt,
	}
	if p, ok := providers[row.Provider]; ok {
		title := p.Title
		out.Via = &title
	}
	return out
}

// MineOptions configures ServeMine.
type MineOptions struct {
	// OnSignInsChanged optionally subscribes to store mutations; returns an unsubscribe func.
	WatchSignIns func(onChange func()) func()
	// Providers optionally supplies the live provider map if SignInProvidersRegistry is not served.
	Providers func() map[string]signin.SignInProvider
}

// ServeMine serves MySignIns (`pi.sign-in.mine` v1) on h.
// Refuses non-person principals (workers, server) with Chord CodeForbidden.
// Pages a person's sign-ins 50 at a time ordered by lastUsedAt DESC, resolving
// `via` dynamically from registered sign-in providers.
// Upstream: apps/p4/plugins/sign-in/mine.ts:11-41.
func ServeMine(h host.FacetHost, opts ...MineOptions) error {
	var opt MineOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	return h.Serve(
		MySignIns,
		host.RemoteFactory(func(_ *delta.JsonObject, principal data.Principal, plain host.Self) (contracts.MembersImplementation, error) {
			parsed, ok := base.ParsePrincipal(principal)
			if !ok || parsed.Kind != "person" || parsed.Person == "" {
				return contracts.MembersImplementation{}, data.NewChordError(data.ChordErrorInit{
					Code:    data.CodeForbidden,
					Message: "sign-in: MySignIns is a person's own",
				}, nil)
			}
			person := string(parsed.Person)
			signInsRef := plain.Get(signin.SignIns, delta.NewJsonObject(0))
			var providersReg *registries.RegistryValueSource
			if opt.Providers == nil {
				providersReg = plain.Registry(base.EraseRegistry(signin.SignInProvidersRegistry))
			}

			var mu sync.Mutex
			limit := minePageSize
			listW := plain.Writable(delta.JsonObjectOf("rows", []any{}, "moreAfter", false))

			refresh := func(ctx context.Context) {
				mu.Lock()
				curLimit := limit
				mu.Unlock()

				ofPerson := signInsRef.Queries("rows")["ofPersonByLastUse"]
				if ofPerson == nil {
					return
				}
				page, err := ofPerson.Page(delta.JsonObjectOf("person", person), int64(curLimit+1), ctx, contracts.QueryPageOptions{})
				if err != nil {
					return
				}
				var byName map[string]signin.SignInProvider
				if opt.Providers != nil {
					byName = opt.Providers()
				} else if providersReg != nil {
					byName, _ = providersReg.Value().(map[string]signin.SignInProvider)
				}

				moreAfter := len(page.Items) > curLimit
				count := len(page.Items)
				if count > curLimit {
					count = curLimit
				}
				rowsJSON := make([]any, 0, count)
				for i := 0; i < count; i++ {
					obj, _ := page.Items[i].(*delta.JsonObject)
					if obj == nil {
						continue
					}
					row := signInRowFromJSON(obj)
					shown := ShownMySignIn(row, byName)
					rowsJSON = append(rowsJSON, mySignInToJSON(shown))
				}
				_ = listW.Set(delta.JsonObjectOf("rows", rowsJSON, "moreAfter", moreAfter))
			}

			plain.Open(
				func(ctx context.Context) (any, error) {
					refresh(ctx)
					var unsub func()
					if opt.WatchSignIns != nil {
						unsub = opt.WatchSignIns(func() { refresh(context.Background()) })
					}
					return unsub, nil
				},
				func(v any, _ host.NativeCloseReason, _ context.Context) error {
					if unsub, ok := v.(func()); ok && unsub != nil {
						unsub()
					}
					return nil
				},
			)

			var listState chord.Watchable[delta.JsonValue]
			if providersReg != nil {
				listState = plain.Derive([]any{listW, providersReg}, func(vals []any) (delta.JsonValue, error) {
					obj, _ := vals[0].(*delta.JsonObject)
					if obj == nil {
						return delta.JsonObjectOf("rows", []any{}, "moreAfter", false), nil
					}
					byName, _ := vals[1].(map[string]signin.SignInProvider)
					rawRows, _ := obj.Value("rows").([]any)
					rebuilt := make([]any, 0, len(rawRows))
					for _, raw := range rawRows {
						ro, _ := raw.(*delta.JsonObject)
						if ro == nil {
							continue
						}
						prov := jsonStr(ro, "provider")
						cp := delta.JsonObjectOf(
							"signIn", jsonStr(ro, "signIn"),
							"provider", prov,
							"label", jsonStr(ro, "label"),
							"kind", jsonStr(ro, "kind"),
							"createdAt", jsonInt64(ro, "createdAt"),
							"lastUsedAt", jsonInt64(ro, "lastUsedAt"),
						)
						if p, ok := byName[prov]; ok {
							cp.Set("via", messageDataToJSON(p.Title))
						}
						rebuilt = append(rebuilt, cp)
					}
					moreAfter, _ := obj.Value("moreAfter").(bool)
					return delta.JsonObjectOf("rows", rebuilt, "moreAfter", moreAfter), nil
				})
			} else {
				listState = host.Expose(listW)
			}

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"list": listState,
				},
				Methods: map[string]contracts.MethodFunction{
					"more": func(_ delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						mu.Lock()
						limit += minePageSize
						mu.Unlock()
						refresh(ctx)
						return nil, nil
					},
					"revoke": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						signInID := jsonStr(obj, "signIn")
						res, err := signInsRef.Call("revoke", delta.JsonObjectOf(
							"person", person,
							"signIn", signInID,
						), ctx)
						if err != nil {
							return nil, err
						}
						refresh(ctx)
						return res, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func signInRowFromJSON(obj *delta.JsonObject) signin.SignInRow {
	var principal base.P4Principal
	if pObj, ok := obj.Value("principal").(*delta.JsonObject); ok && pObj != nil {
		if parsed, ok := base.ParsePrincipal(pObj); ok {
			principal = parsed
		}
	}
	return signin.SignInRow{
		SignIn:     base.SignInId(jsonStr(obj, "signIn")),
		Provider:   jsonStr(obj, "provider"),
		Subject:    jsonStr(obj, "subject"),
		Label:      jsonStr(obj, "label"),
		Kind:       signin.SignInKind(jsonStr(obj, "kind")),
		Principal:  principal,
		CreatedAt:  jsonInt64(obj, "createdAt"),
		LastUsedAt: jsonInt64(obj, "lastUsedAt"),
	}
}

func mySignInToJSON(m MySignIn) *delta.JsonObject {
	obj := delta.JsonObjectOf(
		"signIn", string(m.SignIn),
		"provider", m.Provider,
		"label", m.Label,
		"kind", string(m.Kind),
		"createdAt", m.CreatedAt,
		"lastUsedAt", m.LastUsedAt,
	)
	if m.Via != nil {
		obj.Set("via", messageDataToJSON(*m.Via))
	}
	return obj
}

func jsonStr(obj *delta.JsonObject, key string) string {
	if obj == nil {
		return ""
	}
	s, _ := obj.Value(key).(string)
	return s
}

func jsonInt64(obj *delta.JsonObject, key string) int64 {
	if obj == nil {
		return 0
	}
	switch v := obj.Value(key).(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}

var _ = slices.Clone[[]any]
