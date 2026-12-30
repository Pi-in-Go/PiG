// SPDX-License-Identifier: MIT

// Command roam-go-plugin is a minimal standalone pure-Go PiG Roam plugin
// using chord/sdk over chord/next/link protocol v6 with an embedded web UI.
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"syscall"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/sdk"
)

//go:embed web/*
var embeddedWeb embed.FS

const pluginName = "roam-go-example"

func greeterContract() *contracts.Contract {
	c, err := contracts.Remote("roam.example.greeter", contracts.RemoteDeclaration{
		Version: 1,
		Params:  contracts.Params{contracts.Prop("plugin", contracts.Str())},
		HostAddress: func(params *delta.JsonObject) (contracts.Address, error) {
			name, _ := params.Value("plugin").(string)
			return sdk.GoPluginAddress(name), nil
		},
		State: []contracts.RemoteStateEntry{
			contracts.StateEntry("greeting", contracts.Str()),
		},
		Methods: []contracts.RemoteMethodEntry{
			contracts.Meth("greet", contracts.NewMethod(
				contracts.Obj(contracts.Prop("name", contracts.Str())),
				contracts.Obj(contracts.Prop("message", contracts.Str())),
			)),
		},
	})
	if err != nil {
		panic("declare greeter contract: " + err.Error())
	}
	return c
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "roam-go-plugin: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	webFS, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		return fmt.Errorf("sub web fs: %w", err)
	}

	greeter := greeterContract()
	facet := sdk.DefineFacet(func(h sdk.FacetHost, _ sdk.FacetSelf) error {
		return h.Serve(greeter, func(_ *delta.JsonObject, _ data.Principal, _ sdk.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"greeting": sdk.Constant("Hello from Pure Go PiG Roam Plugin!"),
				},
				Methods: map[string]contracts.MethodFunction{
					"greet": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						who := "world"
						if obj, ok := args.(*delta.JsonObject); ok {
							if s, ok := obj.Value("name").(string); ok && s != "" {
								who = s
							}
						}
						out := delta.NewJsonObject(1)
						out.Set("message", fmt.Sprintf("Hello, %s! (served by pure Go over Chord v6)", who))
						return out, nil
					},
				},
			}, nil
		}, sdk.ServeOptions{})
	})

	return sdk.RunStdio(ctx, sdk.Plugin{
		Manifest: sdk.Manifest{
			Name:        pluginName,
			Version:     "0.1.0",
			Description: "Minimal standalone pure-Go PiG Roam plugin example",
			WebFS:       webFS,
		},
		Facet: facet,
	})
}
