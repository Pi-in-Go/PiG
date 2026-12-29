package roamsessions

import "testing"

// Ports apps/p4/plugins/sessions/test/status.test.ts.
func TestMarkOf(t *testing.T) {
	attentions := []string{"none", "working", "needs-you", "failed"}

	makeRow := func(attention string, answered int64, read *int64) RowStatus {
		marks := map[string]any{}
		if read != nil {
			marks[ReadAtMarkName] = *read
		}
		return RowStatus{
			Attention: attention,
			Summary:   map[string]any{"run": "idle", "busy": 0, "answeredAt": answered},
			Marks:     marks,
		}
	}

	i64 := func(v int64) *int64 { return &v }

	t.Run("is failed, then working, then unread, else idle, for every attention and read state", func(t *testing.T) {
		reads := []struct {
			read   *int64
			unread bool
		}{
			{nil, false},
			{i64(900), true},
			{i64(1200), false},
			{i64(1500), false},
		}
		for _, attention := range attentions {
			for _, tc := range reads {
				want := StatusIdle
				switch {
				case attention == "failed":
					want = StatusFailed
				case attention == "working":
					want = StatusWorking
				case tc.unread:
					want = StatusUnread
				}
				row := makeRow(attention, 1200, tc.read)
				if got := MarkOf(row); got != want {
					t.Errorf("MarkOf(attention=%q, read=%v) = %q, want %q", attention, tc.read, got, want)
				}
				// Child presence carries the exact same fields.
				child := RowStatus{Attention: row.Attention, Summary: row.Summary, Marks: row.Marks}
				if got := MarkOf(child); got != want {
					t.Errorf("MarkOf(child attention=%q, read=%v) = %q, want %q", attention, tc.read, got, want)
				}
			}
		}
	})

	t.Run("is working, not unread, while a run is under way", func(t *testing.T) {
		if got := MarkOf(makeRow("working", 1200, i64(900))); got != StatusWorking {
			t.Fatalf("got %q, want working", got)
		}
		if got := MarkOf(makeRow("none", 1200, i64(900))); got != StatusUnread {
			t.Fatalf("got %q, want unread", got)
		}
	})

	t.Run("is never unread without read mark stored, with nil summary, or from unrelated marks", func(t *testing.T) {
		if got := MarkOf(makeRow("none", 1200, nil)); got != StatusIdle {
			t.Fatalf("no read mark: got %q, want idle", got)
		}
		nilSummary := makeRow("none", 0, i64(5))
		nilSummary.Summary = nil
		if got := MarkOf(nilSummary); got != StatusIdle {
			t.Fatalf("nil summary: got %q, want idle", got)
		}
		otherMarks := makeRow("none", 1200, nil)
		otherMarks.Marks = map[string]any{"coding.pinned": true, "other.read-at": int64(1)}
		if got := MarkOf(otherMarks); got != StatusIdle {
			t.Fatalf("unrelated marks: got %q, want idle", got)
		}
		nonNumericRead := makeRow("none", 1200, nil)
		nonNumericRead.Marks = map[string]any{ReadAtMarkName: "900"}
		if got := MarkOf(nonNumericRead); got != StatusIdle {
			t.Fatalf("non-numeric read mark: got %q, want idle", got)
		}
	})
}
