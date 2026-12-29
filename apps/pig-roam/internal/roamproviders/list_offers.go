package roamproviders

import (
	"context"
	"slices"
	"sync"

	"github.com/Pi-in-Go/PiG/chord"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/state"
)

// ListOffers checks whether `sessionModelsRef` (a SessionModels reference held by caller)
// lists `choice.Provider` once `complete` becomes true and whether that provider's
// `ModelProviderModels.models` includes `choice.Model` (watching once and stopping immediately).
// Upstream: apps/p4/plugins/providers/list-offers.ts:13-25.
func ListOffers(ctx context.Context, h host.Host, sessionModelsRef *host.Reference, choice ModelChoice) (bool, error) {
	if sessionModelsRef == nil || h == nil {
		return false, nil
	}
	if err := waitUntilBool(ctx, sessionModelsRef.Member("complete"), true); err != nil {
		return false, err
	}
	providersVal, err := sessionModelsRef.Member("providers").Value()
	if err != nil {
		return false, err
	}
	listed := false
	if arr, ok := providersVal.([]any); ok {
		for _, raw := range arr {
			if s, ok := raw.(string); ok && s == string(choice.Provider) {
				listed = true
				break
			}
		}
	}
	if !listed {
		return false, nil
	}

	mpmRef, err := h.Get(ctx, ModelProviderModels, delta.JsonObjectOf("provider", string(choice.Provider)), host.GetOptions{})
	if err != nil {
		return false, err
	}
	defer mpmRef.Release()

	watch, err := mpmRef.Member("models").Watch(ctx)
	if err != nil {
		return false, err
	}
	val := watch.Value()
	_, _ = watch.Stop()

	arr, ok := val.([]any)
	if !ok {
		return false, nil
	}
	for _, raw := range arr {
		if info, ok := ModelInfoFromJSON(raw); ok && string(info.Model) == string(choice.Model) {
			return true, nil
		}
	}
	return false, nil
}

// waitUntilBool watches a Chord ReferenceMember until it matches want or ctx is cancelled.
func waitUntilBool(ctx context.Context, member *host.ReferenceMember, want bool) error {
	val, err := member.Value()
	if err == nil {
		if b, ok := val.(bool); ok && b == want {
			return nil
		}
	}
	w, err := member.Watch(ctx)
	if err != nil {
		return err
	}
	defer func() { _, _ = w.Stop() }()
	if b, ok := w.Value().(bool); ok && b == want {
		return nil
	}
	done := make(chan struct{})
	var once sync.Once
	if !chord.StartUnlessEnded(func() {
		w.Start(func(_ context.Context, call chord.WatchCall[delta.JsonValue]) error {
			if call.Kind == chord.WatchCallValue {
				if b, ok := call.Value.(bool); ok && b == want {
					once.Do(func() { close(done) })
				}
			}
			return nil
		})
	}) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return chord.ErrWatchStopped
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ModelInfoFromJSON decodes a delta.JsonValue into ModelInfo.
func ModelInfoFromJSON(raw delta.JsonValue) (ModelInfo, bool) {
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return ModelInfo{}, false
	}
	modelID, _ := obj.Value("model").(string)
	if modelID == "" {
		return ModelInfo{}, false
	}
	name, _ := obj.Value("name").(string)
	reasoning, _ := obj.Value("reasoning").(bool)
	cw := intFromJSON(obj.Value("contextWindow"))
	var cost ModelCost
	if costObj, ok := obj.Value("cost").(*delta.JsonObject); ok && costObj != nil {
		cost.Input = floatFromJSON(costObj.Value("input"))
		cost.Output = floatFromJSON(costObj.Value("output"))
		cost.CacheRead = floatFromJSON(costObj.Value("cacheRead"))
		cost.CacheWrite = floatFromJSON(costObj.Value("cacheWrite"))
	}
	return ModelInfo{
		Model:         ModelID(modelID),
		Name:          name,
		Reasoning:     reasoning,
		ContextWindow: cw,
		Cost:          cost,
	}, true
}

// ModelInfoToJSON encodes ModelInfo as *delta.JsonObject.
func ModelInfoToJSON(m ModelInfo) *delta.JsonObject {
	return delta.JsonObjectOf(
		"model", string(m.Model),
		"name", m.Name,
		"reasoning", m.Reasoning,
		"contextWindow", m.ContextWindow,
		"cost", delta.JsonObjectOf(
			"input", m.Cost.Input,
			"output", m.Cost.Output,
			"cacheRead", m.Cost.CacheRead,
			"cacheWrite", m.Cost.CacheWrite,
		),
	)
}

// ProviderRowsFromJSON decodes a delta.JsonValue into ProviderRows.
func ProviderRowsFromJSON(raw delta.JsonValue) (ProviderRows, bool) {
	obj, ok := raw.(*delta.JsonObject)
	if !ok || obj == nil {
		return ProviderRows{}, false
	}
	provider, _ := obj.Value("provider").(string)
	if provider == "" {
		return ProviderRows{}, false
	}
	name, _ := obj.Value("name").(string)
	providerName, _ := obj.Value("providerName").(string)
	var models []ModelInfo
	if arr, ok := obj.Value("models").([]any); ok {
		models = make([]ModelInfo, 0, len(arr))
		for _, item := range arr {
			if info, ok := ModelInfoFromJSON(item); ok {
				models = append(models, info)
			}
		}
	}
	return ProviderRows{
		Provider:     ProviderID(provider),
		Name:         name,
		ProviderName: providerName,
		Models:       models,
	}, true
}

// ProviderRowsToJSON encodes ProviderRows as *delta.JsonObject.
func ProviderRowsToJSON(pr ProviderRows) *delta.JsonObject {
	models := make([]any, len(pr.Models))
	for i, m := range pr.Models {
		models[i] = ModelInfoToJSON(m)
	}
	return delta.JsonObjectOf(
		"provider", string(pr.Provider),
		"name", pr.Name,
		"providerName", pr.ProviderName,
		"models", models,
	)
}

func intFromJSON(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

func floatFromJSON(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

// ListOffersRows is a pure-data helper checking whether `rows` offers `choice`.
func ListOffersRows(rows []ProviderRows, choice ModelChoice) bool {
	return slices.ContainsFunc(rows, func(r ProviderRows) bool {
		if string(r.Provider) != string(choice.Provider) {
			return false
		}
		return slices.ContainsFunc(r.Models, func(m ModelInfo) bool {
			return string(m.Model) == string(choice.Model)
		})
	})
}

var _ = state.NewConstant
