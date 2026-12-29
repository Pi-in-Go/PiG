// This file ports upstream apps/p4/src/web/components.ts: the composition rule
// of the page's Components registry. Per token, the first entry contributed
// with Replaces=true in plugin order wins over plain entries with no conflict;
// a second override is reported and the first kept, as is a second plain entry.
package roamcore

import "github.com/Pi-in-Go/PiG/chord/next/registries"

// ComponentToken identifies a replaceable web component slot by its full name.
type ComponentToken struct {
	Name string
}

// ComponentEntry is one contribution to the page's Components registry.
type ComponentEntry struct {
	Token     ComponentToken
	Component any
	Replaces  bool
}

// ComponentOf creates a ComponentEntry for token and component. Pass
// replaces=true to declare an intentional override.
func ComponentOf(token ComponentToken, component any, replaces ...bool) ComponentEntry {
	rep := false
	if len(replaces) > 0 {
		rep = replaces[0]
	}
	return ComponentEntry{
		Token:     token,
		Component: component,
		Replaces:  rep,
	}
}

// ComposedComponents composes table into a map of token name -> winning
// TableItem[ComponentEntry] (upstream apps/p4/src/web/components.ts:11-23).
func ComposedComponents(
	table registries.RegistryTable[[]ComponentEntry],
	report func(registries.RegistryConflict),
) map[string]registries.TableItem[ComponentEntry] {
	plain := registries.KeyedEntries(table, func(entries []ComponentEntry) []registries.RecordEntry[ComponentEntry] {
		return entriesByToken(entries, false)
	}, report)
	replacing := registries.KeyedEntries(table, func(entries []ComponentEntry) []registries.RecordEntry[ComponentEntry] {
		return entriesByToken(entries, true)
	}, report)

	// Overrides laid over plain entries: an override wins its token with no report.
	out := make(map[string]registries.TableItem[ComponentEntry], plain.Len()+replacing.Len())
	for k, item := range plain.All() {
		out[k] = item
	}
	for k, item := range replacing.All() {
		out[k] = item
	}
	return out
}

// entriesByToken matches JS Object.fromEntries: within a single contribution
// naming the same token twice, the last entry wins.
func entriesByToken(entries []ComponentEntry, wantReplacing bool) []registries.RecordEntry[ComponentEntry] {
	var order []string
	byKey := make(map[string]ComponentEntry)
	for _, entry := range entries {
		if entry.Replaces != wantReplacing {
			continue
		}
		if _, exists := byKey[entry.Token.Name]; !exists {
			order = append(order, entry.Token.Name)
		}
		byKey[entry.Token.Name] = entry
	}
	out := make([]registries.RecordEntry[ComponentEntry], 0, len(order))
	for _, key := range order {
		out = append(out, registries.RecordEntry[ComponentEntry]{Key: key, Value: byKey[key]})
	}
	return out
}
