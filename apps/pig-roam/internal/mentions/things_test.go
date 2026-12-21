package mentions

import (
	"context"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

func TestRowsOfKind(t *testing.T) {
	rows := []things.ThingListRow{
		{Thing: "n1", Kind: "notes", Name: "Plan", Ticks: []string{"read"}, Hidden: false},
		{Thing: "t1", Kind: "tally", Name: "Votes", Ticks: []string{"read"}, Hidden: false},
		{Thing: "n2", Kind: "notes", Name: "", Ticks: []string{"read"}, Hidden: false},
		{Thing: "n3", Kind: "notes", Name: "Hidden", Ticks: nil, Hidden: false},
		{Thing: "n4", Kind: "notes", Name: "From above", Ticks: []string{"read"}, Hidden: true},
	}
	notes := RowsOfKind(rows, "notes")
	if len(notes) != 1 || notes[0].Thing != "n1" {
		t.Fatalf("RowsOfKind(notes) = %+v", notes)
	}
	if got := RowsOfKind(rows, "tally"); len(got) != 1 || got[0].Thing != "t1" {
		t.Fatalf("RowsOfKind(tally) = %+v", got)
	}
	if got := RowsOfKind(rows, "other"); len(got) != 0 {
		t.Fatalf("RowsOfKind(other) = %+v", got)
	}
}

type stubThingOpener struct {
	ticks map[string][]string
}

func (s *stubThingOpener) OpenThing(_ context.Context, _ string, thing base.ThingId) ([]string, func(context.Context, Budget) (Expanded, error), error) {
	t, ok := s.ticks[string(thing)]
	if !ok {
		return nil, nil, data.Forbidden("not accessible", nil)
	}
	return t, nil, nil
}

func TestThingMentionWorker(t *testing.T) {
	opener := &stubThingOpener{
		ticks: map[string][]string{
			"card-1": {"read"},
			"card-0": {}, // no ticks
		},
	}
	generic := NewThingMentionWorker("p4.test.pin", opener, nil)
	custom := NewThingMentionWorker("p4.test.card", opener, func(_ context.Context, thing base.ThingId, _ Budget) (Expanded, error) {
		return Expanded{
			Kind:    ExpandedOK,
			Content: []ContentBlock{TextBlock("title: A card " + string(thing))},
		}, nil
	})

	subjOK := delta.JsonObjectOf("workspace", "w1", "thing", "card-1")
	subjGone := delta.JsonObjectOf("workspace", "w1", "thing", "missing")
	subjNoTicks := delta.JsonObjectOf("workspace", "w1", "thing", "card-0")

	if avail, err := custom.Available(context.Background(), subjOK, ExpandAt{}); err != nil || avail.Kind != AvailabilityReadable {
		t.Fatalf("custom available = (%+v, %v)", avail, err)
	}
	if avail, err := custom.Available(context.Background(), subjGone, ExpandAt{}); err != nil || avail.Kind != AvailabilityUnavailable {
		t.Fatalf("missing available = (%+v, %v)", avail, err)
	}
	if avail, err := custom.Available(context.Background(), subjNoTicks, ExpandAt{}); err != nil || avail.Kind != AvailabilityUnavailable {
		t.Fatalf("no ticks available = (%+v, %v)", avail, err)
	}

	expCustom, err := custom.Expand(context.Background(), subjOK, ExpandAt{}, DefaultMentionBudget)
	if err != nil || expCustom.Kind != ExpandedOK {
		t.Fatalf("custom expand = (%+v, %v)", expCustom, err)
	}
	if !strings.Contains(expCustom.Content[0].Text, "title: A card card-1") {
		t.Fatalf("unexpected custom content: %+v", expCustom.Content)
	}

	expGen, err := generic.Expand(context.Background(), subjOK, ExpandAt{}, DefaultMentionBudget)
	if err != nil || expGen.Kind != ExpandedOK {
		t.Fatalf("generic expand = (%+v, %v)", expGen, err)
	}
	if expGen.Content[0].Text != "A thing of kind p4__test__pin, id card-1." {
		t.Fatalf("generic text = %q", expGen.Content[0].Text)
	}

	expGone, err := generic.Expand(context.Background(), subjGone, ExpandAt{}, DefaultMentionBudget)
	if err != nil || expGone.Kind != ExpandedUnavailable {
		t.Fatalf("gone expand = (%+v, %v)", expGone, err)
	}
}
