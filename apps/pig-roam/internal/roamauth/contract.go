package roamauth

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// AttemptID is a sign-in attempt's id: made when the attempt starts (or is held for server code's make).
// Upstream: apps/p4/plugins/auth/contract.ts (`AttemptId`).
type AttemptID string

// FlowName is a sign-in flow's name (a kind's flow is named as the kind: a model provider kind's, the MCP server's).
// Upstream: apps/p4/plugins/auth/contract.ts (`FlowName`).
type FlowName string

// FlowOf returns the sign-in flow name of kindName (a model provider kind or the MCP server kind).
// Upstream: apps/p4/plugins/auth/contract.ts (`flowOf`).
func FlowOf(kindName string) FlowName {
	return FlowName(kindName)
}

// PromptID is a sign-in's question's id: made when the sign-in asks it.
// Upstream: apps/p4/plugins/auth/contract.ts (`PromptId`).
type PromptID string

// ThingID identifies a Thing.
type ThingID = string

// PersonID identifies a Person.
type PersonID = string

// LoginSource is the source attached to a held login: stored as is ("stored"), or a key the caller follows from an
// environment variable ("env").
// Upstream: apps/p4/plugins/auth/contract.ts (`LoginSource`).
type LoginSource struct {
	Kind     string `json:"kind"` // "stored" | "env"
	Variable string `json:"variable,omitempty"`
}

// SelectOption is one option in a select Prompt.
type SelectOption struct {
	Option      string `json:"option"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Prompt is a question a sign-in waits for: "text", "secret", "select", or "manual_code".
// Upstream: apps/p4/plugins/auth/contract.ts (`Prompt`).
type Prompt struct {
	Prompt      PromptID       `json:"prompt"`
	Type        string         `json:"type"`
	Message     string         `json:"message"`
	Placeholder string         `json:"placeholder,omitempty"`
	Options     []SelectOption `json:"options,omitempty"`
}

// NoticeLink is an external link on an info Notice.
type NoticeLink struct {
	URL   string `json:"url"`
	Label string `json:"label,omitempty"`
}

// Notice is what a sign-in told the person so far: "info", "auth_url", "device_code", or "progress".
// Upstream: apps/p4/plugins/auth/contract.ts (`Notice`).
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

// Attempt is a person's sign-in (one per person at a time), tagged by Status:
// "working", "done", or "ended". Thing is non-nil when its kind started it for a Thing.
// Upstream: apps/p4/plugins/auth/contract.ts (`Attempt`).
type Attempt struct {
	Status  string                 `json:"status"`
	Attempt AttemptID              `json:"attempt"`
	Flow    FlowName               `json:"flow"`
	Method  string                 `json:"method"`
	Thing   *ThingID               `json:"thing"`
	Prompt  *Prompt                `json:"prompt,omitempty"`
	Message *contracts.MessageData `json:"message,omitempty"`
	Notices []Notice               `json:"notices"`
}

// FlowMethodChoice is one sign-in method offered by a FlowChoice.
type FlowMethodChoice struct {
	Method string                `json:"method"`
	Label  contracts.MessageData `json:"label"`
}

// FlowChoice is a sign-in flow a person may start, and how it signs in.
// Upstream: apps/p4/plugins/auth/contract.ts (`FlowChoice`).
type FlowChoice struct {
	Flow    FlowName           `json:"flow"`
	Methods []FlowMethodChoice `json:"methods"`
}

// Schemas matching upstream apps/p4/plugins/auth/contract.ts.
var (
	AttemptIDSchema = contracts.Str()
	FlowNameSchema  = contracts.Str()
	PromptIDSchema  = contracts.Str()

	LoginSourceSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("stored"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("env")), contracts.Prop("variable", contracts.Str())),
	})

	PromptSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("prompt", PromptIDSchema),
			contracts.Prop("type", contracts.Lit("text")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("placeholder", contracts.Opt(contracts.Str())),
		),
		contracts.Obj(
			contracts.Prop("prompt", PromptIDSchema),
			contracts.Prop("type", contracts.Lit("secret")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("placeholder", contracts.Opt(contracts.Str())),
		),
		contracts.Obj(
			contracts.Prop("prompt", PromptIDSchema),
			contracts.Prop("type", contracts.Lit("select")),
			contracts.Prop("message", contracts.Str()),
			contracts.Prop("options", contracts.Arr(contracts.Obj(
				contracts.Prop("option", contracts.Str()),
				contracts.Prop("label", contracts.Str()),
				contracts.Prop("description", contracts.Opt(contracts.Str())),
			))),
		),
		contracts.Obj(
			contracts.Prop("prompt", PromptIDSchema),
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

	NullableThingSchema = contracts.Union([]contracts.Schema{contracts.Str(), contracts.Nul()})

	AttemptSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("status", contracts.Lit("working")),
			contracts.Prop("attempt", AttemptIDSchema),
			contracts.Prop("flow", FlowNameSchema),
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("thing", NullableThingSchema),
			contracts.Prop("prompt", contracts.Union([]contracts.Schema{PromptSchema, contracts.Nul()})),
			contracts.Prop("notices", contracts.Arr(NoticeSchema)),
		),
		contracts.Obj(
			contracts.Prop("status", contracts.Lit("done")),
			contracts.Prop("attempt", AttemptIDSchema),
			contracts.Prop("flow", FlowNameSchema),
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("thing", NullableThingSchema),
			contracts.Prop("notices", contracts.Arr(NoticeSchema)),
		),
		contracts.Obj(
			contracts.Prop("status", contracts.Lit("ended")),
			contracts.Prop("attempt", AttemptIDSchema),
			contracts.Prop("flow", FlowNameSchema),
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("thing", NullableThingSchema),
			contracts.Prop("message", contracts.MessageSchema),
			contracts.Prop("notices", contracts.Arr(NoticeSchema)),
		),
	})

	FlowChoiceSchema = contracts.Obj(
		contracts.Prop("flow", FlowNameSchema),
		contracts.Prop("methods", contracts.Arr(contracts.Obj(
			contracts.Prop("method", contracts.Str()),
			contracts.Prop("label", contracts.MessageSchema),
		))),
	)
)

func serverHostAddress(_ *delta.JsonObject) (contracts.Address, error) {
	return base.ServerAddress(), nil
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic("roamauth: declare remote contract " + name + ": " + err.Error())
	}
	return c
}

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic("roamauth: declare local contract " + name + ": " + err.Error())
	}
	return c
}

// CredentialSignIn is the remote contract `pi.auth.credential-sign-in` v2.
// Signing in, on the person's own page, for any person: the flows there are, the caller's current sign-in and its
// steps.
// Upstream: apps/p4/plugins/auth/contract.ts (`CredentialSignIn`).
var CredentialSignIn = mustRemoteContract(PluginID("credential-sign-in"), contracts.RemoteDeclaration{
	Version:     2,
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
				contracts.Prop("flow", FlowNameSchema),
				contracts.Prop("method", contracts.Str()),
			),
			AttemptIDSchema,
		)),
		contracts.Meth("answer", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("prompt", PromptIDSchema),
				contracts.Prop("value", contracts.Str(contracts.Max(100_000))),
			),
		)),
		contracts.Meth("cancel", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("attempt", AttemptIDSchema),
			),
		)),
	},
})
