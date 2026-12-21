// Package transcript ports the pure parts of apps/p4/plugins/transcript/chip-scopes.ts:
// computes the ordered, deduplicated places (MentionScope) a composer's completion sources look in,
// starting with the composer's own place and adding each valid mention chip's scope in draft order.
package transcript

import "slices"

// MentionTypeScopeEntry describes a mention type's subject validation and scope extraction.
type MentionTypeScopeEntry struct {
	// ValidateSubject returns nil if subject satisfies the mention type's schema.
	ValidateSubject func(subject any) error
	// Scope returns the MentionScope contributed by a chip of this type, or ok=false if none.
	Scope func(subject any, label string, where MentionWhere) (MentionScope, bool)
}

// ChipScopes returns the ordered, deduplicated MentionScopes for value's mention chips in where,
// with the composer's own place (at location) first.
func ChipScopes(
	value ComposerMessage,
	types map[string]MentionTypeScopeEntry,
	where MentionWhere,
	location ScopeLocation,
) []MentionScope {
	scopes := []MentionScope{{Workspace: where.Workspace, Location: location}}
	for _, seg := range value {
		if !seg.IsChip || seg.Chip.Kind != ChipMention {
			continue
		}
		entry, ok := types[seg.Chip.Type]
		if !ok || entry.Scope == nil {
			continue
		}
		if entry.ValidateSubject != nil && entry.ValidateSubject(seg.Chip.Subject) != nil {
			continue
		}
		scope, ok := entry.Scope(seg.Chip.Subject, seg.Chip.Label, where)
		if !ok {
			continue
		}
		if slices.ContainsFunc(scopes, func(seen MentionScope) bool { return SameScope(seen, scope) }) {
			continue
		}
		scopes = append(scopes, scope)
	}
	return scopes
}

// SameScope reports whether a and b name the same workspace and location.
func SameScope(a, b MentionScope) bool {
	return a.Workspace == b.Workspace && csSameLocation(a.Location, b.Location)
}

func csSameLocation(a, b ScopeLocation) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == ScopeLocationPlace {
		return a.Place.Machine == b.Place.Machine && a.Place.Folder == b.Place.Folder
	}
	return true
}

// SameScopes reports whether a and b contain the same scopes in the same order.
func SameScopes(a, b []MentionScope) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !SameScope(a[i], b[i]) {
			return false
		}
	}
	return true
}
