package providers

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// Server-side schemas and local contracts matching upstream apps/p4/plugins/providers/contract.server.ts.
var (
	ModelProviderRowSchema = contracts.Obj(
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("providerType", contracts.Str()),
		contracts.Prop("method", SignInMethodSchema),
		contracts.Prop("status", StatusSchema),
		contracts.Prop("models", contracts.Union([]contracts.Schema{contracts.Arr(contracts.Str()), contracts.Nul()})),
	)

	ProviderChangeSchema = contracts.Obj(
		contracts.Prop("method", contracts.Opt(SignInMethodSchema)),
		contracts.Prop("holder", contracts.Opt(contracts.Str())),
		contracts.Prop("failedAt", contracts.Opt(contracts.Num())),
		contracts.Prop("models", contracts.Opt(contracts.Union([]contracts.Schema{contracts.Arr(contracts.Str()), contracts.Nul()}))),
	)

	prepareResultSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("prepared"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("busy"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("changed"))),
	})

	AdoptedSchema = contracts.Obj(
		contracts.Prop("flow", contracts.Str()),
		contracts.Prop("credential", contracts.Unknown()),
	)

	accountValueSchema = contracts.Union([]contracts.Schema{
		contracts.Nul(),
		contracts.Obj(
			contracts.Prop("providerType", contracts.Str()),
			contracts.Prop("providerName", contracts.Str()),
			contracts.Prop("models", contracts.Arr(contracts.Unknown())),
			contracts.Prop("infos", contracts.Arr(ModelInfoSchema)),
		),
	})
)

// ModelProviderStore is the server local contract `p4.providers.model-providers` v3 (untraced).
// Upstream: apps/p4/plugins/providers/contract.server.ts:93-136.
var ModelProviderStore = mustLocalContract(PluginID("model-providers"), contracts.LocalDeclaration{
	Version: 3,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("rows", contracts.Queries(ModelProviderRowSchema, []contracts.Property{
			contracts.Prop("one", contracts.Obj(contracts.Prop("provider", contracts.Str()))),
		})),
		contracts.Mem("create", contracts.NewMethod(contracts.Obj(
			contracts.Prop("provider", contracts.Str()),
			contracts.Prop("providerType", contracts.Str()),
			contracts.Prop("credential", contracts.Unknown()),
		))),
		contracts.Mem("replace", contracts.NewMethod(contracts.Obj(
			contracts.Prop("provider", contracts.Str()),
			contracts.Prop("providerType", contracts.Str()),
			contracts.Prop("credential", contracts.Unknown()),
		))),
		contracts.Mem("remove", contracts.NewMethod(contracts.Obj(
			contracts.Prop("provider", contracts.Str()),
		))),
		contracts.Mem("authorize", contracts.NewMethod(
			contracts.Obj(contracts.Prop("provider", contracts.Str())),
			RequestAuthSchema,
		)),
		contracts.Mem("settle", contracts.NewMethod(contracts.Obj(
			contracts.Prop("provider", contracts.Str()),
			contracts.Prop("expectedRevision", contracts.Str()),
			contracts.Prop("change", ProviderChangeSchema),
		))),
		contracts.Mem("prepareCredential", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("operation", contracts.Str()),
				contracts.Prop("kind", contracts.OneOf("signIn", "refresh")),
				contracts.Prop("provider", contracts.Str()),
				contracts.Prop("expectedRevision", contracts.Str()),
				contracts.Prop("change", ProviderChangeSchema),
			),
			prepareResultSchema,
		)),
		contracts.Mem("settleCredential", contracts.NewMethod(contracts.Obj(
			contracts.Prop("operation", contracts.Str()),
			contracts.Prop("kind", contracts.OneOf("signIn", "refresh")),
			contracts.Prop("provider", contracts.Str()),
			contracts.Prop("expectedRevision", contracts.Str()),
			contracts.Prop("revision", contracts.Str()),
			contracts.Prop("change", ProviderChangeSchema),
		))),
		contracts.Mem("cancelCredential", contracts.NewMethod(contracts.Obj(
			contracts.Prop("provider", contracts.Str()),
			contracts.Prop("operation", contracts.Str()),
		))),
		contracts.Mem("device", contracts.NewMethod(contracts.Obj(), contracts.Str())),
	},
})

// CredentialSignIns is the server local contract `p4.providers.credential-sign-ins` v1
// (params: {person}, untraced, 15m linger).
// Upstream: apps/p4/plugins/providers/contract.server.ts:210-230.
var CredentialSignIns = mustLocalContract(PluginID("credential-sign-ins"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("person", contracts.Str())},
	Members: []contracts.LocalEntry{
		contracts.Mem("attempt", contracts.Union([]contracts.Schema{AttemptSchema, contracts.Nul()})),
		contracts.Mem("start", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("flow", contracts.Str()),
				contracts.Prop("method", contracts.Str()),
			),
			contracts.Str(),
		)),
		contracts.Mem("answer", contracts.NewMethod(contracts.Obj(
			contracts.Prop("prompt", contracts.Str()),
			contracts.Prop("value", contracts.Str(contracts.Max(100_000))),
		))),
		contracts.Mem("cancel", contracts.NewMethod(contracts.Obj(
			contracts.Prop("attempt", contracts.Str()),
		))),
		contracts.Mem("adopt", contracts.NewMethod(
			contracts.Obj(contracts.Prop("attempt", contracts.Str())),
			AdoptedSchema,
		)),
		contracts.Mem("hold", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("flow", contracts.Str()),
				contracts.Prop("credential", contracts.Unknown()),
			),
			contracts.Str(),
		)),
	},
})

