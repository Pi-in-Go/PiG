package roamproviders

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// EnvLogins is the server local contract `pi.providers.env-logins` v1 (untraced):
// exposes the environment variables model providers follow, key change updates,
// and which variables are not currently followed.
// Upstream: apps/p4/plugins/providers/contract.server.ts & env-logins.ts.
var EnvLogins = mustLocalContract(PluginID("env-logins"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("variables", contracts.NewMethod(contracts.Obj(), contracts.Arr(contracts.Str()))),
		contracts.Mem("keyChanged", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("variable", contracts.Str()),
				contracts.Prop("key", contracts.Str(contracts.Min(1))),
			),
			contracts.Bool(),
		)),
		contracts.Mem("notFollowed", contracts.NewMethod(
			contracts.Obj(contracts.Prop("variables", contracts.Arr(contracts.Str()))),
		)),
	},
})

// ServeEnvLogins serves EnvLogins on h over ModelProviderStore (untraced because
// keyChanged arguments carry secret keys).
// Upstream: apps/p4/plugins/providers/env-logins.ts:10-24.
func ServeEnvLogins(h host.FacetHost) error {
	return h.Serve(
		EnvLogins,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			storeRef := self.Get(ModelProviderStore, delta.NewJsonObject(0))
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"variables": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return storeRef.Call("variables", args, ctx)
					},
					"keyChanged": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return storeRef.Call("keyChanged", args, ctx)
					},
					"notFollowed": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						return storeRef.Call("setNotFollowed", args, ctx)
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}
