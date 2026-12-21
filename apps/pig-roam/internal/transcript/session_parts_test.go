package transcript

import (
	"reflect"
	"testing"
)

func sessionPartsTestCompose(contributions ...RegistryContribution[[]SessionPart]) ([]SessionPart, []RegistryConflict) {
	var reports []RegistryConflict
	parts := ComposedSessionParts(contributions, func(c RegistryConflict) {
		reports = append(reports, c)
	})
	return parts, reports
}

func TestSessionPartsPluginOrder(t *testing.T) {
	bPane := SidePartToken[string]{Part: "b.pane"}
	title := MessageData{Namespace: "test", Key: "pane"}
	parts, reports := sessionPartsTestCompose(
		RegistryContribution[[]SessionPart]{
			Plugin:  "a",
			Version: 1,
			Value:   []SessionPart{{Slot: SessionSlotHeader, Part: "a.chip"}},
		},
		RegistryContribution[[]SessionPart]{
			Plugin:  "b",
			Version: 1,
			Value: []SessionPart{
				SidePart(bPane, title, func(v string) []string { return []string{v} }, "", ""),
			},
		},
		RegistryContribution[[]SessionPart]{
			Plugin:  "c",
			Version: 1,
			Value:   []SessionPart{{Slot: SessionSlotHeader, Part: "c.chip"}},
		},
	)
	gotNames := make([]string, len(parts))
	for i, p := range parts {
		gotNames[i] = p.Part
	}
	wantNames := []string{"a.chip", "b.pane", "c.chip"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("parts = %v, want %v", gotNames, wantNames)
	}
	if len(reports) != 0 {
		t.Fatalf("expected no conflicts, got %#v", reports)
	}
}

func TestSessionPartsDuplicateKeptFirstAndReported(t *testing.T) {
	parts, reports := sessionPartsTestCompose(
		RegistryContribution[[]SessionPart]{
			Plugin:  "a",
			Version: 1,
			Value:   []SessionPart{{Slot: SessionSlotHeader, Part: "x.chip"}},
		},
		RegistryContribution[[]SessionPart]{
			Plugin:  "b",
			Version: 1,
			Value: []SessionPart{
				{Slot: SessionSlotHeader, Part: "x.chip"},
				{Slot: SessionSlotHeader, Part: "b.chip"},
				{Slot: SessionSlotHeader, Part: "b.chip"},
			},
		},
	)
	gotNames := make([]string, len(parts))
	for i, p := range parts {
		gotNames[i] = p.Part
	}
	wantNames := []string{"x.chip", "b.chip"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("parts = %v, want %v", gotNames, wantNames)
	}
	wantReports := []RegistryConflict{
		{Message: `"x.chip" is contributed twice`, Plugins: []string{"a", "b"}},
		{Message: `"b.chip" is contributed twice`, Plugins: []string{"b", "b"}},
	}
	if !reflect.DeepEqual(reports, wantReports) {
		t.Fatalf("reports = %#v, want %#v", reports, wantReports)
	}
}

func TestSessionPartsSidePartPieceAndDefaults(t *testing.T) {
	bPane := SidePartToken[string]{Part: "b.pane"}
	cBare := SidePartToken[struct{}]{Part: "c.bare"}
	title := MessageData{Namespace: "test", Key: "pane"}

	entry := SidePart(bPane, title, func(v string) []string { return []string{v} }, "", "")
	if entry.Slot != SessionSlotSide || entry.Part != "b.pane" || !reflect.DeepEqual(entry.Title, title) {
		t.Fatalf("unexpected side entry: %#v", entry)
	}
	if entry.Placement != SidePlacementBeside || entry.Opens != SideOpensToggle {
		t.Fatalf("defaults = (%q, %q), want (beside, toggle)", entry.Placement, entry.Opens)
	}
	if got := entry.PieceOf("notes"); !reflect.DeepEqual(got, []string{"notes"}) {
		t.Fatalf("PieceOf(notes) = %v, want [notes]", got)
	}

	bare := SidePart(cBare, title, nil, SidePlacementApart, SideOpensOpen)
	if bare.Placement != SidePlacementApart || bare.Opens != SideOpensOpen {
		t.Fatalf("explicit placement/opens = (%q, %q), want (apart, open)", bare.Placement, bare.Opens)
	}
	if got := bare.PieceOf(nil); len(got) != 0 {
		t.Fatalf("bare PieceOf(nil) = %v, want empty", got)
	}
}
