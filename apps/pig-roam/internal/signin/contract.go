// Package signin ports upstream apps/p4/plugins/sign-in:
// MySignIns remote contract, SignIns and SignInFlow local contracts,
// SignInProviders registry and /_pig-roam/sign-in/<name>/* (with /_pi-roam/ and /_p4/ aliases) HTTP dispatcher,
// SQLite tables p4.sign-in.sign-ins and p4.sign-in.identities,
// HTTP/WS/URL-token authenticator, LinkOpened revocation, 400-day idle
// retirement loop, browser-label parser, owner provider + owner-link command,
// invite provider, and POST /_pig-roam/sign-out route.
package signin

import (
	"context"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	chordhttp "github.com/Pi-in-Go/PiG/chord/nextnode/http"
)

// PluginName is the sign-in plugin's name prefix ("p4.sign-in").
// Upstream: apps/p4/plugins/sign-in/plugin.ts:7.
const PluginName = "p4.sign-in"

// PluginID builds a "p4.sign-in.<short>" identifier.
func PluginID(short string) string {
	return PluginName + "." + short
}

// Route prefixes and constants. Canonical routes live under /_pig-roam/;
// /_pi-roam/ and /_p4/ are kept routed as backwards-compatible aliases.
const (
	BasePrefix         = "/_pig-roam/"
	PiRoamBasePrefix   = "/_pi-roam/"
	LegacyBasePrefix   = "/_p4/"
	SignInPrefix       = BasePrefix + "sign-in/"
	PiRoamSignInPrefix = PiRoamBasePrefix + "sign-in/"
	LegacySignInPrefix = LegacyBasePrefix + "sign-in/"
	SignOutPath        = BasePrefix + "sign-out"
	SignedInPath       = BasePrefix + "signed-in"
	OwnerProvider      = "owner"
	OwnerPath          = SignInPrefix + OwnerProvider + "/"
	InviteProvider     = "invite"
	InvitePath         = BasePrefix + InviteProvider + "/"

	// SignInIdleMS is how long a sign-in lives unused: 400 days (apps/p4/plugins/sign-in/sign-ins.ts:48).
	SignInIdleMS int64 = 400 * 24 * 60 * 60_000
	// TouchMS is how often lastUsedAt is written at most: once a minute (sign-ins.ts:51).
	TouchMS int64 = 60_000
	// URLTokenMS is how long a single-use URL token is valid: 60 seconds (sign-ins.ts:54).
	URLTokenMS int64 = 60_000
	// URLTokenParam is the query parameter a URL token rides in (sign-ins.ts:57).
	URLTokenParam = "p4-token"
	// OwnerLinkMS is how long an owner link is valid: 10 minutes (owner.ts:17).
	OwnerLinkMS int64 = 10 * 60_000
)

// SignInKind is "browser" or "device".
type SignInKind string

const (
	KindBrowser SignInKind = "browser"
	KindDevice  SignInKind = "device"
)

// Valid reports whether k is "browser" or "device".
func (k SignInKind) Valid() bool {
	return k == KindBrowser || k == KindDevice
}

// SignInOf returns the SignInId prefix of a `<id>.<secret>` token, or "" when invalid.
// Upstream: apps/p4/plugins/sign-in/contract.ts:60-64.
func SignInOf(token string) base.SignInId {
	dot := strings.IndexByte(token, '.')
	if dot <= 0 {
		return ""
	}
	return base.SignInId(token[:dot])
}

// MySignIn is one row of MySignIns.list.
// Upstream: apps/p4/plugins/sign-in/contract.ts:27-35.
type MySignIn struct {
	SignIn     base.SignInId          `json:"signIn"`
	Provider   string                 `json:"provider"`
	Via        *contracts.MessageData `json:"via,omitempty"`
	Label      string                 `json:"label"`
	Kind       SignInKind             `json:"kind"`
	CreatedAt  int64                  `json:"createdAt"`
	LastUsedAt int64                  `json:"lastUsedAt"`
}

// SignInRow is one row as SignIns exposes it (never its token or hash).
// Upstream: apps/p4/plugins/sign-in/contract.server.ts:35-45.
type SignInRow struct {
	SignIn     base.SignInId    `json:"signIn"`
	Provider   string           `json:"provider"`
	Subject    string           `json:"subject"`
	Label      string           `json:"label"`
	Kind       SignInKind       `json:"kind"`
	Principal  base.P4Principal `json:"principal"`
	CreatedAt  int64            `json:"createdAt"`
	LastUsedAt int64            `json:"lastUsedAt"`
}

// IssuedSignIn is returned by SignIns.issue.
type IssuedSignIn struct {
	SignIn base.SignInId `json:"signIn"`
	Token  string        `json:"token"`
}

// Completed is returned by SignInFlow.complete.
type Completed struct {
	Kind   string        `json:"kind"` // "signed-in" or "refused"
	Person string        `json:"person,omitempty"`
	Issued *IssuedSignIn `json:"issued,omitempty"`
	Reason string        `json:"reason,omitempty"` // "unknown" or "removed"
}

