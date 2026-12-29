package roamthings

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"

// Share's pure ordering, Private impact preview, and Use-inherited choice rules.
// Upstream: apps/p4/plugins/things/share-order.ts.

// ShareOrder compares two ShareRows: owners first, then by role descending
// (Admin, Editor, Participant, Viewer), then named before unnamed, then by folded name/key.
func ShareOrder(a, b ShareRow) int {
	if a.Owner != b.Owner {
		if a.Owner {
			return -1
		}
		return 1
	}
	rankDiff := roleRank(b.Role) - roleRank(a.Role)
	if rankDiff != 0 {
		return rankDiff
	}
	if a.Unnamed != b.Unnamed {
		if a.Unnamed {
			return 1
		}
		return -1
	}
	return things.CompareNames(a.Name, a.PartyKey, b.Name, b.PartyKey)
}

// HereFirst returns a comparator putting persons in `here` first, each half ordered by ShareOrder.
func HereFirst(here map[string]struct{}) func(a, b ShareRow) int {
	return func(a, b ShareRow) int {
		aHere := IsHere(a, here)
		bHere := IsHere(b, here)
		if aHere != bHere {
			if aHere {
				return -1
			}
			return 1
		}
		return ShareOrder(a, b)
	}
}

// IsHere reports whether row is a person currently in `here`.
func IsHere(row ShareRow, here map[string]struct{}) bool {
	if row.Party.Kind != "person" {
		return false
	}
	_, ok := here[row.Party.Person]
	return ok
}

// LeavingOnPrivate filters rows to parties that keep no role when the workspace becomes Private.
func LeavingOnPrivate(rows []ShareRow) []ShareRow {
	var out []ShareRow
	for _, r := range rows {
		if r.WhenPrivate != nil && *r.WhenPrivate == RoleNone {
			out = append(out, r)
		}
	}
	return out
}

// InheritedChoice returns what "Use inherited" brings back for row: non-nil only when
// row has its own row on the target (RowHere) and an inherited role exists from above.
func InheritedChoice(row ShareRow) *InheritedRoleInfo {
	if !row.RowHere {
		return nil
	}
	return row.Inherited
}
