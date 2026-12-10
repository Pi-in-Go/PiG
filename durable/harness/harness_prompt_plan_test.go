// Ports packages/durable/test/harness-prompt.test.ts (the cases that plan against a Harness conversation).

package harness

// pi: packages/durable/src/harness/prompt.ts

import (
	"reflect"
	"slices"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/storage"
)

type plannedEntry struct {
	sections [][2]any // name, *string (nil = null)
	omit     []durable.EntryId
}

func sectionPairs(sections ai.OrderedSections) [][2]any {
	pairs := [][2]any{}
	for _, section := range sections {
		var value any
		if section.Value != nil {
			value = *section.Value
		}
		pairs = append(pairs, [2]any{section.Name, value})
	}
	return pairs
}

func pairs(values ...any) [][2]any {
	out := [][2]any{}
	for i := 0; i < len(values); i += 2 {
		out = append(out, [2]any{values[i], values[i+1]})
	}
	return out
}

func promptRoot(t *testing.T) Conversation {
	harness, _ := openHarness(t, storage.NewMemoryStorage(), nil)
	root, err := harness.Root(testContext, nil)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func contextOf(t *testing.T, conversation Conversation) durable.ContextView {
	t.Helper()
	view, err := conversation.Context(testContext, nil)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

// shownOrder returns the sections the model has now, in the order it has them: the conversation's system messages replayed.
func shownOrder(t *testing.T, conversation Conversation) []string {
	t.Helper()
	keys := ReplaySections(contextOf(t, conversation).Messages).Keys()
	if keys == nil {
		return []string{}
	}
	return keys
}

// rebaselines reports whether planning against view writes a baseline: a head marker with no pi.system entry after it.
func rebaselines(view durable.ContextView) bool {
	if view.Head == nil {
		return false
	}
	for i := range view.Entries {
		if durable.SystemEntry.Is(&view.Entries[i]) && view.Entries[i].Id > view.Head.Id {
			return false
		}
	}
	return true
}

// planAndAppend plans against conversation's context and appends the entry, if any: the view planned against and the entry.
func planAndAppend(t *testing.T, conversation Conversation, desired [][2]string, tools []ai.ToolSchema) (durable.ContextView, *SystemDraft) {
	t.Helper()
	view := contextOf(t, conversation)
	draft := PlanSystemEntry(view, orderedOf(desired...), tools, 7)
	if draft != nil {
		_, err := conversation.Commit(testContext, func(tx durable.Tx) (any, error) {
			if _, err := durable.TxAppendEntry(tx, durable.SystemEntry, conversation.Id(), *draft); err != nil {
				return nil, err
			}
			return nil, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return view, draft
}

// applyPlan plans against the current context, appends the plan, and checks that replay then yields desired's values: after a head
// cut (a baseline) in desired's order, otherwise with the sections shown before keeping their places and the new ones
// after them. The planned entry as a list (none or one).
func applyPlan(t *testing.T, conversation Conversation, desired ...[2]string) []plannedEntry {
	t.Helper()
	view, draft := planAndAppend(t, conversation, desired, nil)
	replayed := ReplaySections(contextOf(t, conversation).Messages)
	gotMap := map[string]string{}
	for _, key := range replayed.Keys() {
		value, _ := replayed.Get(key)
		gotMap[key] = value
	}
	wantMap := map[string]string{}
	desiredKeys := make([]string, 0, len(desired))
	for _, pair := range desired {
		wantMap[pair[0]] = pair[1]
		desiredKeys = append(desiredKeys, pair[0])
	}
	if !reflect.DeepEqual(gotMap, wantMap) {
		t.Fatalf("replayed %q, want %q", gotMap, wantMap)
	}
	replayedKeys := replayed.Keys()
	if replayedKeys == nil {
		replayedKeys = []string{}
	}
	if rebaselines(view) {
		if !slices.Equal(replayedKeys, desiredKeys) {
			t.Fatalf("baseline replayed order %q, want %q", replayedKeys, desiredKeys)
		}
	} else {
		kept := []string{}
		for _, key := range ReplaySections(view.Messages).Keys() {
			if _, ok := wantMap[key]; ok {
				kept = append(kept, key)
			}
		}
		if !slices.Equal(replayedKeys[:len(kept)], kept) {
			t.Fatalf("replayed prefix %q, want kept %q", replayedKeys[:len(kept)], kept)
		}
	}
	if draft == nil {
		return []plannedEntry{}
	}
	message := draft.Model[0].(ai.SystemMessage)
	if message.Content != ai.SystemText("") || message.Timestamp != 7 {
		t.Fatalf("message %+v", message)
	}
	entry := plannedEntry{sections: sectionPairs(message.Sections)}
	for _, edit := range draft.Edits {
		if edit.Action != durable.EditOmit {
			t.Fatalf("edit %+v", edit)
		}
		entry.omit = append(entry.omit, edit.Target)
	}
	return []plannedEntry{entry}
}

func expectPlanned(t *testing.T, got []plannedEntry, want ...plannedEntry) {
	t.Helper()
	if want == nil {
		want = []plannedEntry{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func lastSystemId(t *testing.T, conversation Conversation) durable.EntryId {
	t.Helper()
	page, err := conversation.Entries(testContext, durable.EntryQuery{}, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range page.Items {
		if entry.Kind == "pi.system" {
			return entry.Id
		}
	}
	t.Fatal("no pi.system entry")
	return 0
}

func marker(t *testing.T, conversation Conversation, head *durable.EntryId) durable.EntryId {
	t.Helper()
	draft := durable.EntryDraft{Kind: "summary", Model: []ai.Message{user("summary")}}
	if head == nil {
		draft.HeadSelf = true
	} else {
		draft.Head = head
	}
	entry, err := durable.Commit(testContext, conversation, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conversation.Id(), draft)
	})
	if err != nil {
		t.Fatal(err)
	}
	return entry.Id
}

func kv(key, value string) [2]string { return [2]string{key, value} }

func TestSystemPromptPreparationPlans(t *testing.T) {
	t.Run("emits minimal value patches, removals, and additions", func(t *testing.T) {
		conversation := promptRoot(t)
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("b", "2"), kv("c", "3")), plannedEntry{sections: pairs("a", "1", "b", "2", "c", "3")})
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("b", "20"), kv("c", "3"), kv("d", "4")), plannedEntry{sections: pairs("b", "20", "d", "4")})
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("c", "3"), kv("d", "4")), plannedEntry{sections: pairs("b", nil)})
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("c", "3"), kv("d", "4")))
		expectPlanned(t, applyPlan(t, conversation), plannedEntry{sections: pairs("a", nil, "c", nil, "d", nil)})
	})

	t.Run("sends nothing for order-only changes and patches new and returning sections as one key each, keeping the shown order", func(t *testing.T) {
		conversation := promptRoot(t)
		applyPlan(t, conversation, kv("a", "1"), kv("b", "2"))
		// The same values in another order: nothing to send.
		expectPlanned(t, applyPlan(t, conversation, kv("b", "2"), kv("a", "1")))
		expectStrings(t, shownOrder(t, conversation), []string{"a", "b"})
		// A section new before an existing one appends: one key, no removals.
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("x", "9"), kv("b", "2")), plannedEntry{sections: pairs("x", "9")})
		expectStrings(t, shownOrder(t, conversation), []string{"a", "b", "x"})
		readded := promptRoot(t)
		applyPlan(t, readded, kv("a", "1"), kv("b", "2"), kv("c", "3"))
		expectPlanned(t, applyPlan(t, readded, kv("a", "1"), kv("c", "3")), plannedEntry{sections: pairs("b", nil)})
		// Coming back, it appends after c.
		expectPlanned(t, applyPlan(t, readded, kv("a", "1"), kv("b", "2"), kv("c", "3")), plannedEntry{sections: pairs("b", "2")})
		expectStrings(t, shownOrder(t, readded), []string{"a", "c", "b"})
		// The next baseline restores the desired order.
		marker(t, readded, nil)
		expectPlanned(t, applyPlan(t, readded, kv("a", "1"), kv("b", "2"), kv("c", "3")), plannedEntry{sections: pairs("a", "1", "b", "2", "c", "3")})
		expectStrings(t, shownOrder(t, readded), []string{"a", "b", "c"})
	})

	t.Run("rebaselines after a head marker, omitting retained deltas on both sides of it", func(t *testing.T) {
		conversation := promptRoot(t)
		applyPlan(t, conversation, kv("a", "1"), kv("b", "2"))
		if _, err := conversation.Commit(testContext, func(tx durable.Tx) (any, error) {
			return tx.AppendEntry(conversation.Id(), durable.EntryDraft{Kind: "pi.user", Model: []ai.Message{user("hi")}})
		}); err != nil {
			t.Fatal(err)
		}
		applyPlan(t, conversation, kv("a", "1"), kv("b", "20"))
		delta := lastSystemId(t, conversation)
		// The head keeps the delta but cuts its baseline: replay alone would show only b.
		marker(t, conversation, &delta)
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("b", "20")), plannedEntry{sections: pairs("a", "1", "b", "20"), omit: []durable.EntryId{delta}})
		baseline := lastSystemId(t, conversation)
		// A system entry follows the marker now, so later changes are ordinary patches.
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("b", "21")), plannedEntry{sections: pairs("b", "21")})
		after := lastSystemId(t, conversation)
		// A second marker keeps deltas from both sides of the first one.
		marker(t, conversation, &delta)
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1"), kv("b", "21")), plannedEntry{sections: pairs("a", "1", "b", "21"), omit: []durable.EntryId{delta, baseline, after}})
	})

	t.Run("writes a complete post-head baseline even when replay already matches", func(t *testing.T) {
		conversation := promptRoot(t)
		applyPlan(t, conversation, kv("a", "1"))
		baseline := lastSystemId(t, conversation)
		marker(t, conversation, &baseline)
		expectPlanned(t, applyPlan(t, conversation, kv("a", "1")), plannedEntry{sections: pairs("a", "1"), omit: []durable.EntryId{baseline}})
		marker(t, conversation, nil)
		expectPlanned(t, applyPlan(t, conversation), plannedEntry{sections: pairs()})
		expectPlanned(t, applyPlan(t, conversation))
	})
}

