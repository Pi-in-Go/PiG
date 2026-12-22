package transcript

import (
	"reflect"
	"strings"
	"testing"
)

func composerPartsTestEntry(part string, trigger ComposerSuggestionTrigger) ComposerPart {
	return ComposerPart{
		Slot:      ComposerSlotSuggestions,
		Part:      part,
		Trigger:   trigger,
		Completes: ComposerCompletes{Kind: "mentions", AllTypes: true},
	}
}

func TestComposerPartsMergesEquivalentTriggers(t *testing.T) {
	var reported []RegistryConflict
	parts := ComposerParts(
		[]RegistryContribution[[]ComposerPart]{
			{Plugin: "a", Version: 1, Value: []ComposerPart{composerPartsTestEntry("a.at", ComposerSuggestionTrigger{Character: "@"})}},
			{Plugin: "b", Version: 1, Value: []ComposerPart{composerPartsTestEntry("b.at", ComposerSuggestionTrigger{Character: "@", Position: "word-start", Spaces: false})}},
			{Plugin: "c", Version: 1, Value: []ComposerPart{composerPartsTestEntry("c.at", ComposerSuggestionTrigger{Character: "@", Spaces: 0})}},
		},
		func(c RegistryConflict) { reported = append(reported, c) },
	)
	wantKeys := []string{"a.at", "b.at", "c.at"}
	if !reflect.DeepEqual(parts.Keys(), wantKeys) {
		t.Fatalf("keys = %v, want %v", parts.Keys(), wantKeys)
	}
	if len(reported) != 0 {
		t.Fatalf("expected no conflicts, got %#v", reported)
	}
}

func TestComposerPartsReportsConflictingTriggerAndLeavesOut(t *testing.T) {
	var reported []RegistryConflict
	parts := ComposerParts(
		[]RegistryContribution[[]ComposerPart]{
			{Plugin: "a", Version: 1, Value: []ComposerPart{composerPartsTestEntry("a.slash", ComposerSuggestionTrigger{Character: "/", Position: "start"})}},
			{Plugin: "b", Version: 1, Value: []ComposerPart{composerPartsTestEntry("b.slash", ComposerSuggestionTrigger{Character: "/"})}},
		},
		func(c RegistryConflict) { reported = append(reported, c) },
	)
	wantKeys := []string{"a.slash"}
	if !reflect.DeepEqual(parts.Keys(), wantKeys) {
		t.Fatalf("keys = %v, want %v", parts.Keys(), wantKeys)
	}
	if len(reported) != 1 {
		t.Fatalf("len(reported) = %d, want 1", len(reported))
	}
	if !reflect.DeepEqual(reported[0].Plugins, []string{"a", "b"}) {
		t.Fatalf("reported[0].Plugins = %v, want [a b]", reported[0].Plugins)
	}
	wantSub := `b.slash triggers on "/" as a.slash does, otherwise`
	if !strings.Contains(reported[0].Message, wantSub) {
		t.Fatalf("reported[0].Message = %q, want substring %q", reported[0].Message, wantSub)
	}
}

func TestComposerPartsDuplicatePartNamesAndNonSuggestions(t *testing.T) {
	var reported []RegistryConflict
	parts := ComposerParts(
		[]RegistryContribution[[]ComposerPart]{
			{
				Plugin:  "a",
				Version: 1,
				Value: []ComposerPart{
					{Slot: ComposerSlotControls, Part: "voice"},
					composerPartsTestEntry("a.hash", ComposerSuggestionTrigger{Character: "#", Spaces: true}),
				},
			},
			{
				Plugin:  "b",
				Version: 1,
				Value: []ComposerPart{
					{Slot: ComposerSlotControls, Part: "voice"},
					composerPartsTestEntry("b.hash", ComposerSuggestionTrigger{Character: "#", Spaces: 1}),
				},
			},
		},
		func(c RegistryConflict) { reported = append(reported, c) },
	)
	wantKeys := []string{"voice", "a.hash"}
	if !reflect.DeepEqual(parts.Keys(), wantKeys) {
		t.Fatalf("keys = %v, want %v", parts.Keys(), wantKeys)
	}
	if len(reported) != 2 {
		t.Fatalf("expected 2 conflicts (duplicate name + differing spaces), got %#v", reported)
	}
	if reported[0].Message != `"voice" is contributed twice` {
		t.Fatalf("reported[0].Message = %q", reported[0].Message)
	}
	if !strings.Contains(reported[1].Message, `b.hash triggers on "#" as a.hash does, otherwise`) {
		t.Fatalf("reported[1].Message = %q", reported[1].Message)
	}
}
