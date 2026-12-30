package roamthings

import "slices"

// State of a one-per-place kind at a place (Settings' "<Kind> here").
// Upstream: apps/p4/src/things/one-per-place-state.ts.

// PlaceActionFlags indicates whether the reader holds Move and/or Hide at the place.
type PlaceActionFlags struct {
	Move bool
	Hide bool
}

// OnePerPlaceState describes the UI/action state of a one-per-place kind at one workspace.
type OnePerPlaceState struct {
	Here        *ThingListRow
	Above       []ThingListRow
	HiddenAbove []ThingListRow
	Add         bool
	Remove      bool
	Hide        bool
}

// OnePerPlaceStateOf computes the state of one-per-place kind from rows (ordered nearest last),
// makes offered at the place, and the reader's Move/Hide actions.
func OnePerPlaceStateOf(rows []ThingListRow, kind string, makes []string, may PlaceActionFlags) OnePerPlaceState {
	var here *ThingListRow
	var above []ThingListRow
	var hiddenAbove []ThingListRow
	for i := range rows {
		row := rows[i]
		if row.Kind != kind {
			continue
		}
		if row.From == nil {
			if here == nil {
				cp := row
				here = &cp
			}
		} else if row.Hidden {
			hiddenAbove = append(hiddenAbove, row)
		} else {
			above = append(above, row)
		}
	}
	return OnePerPlaceState{
		Here:        here,
		Above:       above,
		HiddenAbove: hiddenAbove,
		Add:         here == nil && slices.Contains(makes, kind),
		Remove:      here != nil && !here.Fixed && may.Move,
		Hide:        may.Hide,
	}
}