type toolPlan struct {
	removed  []string
	added    []string
	sections [][2]any
}

func declaration(name string, description ...string) ai.ToolSchema {
	text := name
	if len(description) > 0 {
		text = description[0]
	}
	return ai.ToolSchema{Name: name, Description: text, Parameters: map[string]any{"type": "object", "properties": map[string]any{}}}
}

// offeredOrder returns the tools the model is offered now, by name, in the order it has them.
func offeredOrder(t *testing.T, conversation Conversation) []string {
	t.Helper()
	offered := ai.GetCurrentTools(contextOf(t, conversation).Messages)
	names := make([]string, 0, len(offered))
	for _, tool := range offered {
		names = append(names, tool.Name)
	}
	return names
}

// applyTools plans tools only, appends the plan, checks that replay offers tools' declarations (after a head cut, a baseline, in
// tools' order; otherwise the ones offered before and unchanged keeping their places, the rest after them), and
// returns the planned entry's changes as a list (none or one).
func applyTools(t *testing.T, conversation Conversation, tools []ai.ToolSchema, sections ...[2]string) []toolPlan {
	t.Helper()
	view, draft := planAndAppend(t, conversation, sections, tools)
	offered := ai.GetCurrentTools(contextOf(t, conversation).Messages)
	offeredByName := map[string]ai.ToolSchema{}
	offeredNames := make([]string, 0, len(offered))
	for _, tool := range offered {
		offeredByName[tool.Name] = tool
		offeredNames = append(offeredNames, tool.Name)
	}
	wantByName := map[string]ai.ToolSchema{}
	wantNames := make([]string, 0, len(tools))
	for _, tool := range tools {
		decl := ai.ToToolDeclaration(tool)
		wantByName[decl.Name] = decl
		wantNames = append(wantNames, decl.Name)
	}
	if len(offeredByName) != len(wantByName) {
		t.Fatalf("offered %d tools, want %d", len(offeredByName), len(wantByName))
	}
	for name, wantDecl := range wantByName {
		gotDecl, ok := offeredByName[name]
		if !ok || !ai.DeclarationsEqual(gotDecl, wantDecl) {
			t.Fatalf("offered %s = %+v, want %+v", name, gotDecl, wantDecl)
		}
	}
	if rebaselines(view) {
		if !slices.Equal(offeredNames, wantNames) {
			t.Fatalf("baseline offered order %q, want %q", offeredNames, wantNames)
		}
	} else {
		unchangedNames := []string{}
		for _, prev := range ai.GetCurrentTools(view.Messages) {
			if next, ok := wantByName[prev.Name]; ok && ai.DeclarationsEqual(next, prev) {
				unchangedNames = append(unchangedNames, prev.Name)
			}
		}
		if !slices.Equal(offeredNames[:len(unchangedNames)], unchangedNames) {
			t.Fatalf("offered prefix %q, want unchanged %q", offeredNames[:len(unchangedNames)], unchangedNames)
		}
	}
	if draft == nil {
		return []toolPlan{}
	}
	message := draft.Model[0].(ai.SystemMessage)
	var plan toolPlan
	if message.ToolsRemoved != nil {
		plan.removed = []string{}
		for _, tool := range message.ToolsRemoved {
			plan.removed = append(plan.removed, tool.Name)
		}
	}
	if message.ToolsAdded != nil {
		plan.added = []string{}
		for _, tool := range message.ToolsAdded {
			plan.added = append(plan.added, tool.Name)
		}
	}
	if message.Sections != nil {
		plan.sections = sectionPairs(message.Sections)
	}
	return []toolPlan{plan}
}

