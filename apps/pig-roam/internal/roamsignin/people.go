package roamsignin

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// PersonSignIns summarizes one person's active sign-ins for owners.
// Upstream: apps/p4/plugins/sign-in/contract.ts:68-71.
type PersonSignIns struct {
	Person     base.PersonId `json:"person"`
	Count      int           `json:"count"`
	LastUsedAt int64         `json:"lastUsedAt"`
}

// PersonSignInsSchema is the Chord schema for PersonSignIns.
var PersonSignInsSchema = contracts.Obj(
	contracts.Prop("person", contracts.Str()),
	contracts.Prop("count", contracts.Int(contracts.Min(1))),
	contracts.Prop("lastUsedAt", contracts.Num()),
)

// PeopleSignIns is the remote contract `pi.sign-in.people` v2.
// Upstream: apps/p4/plugins/sign-in/contract.ts:78-93.
var PeopleSignIns = mustRemoteContract(PluginID("people"), contracts.RemoteDeclaration{
	Version:     2,
	Params:      contracts.Params{},
	HostAddress: serverHostAddress,
	Admission:   new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("people", contracts.WhileFollowed(contracts.Arr(PersonSignInsSchema))),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("endSignIns", contracts.NewMethod(contracts.Obj(contracts.Prop("person", contracts.Str())))),
	},
})

// CountedByPerson groups `rows` by person principal, counting sign-ins and keeping
// the latest `lastUsedAt`, sorted ascending by person id.
// Upstream: apps/p4/plugins/sign-in/people.ts:41-56.
func CountedByPerson(rows []signin.SignInRow) []PersonSignIns {
	byPerson := make(map[base.PersonId]PersonSignIns)
	for _, r := range rows {
		if r.Principal.Kind != "person" || r.Principal.Person == "" {
			continue
		}
		p := r.Principal.Person
		seen, ok := byPerson[p]
		lastUsed := r.LastUsedAt
		if ok && seen.LastUsedAt > lastUsed {
			lastUsed = seen.LastUsedAt
		}
		byPerson[p] = PersonSignIns{
			Person:     p,
			Count:      seen.Count + 1,
			LastUsedAt: lastUsed,
		}
	}
	out := make([]PersonSignIns, 0, len(byPerson))
	for _, v := range byPerson {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b PersonSignIns) int {
		return strings.Compare(string(a.Person), string(b.Person))
	})
	return out
}

// PeopleOptions configures ServePeople.
type PeopleOptions struct {
	IsOwner             func(ctx context.Context, person base.PersonId) bool
	OwnerAccessContract *contracts.Contract
	WatchSignIns        func(onChange func()) func()
}

// ServePeople serves PeopleSignIns (`pi.sign-in.people` v2) on h, admitting
// only owners and refusing `endSignIns` for owners with `ownerNotSignedOut`.
// Upstream: apps/p4/plugins/sign-in/people.ts:13-38.
func ServePeople(h host.FacetHost, opts ...PeopleOptions) error {
	var opt PeopleOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	admitOwner := func(_ *delta.JsonObject, principal data.Principal, self host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		parsed, ok := base.ParsePrincipal(principal)
		if !ok || parsed.Kind != "person" || parsed.Person == "" {
			return host.Expose(state.NewConstant(host.Deny("sign-in: owners only"))), nil
		}
		if opt.IsOwner != nil {
			if !opt.IsOwner(context.Background(), parsed.Person) {
				return host.Expose(state.NewConstant(host.Deny("sign-in: owners only"))), nil
			}
			return host.Expose(state.NewConstant(host.Allow(delta.NewJsonObject(0)))), nil
		}
		if opt.OwnerAccessContract == nil {
			return host.Expose(state.NewConstant(host.Deny("sign-in: owners only"))), nil
		}
		ref := self.Get(opt.OwnerAccessContract, delta.JsonObjectOf("callerKey", string(base.CallerKeyOf(principal))))
		return self.Derive([]any{ref.Member("owner")}, func(vals []any) (delta.JsonValue, error) {
			if len(vals) > 0 && vals[0] == true {
				return host.Allow(delta.NewJsonObject(0)), nil
			}
			return host.Deny("sign-in: owners only"), nil
		}), nil
	}

	return h.Serve(
		PeopleSignIns,
		host.AdmittedFactory(func(_ *delta.JsonObject, _ data.Principal, _ host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			signInsRef := self.Get(signin.SignIns, delta.NewJsonObject(0))
			peopleW := self.Writable(delta.JsonValue([]any{}))

			refresh := func(ctx context.Context) {
				allQuery := signInsRef.Queries("rows")["all"]
				if allQuery == nil {
					return
				}
				var rows []signin.SignInRow
				var after *string
				for {
					var pageOpts contracts.QueryPageOptions
					if after != nil {
						pageOpts.After = after
					}
					page, err := allQuery.Page(delta.NewJsonObject(0), 200, ctx, pageOpts)
					if err != nil {
						return
					}
					for _, item := range page.Items {
						if obj, ok := item.(*delta.JsonObject); ok && obj != nil {
							rows = append(rows, signInRowFromJSON(obj))
						}
					}
					if page.Next == nil || *page.Next == "" {
						break
					}
					after = page.Next
				}
				counted := CountedByPerson(rows)
				out := make([]any, len(counted))
				for i, c := range counted {
					out[i] = delta.JsonObjectOf(
						"person", string(c.Person),
						"count", c.Count,
						"lastUsedAt", c.LastUsedAt,
					)
				}
				_ = peopleW.Set(out)
			}

			self.Open(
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

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"people": self.Derive([]any{peopleW}, func(vals []any) (delta.JsonValue, error) {
						if len(vals) == 0 || vals[0] == nil {
							return []any{}, nil
						}
						return vals[0], nil
					}),
				},
				Methods: map[string]contracts.MethodFunction{
					"endSignIns": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj, _ := args.(*delta.JsonObject)
						person := base.PersonId(jsonStr(obj, "person"))
						isOwner := false
						if opt.IsOwner != nil {
							isOwner = opt.IsOwner(ctx, person)
						} else if opt.OwnerAccessContract != nil {
							callerKey := string(base.CallerKeyOf(base.PersonPrincipal(person, "", "")))
							acc := self.Get(opt.OwnerAccessContract, delta.JsonObjectOf("callerKey", callerKey))
							if v, err := acc.Member("owner").Value(); err == nil && v == true {
								isOwner = true
							}
						}
						if isOwner {
							return nil, data.NewChordError(data.ChordErrorInit{
								Code:    data.CodeInvalid,
								Message: fmt.Sprintf("sign-in: %s is an owner", person),
								Details: delta.JsonObjectOf("kind", "args", "message", messageDataToJSON(Message("ownerNotSignedOut"))),
							}, nil)
						}
						if _, err := signInsRef.Call("revokeOf", delta.JsonObjectOf("persons", []any{string(person)}), ctx); err != nil {
							return nil, err
						}
						refresh(ctx)
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admitOwner},
	)
}
