package loginimport

import (
	"sort"
	"strconv"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
)

// Candidate is one discovered API key credential before deduplication.
// Upstream: apps/p4/plugins/login-import/found.ts:12-17.
type Candidate struct {
	ProviderType providers.ProviderTypeID
	Source       FoundSource
	Secret       string
	Credential   any
}

// Deduped holds the redacted FoundRows and an in-memory map of row ID -> credential.
// Upstream: apps/p4/plugins/login-import/found.ts:20.
type Deduped struct {
	Rows        []FoundRow
	Credentials map[string]any
}

type pendingRow struct {
	providerType providers.ProviderTypeID
	secret       string
	credential   any
	sources      []FoundSource
}

// Last4 returns the trailing 4 bytes of secret for safe display/redaction.
func Last4(secret string) string {
	if len(secret) <= 4 {
		return secret
	}
	return secret[len(secret)-4:]
}

// Redact returns a masked representation of secret (`…<last4>`).
func Redact(secret string) string {
	return "…" + Last4(secret)
}

// Dedupe deduplicates candidates into rows: one per providerType and distinct
// secret, placing environment-variable sources before pi's auth.json, and keeping
// credentials in memory keyed by row ID (never embedded in FoundRow).
// Upstream: apps/p4/plugins/login-import/found.ts:26-42.
func Dedupe(candidates []Candidate) Deduped {
	rank := func(s FoundSource) int {
		if s.Kind == FoundSourceEnv {
			return 0
		}
		return 1
	}
	sorted := make([]Candidate, len(candidates))
	copy(sorted, candidates)
	sort.SliceStable(sorted, func(i, j int) bool {
		return rank(sorted[i].Source) < rank(sorted[j].Source)
	})

	var rows []pendingRow
	for _, c := range sorted {
		foundIdx := -1
		for i := range rows {
			if rows[i].providerType == c.ProviderType && rows[i].secret == c.Secret {
				foundIdx = i
				break
			}
		}
		if foundIdx < 0 {
			rows = append(rows, pendingRow{
				providerType: c.ProviderType,
				secret:       c.Secret,
				credential:   c.Credential,
				sources:      []FoundSource{c.Source},
			})
			continue
		}
		dup := false
		for _, place := range rows[foundIdx].sources {
			if samePlace(place, c.Source) {
				dup = true
				break
			}
		}
		if !dup {
			rows[foundIdx].sources = append(rows[foundIdx].sources, c.Source)
		}
	}

	credentials := make(map[string]any, len(rows))
	outRows := make([]FoundRow, len(rows))
	for i, r := range rows {
		rowID := strconv.Itoa(i)
		credentials[rowID] = r.credential
		outRows[i] = FoundRow{
			Row:          rowID,
			ProviderType: r.providerType,
			Last4:        Last4(r.secret),
			Sources:      r.sources,
		}
	}
	return Deduped{Rows: outRows, Credentials: credentials}
}

func samePlace(a, b FoundSource) bool {
	if a.Kind == FoundSourcePi {
		return b.Kind == FoundSourcePi
	}
	return b.Kind == FoundSourceEnv && a.Variable == b.Variable
}
