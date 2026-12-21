package providers

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// ModelCost is a model's prices per million tokens.
// Upstream: apps/p4/plugins/providers/contract.ts:69.
type ModelCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
}

// ModelInfo is a model's summary as pickers, models_list, and Settings show it.
// Upstream: apps/p4/plugins/providers/contract.ts:74-80.
type ModelInfo struct {
	Model         ModelID   `json:"model"`
	Name          string    `json:"name"`
	Reasoning     bool      `json:"reasoning"`
	ContextWindow int       `json:"contextWindow"`
	Cost          ModelCost `json:"cost"`
}

// ModelProviderInfo is what everyone let in on a model provider sees.
// Upstream: apps/p4/plugins/providers/contract.ts:90-96.
type ModelProviderInfo struct {
	ProviderType ProviderTypeID `json:"providerType"`
	ProviderName string         `json:"providerName"`
	Method       SignInMethod   `json:"method"`
	Status       ProviderStatus `json:"status"`
	Models       []ModelInfo    `json:"models"`
}

// RequestAuthAuth is the nested auth block of RequestAuth.
type RequestAuthAuth struct {
	APIKey  *string            `json:"apiKey,omitempty"`
	Headers map[string]*string `json:"headers,omitempty"`
	BaseURL *string            `json:"baseUrl,omitempty"`
}

// RequestAuth is one model request's auth (pi-ai's AuthResult).
// Upstream: apps/p4/plugins/providers/contract.ts:102-106.
type RequestAuth struct {
	Auth   RequestAuthAuth   `json:"auth"`
	Env    map[string]string `json:"env,omitempty"`
	Source *string           `json:"source,omitempty"`
}

// ProviderRows is one model provider's models as a picker or models_list returns them.
// Upstream: apps/p4/plugins/providers/contract.ts:167.
type ProviderRows struct {
	Provider     ProviderID  `json:"provider"`
	ProviderName string      `json:"providerName"`
	Models       []ModelInfo `json:"models"`
}

