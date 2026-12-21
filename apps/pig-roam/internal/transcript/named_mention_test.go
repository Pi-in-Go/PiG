package transcript

import (
	"reflect"
	"testing"
)

func TestNamedMentionLabelTypedAndFolder(t *testing.T) {
	agent := Naming{Key: "m /w/pi/packages/agent", Label: "packages/agent/", Typed: "~/pi/packages/agent/"}
	seen := SeenWith(NoneSeen[Naming](), []Naming{agent})

	if got, ok := NamedBy(seen, "packages/agent/"); !ok || got != agent {
		t.Fatalf("NamedBy(label) = (%v, %v), want %v", got, ok, agent)
	}
	if got, ok := NamedBy(seen, "~/pi/packages/agent/"); !ok || got != agent {
		t.Fatalf("NamedBy(typed) = (%v, %v), want %v", got, ok, agent)
	}
	if got, ok := NamedBy(seen, "~/pi/packages/agent"); !ok || got != agent {
		t.Fatalf("NamedBy(folder without slash) = (%v, %v), want %v", got, ok, agent)
	}
	if got, ok := NamedBy(seen, "packages/age"); ok {
		t.Fatalf("NamedBy(prefix) = (%v, true), want false", got)
	}
}

func TestNamedMentionAmbiguityAndExactPrecedence(t *testing.T) {
	agent := Naming{Key: "m /w/pi/packages/agent", Label: "packages/agent/", Typed: "~/pi/packages/agent/"}
	other := Naming{Key: "m elsewhere", Label: "packages/agent/"}
	if got, ok := NamedBy(SeenWith(NoneSeen[Naming](), []Naming{agent, other}), "packages/agent/"); ok {
		t.Fatalf("expected ambiguous shared label to return false, got %v", got)
	}

	notes := Naming{Key: "m /w/notes", Label: "notes"}
	notesFolder := Naming{Key: "m /w/notes-dir", Label: "notes/"}
	both := SeenWith(NoneSeen[Naming](), []Naming{notes, notesFolder})
	if got, ok := NamedBy(both, "notes"); !ok || got != notes {
		t.Fatalf("exact match should win over folder without slash: got (%v, %v)", got, ok)
	}
	if got, ok := NamedBy(both, "notes/"); !ok || got != notesFolder {
		t.Fatalf("folder with slash should match notesFolder: got (%v, %v)", got, ok)
	}
}

func TestNamedMentionStaysSeenAndReturnsSamePointerWhenUnchanged(t *testing.T) {
	agent := Naming{Key: "m /w/pi/packages/agent", Label: "packages/agent/", Typed: "~/pi/packages/agent/"}
	notes := Naming{Key: "m /w/notes", Label: "notes"}
	first := SeenWith(NoneSeen[Naming](), []Naming{agent})
	later := SeenWith(first, []Naming{notes, agent})

	if got, ok := NamedBy(later, "~/pi/packages/agent"); !ok || got != agent {
		t.Fatalf("expected agent to remain named, got (%v, %v)", got, ok)
	}
	if unchanged := SeenWith(later, []Naming{agent}); unchanged != later {
		t.Fatalf("expected same *Seen pointer when nothing new is added")
	}
}

func TestNamedAtSpace(t *testing.T) {
	anna := Naming{Key: "p anna", Label: "Anna"}
	annaSmith := Naming{Key: "p anna-smith", Label: "Anna Smith"}

	if got, ok := NamedAtSpace(SeenWith(NoneSeen[Naming](), []Naming{anna}), "Anna "); !ok || got != anna {
		t.Fatalf("expected Anna on trailing space, got (%v, %v)", got, ok)
	}
	if got, ok := NamedAtSpace(SeenWith(NoneSeen[Naming](), []Naming{anna, annaSmith}), "Anna "); ok {
		t.Fatalf("expected none when item goes past space, got %v", got)
	}
	if _, ok := NamedAtSpace(SeenWith(NoneSeen[Naming](), []Naming{anna}), "Anna"); ok {
		t.Fatalf("expected none without trailing space")
	}
	if _, ok := NamedAtSpace(SeenWith(NoneSeen[Naming](), []Naming{anna}), " "); ok {
		t.Fatalf("expected none for blank query")
	}
}

func TestWithChipAt(t *testing.T) {
	chip := ComposerChip{Kind: ChipMention, ID: "c1", Label: "Anna", Type: PartyMentionName, Subject: nil}
	earlier := ComposerChip{Kind: ChipPaste, ID: "p1", Label: "3 lines", Text: "a\nb\nc"}

	val := ComposerMessage{TextSegment("see "), ChipSegment(earlier), TextSegment(" and @Anna now")}
	got, ok := WithChipAt(val, TriggerText{Start: 10, End: 15, Text: "@Anna"}, chip)
	want := ComposerMessage{
		TextSegment("see "),
		ChipSegment(earlier),
		TextSegment(" and "),
		ChipSegment(chip),
		TextSegment(" now"),
	}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("WithChipAt = (%+v, %v), want (%+v, true)", got, ok, want)
	}

	gotSingle, ok := WithChipAt(ComposerMessage{TextSegment("@Anna")}, TriggerText{Start: 0, End: 5, Text: "@Anna"}, chip)
	if !ok || !reflect.DeepEqual(gotSingle, ComposerMessage{ChipSegment(chip)}) {
		t.Fatalf("WithChipAt single = (%+v, %v)", gotSingle, ok)
	}

	if _, ok := WithChipAt(ComposerMessage{TextSegment("hi @Ann")}, TriggerText{Start: 3, End: 8, Text: "@Anna"}, chip); ok {
		t.Fatalf("expected false when text differs")
	}
	if _, ok := WithChipAt(ComposerMessage{}, TriggerText{Start: 0, End: 5, Text: "@Anna"}, chip); ok {
		t.Fatalf("expected false on empty message")
	}
}