// SignInRoute handles a public sign-in provider route under /_pig-roam/sign-in/<name>/ (or its compat aliases).
type SignInRoute func(ctx context.Context, req chordhttp.HttpRequest) (chordhttp.HttpResponse, error)

// SignInProvider is one registered sign-in provider.
// Upstream: apps/p4/plugins/sign-in/contract.server.ts:142-146.
type SignInProvider struct {
	Name   string
	Title  contracts.MessageData
	Routes map[string]SignInRoute
}

// Message catalog ported from apps/p4/plugins/sign-in/messages.ts.
const (
	MsgOwner            = "owner"
	MsgInvite           = "invite"
	MsgSigningIn        = "signingIn"
	MsgLinkUsed         = "linkUsed"
	MsgYourName         = "yourName"
	MsgYourNameHint     = "yourNameHint"
	MsgJoin             = "join"
	MsgRefusedInvalid   = "refusedInvalid"
	MsgRefusedExpired   = "refusedExpired"
	MsgRefusedGone      = "refusedGone"
	MsgRefusedInviter   = "refusedInviter"
	MsgRefusedGuestsOut = "refusedGuestsOut"
	MsgRefusedGroupGone = "refusedGroupGone"
	MsgLinkFailed       = "linkFailed"
	MsgStillSignedIn    = "stillSignedIn"
	MsgNextTime         = "nextTime"
	MsgContinue         = "continueToPi"
	MsgSignedOut        = "signedOut"
	MsgSignInHere       = "signInHere"
	MsgOwnerLinkHint    = "ownerLink"
)

// Message builds a contracts.MessageData in the p4.sign-in namespace.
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

// EnglishMessages holds the exact English strings from apps/p4/plugins/sign-in/messages.ts.
var EnglishMessages = map[string]string{
	MsgOwner:            "Owner link",
	MsgInvite:           "Invite link",
	MsgSigningIn:        "Signing in…",
	MsgLinkUsed:         "This link is used up or expired.",
	MsgYourName:         "Your name",
	MsgYourNameHint:     "The name the others here see.",
	MsgJoin:             "Join",
	MsgRefusedInvalid:   "This link is used up or isn't a valid invite link.",
	MsgRefusedExpired:   "This link has expired. Ask whoever sent it for a new one.",
	MsgRefusedGone:      "The place this link leads to is gone.",
	MsgRefusedInviter:   "Whoever made this link can no longer invite people here. Ask someone there for a new link.",
	MsgRefusedGuestsOut: "Guests have been taken out of this place, so guest links don't work right now. Ask whoever sent it to put Guests back.",
	MsgRefusedGroupGone: "The group this link adds you to is gone. Ask whoever sent it for a new link.",
	MsgLinkFailed:       "Something went wrong. Reload the page to try again.",
	MsgStillSignedIn:    "You're already signed in as {0}.",
	MsgNextTime:         "Next time, open PiG Roam at {0}: this browser stays signed in.",
	MsgContinue:         "Continue to PiG Roam",
	MsgSignedOut:        "Signed out",
	MsgSignInHere:       "Open a sign-in link to use PiG Roam here.",
	MsgOwnerLinkHint:    "On the computer PiG Roam runs on, the pig-roam owner-link command prints the owner's sign-in link.",
}

// Shared Chord schemas.
var (
	SignInKindSchema     = contracts.OneOf("browser", "device")
	SignedInPersonSchema = contracts.Str(contracts.Min(1))

	P4PrincipalSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("person")),
			contracts.Prop("person", contracts.Str()),
			contracts.Prop("name", contracts.Str()),
			contracts.Prop("signIn", contracts.Opt(contracts.Str())),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("worker")),
			contracts.Prop("session", contracts.Str()),
		),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("server"))),
	})

	MySignInSchema = contracts.Obj(
		contracts.Prop("signIn", contracts.Str()),
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("via", contracts.Opt(contracts.MessageSchema)),
		contracts.Prop("label", contracts.Str()),
		contracts.Prop("kind", SignInKindSchema),
		contracts.Prop("createdAt", contracts.Num()),
		contracts.Prop("lastUsedAt", contracts.Num()),
	)

	SignInRowSchema = contracts.Obj(
		contracts.Prop("signIn", contracts.Str()),
		contracts.Prop("provider", contracts.Str()),
		contracts.Prop("subject", contracts.Str()),
		contracts.Prop("label", contracts.Str()),
		contracts.Prop("kind", SignInKindSchema),
		contracts.Prop("principal", P4PrincipalSchema),
		contracts.Prop("createdAt", contracts.Num()),
		contracts.Prop("lastUsedAt", contracts.Num()),
	)

	CompletedSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(
			contracts.Prop("kind", contracts.OneOf("signed-in")),
			contracts.Prop("person", contracts.Str()),
			contracts.Prop("issued", contracts.Obj(
				contracts.Prop("signIn", contracts.Str()),
				contracts.Prop("token", contracts.Str()),
			)),
		),
		contracts.Obj(
			contracts.Prop("kind", contracts.OneOf("refused")),
			contracts.Prop("reason", contracts.OneOf("unknown", "removed")),
		),
	})
)

