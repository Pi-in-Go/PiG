package ai

// Ports packages/ai/src/providers/preferred.ts.

import (
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/internal/jsstring"
)

// PreferredProviderIDs lists the preferred partner provider IDs, most preferred first.
var PreferredProviderIDs = []string{"radius", "openrouter"}

// IsPreferredProvider reports whether providerID is a preferred partner provider.
func IsPreferredProvider(providerID string) bool {
	return slices.Contains(PreferredProviderIDs, providerID)
}

// ProviderSummary holds the ID and display Name compared by CompareProviders.
type ProviderSummary struct {
	ID   string
	Name string
}

// CompareProviders orders providers: preferred partners first, in their order, then all others alphabetically by name.
func CompareProviders(a, b ProviderSummary) int {
	rankA := preferredProviderRank(a.ID)
	rankB := preferredProviderRank(b.ID)
	if rankA != rankB {
		return rankA - rankB
	}
	return strings.Compare(jsstring.ToLower(a.Name), jsstring.ToLower(b.Name))
}

func preferredProviderRank(providerID string) int {
	if idx := slices.Index(PreferredProviderIDs, providerID); idx >= 0 {
		return idx
	}
	return len(PreferredProviderIDs)
}
