package coding

// Upstream apps/p4/plugins/coding/session-things-rows.ts: which of a session's
// things "Things · N" lists: those living in the session (`From == nil`) that
// are not fixed (`!Fixed`), whatever their kind.

// ManagedRow is one row of a workspace's managed things listing (upstream `ManagedRow`).
type ManagedRow struct {
	Thing      string
	Kind       string
	Implements string
	Name       string
	View       *string
	From       *string // nil means living in this workspace
	Level      int
	Hidden     bool
	Available  bool
	LetIn      bool
	Fixed      bool
	Shares     bool
	Ticks      []string
}

// SessionThingRows returns the rows of a session's management listing that
// Things · N lists: living there (From == nil), not fixed (!Fixed).
func SessionThingRows(rows []ManagedRow) []ManagedRow {
	out := make([]ManagedRow, 0, len(rows))
	for _, row := range rows {
		if row.From == nil && !row.Fixed {
			out = append(out, row)
		}
	}
	return out
}
