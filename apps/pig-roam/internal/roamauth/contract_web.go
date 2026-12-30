package roamauth

import "context"

// SignInFormToken is Auth's component token on the page (`pi.auth.sign-in-form`).
// The React component itself (`sign-in-form.tsx`, `web.tsx`) stays out of scope.
// Upstream: apps/p4/plugins/auth/contract.web.ts (`SignInForm`).
var SignInFormToken = PluginID("sign-in-form")

// SignInForThing describes a sign-in scoped to a Thing (e.g. an MCP server).
// Upstream: apps/p4/plugins/auth/contract.web.ts (`SignInForThing`).
type SignInForThing struct {
	Thing   ThingID
	Methods []string // nil/empty offers every method of the flow.
	Start   func(ctx context.Context, method string) (AttemptID, error)
}

// SignInFormProps describes the inputs taken by the shared sign-in form.
// Upstream: apps/p4/plugins/auth/contract.web.ts (`SignInFormProps`).
type SignInFormProps struct {
	Flow     FlowName
	Name     string
	OnDone   func(attempt AttemptID)
	OnUndone func()
	ForThing *SignInForThing
}
