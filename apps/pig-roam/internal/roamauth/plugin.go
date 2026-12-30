// Package roamauth ports upstream apps/p4/plugins/auth (pi.auth): the shared sign-in contract (attempts, prompts,
// notices, flows), Auth's server contract (credential flows, per-person sign-ins, the OAuth return receiver, the
// hand-off to the vault), the person-facing texts for pi-ai's login flows, the per-person sign-in state machine and the
// server facet that serves them. The sign-in form (`sign-in-form.tsx`, `web.tsx`) and its style sheet are browser UI
// and stay out of scope; `contract_web.go` keeps only the form's props as data.
//
// It sits beside internal/providers, which ports the model providers' own copy of these sign-ins (their contract names
// live under `p4.providers`); this package is Auth's own (`pi.auth`).
package roamauth

// PluginName is Auth's declared name (`pi.auth`): the maker of each of its names, `pi.auth.<short>`.
// Upstream: apps/p4/plugins/auth/plugin.ts.
const PluginName = "pi.auth"

// PluginID builds a `pi.auth.<short>` name.
// Upstream: apps/p4/plugins/auth/plugin.ts (`authPlugin.id`).
func PluginID(short string) string {
	return PluginName + "." + short
}
