package roamthings

import (
	"context"
	"slices"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Workspace move options contributed by plugins for post-move steps.
// Upstream: apps/p4/src/things/move-options.ts.

// MoveOptionsRegistryName is the page registry name `pi.things.move-options`.
var MoveOptionsRegistryName = PluginID("move-options")

// MoveOffer is one option's offer for a move: its label, default toggle state, and post-move Run step.
type MoveOffer struct {
	Label     contracts.MessageData
	ByDefault bool
	Run       func(ctx context.Context) error
}

// MoveOfferArgs are passed to each matching MoveOption.Offer.
type MoveOfferArgs struct {
	Workspace string
	Kind      string
	To        string
}

// MoveOption is one plugin's move option for a set of workspace kinds.
type MoveOption struct {
	Kinds []string
	Offer func(ctx context.Context, args MoveOfferArgs) (*MoveOffer, error)
}

// OffersOf collects every non-nil MoveOffer from options whose Kinds includes args.Kind, in order.
func OffersOf(ctx context.Context, options []MoveOption, args MoveOfferArgs) ([]MoveOffer, error) {
	var offers []MoveOffer
	for _, opt := range options {
		if !slices.Contains(opt.Kinds, args.Kind) || opt.Offer == nil {
			continue
		}
		offer, err := opt.Offer(ctx, args)
		if err != nil {
			return nil, err
		}
		if offer != nil {
			offers = append(offers, *offer)
		}
	}
	return offers, nil
}
