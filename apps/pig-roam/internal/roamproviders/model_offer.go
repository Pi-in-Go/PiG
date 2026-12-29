package roamproviders

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
)

// ModelChoice aliases providers.ModelChoice for convenience.
type ModelChoice = providers.ModelChoice

// HarnessModelChoice aliases harness.ModelChoice (uses ThinkingLevel).
type HarnessModelChoice = harness.ModelChoice

// OfferedModel is the model a choice names among the rows, with its provider's
// name as people know it (its row's `Name`).
// Upstream: apps/p4/plugins/providers/model-offer.ts:8.
type OfferedModel struct {
	ProviderLabel string    `json:"providerLabel"`
	Model         ModelInfo `json:"model"`
}

// ModelOffer describes whether a choice is offered among a page's model lists.
// Upstream: apps/p4/plugins/providers/model-offer.ts:14.
type ModelOffer string

const (
	OfferOffered ModelOffer = "offered"
	OfferGone    ModelOffer = "gone"
	OfferNone    ModelOffer = "none"
)

// GetOfferedModel returns the model `choice` names among `models`, with its
// provider's label (`row.Name`), or false when not offered there.
// Upstream: apps/p4/plugins/providers/model-offer.ts:17-21.
func GetOfferedModel(models []ProviderRows, choice ModelChoice) (OfferedModel, bool) {
	pid := ProviderID(choice.Provider)
	mid := ModelID(choice.Model)
	for _, row := range models {
		if row.Provider != pid {
			continue
		}
		for _, info := range row.Models {
			if info.Model == mid {
				return OfferedModel{ProviderLabel: row.Name, Model: info}, true
			}
		}
	}
	return OfferedModel{}, false
}

// CheckModelOffer reports whether `choice` is offered among `models` (`offered`,
// `gone`, or `none` when choice is nil and no provider offers a model).
// Upstream: apps/p4/plugins/providers/model-offer.ts:24-27.
func CheckModelOffer(models []ProviderRows, choice *ModelChoice) ModelOffer {
	if choice == nil {
		for _, row := range models {
			if len(row.Models) > 0 {
				return OfferOffered
			}
		}
		return OfferNone
	}
	if _, ok := GetOfferedModel(models, *choice); ok {
		return OfferOffered
	}
	return OfferGone
}
