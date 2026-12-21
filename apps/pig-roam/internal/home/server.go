package home

import (
	"context"
	"fmt"
	"sync"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// The home plugin on the server (target §21, "Home"): at its start it makes the
// home app the install's default, only while none is set (`Things.offerDefaultApp`:
// one write that checks and sets). A default once set never goes back to none,
// so an owner's choice is never replaced and the check is the record: no store
// of its own.
//
// Upstream: apps/p4/plugins/home/server.ts.

// DefaultObjectName is the local singleton contract name (`pi.home.default`)
// contributed by the home server facet to run its startup pass.
var DefaultObjectName = PluginID("default")

// DefaultAppOfferer offers an app ID as the install's default app only when no
// default app is currently set.
type DefaultAppOfferer interface {
	OfferDefaultApp(ctx context.Context, app string) error
}

// DefaultAppOffererFunc adapts a function to DefaultAppOfferer.
type DefaultAppOffererFunc func(ctx context.Context, app string) error

// OfferDefaultApp implements DefaultAppOfferer.
func (f DefaultAppOffererFunc) OfferDefaultApp(ctx context.Context, app string) error {
	return f(ctx, app)
}

// ThingsContractName is the local/server Things contract name used when
// ServerFacet resolves offerDefaultApp via Chord.
const ThingsContractName = "p4.things.things"

// ThingsContract is the local contract exposing `offerDefaultApp` on the server
// host (matching upstream `@earendil-works/p4/v1/server` `Things`).
var ThingsContract = mustLocalContract(ThingsContractName, contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{
		contracts.Mem("offerDefaultApp", contracts.NewMethod(contracts.Obj(
			contracts.Prop("app", contracts.Str()),
		))),
	},
})

var defaultStartupContract = mustLocalContract(DefaultObjectName, contracts.LocalDeclaration{
	Version: 1,
	Params:  contracts.Params{},
	Members: []contracts.LocalEntry{},
})

func mustLocalContract(name string, decl contracts.LocalDeclaration) *contracts.Contract {
	c, err := contracts.Local(name, decl)
	if err != nil {
		panic(fmt.Sprintf("home: local contract %s: %v", name, err))
	}
	return c
}

// ServerFacet returns the host.Facet for `pi.home` on the server.
// If offerer is non-nil, the startup pass calls offerer.OfferDefaultApp(ctx, HomeApp).
// If offerer is nil, the startup pass gets ThingsContract from the Chord host
// and invokes its `offerDefaultApp` method with `{app: HomeApp}`.
func ServerFacet(offerer DefaultAppOfferer) host.Facet {
	return host.DefineFacet(func(h host.FacetHost, _ host.FacetSelf) error {
		return ServeServerFacet(h, offerer)
	})
}

// ServeServerFacet registers the home plugin's startup contribution on h.
func ServeServerFacet(h host.FacetHost, offerer DefaultAppOfferer) error {
	return h.Serve(
		defaultStartupContract,
		func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			var thingsRef *host.Reference
			if offerer == nil {
				thingsRef = self.Get(ThingsContract, delta.NewJsonObject(0))
			}
			// One pass at the start (runs off the section loop during activation;
			// a failure retries after Chord's backoff).
			self.Open(
				func(ctx context.Context) (any, error) {
					if offerer != nil {
						return nil, offerer.OfferDefaultApp(ctx, HomeApp)
					}
					_, err := thingsRef.Call("offerDefaultApp", delta.JsonObjectOf("app", HomeApp), ctx)
					return nil, err
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error {
					return nil
				},
			)
			return contracts.MembersImplementation{}, nil
		},
		host.ServeOptions{},
	)
}

// WorldOfferer adapts *things.World into a conditional DefaultAppOfferer that
// sets the install's default app only when none is set yet.
type WorldOfferer struct {
	mu    sync.Mutex
	world *things.World
}

// NewWorldOfferer returns a conditional DefaultAppOfferer backed by w.
func NewWorldOfferer(w *things.World) *WorldOfferer {
	return &WorldOfferer{world: w}
}

// OfferDefaultApp sets app as the default app on w only if no default app is
// currently set (mirroring upstream `Things.offerDefaultApp`).
func (o *WorldOfferer) OfferDefaultApp(_ context.Context, app string) error {
	if o == nil || o.world == nil {
		return fmt.Errorf("home: nil things world")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	server := things.Caller{Kind: "server"}
	current, err := o.world.DefaultApp(server)
	if err != nil {
		return err
	}
	if current != "" {
		return nil
	}
	return o.world.SetDefaultApp(server, app)
}
