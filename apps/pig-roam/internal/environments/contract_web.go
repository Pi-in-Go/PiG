package environments

import (
	"slices"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// SortMachinesByName returns a new slice of rows ordered by folded name
// (`things.FoldName`, matching the server's name ordering), with the machine's id breaking ties.
// Returns nil when rows is nil (representing a loading or non-present workspace state).
// Upstream: apps/p4/plugins/environments/contract.web.ts (`byName`, `useMachines`).
func SortMachinesByName(rows []MachineRow) []MachineRow {
	if rows == nil {
		return nil
	}
	type keyedRow struct {
		folded string
		row    MachineRow
	}
	keyed := make([]keyedRow, len(rows))
	for i, row := range rows {
		keyed[i] = keyedRow{folded: things.FoldName(row.Name), row: row}
	}
	slices.SortFunc(keyed, func(a, b keyedRow) int {
		if c := compareStrings(a.folded, b.folded); c != 0 {
			return c
		}
		return compareStrings(string(a.row.Machine), string(b.row.Machine))
	})
	out := make([]MachineRow, len(keyed))
	for i, k := range keyed {
		out[i] = k.row
	}
	return out
}

// compareStrings returns -1, 0, or 1 as a sorts before, with, or after b (UTF-8 / code-unit order).
// Upstream: apps/p4/plugins/environments/contract.web.ts (`compare`).
func compareStrings(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
