package mcp

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamauth"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ServerFacetOptions configures ServeServerFacet.
type ServerFacetOptions struct {
	World                     *things.World
	SignInsOptions            SignInsOptions
	ConnectionOptions         ConnectionOptions
	SignInFlowOptions         SignInFlowOptions
	CredentialSignInsContract *contracts.Contract
	// GetHost optionally supplies the host.Host for World lifecycle hooks before
	// any McpServer or McpFiles object is activated.
	GetHost func() host.Host
	// ContributeCredentialFlow registers McpSignInFlow into AuthCredentialFlowsRegistry when non-nil.
	ContributeCredentialFlow func(flow AuthCredentialFlow) error
	// RegisterOAuthRoutes registers the HTTPS OAuth start & callback routes when true.
	RegisterOAuthRoutes bool
	// OAuthReturns optionally supplies a fixed OAuthReturnHandler for tests.
	OAuthReturns func() roamauth.OAuthReturnHandler
}

// ServeServerFacet serves all server-side mcp plugin registries, local stores,
// ThingKinds (`McpServerKind`, `McpFilesKind`), connection objects, and OAuth
// sign-in routes and flows on h / self.
// Upstream: apps/p4/plugins/mcp/server.ts:19-74.
func ServeServerFacet(h host.FacetHost, self host.FacetSelf, opts ServerFacetOptions) error {
	if err := ServeSignInSources(h); err != nil {
		return err
	}
	if err := ServeStore(h); err != nil {
		return err
	}
	if err := ServeSignIns(h, opts.SignInsOptions); err != nil {
		return err
	}
	if err := ServeConnection(h, opts.ConnectionOptions); err != nil {
		return err
	}

	var hostMu sync.RWMutex
	var cachedHost host.Host
	setHost := func(hh host.Host) {
		if hh == nil {
			return
		}
		hostMu.Lock()
		cachedHost = hh
		hostMu.Unlock()
	}
	getHost := func() host.Host {
		hostMu.RLock()
		hh := cachedHost
		hostMu.RUnlock()
		if hh != nil {
			return hh
		}
		if opts.GetHost != nil {
			return opts.GetHost()
		}
		return nil
	}

	if err := ServeMcpServer(h, McpServerOptions{
		World:                     opts.World,
		GetHost:                   getHost,
		OnHost:                    setHost,
		CredentialSignInsContract: opts.CredentialSignInsContract,
	}); err != nil {
		return err
	}

	if err := ServeFilesStore(h); err != nil {
		return err
	}
	if err := serveMcpFilesKind(h, opts.World, getHost, setHost); err != nil {
		return err
	}

	returnsFn := opts.OAuthReturns
	if returnsFn == nil {
		returnsFn = func() roamauth.OAuthReturnHandler {
			hh := getHost()
			if hh == nil {
				return nil
			}
			src, err := hh.Registry(context.Background(), base.EraseRegistry(AuthOAuthReturnReceiverRegistry), host.GetOptions{})
			if err != nil || src == nil {
				return nil
			}
			v, _ := src.Value().(roamauth.OAuthReturnHandler)
			return v
		}
	}
	if opts.RegisterOAuthRoutes && self != nil {
		if err := ServeMcpOAuth(self, returnsFn); err != nil {
			return err
		}
	}
	if self != nil || opts.ContributeCredentialFlow != nil {
		flow := McpSignInFlow(returnsFn, getHost, opts.SignInFlowOptions)
		if opts.ContributeCredentialFlow != nil {
			if err := opts.ContributeCredentialFlow(flow); err != nil {
				return err
			}
		} else if self != nil {
			if err := self.Contribute(base.EraseRegistry(AuthCredentialFlowsRegistry), []*roamauth.CredentialFlow{flow}); err != nil {
				return err
			}
		}
	}

	return nil
}

