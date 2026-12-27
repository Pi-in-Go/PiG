package coding

// Ports packages/coding-agent/src/core/billing.ts and the billing helpers of
// packages/coding-agent/src/core/radius.ts.

import (
	"sync"

	"github.com/Pi-in-Go/PiG/ai"
)

type radiusCreditPoolState struct {
	mu       sync.Mutex
	provider string
	modelID  string
	pool     string
}

func modelProviderID(model *ai.Model) string {
	if model == nil {
		return ""
	}
	if model.ProviderMeta.ProviderID != "" {
		return model.ProviderMeta.ProviderID
	}
	if model.Provider != nil {
		return model.Provider.ID()
	}
	return ""
}

// HandleRadiusBillingResponse inspects an HTTP 2xx provider response for Radius
// credit pool transitions and returns a warning when a session transitions from
// plan credits to pay-as-you-go credits on the same model.
//
// Only the latest observed HTTP 2xx response counts. Requests that bypass onResponse
// (such as WebSocket requests) neither replace the label nor break a warning sequence.
//
// upstream: core/radius.ts handleRadiusBillingResponse
func HandleRadiusBillingResponse(session *Session, model *ai.Model, response ai.ProviderResponse) string {
	if session == nil || model == nil {
		return ""
	}
	var pool string
	if model.ProviderMeta.API == ai.APIPiMessages {
		pool = response.Headers["x-radius-credit-pool"]
	}
	// Other providers and BYOK routes don't report a Radius credit pool.
	if pool != "plan" && pool != "payg" {
		session.radiusPool.mu.Lock()
		session.radiusPool.provider = ""
		session.radiusPool.modelID = ""
		session.radiusPool.pool = ""
		session.radiusPool.mu.Unlock()
		return ""
	}

	providerID := modelProviderID(model)
	session.radiusPool.mu.Lock()
	var previous string
	if session.radiusPool.provider == providerID && session.radiusPool.modelID == model.ID {
		previous = session.radiusPool.pool
	}
	session.radiusPool.provider = providerID
	session.radiusPool.modelID = model.ID
	session.radiusPool.pool = pool
	session.radiusPool.mu.Unlock()

	if previous == "plan" && pool == "payg" {
		return "Your Radius membership credits have been used up. This model is now using pay-as-you-go credits."
	}
	return ""
}

// GetRadiusCreditPool returns the latest observed Radius credit pool ("plan" or "payg")
// for the given session and model, or "" if none applies.
//
// upstream: core/radius.ts getRadiusCreditPool
func GetRadiusCreditPool(session *Session, model *ai.Model) string {
	if session == nil || model == nil || model.ProviderMeta.API != ai.APIPiMessages {
		return ""
	}
	providerID := modelProviderID(model)
	session.radiusPool.mu.Lock()
	defer session.radiusPool.mu.Unlock()
	if session.radiusPool.provider == providerID && session.radiusPool.modelID == model.ID {
		return session.radiusPool.pool
	}
	return ""
}

// HandleBillingResponse returns any billing warning at HTTP 2xx, without waiting
// for the stream to finish.
//
// upstream: core/billing.ts handleBillingResponse
func HandleBillingResponse(session *Session, model *ai.Model, response ai.ProviderResponse) string {
	if response.Status < 200 || response.Status >= 300 {
		return ""
	}
	return HandleRadiusBillingResponse(session, model, response)
}

// GetBillingLabel returns the selected model's billing label ("(sub)", "(payg)", or ""),
// not a breakdown of the session total.
//
// upstream: core/billing.ts getBillingLabel
func GetBillingLabel(session *Session) string {
	if session == nil {
		return ""
	}
	return session.BillingLabel(session.Model())
}

// BillingLabel returns the billing label ("(sub)", "(payg)", or "") for model in this session.
func (s *Session) BillingLabel(model *ai.Model) string {
	if s == nil || model == nil {
		return ""
	}
	switch GetRadiusCreditPool(s, model) {
	case "plan":
		return "(sub)"
	case "payg":
		return "(payg)"
	}
	providerID := modelProviderID(model)
	// Kimi Coding is subscription-backed despite using API-key authentication.
	//portlint:allow providerliteral Kimi Coding is subscription-backed despite API-key auth
	if providerID == "kimi-coding" {
		return "(sub)"
	}
	if rt := s.ModelRuntime(); rt != nil && rt.IsUsingSubscription(providerID) {
		return "(sub)"
	}
	return ""
}
