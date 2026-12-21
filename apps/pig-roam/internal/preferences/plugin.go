// Package preferences ports upstream apps/p4/plugins/preferences (contract,
// contract.server, contract.web, messages, plugin, store, and server):
// versioned preference declarations, Chord-backed personal preference storage
// with schema/version/migration validation, atomic JSON file-backed preference
// persistence with change subscriptions, and personal preferences documents.
package preferences

import (
	"regexp"

	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// PluginName is the preferences plugin's declared name (`p4.preferences`).
// Upstream: apps/p4/plugins/preferences/plugin.ts:6.
const PluginName = "p4.preferences"

// PluginID builds a `p4.preferences.<short>` identifier.
// Upstream: apps/p4/plugins/preferences/plugin.ts:6.
func PluginID(short string) string {
	return PluginName + "." + short
}

// PreferenceKeyPattern matches upstream VIEW_ID_PATTERN (`^[a-z][a-z0-9]*(-[a-z0-9]+)*(\.[a-z][a-z0-9]*(-[a-z0-9]+)*)*$`).
// Length 1..256 is enforced by IsValidPreferenceKey and PreferenceKeySchema.
const PreferenceKeyPattern = `^[a-z][a-z0-9]*(-[a-z0-9]+)*(\.[a-z][a-z0-9]*(-[a-z0-9]+)*)*$`

var preferenceKeyRegex = regexp.MustCompile(PreferenceKeyPattern)

// IsValidPreferenceKey reports whether key matches VIEW_ID_PATTERN and is 1..256 chars.
func IsValidPreferenceKey(key string) bool {
	return len(key) >= 1 && len(key) <= 256 && preferenceKeyRegex.MatchString(key)
}

// PreferenceKeySchema validates a preference key with the same kebab-case parts and wire bound as VIEW_ID_PATTERN.
// Upstream: apps/p4/plugins/preferences/contract.ts:34.
var PreferenceKeySchema = contracts.Str(contracts.Min(1), contracts.Max(256), contracts.Pattern(PreferenceKeyPattern))
