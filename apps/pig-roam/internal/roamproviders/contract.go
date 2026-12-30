package roamproviders

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

// Branded ID types matching upstream apps/p4/plugins/providers/contract.ts.
type (
	// ModelID is a model's id within its model provider (pi-ai's Model.id).
	ModelID string
	// ProviderTypeID is a pi-ai provider's id (e.g. "anthropic").
	ProviderTypeID string
	// ProviderID is a model provider thing's id (a thing implementing ModelProviderV1).
	ProviderID string
)

// SignInMethod is how a model provider signs in: "api_key" or "oauth".
type SignInMethod string

const (
	SignInMethodAPIKey SignInMethod = "api_key"
	SignInMethodOAuth  SignInMethod = "oauth"
)

// ProviderStatus reports whether a model provider's last refresh worked.
type ProviderStatus string

const (
	ProviderStatusSignedIn    ProviderStatus = "signedIn"
	ProviderStatusSignInAgain ProviderStatus = "signInAgain"
)

// AgentsScope selects which agents in a workspace SessionModels inspects.
// Upstream: apps/p4/plugins/providers/contract.ts:188.
type AgentsScope string

const (
	AgentsOwn AgentsScope = "own"
	AgentsNew AgentsScope = "new"
)

// LoginSourceInfo describes where a model provider's credential comes from as
// everyone let in sees it (`stored`, or `env` with `variable` and live `followed`).
// Upstream: apps/p4/plugins/providers/contract.ts:59-65.
type LoginSourceInfo struct {
	Kind     string `json:"kind"` // "stored" | "env"
	Variable string `json:"variable,omitempty"`
	Followed bool   `json:"followed,omitempty"`
}

// ModelCost is a model's prices per million tokens.
// Upstream: apps/p4/plugins/providers/contract.ts:68.
type ModelCost = providers.ModelCost

// ModelInfo is a model's summary as pickers, models__list, and Settings show it.
// Upstream: apps/p4/plugins/providers/contract.ts:73-82.
type ModelInfo struct {
	Model         ModelID   `json:"model"`
	Name          string    `json:"name"`
	Reasoning     bool      `json:"reasoning"`
	ContextWindow int       `json:"contextWindow"`
	Cost          ModelCost `json:"cost"`
}

// ModelProviderInfo is what everyone let in on a model provider sees.
// Upstream: apps/p4/plugins/providers/contract.ts:88-97.
type ModelProviderInfo struct {
	ProviderType ProviderTypeID `json:"providerType"`
	ProviderName string         `json:"providerName"`
	Method       SignInMethod   `json:"method"`
	Status       ProviderStatus `json:"status"`
	Models       []ModelInfo    `json:"models"`
}

// RequestAuthAuth carries resolved request credentials.
type RequestAuthAuth = providers.RequestAuthAuth

// RequestAuth is one model request's auth.
// Upstream: apps/p4/plugins/providers/contract.ts:100-107.
type RequestAuth = providers.RequestAuth

// ModelProviderInput is a built-in model provider kind's make input.
// Upstream: apps/p4/plugins/providers/contract.ts:139.
type ModelProviderInput struct {
	Attempt roamauth.AttemptID `json:"attempt"`
}

// ProviderRows is one model provider's models as a picker lists them:
// `Name` is the thing's name when non-empty (falling back to `ProviderName`),
// while `ProviderName` is the pi-ai provider's name ("Anthropic", "Radius").
// Upstream: apps/p4/plugins/providers/contract.ts:170-173.
type ProviderRows struct {
	Provider     ProviderID  `json:"provider"`
	Name         string      `json:"name"`
	ProviderName string      `json:"providerName"`
	Models       []ModelInfo `json:"models"`
}

// Messages holds the pi.providers English message catalog.
// Upstream: apps/p4/plugins/providers/messages.ts:8-69.
var Messages = mustDefineMessages()

func msgFunc1(key string, fn func(string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 1 {
			return "", fmt.Errorf("%s.%s: expected 1 arg, got %d", PluginName, key, len(args))
		}
		return fn(fmt.Sprint(args[0])), nil
	}
}

func msgFunc2(key string, fn func(string, string) string) surfaces.MessageFunc {
	return func(_ *surfaces.Language, args ...any) (string, error) {
		if len(args) < 2 {
			return "", fmt.Errorf("%s.%s: expected 2 args, got %d", PluginName, key, len(args))
		}
		return fn(fmt.Sprint(args[0]), fmt.Sprint(args[1])), nil
	}
}

