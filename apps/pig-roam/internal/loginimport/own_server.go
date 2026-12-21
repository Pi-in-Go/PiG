package loginimport

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// EnvFollower is the follower ID used by login-import when subscribing to ShellEnv.
// Upstream: apps/p4/plugins/login-import/own.server.ts:7.
var EnvFollower = PluginID("env-logins")

// EnvFollow is the server-only local contract `p4.login-import.env-follow` v1.
// Upstream: apps/p4/plugins/login-import/own.server.ts:17-25.
var EnvFollow = mustLocalContract(PluginID("env-follow"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("refresh", contracts.NewMethod(contracts.Obj())),
		contracts.Mem("changed", contracts.NewMethod(contracts.Obj(
			contracts.Prop("variable", contracts.Str()),
			contracts.Prop("value", contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})),
		))),
		contracts.Mem("notFollowed", contracts.NewMethod(contracts.Obj(
			contracts.Prop("variables", contracts.Arr(contracts.Str())),
		))),
	},
})

// EnvLogins is the local contract `p4.providers.env-logins` v1 consumed by
// login-import's EnvFollow to sync environment-backed provider logins.
// Upstream: apps/p4/plugins/providers/contract.server.ts:68-76.
var EnvLogins = mustLocalContract(providers.PluginID("env-logins"), contracts.LocalDeclaration{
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
		contracts.Mem("notFollowed", contracts.NewMethod(contracts.Obj(
			contracts.Prop("variables", contracts.Arr(contracts.Str())),
		))),
	},
})

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("loginimport: declare local contract %s: %v", name, err))
	}
	return c
}
