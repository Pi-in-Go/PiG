package terminals

// Which of a session's terminals changed while the pane showed another: new
// output from a running one, or its end.
// Ports apps/p4/plugins/terminals/unseen.ts.

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"

// GraceMs is how long after switching away a terminal's changes still count as seen.
const GraceMs float64 = 2000

// Looked records what the pane saw of a terminal: its last change seen, and
// until when (page clock, ms) its changes count as seen.
type Looked struct {
	At    base.EpochMs
	Until float64
}

// UnseenOf returns the set of terminal IDs in rows (excluding shown) whose last
// change is later than looked has them, past their grace at now.
func UnseenOf(
	rows []TerminalRow,
	screens []TerminalScreen,
	shown *TerminalId,
	looked map[TerminalId]Looked,
	now float64,
) map[TerminalId]bool {
	unseen := make(map[TerminalId]bool)
	for _, row := range rows {
		seen, ok := looked[row.Terminal]
		if (shown != nil && row.Terminal == *shown) || !ok || now < seen.Until {
			continue
		}
		changed, hasChanged := changedAt(row, screens)
		if hasChanged && changed > seen.At {
			unseen[row.Terminal] = true
		}
	}
	return unseen
}

// NoteLooked updates looked at now with what the pane has seen: the shown
// terminal's last change (seen for GraceMs more), a terminal within its grace,
// and a terminal seen for the first time at its last change then; terminals no
// longer listed are forgotten.
func NoteLooked(
	looked map[TerminalId]Looked,
	rows []TerminalRow,
	screens []TerminalScreen,
	shown *TerminalId,
	now float64,
) {
	listed := make(map[TerminalId]bool, len(rows))
	for _, row := range rows {
		listed[row.Terminal] = true
		changed, hasChanged := changedAt(row, screens)
		seen, hasSeen := looked[row.Terminal]
		if !hasChanged {
			continue
		}
		switch {
		case shown != nil && row.Terminal == *shown:
			looked[row.Terminal] = Looked{At: changed, Until: now + GraceMs}
		case !hasSeen:
			looked[row.Terminal] = Looked{At: changed, Until: now}
		case now < seen.Until:
			looked[row.Terminal] = Looked{At: changed, Until: seen.Until}
		}
	}
	for id := range looked {
		if !listed[id] {
			delete(looked, id)
		}
	}
}

func changedAt(row TerminalRow, screens []TerminalScreen) (base.EpochMs, bool) {
	if row.Run.Kind == "ended" {
		return row.Run.At, true
	}
	for _, s := range screens {
		if s.Terminal == row.Terminal {
			return s.OutputAt, true
		}
	}
	return 0, false
}
