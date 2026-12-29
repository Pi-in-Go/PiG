package roamthings

import "slices"

// The invite sheet's preview in words: per thing shown in the reader's things list,
// its kind's ticks the newcomer would get, ordered lowest people rung first.
// Upstream: apps/p4/plugins/things/invite-preview.ts.

// PreviewedThing is one World invite-preview answer (thing ID + granted tick names).
type PreviewedThing struct {
	Thing string
	Ticks []string
}

// PreviewLine pairs a ThingListRow with the declared ticks the newcomer would hold on it.
type PreviewLine struct {
	Row   ThingListRow
	Ticks []TableTick
}

// PreviewLines formats previewed against rows (in rows' order) and kinds, sorting each thing's
// granted ticks lowest people rung first (preserving kind declaration order within a rung).
func PreviewLines(rows []ThingListRow, kinds map[string]AdvertisedKindView, previewed []PreviewedThing) []PreviewLine {
	given := make(map[string]map[string]struct{}, len(previewed))
	for _, p := range previewed {
		set := make(map[string]struct{}, len(p.Ticks))
		for _, t := range p.Ticks {
			set[t] = struct{}{}
		}
		given[p.Thing] = set
	}

	var lines []PreviewLine
	for _, row := range rows {
		names, hasThing := given[row.Thing]
		kind, hasKind := kinds[row.Kind]
		if !hasThing || !hasKind {
			continue
		}
		var ticks []TableTick
		for _, tick := range kind.Ticks {
			if _, ok := names[tick.Name]; ok {
				ticks = append(ticks, tick)
			}
		}
		slices.SortStableFunc(ticks, func(a, b TableTick) int {
			return rankOf(a.AtLeast.People.Rung) - rankOf(b.AtLeast.People.Rung)
		})
		if len(ticks) > 0 {
			lines = append(lines, PreviewLine{Row: row, Ticks: ticks})
		}
	}
	return lines
}