func expectToolPlans(t *testing.T, got []toolPlan, want ...toolPlan) {
	t.Helper()
	if want == nil {
		want = []toolPlan{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestToolLoadoutPreparation(t *testing.T) {
	t.Run("adds, removes and replaces changed declarations, keeping the offered order", func(t *testing.T) {
		conversation := promptRoot(t)
		a, b, c := declaration("a"), declaration("b"), declaration("c")
		tools := func(items ...ai.ToolSchema) []ai.ToolSchema { return items }
		expectToolPlans(t, applyTools(t, conversation, tools(a, b)), toolPlan{added: []string{"a", "b"}})
		expectToolPlans(t, applyTools(t, conversation, tools(a, b)))
		expectToolPlans(t, applyTools(t, conversation, tools(a, b, c)), toolPlan{added: []string{"c"}})
		expectToolPlans(t, applyTools(t, conversation, tools(a, c)), toolPlan{removed: []string{"b"}})
		// A changed declaration is removed and re-added: it moves to the end, the others stay.
		a2 := declaration("a", "changed")
		expectToolPlans(t, applyTools(t, conversation, tools(a2, c)), toolPlan{removed: []string{"a"}, added: []string{"a"}})
		expectStrings(t, offeredOrder(t, conversation), []string{"c", "a"})
		// The same declarations in another order: nothing to send.
		expectToolPlans(t, applyTools(t, conversation, tools(a2, c)))
		// A tool new before an offered one appends: one addition, no removals.
		expectToolPlans(t, applyTools(t, conversation, tools(b, a2, c)), toolPlan{added: []string{"b"}})
		expectStrings(t, offeredOrder(t, conversation), []string{"c", "a", "b"})
		expectToolPlans(t, applyTools(t, conversation, tools()), toolPlan{removed: []string{"c", "a", "b"}})
	})

	t.Run("puts tool changes on the section entry and re-declares every tool in order after a head cut", func(t *testing.T) {
		conversation := promptRoot(t)
		a, b, c := declaration("a"), declaration("b"), declaration("c")
		expectToolPlans(t, applyTools(t, conversation, []ai.ToolSchema{a}, kv("x", "1"), kv("y", "2")),
			toolPlan{added: []string{"a"}, sections: pairs("x", "1", "y", "2")})
		kept, err := durable.Commit(testContext, conversation, func(tx durable.Tx) (durable.EntryRecord, error) {
			return tx.AppendEntry(conversation.Id(), durable.EntryDraft{Kind: "pi.user", Model: []ai.Message{user("keep")}})
		})
		if err != nil {
			t.Fatal(err)
		}
		// A section order change alone sends nothing: the tool change has an entry of its own.
		expectToolPlans(t, applyTools(t, conversation, []ai.ToolSchema{a, b}, kv("y", "2"), kv("x", "1")),
			toolPlan{added: []string{"b"}})
		// A section and a tool change share one entry.
		expectToolPlans(t, applyTools(t, conversation, []ai.ToolSchema{a, b, c}, kv("y", "2"), kv("x", "10")),
			toolPlan{added: []string{"c"}, sections: pairs("x", "10")})
		// A tool order change alone sends nothing either.
		expectToolPlans(t, applyTools(t, conversation, []ai.ToolSchema{c, b, a}, kv("y", "2"), kv("x", "10")))
		// A head keeping the deltas that declared b and c (offered as a, b, c): the baseline omits them and declares
		// every tool in the desired order.
		marker(t, conversation, &kept.Id)
		expectToolPlans(t, applyTools(t, conversation, []ai.ToolSchema{c, b, a}, kv("y", "2"), kv("x", "10")),
			toolPlan{added: []string{"c", "b", "a"}, sections: pairs("y", "2", "x", "10")})
		expectStrings(t, offeredOrder(t, conversation), []string{"c", "b", "a"})
		// After a head that cuts everything, the same.
		marker(t, conversation, nil)
		expectToolPlans(t, applyTools(t, conversation, []ai.ToolSchema{c, b, a}, kv("y", "2"), kv("x", "10")),
			toolPlan{added: []string{"c", "b", "a"}, sections: pairs("y", "2", "x", "10")})
	})
}