// MySignIns is the remote contract `p4.sign-in.mine` v1 (apps/p4/plugins/sign-in/contract.ts:46-57).
var MySignIns = mustRemoteContract(PluginID("mine"), contracts.RemoteDeclaration{
	Version:     1,
	Params:      contracts.Params{},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) { return base.ServerAddress(), nil },
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("list", contracts.Obj(
			contracts.Prop("rows", contracts.Arr(MySignInSchema)),
			contracts.Prop("moreAfter", contracts.Bool()),
		)),
	},
	Methods: []contracts.RemoteMethodEntry{
		contracts.Meth("more", contracts.NewMethod()),
		contracts.Meth("revoke", contracts.NewMethod(
			contracts.Obj(contracts.Prop("signIn", contracts.Str())),
			contracts.Bool(),
		)),
	},
})

// SignIns is the local contract `p4.sign-in.sign-ins` v1 (apps/p4/plugins/sign-in/contract.server.ts:51-95).
var SignIns = mustLocalContract(PluginID("sign-ins"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("rows", contracts.Queries(SignInRowSchema, []contracts.Property{
			contracts.Prop("ofPersonByLastUse", contracts.Obj(contracts.Prop("person", SignedInPersonSchema))),
			contracts.Prop("ofIdentity", contracts.Obj(
				contracts.Prop("provider", contracts.Str()),
				contracts.Prop("subject", contracts.Str()),
			)),
			contracts.Prop("all", contracts.Obj()),
		})),
		contracts.Mem("issue", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("person", SignedInPersonSchema),
				contracts.Prop("name", contracts.Str()),
				contracts.Prop("provider", contracts.Str()),
				contracts.Prop("subject", contracts.Str()),
				contracts.Prop("label", contracts.Str()),
				contracts.Prop("kind", SignInKindSchema),
			),
			contracts.Obj(
				contracts.Prop("signIn", contracts.Str()),
				contracts.Prop("token", contracts.Str()),
			),
		)),
		contracts.Mem("verify", contracts.NewMethod(
			contracts.Str(),
			contracts.Union([]contracts.Schema{P4PrincipalSchema, contracts.Nul()}),
		)),
		contracts.Mem("revoke", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("person", SignedInPersonSchema),
				contracts.Prop("signIn", contracts.Str()),
			),
			contracts.Bool(),
		)),
		contracts.Mem("revokeOf", contracts.NewMethod(
			contracts.Obj(contracts.Prop("persons", contracts.Arr(SignedInPersonSchema))),
		)),
		contracts.Mem("urlToken", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("signIn", contracts.Str()),
				contracts.Prop("path", contracts.Str(contracts.Min(1))),
			),
			contracts.Obj(contracts.Prop("url", contracts.Str())),
		)),
	},
})

// SignInFlow is the local contract `p4.sign-in.flow` v1 (apps/p4/plugins/sign-in/contract.server.ts:114-133).
var SignInFlow = mustLocalContract(PluginID("flow"), contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("complete", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("provider", contracts.Str(contracts.Min(1))),
				contracts.Prop("subject", contracts.Str(contracts.Min(1))),
				contracts.Prop("name", contracts.Str(contracts.Min(1), contracts.Max(200))),
				contracts.Prop("makes", contracts.OneOf("person", "none")),
				contracts.Prop("groups", contracts.Opt(contracts.Arr(contracts.Str(contracts.Min(1), contracts.Max(200))))),
				contracts.Prop("label", contracts.Str()),
				contracts.Prop("kind", SignInKindSchema),
			),
			CompletedSchema,
		)),
		contracts.Mem("identify", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("provider", contracts.Str(contracts.Min(1))),
				contracts.Prop("subject", contracts.Str(contracts.Min(1))),
				contracts.Prop("person", SignedInPersonSchema),
			),
		)),
		contracts.Mem("revokeIdentity", contracts.NewMethod(
			contracts.Obj(
				contracts.Prop("provider", contracts.Str(contracts.Min(1))),
				contracts.Prop("subject", contracts.Str(contracts.Min(1))),
			),
		)),
	},
})

// SignInProvidersRegistry is the registry `p4.sign-in.providers` v1
// (apps/p4/plugins/sign-in/contract.server.ts:149-151).
var SignInProvidersRegistry = mustRegistry[SignInProvider, map[string]SignInProvider](PluginID("providers"), 1)

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("signin: define local contract %s: %v", name, err))
	}
	return c
}

func mustRemoteContract(name string, decl contracts.RemoteDeclaration) *contracts.Contract {
	c, err := contracts.Remote(name, decl)
	if err != nil {
		panic(fmt.Sprintf("signin: define remote contract %s: %v", name, err))
	}
	return c
}

func mustRegistry[C, V any](name string, version int) registries.Registry[C, V] {
	r, err := registries.DefineRegistry[C, V](name, registries.DefineRegistryOptions{Version: version})
	if err != nil {
		panic(fmt.Sprintf("signin: define registry %s: %v", name, err))
	}
	return r
}
