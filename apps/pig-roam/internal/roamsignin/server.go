package roamsignin

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// ServerFacetOptions configures ServeServerFacet.
type ServerFacetOptions struct {
	World          *things.World
	SignInsOptions signin.SignInsOptions
	MineOptions    MineOptions
	PeopleOptions  PeopleOptions
	Registry       *signin.ProviderRegistry
	OwnerLink      *signin.OwnerLink
}

// ServerFacetHandles exposes the runtime handles initialized by ServeServerFacet.
type ServerFacetHandles struct {
	Controller *signin.SignInsController
	OwnerLink  *signin.OwnerLink
	Registry   *signin.ProviderRegistry
}

// ServeServerFacet composes all sign-in server facets: SignIns, SignInFlow,
// SignInProviders registry, Owner provider, Invite provider, MySignIns (`mine.go`),
// and PeopleSignIns (`people.go`).
// Upstream: apps/p4/plugins/sign-in/server.ts:17-26.
func ServeServerFacet(h host.FacetHost, _ host.FacetSelf, opts ServerFacetOptions) (*ServerFacetHandles, error) {
	ctrl, err := signin.ServeSignIns(h, opts.SignInsOptions)
	if err != nil {
		return nil, err
	}
	if err := signin.ServeFlow(h, signin.WorldFlowStore{World: opts.World}); err != nil {
		return nil, err
	}
	if err := signin.ServeProvidersRegistry(h); err != nil {
		return nil, err
	}
	reg := opts.Registry
	if reg == nil {
		reg = signin.NewProviderRegistry()
	}
	ownerLink := opts.OwnerLink
	if ownerLink == nil {
		ownerLink = signin.NewOwnerLink(nil)
	}
	if opts.World != nil {
		ownerFn := func(_ context.Context) (string, string, error) {
			id := opts.World.MachineOwner()
			if id == "" {
				return "", "", nil
			}
			info, err := opts.World.Me(things.PersonCaller(id))
			if err != nil || info == nil {
				return id, "", nil
			}
			return id, info.Name, nil
		}
		reg.Register(PluginName, signin.NewOwnerProvider(ownerLink, ownerFn, nil, nil))
	}
	if err := ServeMine(h, opts.MineOptions); err != nil {
		return nil, err
	}
	peopleOpts := opts.PeopleOptions
	if peopleOpts.IsOwner == nil && opts.World != nil {
		peopleOpts.IsOwner = func(_ context.Context, person base.PersonId) bool {
			return opts.World.MachineOwner() == string(person)
		}
	}
	if err := ServePeople(h, peopleOpts); err != nil {
		return nil, err
	}
	return &ServerFacetHandles{
		Controller: ctrl,
		OwnerLink:  ownerLink,
		Registry:   reg,
	}, nil
}
