package things

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

// ModelOfferChecker checks whether (providerID, modelID) is offered to workspace.
// Ported from apps/p4/plugins/things/model-offered.ts:10.
type ModelOfferChecker func(ctx context.Context, workspace, providerID, modelID string) (bool, error)

// ModelOffered builds a ModelOfferChecker backed by the providers plugin's
// `p4.providers.new-session-models` contract (`NewSessionModels`, method `listOffers`)
// called as server root on host `h` (apps/p4/plugins/things/model-offered.ts:10-26).
func ModelOffered(h host.Host, newSessionModelsContract *contracts.Contract) ModelOfferChecker {
	return func(ctx context.Context, workspace, providerID, modelID string) (bool, error) {
		if h == nil || newSessionModelsContract == nil {
			return false, nil
		}
		ref, err := h.Get(ctx, newSessionModelsContract, delta.JsonObjectOf("workspace", workspace), host.GetOptions{})
		if err != nil {
			return false, err
		}
		defer ref.Release()
		res, err := ref.Call("listOffers", delta.JsonObjectOf("provider", providerID, "model", modelID), ctx)
		if err != nil {
			return false, err
		}
		if b, ok := res.(bool); ok {
			return b, nil
		}
		if obj, ok := res.(*delta.JsonObject); ok && obj != nil {
			if offered, ok := obj.Value("offered").(bool); ok {
				return offered, nil
			}
		}
		if arr, ok := res.([]delta.JsonValue); ok {
			for _, item := range arr {
				obj, ok := item.(*delta.JsonObject)
				if !ok || obj == nil {
					continue
				}
				p, _ := obj.Value("provider").(string)
				m, _ := obj.Value("model").(string)
				if p == providerID && (modelID == "" || m == modelID) {
					return true, nil
				}
			}
		}
		return false, nil
	}
}
