package mentions

import (
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

func TestSentValue(t *testing.T) {
	placed := func(label string, at int) SentMention {
		return SentMention{
			Type:    "test.note",
			Subject: delta.JsonObjectOf("id", label),
			Label:   label,
			At:      at,
			End:     at + len(label) + 1,
			Blocks:  1,
			Outcome: OutcomeExpanded,
		}
	}

	segs, ok := SentValue(harness.INPUT_ENTRY, "@Plan and @Leo, look", []SentMention{
		placed("Plan", 0),
		placed("Leo", 10),
	})
	if !ok {
		t.Fatalf("expected ok=true for INPUT_ENTRY")
	}
	if len(segs) != 4 {
		t.Fatalf("len(segs) = %d, want 4: %+v", len(segs), segs)
	}
	if segs[0].Chip == nil || segs[0].Chip.Label != "Plan" || segs[0].Chip.Type != "test.note" || segs[0].Chip.ID == "" {
		t.Fatalf("seg[0] = %+v", segs[0])
	}
	if segs[1].Text != " and " {
		t.Fatalf("seg[1] = %+v", segs[1])
	}
	if segs[2].Chip == nil || segs[2].Chip.Label != "Leo" {
		t.Fatalf("seg[2] = %+v", segs[2])
	}
	if segs[3].Text != ", look" {
		t.Fatalf("seg[3] = %+v", segs[3])
	}

	// Range mismatch keeps words; non-input entry returns false (sent-value.test.ts:55).
	segs2, ok := SentValue(harness.INPUT_ENTRY, "hi @Plan", []SentMention{placed("Plan", 0)})
	if !ok || len(segs2) != 1 || segs2[0].Text != "hi @Plan" {
		t.Fatalf("mismatched range = (%+v, %v)", segs2, ok)
	}
	if _, ok := SentValue("pi.user", "hi", nil); ok {
		t.Fatalf("expected ok=false for non-input entry")
	}
}
