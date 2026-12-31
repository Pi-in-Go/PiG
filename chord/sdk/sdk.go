// SPDX-License-Identifier: MIT

// Package sdk provides the Pure Go PiG Roam Plugin SDK.
//
// Plugins define Chord facets over chord/next/host and run as standalone Go
// binaries communicating with a PiG Roam host over chord/next/link protocol v6
// on stdin/stdout — with zero Node.js dependency.
package sdk

import (
	"io/fs"
	"sync"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// Thin ergonomic re-exports over chord/next/host so plugin authors only need
// chord/sdk alongside chord/next/contracts and chord/delta.
type (
	Facet         = host.Facet
	FacetHost     = host.FacetHost
	FacetSelf     = host.FacetSelf
	ServeOptions  = host.ServeOptions
	HostFacet     = host.HostFacet
	Self          = host.Self
	Ctx           = host.Ctx
	Host          = host.Host
	HostOptions   = host.HostOptions
	LinkOptions   = host.LinkOptions
	Reference     = host.Reference
	LocalFactory  = host.LocalFactory
	RemoteFactory = host.RemoteFactory
)

// DefineFacet defines a Chord plugin facet.
func DefineFacet(setup func(h FacetHost, self FacetSelf) error) Facet {
	return host.DefineFacet(setup)
}

// Constant wraps a static JSON value as a Chord watchable for state members.
func Constant(value delta.JsonValue) chord.Watchable[delta.JsonValue] {
	return host.Expose(state.NewConstant(value))
}

// Manifest describes a pure-Go PiG Roam plugin.
type Manifest struct {
	Name        string `json:"name"`
	Version     string `json:"version,omitempty"`
	Description string `json:"description,omitempty"`
	// WebFS is an optional embedded filesystem (e.g. //go:embed web/*) containing
	// the plugin's static web UI assets. When non-nil, RunStdio automatically
	// serves WebAssetsContract so the host can serve these assets over HTTP.
	WebFS fs.FS `json:"-"`
}

// Plugin configures a standalone pure-Go PiG Roam plugin executed via RunStdio.
type Plugin struct {
	Manifest Manifest
	// Facet is the primary facet loaded under Manifest.Name.
	Facet Facet
	// Facets are optional additional facets loaded alongside Facet.
	Facets []HostFacet
	// Address optionally overrides the Chord host address for this plugin.
	// When nil, defaults to GoPluginAddress(Manifest.Name).
	Address *contracts.Address
	// Principal optionally overrides the Chord principal for this plugin host.
	// When nil, defaults to GoPluginPrincipal(Manifest.Name).
	Principal data.Principal
	// OnError receives background Chord host errors. Defaults to logging on stderr.
	OnError func(host.HostError)
}

var (
	goPluginKindOnce sync.Once
	goPluginKind     *contracts.HostKind

	webAssetsContractOnce sync.Once
	webAssetsContract     *contracts.Contract
)

// GoPluginHostKind returns the Chord HostKind ("go-plugin", param "name": str)
// used to route remote contracts to standalone Go plugin processes.
func GoPluginHostKind() *contracts.HostKind {
	goPluginKindOnce.Do(func() {
		kind, err := contracts.NewHostKind("go-plugin", contracts.Prop("name", contracts.Str()))
		if err != nil {
			panic("chord/sdk: declare go-plugin host kind: " + err.Error())
		}
		goPluginKind = kind
	})
	return goPluginKind
}

// GoPluginAddress returns the Chord Address for a named Go plugin.
func GoPluginAddress(name string) contracts.Address {
	params := delta.NewJsonObject(1)
	params.Set("name", name)
	return GoPluginHostKind().Address(params)
}

// GoPluginPrincipal returns the default Chord Principal for a named Go plugin.
func GoPluginPrincipal(name string) data.Principal {
	p := delta.NewJsonObject(2)
	p.Set("kind", "go-plugin")
	p.Set("name", name)
	return p
}

// HostPrincipal returns the default Chord Principal representing the parent Roam host.
func HostPrincipal() data.Principal {
	p := delta.NewJsonObject(1)
	p.Set("kind", "roam-host")
	return p
}

// WebAssetsContract returns the built-in remote Chord contract used to fetch
// embedded WebFS assets from a running Go plugin process over protocol v6.
func WebAssetsContract() *contracts.Contract {
	webAssetsContractOnce.Do(func() {
		c, err := contracts.Remote("roam.go-plugin.assets", contracts.RemoteDeclaration{
			Version: 1,
			Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
			HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
				name, _ := params.Value("plugin").(string)
				return GoPluginAddress(name), nil
			},
			State: []contracts.RemoteStateEntry{
				contracts.StateEntry("name", contracts.Str()),
				contracts.StateEntry("version", contracts.Str()),
			},
			Methods: []contracts.RemoteMethodEntry{
				contracts.Meth("readFile", contracts.NewMethod(
					contracts.Obj(contracts.Prop("path", contracts.Str())),
					contracts.Obj(
						contracts.Prop("found", contracts.Bool()),
						contracts.Prop("contentType", contracts.Str()),
						contracts.Prop("bodyBase64", contracts.Str()),
					),
				)),
			},
		})
		if err != nil {
			panic("chord/sdk: declare web assets contract: " + err.Error())
		}
		webAssetsContract = c
	})
	return webAssetsContract
}