func mustDefineMessages() *surfaces.Messages {
	m, err := surfaces.DefineMessages(
		PluginName,
		surfaces.LocaleCatalog{
			Locale: "en",
			Catalog: surfaces.Catalog{
				"plugin":             "Model providers",
				"modelProviders":     "Model providers",
				"modelProvider":      "Model provider",
				"tickRead":           "See",
				"tickUse":            "Use",
				"tickManage":         "Manage",
				"providerText":       msgFunc1("providerText", func(s string) string { return s }),
				"provider":           "Provider",
				"status":             "Status",
				"signedIn":           "Signed in",
				"signedInHow":        msgFunc1("signedInHow", func(how string) string { return "Signed in · " + how }),
				"methodSubscription": "subscription",
				"methodApiKey":       "API key",
				"fromVariable":       msgFunc1("fromVariable", func(v string) string { return "From environment variable " + v }),
				"fromVariableNotFollowed": msgFunc1("fromVariableNotFollowed", func(v string) string {
					return "From environment variable " + v + " · changes aren't picked up until PiG Roam restarts"
				}),
				"signInAgain":    "Sign in again",
				"finishSignIn":   "Finish signing in first.",
				"models":         "Models",
				"noModels":       "No models for this account.",
				"model":          "Model",
				"modelSkeleton":  "Model name",
				"chooseModel":    "Choose a model",
				"noModel":        "No model chosen",
				"noModelRow":     "No model",
				"search":         "Search models",
				"noneFound":      "No models found.",
				"notAvailable":   "Not available here",
				"noProviders":    "No models here: a model provider in this workspace or above gives them",
				"noModelsHere":   "No models here: a model provider in this place or above gives them.",
				"addProvider":    "Add a model provider",
				"noModelsNotice": msgFunc1("noModelsNotice", func(s string) string { return s + ". Messages get no answer until one does." }),
				"modelGone": msgFunc1("modelGone", func(m string) string {
					return m + " isn't offered here any more: messages get no answer until another model is chosen."
				}),
				"thinkingLevel":   "Thinking level",
				"thinking":        "Thinking",
				"pickedModel":     msgFunc2("pickedModel", func(name, provider string) string { return fmt.Sprintf("Model: %s (%s)", name, provider) }),
				"pickedLevel":     msgFunc1("pickedLevel", func(level string) string { return "Thinking level: " + level }),
				"modelsTitle":     "Models",
				"modelMention":    "model",
				"thinkingTitle":   "Thinking levels",
				"thinkingMention": "thinking level",
				"noAttempt":       "That attempt to sign in isn't yours, was used, or ran out. Try signing in again.",
				"notInSession":    "Nothing of this session is given to you.",
				"notPresent":      "You are not in this workspace.",
				"notOffered":      "This model is not offered here.",
				"signInFirst":     "Sign in to this provider again.",
				"providersLine":   "The model providers the sessions here sign in to for models.",
			},
		},
	)
	if err != nil {
		panic(fmt.Sprintf("roamproviders: define messages: %v", err))
	}
	return m
}

// Message builds a contracts.MessageData in the pi.providers namespace.
func Message(key string, params ...any) contracts.MessageData {
	if params == nil {
		params = []any{}
	}
	return contracts.MessageData{
		Namespace: PluginName,
		Key:       key,
		Params:    params,
	}
}

func messageDataToJSON(msg contracts.MessageData) *delta.JsonObject {
	params := make([]any, len(msg.Params))
	copy(params, msg.Params)
	return delta.JsonObjectOf(
		"namespace", msg.Namespace,
		"key", msg.Key,
		"params", params,
	)
}

func serverHostAddress(_ *delta.JsonObject) (contracts.Address, error) {
	return base.ServerAddress(), nil
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roamproviders: declare local contract %s: %v", name, err))
	}
	return c
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("roamproviders: declare remote contract %s: %v", name, err))
	}
	return c
}

// Shared Chord schemas matching apps/p4/plugins/providers/contract.ts.
var (
	SignInMethodSchema = contracts.OneOf("api_key", "oauth")
	StatusSchema       = contracts.OneOf("signedIn", "signInAgain")
	AgentsScopeSchema  = contracts.OneOf("own", "new")

	LoginSourceInfoSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("stored"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("env")),
			contracts.Prop("variable", contracts.Str()),
			contracts.Prop("followed", contracts.Bool()),
		),
	})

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

	ProviderRowsSchema = contracts.Obj(
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("providerName", contracts.Str()),
		contracts.Prop("models", contracts.Arr(ModelInfoSchema)),
	)

	ModelProviderInputSchema = contracts.Obj(
		contracts.Prop("attempt", roamauth.AttemptIDSchema),
	)
)

// ModelProviderV1 is the Thing interface `pi.providers.model-provider` v1.
// Upstream: apps/p4/plugins/providers/contract.ts:115-132.
var ModelProviderV1 = mustDefineModelProviderInterface()

// ModelProviderTickRungs records the minimum access rungs declared by ModelProviderV1
// (read=viewer for people, use=viewer for agents, manage=admin for people) and make=editor.
var ModelProviderTickRungs = map[string]string{
	"read":   "viewer",
	"use":    "viewer",
	"manage": "admin",
}

