package roamsessions

// A session row's status: the one rule every sidebar draws (`MarkOf`), over any
// row's facts, summary, and marks (a Selection's row as it is, or a level's
// child by its presence when present).
// Upstream: apps/p4/plugins/sessions/status.ts.

// SessionStatus is a session row's status mark, in priority order (`MarkOf`).
type SessionStatus string

const (
	StatusFailed  SessionStatus = "failed"
	StatusWorking SessionStatus = "working"
	StatusUnread  SessionStatus = "unread"
	StatusIdle    SessionStatus = "idle"
)

// RowStatus holds the fields a session row's status is computed from:
// its attention, summary, and the viewer's marks on it.
// Upstream: apps/p4/plugins/sessions/status.ts (`RowStatus`).
type RowStatus struct {
	Attention string
	Summary   map[string]any
	Marks     map[string]any
}

// MarkOf returns row's status in priority order:
//   - failed  (row.Attention == "failed")
//   - working (row.Attention == "working": a run under way shows as working
//     whatever was answered before it)
//   - unread  (the viewer's stored ReadAt mark is a number strictly less than
//     summary.answeredAt, also a number)
//   - idle    (otherwise)
//
// A row with no ReadAt mark stored is never unread.
// Upstream: apps/p4/plugins/sessions/status.ts (`markOf`).
func MarkOf(row RowStatus) SessionStatus {
	if row.Attention == string(StatusFailed) {
		return StatusFailed
	}
	if row.Attention == string(StatusWorking) {
		return StatusWorking
	}
	if row.Marks == nil || row.Summary == nil {
		return StatusIdle
	}
	read, okRead := numericValue(row.Marks[ReadAtMarkName])
	answered, okAnswered := numericValue(row.Summary["answeredAt"])
	if okRead && okAnswered && read < answered {
		return StatusUnread
	}
	return StatusIdle
}

func numericValue(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case uint32:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case EpochMs:
		return float64(n), true
	default:
		return 0, false
	}
}
