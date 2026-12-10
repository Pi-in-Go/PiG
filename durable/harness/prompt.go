// Ports packages/durable/src/harness/prompt.ts.

package harness

import (
	"context"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
)

// SystemDraft is a planned pi.system entry.
type SystemDraft = durable.TypedEntryDraft[durable.Never]

// ReplaySections returns the sections in effect after replaying system messages in order: a value sets in place, a nil value deletes, and a re-added key appends.
func ReplaySections(messages []ai.Message) *OrderedMap[string] {
	shown := NewOrderedMap[string]()
	for _, message := range messages {
		system, ok := message.(ai.SystemMessage)
		if !ok || system.Sections == nil {
			continue
		}
		for _, section := range system.Sections {
			if section.Value == nil {
				shown.Delete(section.Name)
			} else {
				shown.Set(section.Name, *section.Value)
			}
		}
	}
	return shown
}

// RenderSections renders the agent's sections in order. A nil text omits a section; tagged text is wrapped as `<key>\n...\n</key>`. A section that fails keeps its shown text, if any, and is reported; errors after ctx is cancelled propagate.
func RenderSections(ctx context.Context, sections []*durable.PromptSection, input durable.PromptInput, shown *OrderedMap[string], report func(err error, section *durable.PromptSection)) (*OrderedMap[string], error) {
	desired := NewOrderedMap[string]()
	for _, section := range sections {
		text, err := section.Render(ctx, input)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			report(err, section)
			if kept, ok := shown.Get(section.Key); ok {
				desired.Set(section.Key, kept)
			}
			continue
		}
		if text == nil {
			continue
		}
		if section.Tag != nil && !*section.Tag {
			desired.Set(section.Key, *text)
		} else {
			desired.Set(section.Key, "<"+section.Key+">\n"+*text+"\n</"+section.Key+">")
		}
	}
	return desired, nil
}

// PlanSystemEntry plans the pi.system entry that makes the replayed sections and tools of view equal desired and tools in values;
// nil when they are equal already.
//
//   - A head marker with no later pi.system entry in context: a complete baseline in the desired order that omits every
//     retained earlier pi.system entry, written even when it restates the replayed values.
//   - Otherwise the minimal section patch (changed values, new sections, nil removals) with the minimal tool changes
//     (pi-ai's GetToolStateChanges, as the coding agent declares them: new and changed declarations added, gone and
//     changed ones removed). A section keeps the place the model has it in, also when its value changes; a new one or one
//     that comes back appends. A tool keeps its place unless its declaration changed: new and changed ones append. So
//     the shown order may differ from the desired one until the next baseline (restating everything to restore the order
//     would re-send the whole prompt or tool set for no change in meaning).
func PlanSystemEntry(view durable.ContextView, desired *OrderedMap[string], tools []ai.ToolSchema, timestamp int64) *SystemDraft {
	head := view.Head
	if head != nil && !hasLaterSystemEntry(view.Entries, head.Id) {
		var edits []durable.ContextEdit
		for i := range view.Entries {
			if durable.SystemEntry.Is(&view.Entries[i]) {
				edits = append(edits, durable.ContextEdit{Target: view.Entries[i].Id, Action: durable.EditOmit})
			}
		}
		declarations := make([]ai.ToolSchema, 0, len(tools))
		for _, tool := range tools {
			declarations = append(declarations, ai.ToToolDeclaration(tool))
		}
		baseline := systemEntry(sectionsOf(desired), ai.ToolStateChanges{ToolsAdded: declarations}, timestamp)
		baseline.Edits = edits
		return &baseline
	}
	sections := planSections(ReplaySections(view.Messages), desired)
	changes := ai.GetToolStateChanges(ai.GetCurrentTools(view.Messages), tools)
	toolsChanged := len(changes.ToolsRemoved) > 0 || len(changes.ToolsAdded) > 0
	if sections == nil && !toolsChanged {
		return nil
	}
	entry := systemEntry(sections, changes, timestamp)
	return &entry
}

// PlanSystemEntries returns PlanSystemEntry as a slice of zero or one entry.
func PlanSystemEntries(view durable.ContextView, desired *OrderedMap[string], tools []ai.ToolSchema, timestamp int64) []SystemDraft {
	entry := PlanSystemEntry(view, desired, tools, timestamp)
	if entry == nil {
		return nil
	}
	return []SystemDraft{*entry}
}

func hasLaterSystemEntry(entries []durable.EntryRecord, headId durable.EntryId) bool {
	for i := range entries {
		if durable.SystemEntry.Is(&entries[i]) && entries[i].Id > headId {
			return true
		}
	}
	return false
}

func sectionsOf(values *OrderedMap[string]) ai.OrderedSections {
	sections := ai.OrderedSections{}
	for _, key := range values.Keys() {
		value, _ := values.Get(key)
		sections = append(sections, ai.PromptSection{Name: key, Value: new(value)})
	}
	return sections
}

// planSections returns the minimal section patch from shown to desired: each changed or new value, nil for each section gone;
// nil when the values are equal. Order is not compared (see PlanSystemEntry).
func planSections(shown *OrderedMap[string], desired *OrderedMap[string]) ai.OrderedSections {
	patch := ai.OrderedSections{}
	for _, key := range shown.Keys() {
		value, _ := shown.Get(key)
		next, ok := desired.Get(key)
		if !ok {
			patch = append(patch, ai.PromptSection{Name: key})
		} else if next != value {
			patch = append(patch, ai.PromptSection{Name: key, Value: new(next)})
		}
	}
	for _, key := range desired.Keys() {
		if !shown.Has(key) {
			value, _ := desired.Get(key)
			patch = append(patch, ai.PromptSection{Name: key, Value: new(value)})
		}
	}
	if len(patch) == 0 {
		return nil
	}
	return patch
}

func systemEntry(sections ai.OrderedSections, tools ai.ToolStateChanges, timestamp int64) SystemDraft {
	message := ai.SystemMessage{Content: ai.SystemText(""), Sections: sections, Timestamp: timestamp}
	if len(tools.ToolsRemoved) > 0 {
		message.ToolsRemoved = tools.ToolsRemoved
	}
	if len(tools.ToolsAdded) > 0 {
		message.ToolsAdded = tools.ToolsAdded
	}
	return SystemDraft{Model: []ai.Message{message}}
}
