// Package transcript ports the pure parts of apps/p4/plugins/transcript/model-choice.ts:
// resolves whether an optimistic model/thinking pick should still be shown over the server's saved choice,
// whether a refused pick only changed the thinking level, and how to look up a refused model's display name.
package transcript

// ModelChoiceState represents the three states of `ModelChoice | null | undefined` in TypeScript.
type ModelChoiceState uint8

const (
	ModelChoiceUnloaded ModelChoiceState = iota // undefined (not loaded yet)
	ModelChoiceDefault                          // null (the agent's default)
	ModelChoiceSet                              // explicit ModelChoice
)

// OptionalModelChoice models `ModelChoice | null | undefined`.
type OptionalModelChoice struct {
	State  ModelChoiceState
	Choice ModelChoice
}

// UnloadedModelChoice returns an unloaded (undefined) choice.
func UnloadedModelChoice() OptionalModelChoice {
	return OptionalModelChoice{State: ModelChoiceUnloaded}
}

// DefaultModelChoice returns the agent's default (null) choice.
func DefaultModelChoice() OptionalModelChoice {
	return OptionalModelChoice{State: ModelChoiceDefault}
}

// ExplicitModelChoice returns a concrete ModelChoice.
func ExplicitModelChoice(choice ModelChoice) OptionalModelChoice {
	return OptionalModelChoice{State: ModelChoiceSet, Choice: choice}
}

// PendingModelChoice represents an in-flight pick and all saved choices it was made over.
type PendingModelChoice struct {
	Choice ModelChoice
	Over   []OptionalModelChoice
}

// ProviderModelInfo describes one model offered by a provider.
type ProviderModelInfo struct {
	Model string
	Name  string
}

// ProviderModelRows describes a provider and its offered models.
type ProviderModelRows struct {
	Provider string
	Models   []ProviderModelInfo
}

// ShownPick returns pending while saved is still one of the choices pending was made over;
// otherwise nil (meaning the server took it or someone changed it from outside).
func ShownPick(pending *PendingModelChoice, saved OptionalModelChoice) *PendingModelChoice {
	if pending == nil {
		return nil
	}
	for _, each := range pending.Over {
		if SameModelChoice(saved, each) {
			return pending
		}
	}
	return nil
}

// LevelPicked reports whether next picks only another thinking level for the model current names.
func LevelPicked(current *ModelChoice, next ModelChoice) bool {
	return current != nil &&
		current.Provider == next.Provider &&
		current.Model == next.Model &&
		current.Thinking != next.Thinking
}

// ModelDisplayName returns the human-readable name of choice among models, or choice.Model if not found.
func ModelDisplayName(models []ProviderModelRows, choice ModelChoice) string {
	for _, row := range models {
		if row.Provider != choice.Provider {
			continue
		}
		for _, m := range row.Models {
			if m.Model == choice.Model {
				return m.Name
			}
		}
	}
	return choice.Model
}

// SameModelChoice reports whether two OptionalModelChoices are equal field by field.
func SameModelChoice(a, b OptionalModelChoice) bool {
	if a.State != b.State {
		return false
	}
	if a.State == ModelChoiceSet {
		return a.Choice == b.Choice
	}
	return true
}
