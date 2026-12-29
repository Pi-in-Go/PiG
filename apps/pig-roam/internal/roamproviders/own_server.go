package roamproviders

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// DeviceID is this Pi's OAuth device id (`pi.providers.device`).
// Upstream: apps/p4/plugins/providers/own.server.ts:55-57.
type DeviceID string

// ModelProviderRow is a model provider as its server holders read it (never the credential).
// Upstream: apps/p4/plugins/providers/own.server.ts:42-52.
type ModelProviderRow struct {
	Provider     ProviderID         `json:"provider"`
	ProviderType ProviderTypeID     `json:"providerType"`
	Method       SignInMethod       `json:"method"`
	Status       ProviderStatus     `json:"status"`
	Models       []ModelID          `json:"models"` // nil means all models of providerType
	Source       roamauth.LoginSource `json:"source"`
}

// ProviderChange is a conditional provider metadata update while the row still
// selects the writer's Secrets token.
// Upstream: apps/p4/plugins/providers/own.server.ts:60-68.
type ProviderChange struct {
	Method   *SignInMethod `json:"method,omitempty"`
	Holder   *string       `json:"holder,omitempty"`
	FailedAt *int64        `json:"failedAt,omitempty"`
	Models   *[]ModelID    `json:"models,omitempty"`
}

// ProviderSignIn is the attempt input a Provider Make or Manage operation passes to the store.
// Upstream: apps/p4/plugins/providers/own.server.ts:71-80.
type ProviderSignIn struct {
	Provider     ProviderID       `json:"provider"`
	ProviderType ProviderTypeID   `json:"providerType"`
	Person       roamauth.PersonID  `json:"person"`
	Attempt      roamauth.AttemptID `json:"attempt"`
	Flow         roamauth.FlowName  `json:"flow"`
}

// ProviderSet is the computed list of model providers reaching some agents.
// Upstream: apps/p4/plugins/providers/own.server.ts:137-145.
type ProviderSet struct {
	Complete  bool                  `json:"complete"`
	Providers []ProviderID          `json:"providers"`
	Rows      []ProviderRows        `json:"rows"`
	Kinds     map[ProviderID]string `json:"kinds"`
}

// Server-private schemas matching upstream apps/p4/plugins/providers/own.server.ts.
var (
	ModelProviderRowSchema = contracts.Obj(
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("providerType", contracts.Str()),
		contracts.Prop("method", SignInMethodSchema),
		contracts.Prop("status", StatusSchema),
		contracts.Prop("models", contracts.Union([]contracts.Schema{contracts.Arr(contracts.Str()), contracts.Nul()})),
		contracts.Prop("source", roamauth.LoginSourceSchema),
	)

	ProviderChangeSchema = contracts.Obj(
		contracts.Prop("method", contracts.Opt(SignInMethodSchema)),
		contracts.Prop("holder", contracts.Opt(contracts.Str())),
		contracts.Prop("failedAt", contracts.Opt(contracts.Num())),
		contracts.Prop("models", contracts.Opt(contracts.Union([]contracts.Schema{contracts.Arr(contracts.Str()), contracts.Nul()}))),
	)

	ProviderSignInInputSchema = contracts.Obj(
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("providerType", contracts.Str()),
		contracts.Prop("person", contracts.Str()),
		contracts.Prop("attempt", roamauth.AttemptIDSchema),
		contracts.Prop("flow", roamauth.FlowNameSchema),
	)

	ProviderSetSchema = contracts.Obj(
		contracts.Prop("complete", contracts.Bool()),
		contracts.Prop("providers", contracts.Arr(contracts.Str())),
		contracts.Prop("rows", contracts.Arr(ProviderRowsSchema)),
		contracts.Prop("kinds", contracts.Map(contracts.Str())),
	)

	AccountValueSchema = contracts.Union([]contracts.Schema{
		contracts.Nul(),
		contracts.Obj(
			contracts.Prop("providerType", contracts.Str()),
			contracts.Prop("providerName", contracts.Str()),
			contracts.Prop("models", contracts.Arr(contracts.Unknown())),
			contracts.Prop("infos", contracts.Arr(ModelInfoSchema)),
		),
	})
)

// ModelProviderStore is the server local contract `pi.providers.model-providers` v6.
// Upstream: apps/p4/plugins/providers/own.server.ts:87-115.
var ModelProviderStore = mustLocalContract(PluginID("model-providers"), contracts.LocalDeclaration{
	Version: 6,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("notFollowed", contracts.Arr(contracts.Str())),
		contracts.Mem("rows", contracts.Queries(ModelProviderRowSchema, []contracts.Property{
			contracts.Prop("one", contracts.Obj(contracts.Prop("provider", contracts.Str()))),
		})),
		contracts.Mem("create", contracts.NewMethod(ProviderSignInInputSchema)),
		contracts.Mem("replace", contracts.NewMethod(ProviderSignInInputSchema)),
		contracts.Mem("remove", contracts.NewMethod(contracts.Obj(contracts.Prop("provider", contracts.Str())))),
		contracts.Mem("authorize", contracts.NewMethod(contracts.Obj(contracts.Prop("provider", contracts.Str())), RequestAuthSchema)),
		contracts.Mem("settle", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("provider", contracts.Str()),
				contracts.Prop("expectedToken", contracts.Str()),
				contracts.Prop("change", ProviderChangeSchema),
			),
			contracts.Bool(),
		)),
		contracts.Mem("variables", contracts.NewMethod(contracts.Obj(), contracts.Arr(contracts.Str()))),
		contracts.Mem("keyChanged", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("variable", contracts.Str()),
				contracts.Prop("key", contracts.Str(contracts.Min(1))),
			),
			contracts.Bool(),
		)),
		contracts.Mem("setNotFollowed", contracts.NewMethod(contracts.Obj(contracts.Prop("variables", contracts.Arr(contracts.Str()))))),
		contracts.Mem("device", contracts.NewMethod(contracts.Obj(), contracts.Str())),
	},
})

// ModelProviderAccount is the server local contract `pi.providers.model-provider-account` v1.
// Upstream: apps/p4/plugins/providers/own.server.ts:122-131.
var ModelProviderAccount = mustLocalContract(PluginID("model-provider-account"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("providerType", contracts.Str()),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("account", AccountValueSchema),
	},
})

// SessionModelSet is the server local contract `pi.providers.session-model-set` v2.
// Upstream: apps/p4/plugins/providers/own.server.ts:151-156.
var SessionModelSet = mustLocalContract(PluginID("session-model-set"), contracts.LocalDeclaration{
	Version: 2,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("agents", AgentsScopeSchema),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("set", ProviderSetSchema),
	},
})
