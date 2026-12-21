package loginimport

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// FoundSourceKind discriminates where a key was discovered.
type FoundSourceKind string

const (
	FoundSourceEnv FoundSourceKind = "env"
	FoundSourcePi  FoundSourceKind = "pi"
)

// FoundSource identifies where an API key was found: an environment variable
// (`kind: "env"`, `variable`) or pi's auth.json (`kind: "pi"`).
// Upstream: apps/p4/plugins/login-import/own.ts:13-16.
type FoundSource struct {
	Kind     FoundSourceKind `json:"kind"`
	Variable string          `json:"variable,omitempty"`
}

// FoundRow is one deduplicated API key candidate returned by find (never carrying the secret).
// Upstream: apps/p4/plugins/login-import/own.ts:23-31.
type FoundRow struct {
	Row          string                   `json:"row"`
	ProviderType providers.ProviderTypeID `json:"providerType"`
	Last4        string                   `json:"last4"`
	Sources      []FoundSource            `json:"sources"`
}

// HeldKind discriminates the outcome of holding a found row.
type HeldKind string

const (
	HeldKindHeld    HeldKind = "held"
	HeldKindRefused HeldKind = "refused"
)

// Held describes the outcome of holding a row picked from find.
// Upstream: apps/p4/plugins/login-import/own.ts:37-43.
type Held struct {
	Kind    HeldKind `json:"kind"`
	Row     string   `json:"row"`
	Attempt string   `json:"attempt,omitempty"`
	Reason  string   `json:"reason,omitempty"`
}

// Schemas matching apps/p4/plugins/login-import/own.ts:13-40.
var (
	FoundSourceSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("env")), contracts.Prop("variable", contracts.Str())),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("pi"))),
	})

	FoundRowSchema = contracts.Obj(
		contracts.Prop("row", contracts.Str()),
		contracts.Prop("providerType", contracts.Str()),
		contracts.Prop("last4", contracts.Str()),
		contracts.Prop("sources", contracts.Arr(FoundSourceSchema)),
	)

	HeldSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("held")),
			contracts.Prop("row", contracts.Str()),
			contracts.Prop("attempt", contracts.Str()),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("refused")),
			contracts.Prop("row", contracts.Str()),
			contracts.Prop("reason", contracts.OneOf("gone")),
		),
	})
)

// LoginImport is the owner-only remote contract `p4.login-import.import` v2.
// Upstream: apps/p4/plugins/login-import/own.ts:52-64.
var LoginImport = mustRemoteContract(PluginID("import"), contracts.RemoteDeclaration{
	Version: 2,
	Params:  contracts.Params{},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: new(contracts.Obj()),
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("find", contracts.NewMethod(contracts.Obj(), contracts.Arr(FoundRowSchema))),
		contracts.Meth("hold", contracts.NewMethod(
			contracts.Obj(contracts.Prop("rows", contracts.Arr(contracts.Str()))),
			contracts.Arr(HeldSchema),
		)),
		contracts.Meth("made", contracts.NewMethod(contracts.Obj())),
	},
})

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("loginimport: declare remote contract %s: %v", name, err))
	}
	return c
}