// SelectOption is one option in a select Prompt.
type SelectOption struct {
	Option      string `json:"option"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Prompt is a question a sign-in waits for ("text"|"secret"|"select"|"manual_code").
// Upstream: apps/p4/plugins/providers/contract.ts:230-241.
type Prompt struct {
	Prompt      PromptID       `json:"prompt"`
	Type        string         `json:"type"`
	Message     string         `json:"message"`
	Placeholder string         `json:"placeholder,omitempty"`
	Options     []SelectOption `json:"options,omitempty"`
}

// NoticeLink is an optional external link on an info Notice.
type NoticeLink struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
}

// Notice is what a sign-in told the person so far ("info"|"auth_url"|"device_code"|"progress").
// Upstream: apps/p4/plugins/providers/contract.ts:247-258.
type Notice struct {
	Type             string       `json:"type"`
	Message          string       `json:"message,omitempty"`
	Links            []NoticeLink `json:"links,omitempty"`
	URL              string       `json:"url,omitempty"`
	Instructions     string       `json:"instructions,omitempty"`
	UserCode         string       `json:"userCode,omitempty"`
	VerificationURI  string       `json:"verificationUri,omitempty"`
	IntervalSeconds  *float64     `json:"intervalSeconds,omitempty"`
	ExpiresInSeconds *float64     `json:"expiresInSeconds,omitempty"`
}

// Attempt is a person's current sign-in ("working"|"done"|"ended").
// Upstream: apps/p4/plugins/providers/contract.ts:268-286.
type Attempt struct {
	Status  string                 `json:"status"`
	Attempt AttemptID              `json:"attempt"`
	Flow    FlowName               `json:"flow"`
	Method  string                 `json:"method"`
	Prompt  *Prompt                `json:"prompt,omitempty"`
	Message *contracts.MessageData `json:"message,omitempty"`
	Notices []Notice               `json:"notices"`
}

// FlowMethodChoice is one sign-in method offered by a FlowChoice.
type FlowMethodChoice struct {
	Method string                `json:"method"`
	Label  contracts.MessageData `json:"label"`
}

// FlowChoice is a sign-in flow a person may start.
// Upstream: apps/p4/plugins/providers/contract.ts:292.
type FlowChoice struct {
	Flow    FlowName           `json:"flow"`
	Methods []FlowMethodChoice `json:"methods"`
}

// Chord schemas matching upstream contract.ts.
var (
	SignInMethodSchema = contracts.OneOf("api_key", "oauth")
	StatusSchema       = contracts.OneOf("signedIn", "signInAgain")

	ModelCostSchema = contracts.Obj(
		contracts.Prop("input", contracts.Num()),
		contracts.Prop("output", contracts.Num()),
		contracts.Prop("cacheRead", contracts.Num()),
		contracts.Prop("cacheWrite", contracts.Num()),
	)

	ModelInfoSchema = contracts.Obj(
		contracts.Prop("model", contracts.Str()),
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("reasoning", contracts.Bool()),
		contracts.Prop("contextWindow", contracts.Num()),
		contracts.Prop("cost", ModelCostSchema),
	)

	ModelProviderInfoSchema = contracts.Obj(
		contracts.Prop("providerType", contracts.Str()),
		contracts.Prop("providerName", contracts.Str()),
		contracts.Prop("method", SignInMethodSchema),
		contracts.Prop("status", StatusSchema),
		contracts.Prop("models", contracts.Arr(ModelInfoSchema)),
	)

	RequestAuthSchema = contracts.Obj(
		contracts.Prop("auth", contracts.Obj(
			contracts.Prop("apiKey", contracts.Opt(contracts.Str())),
			contracts.Prop("headers", contracts.Opt(contracts.Map(contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})))),
			contracts.Prop("baseUrl", contracts.Opt(contracts.Str())),
		)),
		contracts.Prop("env", contracts.Opt(contracts.Map(contracts.Str()))),
		contracts.Prop("source", contracts.Opt(contracts.Str())),
	)

	ModelProviderInputSchema = contracts.Obj(
		contracts.Prop("attempt", contracts.Str()),
	)

	ProviderRowsSchema = contracts.Obj(
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("providerName", contracts.Str()),
		contracts.Prop("models", contracts.Arr(ModelInfoSchema)),
	)

	MessageDataSchema = contracts.Obj(
		contracts.Prop("namespace", contracts.Str()),
		contracts.Prop("key", contracts.Str()),
		contracts.Prop("params", contracts.Arr(contracts.Unknown())),
	)

	PromptSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("prompt", contracts.Str()),
			contracts.Prop("type", contracts.Lit("text")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("placeholder", contracts.Opt(contracts.Str())),
		),
		contracts.Obj(
			contracts.Prop("prompt", contracts.Str()),
			contracts.Prop("type", contracts.Lit("secret")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("placeholder", contracts.Opt(contracts.Str())),
		),
		contracts.Obj(
			contracts.Prop("prompt", contracts.Str()),
			contracts.Prop("type", contracts.Lit("select")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("options", contracts.Arr(contracts.Obj(
				contracts.Prop("option", contracts.Str()),
				contracts.Prop("label", contracts.Str()),
				contracts.Prop("description", contracts.Opt(contracts.Str())),
			))),
		),
		contracts.Obj(
			contracts.Prop("prompt", contracts.Str()),
			contracts.Prop("type", contracts.Lit("manual_code")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("placeholder", contracts.Opt(contracts.Str())),
		),
	})

	NoticeSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("type", contracts.Lit("info")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("links", contracts.Opt(contracts.Arr(contracts.Obj(
				contracts.Prop("url", contracts.Str()),
				contracts.Prop("label", contracts.Opt(contracts.Str())),
			)))),
		),
		contracts.Obj(
			contracts.Prop("type", contracts.Lit("auth_url")),
			contracts.Prop("url", contracts.Str()),
			contracts.Prop("instructions", contracts.Opt(contracts.Str())),
		),
		contracts.Obj(
			contracts.Prop("type", contracts.Lit("device_code")),
			contracts.Prop("userCode", contracts.Str()),
			contracts.Prop("verificationUri", contracts.Str()),
			contracts.Prop("intervalSeconds", contracts.Opt(contracts.Num())),
			contracts.Prop("expiresInSeconds", contracts.Opt(contracts.Num())),
		),
		contracts.Obj(
			contracts.Prop("type", contracts.Lit("progress")),
			contracts.Prop("message", contracts.Str()),
		),
	})

	AttemptSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("status", contracts.Lit("working")),
			contracts.Prop("attempt", contracts.Str()),
			contracts.Prop("flow", contracts.Str()),
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("prompt", contracts.Union([]contracts.Schema{PromptSchema, contracts.Nul()})),
			contracts.Prop("notices", contracts.Arr(NoticeSchema)),
		),
		contracts.Obj(
			contracts.Prop("status", contracts.Lit("done")),
			contracts.Prop("attempt", contracts.Str()),
			contracts.Prop("flow", contracts.Str()),
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("notices", contracts.Arr(NoticeSchema)),
		),
		contracts.Obj(
			contracts.Prop("status", contracts.Lit("ended")),
			contracts.Prop("attempt", contracts.Str()),
			contracts.Prop("flow", contracts.Str()),
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("message", MessageDataSchema),
			contracts.Prop("notices", contracts.Arr(NoticeSchema)),
		),
	})

	FlowChoiceSchema = contracts.Obj(
		contracts.Prop("flow", contracts.Str()),
		contracts.Prop("methods", contracts.Arr(contracts.Obj(
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("label", MessageDataSchema),
		))),
	)
)

// ModelProviderV1 is the Thing interface `p4.providers.model-provider` v1.
// Upstream: apps/p4/plugins/providers/contract.ts:117-132.
var ModelProviderV1 = mustDefineModelProviderInterface()

func mustDefineModelProviderInterface() *things.ThingInterface {
	iface, err := things.DefineInterface(PluginID("model-provider"), things.InterfaceDeclaration{
		Version: 1,
		State: map[string]contracts.Schema{
			"info": ModelProviderInfoSchema,
		},
		Methods: map[string]*contracts.Method{
			"authorize":   contracts.NewMethod(contracts.Obj(), RequestAuthSchema),
			"signInAgain": contracts.NewMethod(contracts.Obj(contracts.Prop("attempt", contracts.Str()))),
		},
		Ticks: map[string]things.TickDeclaration{
			"use": {
				Label: new(Message("tickUse")),
				For:   things.TickForAgents,
				Gives: []string{"authorize"},
			},
			"manage": {
				Label: new(Message("tickManage")),
				For:   things.TickForPeople,
				Gives: []string{"signInAgain"},
			},
		},
		DefaultTicks: things.DefaultTicks{
			Agents: []string{"use"},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("providers: define ModelProviderV1: %v", err))
	}
	return iface
}

// BuiltInModelProvider builds a built-in model provider ThingKind (`p4.providers.<providerType>`).
// Upstream: apps/p4/plugins/providers/contract.ts:144-153.
func BuiltInModelProvider(providerType string) (*things.ThingKind, error) {
	input := ModelProviderInputSchema
	return things.DefineThing(PluginID(providerType), things.ThingDeclaration{
		Implements: ModelProviderV1,
		Version:    1,
		Makers:     things.MakersPeople,
		Ticks:      map[string]things.TickDeclaration{},
		Input:      &input,
	})
}

// BuiltInModelProviders contains all 43 built-in model provider ThingKinds in BuiltInProviders order.
// Upstream: apps/p4/plugins/providers/contract.ts:156-158.
var BuiltInModelProviders = mustBuildBuiltInModelProviders()

func mustBuildBuiltInModelProviders() []*things.ThingKind {
	kinds := make([]*things.ThingKind, len(BuiltInProviders))
	for i, p := range BuiltInProviders {
		k, err := BuiltInModelProvider(p.ProviderType)
		if err != nil {
			panic(fmt.Sprintf("providers: define kind %s: %v", p.ProviderType, err))
		}
		kinds[i] = k
	}
	return kinds
}

// BuiltInKindByType returns the built-in ThingKind for providerType, or nil.
func BuiltInKindByType(providerType string) *things.ThingKind {
	name := PluginID(providerType)
	for _, k := range BuiltInModelProviders {
		if k.Name == name {
			return k
		}
	}
	return nil
}

func serverHostAddress(_ *delta.JsonObject) (contracts.Address, error) {
	return base.ServerAddress(), nil
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("providers: declare remote contract %s: %v", name, err))
	}
	return c
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("providers: declare local contract %s: %v", name, err))
	}
	return c
}

// ModelProviderModels is the remote contract `p4.providers.model-provider-models` v1.
// PiG chord/next/contracts v0.9.0 does not yet expose `whileFollowed(...)`; `models`
// is declared as a standard state member of `arr(ModelInfo)` (recorded as a Chord gap).
// Upstream: apps/p4/plugins/providers/contract.ts:177-183.
var ModelProviderModels = mustRemoteContract(PluginID("model-provider-models"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{contracts.Prop("provider", contracts.Str())},
	HostAddress: serverHostAddress,
	Admission:   new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("providerName", contracts.Str()),
		contracts.StateEntry("models", contracts.Arr(ModelInfoSchema)),
	},
})

// SessionModels is the remote contract `p4.providers.session-models` v1.
// Upstream: apps/p4/plugins/providers/contract.ts:192-209.
var SessionModels = mustRemoteContract(PluginID("session-models"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{contracts.Prop("session", contracts.Str())},
	HostAddress: serverHostAddress,
	Admission:   new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("complete", contracts.Bool()),
		contracts.StateEntry("providers", contracts.Arr(contracts.Str())),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("definition", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("provider", contracts.Str()),
				contracts.Prop("model", contracts.Str()),
			),
			contracts.Unknown(),
		)),
		contracts.Meth("list", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("query", contracts.Opt(contracts.Str(contracts.Max(200)))),
			),
			contracts.Arr(ProviderRowsSchema),
		)),
	},
	Ticks: []contracts.TickEntry{
		contracts.Tick("worker", contracts.TickDeclaration{Gives: []string{"definition", "list"}}),
	},
})

// NewSessionModels is the remote contract `p4.providers.new-session-models` v1.
// Upstream: apps/p4/plugins/providers/contract.ts:221-227.
var NewSessionModels = mustRemoteContract(PluginID("new-session-models"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{contracts.Prop("workspace", contracts.Str())},
	HostAddress: serverHostAddress,
	Admission:   new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("complete", contracts.Bool()),
		contracts.StateEntry("providers", contracts.Arr(contracts.Str())),
	},
})

// CredentialSignIn is the remote contract `p4.providers.credential-sign-in` v1.
// Upstream: apps/p4/plugins/providers/contract.ts:302-316.
var CredentialSignIn = mustRemoteContract(PluginID("credential-sign-in"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{},
	HostAddress: serverHostAddress,
	Admission:   new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("flows", contracts.Arr(FlowChoiceSchema)),
		contracts.StateEntry("attempt", contracts.Union([]contracts.Schema{AttemptSchema, contracts.Nul()})),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("start", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("flow", contracts.Str()),
				contracts.Prop("method", contracts.Str()),
			),
			contracts.Str(),
		)),
		contracts.Meth("answer", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("prompt", contracts.Str()),
				contracts.Prop("value", contracts.Str(contracts.Max(100_000))),
			),
		)),
		contracts.Meth("cancel", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("attempt", contracts.Str()),
			),
		)),
	},
})