// ModelProviderAccount is the server local contract `p4.providers.model-provider-account` v1.
// Upstream: apps/p4/plugins/providers/contract.server.ts:237-246.
var ModelProviderAccount = mustLocalContract(PluginID("model-provider-account"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("providerType", contracts.Str()),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("account", accountValueSchema),
	},
})

func providerSetMembers() []contracts.LocalEntry {
	return []contracts.LocalEntry{
		contracts.Mem("complete", contracts.Bool()),
		contracts.Mem("providers", contracts.Arr(contracts.Str())),
		contracts.Mem("rows", contracts.Arr(ProviderRowsSchema)),
		contracts.Mem("kinds", contracts.Map(contracts.Str())),
	}
}

// SessionModelSet is the server local contract `p4.providers.session-model-set` v1.
// Upstream: apps/p4/plugins/providers/contract.server.ts:255-259.
var SessionModelSet = mustLocalContract(PluginID("session-model-set"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("session", contracts.Str())},
	Members: providerSetMembers(),
})

// NewSessionModelSet is the server local contract `p4.providers.new-session-model-set` v1.
// Upstream: apps/p4/plugins/providers/contract.server.ts:265-269.
var NewSessionModelSet = mustLocalContract(PluginID("new-session-model-set"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{contracts.Prop("workspace", contracts.Str())},
	Members: providerSetMembers(),
})

// ModelProviderType is a lazy loader entry in ModelProviderTypes.
// Upstream: apps/p4/plugins/providers/contract.server.ts:143-147.
type ModelProviderType struct {
	ProviderType ProviderTypeID
	Name         string
	Load         func() (*ai.ModelsProvider, error)
}

// ModelDefinitionSource resolves a single model definition for a Thing kind.
// Upstream: apps/p4/plugins/providers/contract.server.ts:161-164.
type ModelDefinitionSource struct {
	Kind       string
	Definition func(ctx context.Context, provider ProviderID, model ModelID) (delta.JsonValue, bool, error)
}

// CredentialInteraction is what a sign-in flow asks and tells the person while it runs.
// Upstream: apps/p4/plugins/providers/contract.server.ts:173-177.
type CredentialInteraction struct {
	Prompt func(ctx context.Context, prompt ai.AuthPrompt) (string, error)
	Notify func(event ai.AuthEvent)
}

// CredentialMethod is one sign-in method offered by a CredentialFlow.
// Upstream: apps/p4/plugins/providers/contract.server.ts:180.
type CredentialMethod struct {
	Method string
	Label  contracts.MessageData
}

// CredentialFlow is one sign-in flow registered in CredentialFlows.
// Upstream: apps/p4/plugins/providers/contract.server.ts:186-194.
type CredentialFlow struct {
	Flow    FlowName
	Methods []CredentialMethod
	Run     func(ctx context.Context, interaction CredentialInteraction, method string) (delta.JsonValue, error)
}

// ModelProviderRequests is one worker request-code loader entry in ModelProviderCode.
// Upstream: apps/p4/plugins/providers/contract.worker.ts:9.
type ModelProviderRequests struct {
	Kind string
	Load func() (*ai.ModelsProvider, error)
}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("providers: define registry %s: %v", name, err))
	}
	return r
}

// Server and worker Chord registries matching upstream names and versions.
var (
	// ModelProviderTypes (`p4.providers.model-provider-types` v1).
	// Upstream: apps/p4/plugins/providers/contract.server.ts:150-153.
	ModelProviderTypes = mustRegistry[[]ModelProviderType, *OrderedMap[ProviderTypeID, TableItem[ModelProviderType]]](
		PluginID("model-provider-types"), 1,
	)

	// ModelDefinitions (`p4.providers.model-definitions` v1).
	// Upstream: apps/p4/plugins/providers/contract.server.ts:167-170.
	ModelDefinitions = mustRegistry[[]ModelDefinitionSource, *OrderedMap[string, TableItem[ModelDefinitionSource]]](
		PluginID("model-definitions"), 1,
	)

	// CredentialFlows (`p4.providers.credential-flows` v1).
	// Upstream: apps/p4/plugins/providers/contract.server.ts:197-200.
	CredentialFlows = mustRegistry[[]CredentialFlow, *OrderedMap[FlowName, TableItem[CredentialFlow]]](
		PluginID("credential-flows"), 1,
	)

	// ModelProviderCode (`p4.providers.code` v1, worker registry).
	// Upstream: apps/p4/plugins/providers/contract.worker.ts:12-15.
	ModelProviderCode = mustRegistry[[]ModelProviderRequests, *OrderedMap[string, TableItem[ModelProviderRequests]]](
		PluginID("code"), 1,
	)
)
