package roamauth

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
)

// ServerFacet returns Auth's server facet: collects sign-in flows, serves people's attempts,
// and holds pending browser returns.
// Upstream: apps/p4/plugins/auth/server.ts.
func ServerFacet(opts ...SignInOptions) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, self host.FacetSelf) error {
		return ServeServerFacet(h, self, opts...)
	})
}

// ServeServerFacet registers OAuthReturnReceiver, contributes NewOAuthReturns(),
// registers CredentialFlows, and serves CredentialSignIns and CredentialSignIn.
// Upstream: apps/p4/plugins/auth/server.ts.
func ServeServerFacet(h host.FacetHost, self host.FacetSelf, opts ...SignInOptions) error {
	if err := h.Serve(
		base.EraseRegistry(OAuthReturnReceiver),
		registries.RegistryProvider[OAuthReturnHandler, OAuthReturnHandler]{
			Compose: ComposeOAuthReturnReceiver,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	if err := self.Contribute(base.EraseRegistry(OAuthReturnReceiver), OAuthReturnHandler(NewOAuthReturns())); err != nil {
		return err
	}
	if err := h.Serve(
		base.EraseRegistry(CredentialFlows),
		registries.RegistryProvider[[]*CredentialFlow, *OrderedMap[FlowName, TableItem[*CredentialFlow]]]{
			Compose: ComposeCredentialFlows,
		}.Erase(),
		host.ServeOptions{},
	); err != nil {
		return err
	}
	return ServeCredentialSignIns(h, opts...)
}

// ComposeOAuthReturnReceiver keeps the first contributed OAuthReturnHandler and reports if >1 plugins contribute.
// Upstream: apps/p4/plugins/auth/server.ts.
func ComposeOAuthReturnReceiver(
	table registries.RegistryTable[OAuthReturnHandler],
	ctx registries.ComposeContext,
) (OAuthReturnHandler, error) {
	if len(table) > 1 && ctx.Report != nil {
		plugins := make([]string, len(table))
		for i, item := range table {
			plugins[i] = item.Plugin
		}
		ctx.Report(registries.RegistryConflict{
			Message: "only Auth supplies the OAuth return receiver",
			Plugins: plugins,
		})
	}
	if len(table) == 0 {
		return nil, nil
	}
	return table[0].Value, nil
}

// ComposeCredentialFlows collects sign-in flows in table order, keeping the first per FlowName and reporting duplicates.
// Upstream: apps/p4/plugins/auth/server.ts.
func ComposeCredentialFlows(
	table registries.RegistryTable[[]*CredentialFlow],
	ctx registries.ComposeContext,
) (*OrderedMap[FlowName, TableItem[*CredentialFlow]], error) {
	flows := NewOrderedMap[FlowName, TableItem[*CredentialFlow]]()
	for _, contrib := range table {
		for _, flow := range contrib.Value {
			if flow == nil {
				continue
			}
			if taken, exists := flows.Get(flow.Flow); exists {
				if ctx.Report != nil {
					ctx.Report(registries.RegistryConflict{
						Message: fmt.Sprintf("%q is contributed twice", string(flow.Flow)),
						Plugins: []string{taken.Plugin, contrib.Plugin},
					})
				}
				continue
			}
			flows.set(flow.Flow, TableItem[*CredentialFlow]{Value: flow, Plugin: contrib.Plugin})
		}
	}
	return flows, nil
}
