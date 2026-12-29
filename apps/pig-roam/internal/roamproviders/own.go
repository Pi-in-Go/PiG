package roamproviders

import (
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// ModelProviderModels is the remote contract `pi.providers.model-provider-models` v1.
// `models` is computed and sent only while watched (`whileFollowed`).
// Upstream: apps/p4/plugins/providers/own.ts:16-22.
var ModelProviderModels = mustRemoteContract(PluginID("model-provider-models"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{contracts.Prop("provider", contracts.Str())},
	HostAddress: serverHostAddress,
	Admission:   new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("providerName", contracts.Str()),
		contracts.StateEntry("models", contracts.WhileFollowed(contracts.Arr(ModelInfoSchema))),
	},
})

// NotOfferedCode is the PluginError code returned by SessionModels.definition
// when a model is not offered or its provider is not listed (`pi.providers.not-offered`).
// Upstream: apps/p4/plugins/providers/own.ts:28.
var NotOfferedCode = PluginID("not-offered")