// ModelProviderMakeMinRung is the minimum rung required to make a built-in provider Thing.
const ModelProviderMakeMinRung = "editor"

func mustDefineModelProviderInterface() *things.ThingInterface {
	iface, err := things.DefineInterface(PluginID("model-provider"), things.InterfaceDeclaration{
		Version: 1,
		State: map[string]contracts.Schema{
			"info": ModelProviderInfoSchema,
		},
		Methods: map[string]*contracts.Method{
			"authorize":   contracts.NewMethod(contracts.Obj(), RequestAuthSchema),
			"signInAgain": contracts.NewMethod(contracts.Obj(contracts.Prop("attempt", roamauth.AttemptIDSchema))),
		},
		Ticks: map[string]things.TickDeclaration{
			"read": {
				Label: new(Message("tickRead")),
				For:   things.TickForPeople,
			},
			"use": {
				Label: new(Message("tickUse")),
				For:   things.TickForAgents,
				Gives: []string{"authorize"},
			},
			"manage": {
				Label: new(Message("tickManage")),
				For:   things.TickForPeople,
				Gives: []string{"read", "signInAgain"},
			},
		},
		DefaultTicks: things.DefaultTicks{
			Agents: []string{"use"},
		},
	})
	if err != nil {
		panic(fmt.Sprintf("roamproviders: define ModelProviderV1: %v", err))
	}
	return iface
}

// BuiltInModelProviders declares all 43 pi.providers.<id> v2 built-in kinds
// implementing ModelProviderV1, each adding plain `source` (`LoginSourceInfo`).
// Upstream: apps/p4/plugins/providers/contract.ts:146-163.
var BuiltInModelProviders = buildBuiltInModelProviders()

func buildBuiltInModelProviders() []*things.ThingKind {
	kinds := make([]*things.ThingKind, len(providers.BuiltInProviders))
	for i, bp := range providers.BuiltInProviders {
		kinds[i] = NewBuiltInModelProviderKind(bp.ProviderType)
	}
	return kinds
}

// NewBuiltInModelProviderKind constructs a built-in model provider ThingKind
// (`pi.providers.<providerType>` v2) implementing ModelProviderV1 with plain `source`.
// Upstream: apps/p4/plugins/providers/contract.ts:146-158.
func NewBuiltInModelProviderKind(providerType string) *things.ThingKind {
	input := ModelProviderInputSchema
	v1, err := things.DefineThing(PluginID(providerType), things.ThingDeclaration{
		Implements: ModelProviderV1,
		Version:    1,
		Makers:     things.MakersPeople,
		Ticks:      map[string]things.TickDeclaration{},
		Input:      &input,
	})
	if err != nil {
		panic(fmt.Sprintf("roamproviders: define kind %s v1: %v", providerType, err))
	}
	v2, err := v1.Evolve(func(e *things.ThingEditor) *things.ThingEditor {
		return e.AddState("source", LoginSourceInfoSchema)
	})
	if err != nil {
		panic(fmt.Sprintf("roamproviders: evolve kind %s v2: %v", providerType, err))
	}
	return v2
}

// SessionModels is the remote contract `pi.providers.session-models` v3.
// Upstream: apps/p4/plugins/providers/contract.ts:185-204.
var SessionModels = mustRemoteContract(PluginID("session-models"), contracts.RemoteDeclaration{
	Version: 3,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("agents", AgentsScopeSchema),
	},
	HostAddress: serverHostAddress,
	Admission:   new(contracts.Obj()),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("complete", contracts.Bool()),
		contracts.StateEntry("providers", contracts.Arr(contracts.Str())),
		contracts.StateEntry("names", contracts.Map(contracts.Str())),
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
			contracts.Obj(contracts.Prop("query", contracts.Opt(contracts.Str(contracts.Max(200))))),
			contracts.Arr(ProviderRowsSchema),
		)),
	},
	Ticks: []contracts.TickEntry{
		contracts.Tick("worker", contracts.TickDeclaration{Gives: []string{"definition", "list"}}),
	},
})

// InvalidArgsError builds a Chord invalid error with an optional MessageData payload.
func InvalidArgsError(text string, msg ...contracts.MessageData) *data.ChordError {
	details := delta.JsonObjectOf("kind", "args")
	if len(msg) > 0 {
		details.Set("message", messageDataToJSON(msg[0]))
	}
	return data.NewChordError(data.ChordErrorInit{
		Code:    data.CodeInvalid,
		Message: text,
		Details: details,
	}, nil)
}

// NotOfferedError builds the `pi.providers.not-offered` PluginError.
// Upstream: apps/p4/plugins/providers/session-models.ts:119-123.
func NotOfferedError(provider ProviderID, model ModelID) *data.PluginError {
	return data.NewPluginError(
		NotOfferedCode,
		fmt.Sprintf("providers: %s offers no model %s here", provider, model),
		delta.JsonObjectOf("message", messageDataToJSON(Message("notOffered"))),
	)
}
