package transcript

// ComposerParts' value, as the transcript's web facet composes it (apps/p4/plugins/transcript/composer-parts.ts):
// every plugin's parts by part name, the first by plugin name keeping a name; and a suggestions entry whose trigger
// character an earlier entry took with a trigger that matches other text is reported once per compose and left out.
// Two triggers match the same text when they do with Elanor's defaults filled in (word-start, no spaces).

// ComposerPart slot kinds.
const (
	ComposerSlotControls    = "controls"
	ComposerSlotFooter      = "footer"
	ComposerSlotAttach      = "attach"
	ComposerSlotSuggestions = "suggestions"
)

// ComposerSuggestionTrigger configures when a suggestions composer part triggers.
type ComposerSuggestionTrigger struct {
	Character string
	// Position defaults to "word-start" when empty (e.g. "word-start", "start").
	Position string
	// Spaces controls spaces allowed in a query: nil, false, or 0 mean no spaces (normalized to 0);
	// true means unlimited spaces; a positive int means at most that many spaces.
	Spaces any
}

// ComposerCompletes describes what a suggestions composer part completes ("mentions" or "text").
type ComposerCompletes struct {
	Kind         string // "mentions" | "text"
	AllTypes     bool
	MentionTypes []string
	Title        MessageData
}

// ComposerPart is one non-UI contribution to the composer.
type ComposerPart struct {
	Slot      string // "controls" | "footer" | "attach" | "suggestions"
	Part      string
	Trigger   ComposerSuggestionTrigger
	Completes ComposerCompletes
}

// ComposedComposerParts is the ordered map result of ComposerParts, preserving plugin insertion order like JS Map.
type ComposedComposerParts struct {
	ByName map[string]TableItem[ComposerPart]
	Order  []string
}

// Keys returns the kept part names in plugin order.
func (c ComposedComposerParts) Keys() []string {
	out := make([]string, len(c.Order))
	copy(out, c.Order)
	return out
}

// ComposerParts composes every plugin's composer parts by part name (first wins, duplicates reported), then removes
// any suggestions entry whose trigger character an earlier entry in plugin order took with a different trigger,
// reporting the conflict naming both plugins.
func ComposerParts(
	table []RegistryContribution[[]ComposerPart],
	report func(RegistryConflict),
) ComposedComposerParts {
	byName, order := composerPartsCollectedByKey(table, func(entry ComposerPart) string { return entry.Part }, report)
	taken := make(map[string]TableItem[ComposerPart])
	keptOrder := make([]string, 0, len(order))
	for _, name := range order {
		item := byName[name]
		part := item.Value
		if part.Slot != ComposerSlotSuggestions {
			keptOrder = append(keptOrder, name)
			continue
		}
		first, exists := taken[part.Trigger.Character]
		if !exists {
			taken[part.Trigger.Character] = item
			keptOrder = append(keptOrder, name)
			continue
		}
		if !composerPartsSameTrigger(first.Value.Trigger, part.Trigger) {
			if report != nil {
				report(RegistryConflict{
					Message: "composer part " + name + " triggers on \"" + part.Trigger.Character + "\" as " + first.Value.Part + " does, otherwise",
					Plugins: []string{first.Plugin, item.Plugin},
				})
			}
			delete(byName, name)
			continue
		}
		keptOrder = append(keptOrder, name)
	}
	return ComposedComposerParts{ByName: byName, Order: keptOrder}
}

func composerPartsCollectedByKey[T any](
	table []RegistryContribution[[]T],
	keyOf func(T) string,
	report func(RegistryConflict),
) (map[string]TableItem[T], []string) {
	byKey := make(map[string]TableItem[T])
	var order []string
	for _, contrib := range table {
		for _, entry := range contrib.Value {
			key := keyOf(entry)
			if taken, exists := byKey[key]; exists {
				if report != nil {
					report(RegistryConflict{
						Message: "\"" + key + "\" is contributed twice",
						Plugins: []string{taken.Plugin, contrib.Plugin},
					})
				}
				continue
			}
			byKey[key] = TableItem[T]{
				Value:  entry,
				Plugin: contrib.Plugin,
				Type:   contrib.Type,
			}
			order = append(order, key)
		}
	}
	return byKey, order
}

func composerPartsSameTrigger(a, b ComposerSuggestionTrigger) bool {
	posA := a.Position
	if posA == "" {
		posA = "word-start"
	}
	posB := b.Position
	if posB == "" {
		posB = "word-start"
	}
	return posA == posB && composerPartsSpaces(a.Spaces) == composerPartsSpaces(b.Spaces)
}

func composerPartsSpaces(v any) any {
	if v == nil {
		return 0
	}
	switch s := v.(type) {
	case bool:
		if !s {
			return 0
		}
		return true
	case int:
		return s
	case int64:
		return int(s)
	case float64:
		if s == float64(int(s)) {
			return int(s)
		}
		return s
	default:
		return v
	}
}