func serveMcpFilesKind(
	h host.FacetHost,
	world *things.World,
	getHost func() host.Host,
	onHost func(host.Host),
) error {
	if world != nil {
		world.RegisterKind(McpFilesKind, &things.KindHookSet{
			Making: func(thingID, _ string, input any) error {
				hh := getHost()
				if hh == nil {
					return nil
				}
				sw := extractSomeFilesSwitches(input)
				if sw.MachineFile == nil && sw.ProjectFile == nil {
					return nil
				}
				ctx := context.Background()
				storeRef, err := hh.Get(ctx, McpFilesStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer storeRef.Release()
				swObj := delta.NewJsonObject(2)
				if sw.MachineFile != nil {
					swObj.Set("machineFile", *sw.MachineFile)
				}
				if sw.ProjectFile != nil {
					swObj.Set("projectFile", *sw.ProjectFile)
				}
				_, err = storeRef.Call("set", delta.JsonObjectOf("thing", thingID, "switches", swObj), ctx)
				return err
			},
			Deleted: func(thingID string) error {
				hh := getHost()
				if hh == nil {
					return nil
				}
				ctx := context.Background()
				storeRef, err := hh.Get(ctx, McpFilesStore, delta.NewJsonObject(0), host.GetOptions{})
				if err != nil {
					return err
				}
				defer storeRef.Release()
				_, err = storeRef.Call("clear", delta.JsonObjectOf("thing", thingID), ctx)
				return err
			},
		})
	}

	admit := func(params *delta.JsonObject, principal data.Principal, _ host.AdmitSelf) (chord.Watchable[delta.JsonValue], error) {
		parsed, ok := base.ParsePrincipal(principal)
		if !ok {
			return host.Expose(state.NewConstant(host.Deny("mcp: invalid principal"))), nil
		}
		if world == nil || parsed.Kind == "server" {
			return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
				"name", jsonStr(params, "thing"),
				"granted", []any{"read", "edit"},
			)))), nil
		}
		ws := jsonStr(params, "workspace")
		thingID := jsonStr(params, "thing")
		caller := things.CallerFromPrincipal(principal, world)
		ans := world.Answers(ws, caller)[thingID]
		if ans == nil {
			return host.Expose(state.NewConstant(host.Deny("mcp: files thing is not accessible here"))), nil
		}
		granted := make([]any, 0, len(ans.Ticks))
		for _, tick := range ans.Ticks {
			granted = append(granted, tick)
		}
		return host.Expose(state.NewConstant(host.Allow(delta.JsonObjectOf(
			"name", ans.Name,
			"granted", granted,
		)))), nil
	}

	return h.Serve(
		McpFilesKind.Contract,
		host.AdmittedFactory(func(params *delta.JsonObject, _ data.Principal, admitted host.AdmittedValue, self host.Self) (contracts.MembersImplementation, error) {
			if onHost != nil {
				if hh, ok := self.(interface{ Host() host.Host }); ok {
					onHost(hh.Host())
				}
			}
			thing := jsonStr(params, "thing")
			nameVal := thing
			if admitted.Data != nil {
				if n := jsonStr(admitted.Data, "name"); n != "" {
					nameVal = n
				}
			}
			storeRef := self.Get(McpFilesStore, delta.NewJsonObject(0))
			switchesDoc, err := storeRef.Keyed("switches").At(thing)
			if err != nil {
				return contracts.MembersImplementation{}, err
			}

			machineDerived := self.Derive([]any{switchesDoc}, func(vals []any) (delta.JsonValue, error) {
				return filesSwitchesFromJSON(vals[0]).MachineFile, nil
			})
			projectDerived := self.Derive([]any{switchesDoc}, func(vals []any) (delta.JsonValue, error) {
				return filesSwitchesFromJSON(vals[0]).ProjectFile, nil
			})

			return contracts.MembersImplementation{
				State: map[string]chord.Watchable[delta.JsonValue]{
					"name": host.Expose(state.NewConstant(delta.JsonValue(nameVal))),
				},
				StateBuild: map[string]contracts.StateBuilder{
					"machineFile": func() chord.Watchable[delta.JsonValue] { return machineDerived },
					"projectFile": func() chord.Watchable[delta.JsonValue] { return projectDerived },
				},
				Methods: map[string]contracts.MethodFunction{
					"set": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						_, err := storeRef.Call("set", delta.JsonObjectOf("thing", thing, "switches", args), ctx)
						return nil, err
					},
				},
			}, nil
		}),
		host.ServeOptions{Admit: admit},
	)
}

func extractSomeFilesSwitches(raw any) SomeFilesSwitches {
	var out SomeFilesSwitches
	switch v := raw.(type) {
	case SomeFilesSwitches:
		return v
	case *SomeFilesSwitches:
		if v != nil {
			return *v
		}
	case map[string]any:
		if b, ok := v["machineFile"].(bool); ok {
			out.MachineFile = &b
		}
		if b, ok := v["projectFile"].(bool); ok {
			out.ProjectFile = &b
		}
	case *delta.JsonObject:
		if v != nil {
			if b, ok := v.Value("machineFile").(bool); ok {
				out.MachineFile = &b
			}
			if b, ok := v.Value("projectFile").(bool); ok {
				out.ProjectFile = &b
			}
		}
	}
	return out
}

var _ = fmt.Sprintf
