package transcript

import "testing"

func TestShownPick(t *testing.T) {
	a := ModelChoice{Provider: "p", Model: "a", Thinking: ThinkingMedium}
	b := ModelChoice{Provider: "p", Model: "b", Thinking: ThinkingMedium}

	pending := &PendingModelChoice{
		Choice: b,
		Over:   []OptionalModelChoice{ExplicitModelChoice(a)},
	}
	if got := ShownPick(pending, ExplicitModelChoice(ModelChoice{Provider: "p", Model: "a", Thinking: ThinkingMedium})); got != pending {
		t.Fatalf("expected pending to show over matching saved choice, got %v", got)
	}
	if got := ShownPick(pending, ExplicitModelChoice(b)); got != nil {
		t.Fatalf("expected nil when taken, got %v", got)
	}
	changed := ModelChoice{Provider: "p", Model: "a", Thinking: ThinkingHigh}
	if got := ShownPick(pending, ExplicitModelChoice(changed)); got != nil {
		t.Fatalf("expected nil when changed from outside, got %v", got)
	}
	if got := ShownPick(nil, ExplicitModelChoice(a)); got != nil {
		t.Fatalf("expected nil for nil pending, got %v", got)
	}

	overDefault := &PendingModelChoice{
		Choice: a,
		Over:   []OptionalModelChoice{DefaultModelChoice()},
	}
	if got := ShownPick(overDefault, DefaultModelChoice()); got != overDefault {
		t.Fatalf("expected pending over agent default (null) to show, got %v", got)
	}
	if got := ShownPick(overDefault, UnloadedModelChoice()); got != nil {
		t.Fatalf("expected nil over unloaded (undefined), got %v", got)
	}
}

func TestLevelPickedAndModelDisplayName(t *testing.T) {
	a := ModelChoice{Provider: "p", Model: "a", Thinking: ThinkingMedium}
	b := ModelChoice{Provider: "p", Model: "b", Thinking: ThinkingMedium}

	if !LevelPicked(&a, ModelChoice{Provider: "p", Model: "a", Thinking: ThinkingLow}) {
		t.Fatalf("expected different thinking on same model to be a level pick")
	}
	if LevelPicked(&a, a) {
		t.Fatalf("same choice is not a level pick")
	}
	if LevelPicked(&a, b) {
		t.Fatalf("different model is not a level pick")
	}
	if LevelPicked(&a, ModelChoice{Provider: "q", Model: "a", Thinking: ThinkingMedium}) {
		t.Fatalf("different provider is not a level pick")
	}
	if LevelPicked(nil, a) {
		t.Fatalf("nil current is not a level pick")
	}

	rows := []ProviderModelRows{
		{
			Provider: "p",
			Models: []ProviderModelInfo{
				{Model: "a", Name: "Alpha"},
			},
		},
	}
	if got := ModelDisplayName(rows, a); got != "Alpha" {
		t.Fatalf("ModelDisplayName(a) = %q, want Alpha", got)
	}
	if got := ModelDisplayName(rows, b); got != "b" {
		t.Fatalf("ModelDisplayName(b) = %q, want b", got)
	}
}
