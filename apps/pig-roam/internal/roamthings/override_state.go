package roamthings

import "slices"

// State of an `override` kind at a place (Settings' Applies here, coding app's sheet, "+ New").
// Upstream: apps/p4/src/things/override-state.ts.

// OverrideState describes which thing applies, what a make here overrides, and available actions.
type OverrideState struct {
	InEffect    *ThingListRow
	Here        bool
	Overrides   *string
	HiddenAbove []ThingListRow
	ChangeHere  bool
	Mine        *ThingListRow
	UseAbove    bool
	Show        bool
	After       *ThingListRow
}

// OverrideStateOf computes the override state for kind from rows (nearest last), makes, and actions.
func OverrideStateOf(rows []ThingListRow, kind string, makes []string, may PlaceActionFlags) OverrideState {
	var inEffect *ThingListRow
	var mine *ThingListRow
	var hiddenAbove []ThingListRow
	var after *ThingListRow

	for i := range rows {
		row := rows[i]
		if row.Kind != kind {
			continue
		}
		applies := row.LetIn && !row.Hidden
		if applies {
			cp := row
			inEffect = &cp
		}
		if row.From == nil {
			if mine == nil {
				cp := row
				mine = &cp
			}
		} else {
			if row.Hidden {
				hiddenAbove = append(hiddenAbove, row)
			}
			if applies {
				cp := row
				after = &cp
			}
		}
	}

	here := inEffect != nil && inEffect.From == nil
	var overrides *string
	if inEffect != nil && inEffect.From != nil {
		id := inEffect.Thing
		overrides = &id
	}
	return OverrideState{
		InEffect:    inEffect,
		Here:        here,
		Overrides:   overrides,
		HiddenAbove: hiddenAbove,
		ChangeHere:  mine == nil && slices.Contains(makes, kind),
		Mine:        mine,
		UseAbove:    mine != nil && !mine.Fixed && may.Move,
		Show:        may.Hide,
		After:       after,
	}
}
