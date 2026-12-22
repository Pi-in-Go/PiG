package transcript

import (
	"errors"
	"testing"
)

func TestChipScopesOrderAndDeduplication(t *testing.T) {
	const placeType = "test.place"
	const plainType = "test.plain"

	types := map[string]MentionTypeScopeEntry{
		placeType: {
			ValidateSubject: func(subject any) error {
				m, ok := subject.(map[string]any)
				if !ok {
					return errors.New("expected object")
				}
				ws, ok := m["workspace"].(string)
				if !ok || ws == "" {
					return errors.New("missing workspace")
				}
				return nil
			},
			Scope: func(subject any, _ string, _ MentionWhere) (MentionScope, bool) {
				m := subject.(map[string]any)
				return MentionScope{Workspace: m["workspace"].(string)}, true
			},
		},
		plainType: {
			ValidateSubject: func(subject any) error { return nil },
		},
	}

	chip := func(typ string, subject any, id string) ComposerMessageSegment {
		return ChipSegment(ComposerChip{Kind: ChipMention, ID: id, Label: "x", Type: typ, Subject: subject})
	}

	const here = "ws:here"
	where := MentionWhere{Workspace: here}
	code := ScopeLocationAt(Location{Machine: "m1", Folder: "/code"})

	value := ComposerMessage{
		TextSegment("work in "),
		chip(placeType, map[string]any{"workspace": "ws:b"}, "1"),
		TextSegment(" and "),
		chip(placeType, map[string]any{"workspace": "ws:a"}, "2"),
		chip(placeType, map[string]any{"workspace": "ws:b"}, "3"),
		chip(placeType, map[string]any{"workspace": here}, "4"),
	}

	got := ChipScopes(value, types, where, code)
	want := []MentionScope{
		{Workspace: here, Location: code},
		{Workspace: "ws:b", Location: ScopeLocationOmitted()},
		{Workspace: "ws:a", Location: ScopeLocationOmitted()},
		{Workspace: here, Location: ScopeLocationOmitted()},
	}
	if !SameScopes(got, want) {
		t.Fatalf("ChipScopes = %+v, want %+v", got, want)
	}

	invalidValue := ComposerMessage{
		chip(plainType, map[string]any{"workspace": "ws:b"}, "1"),
		chip(placeType, map[string]any{"place": "b"}, "2"),
		chip("test.gone", map[string]any{"workspace": "ws:c"}, "3"),
	}
	gotInvalid := ChipScopes(invalidValue, types, where, ScopeLocationOmitted())
	wantInvalid := []MentionScope{{Workspace: here, Location: ScopeLocationOmitted()}}
	if !SameScopes(gotInvalid, wantInvalid) {
		t.Fatalf("ChipScopes(invalid) = %+v, want %+v", gotInvalid, wantInvalid)
	}
}

func TestSameScopeDistinguishesWorkspaceAndThreeStateLocation(t *testing.T) {
	const here = "ws:here"
	codeLoc := Location{Machine: "m1", Folder: "/code"}
	code := ScopeLocationAt(codeLoc)

	if SameScope(MentionScope{Workspace: here, Location: ScopeLocationOmitted()}, MentionScope{Workspace: here, Location: ScopeLocationNull()}) {
		t.Fatalf("omitted location must not equal explicit null location")
	}
	if !SameScope(MentionScope{Workspace: here, Location: ScopeLocationNull()}, MentionScope{Workspace: here, Location: ScopeLocationNull()}) {
		t.Fatalf("null locations should match")
	}
	if !SameScope(MentionScope{Workspace: here, Location: code}, MentionScope{Workspace: here, Location: ScopeLocationAt(Location{Machine: "m1", Folder: "/code"})}) {
		t.Fatalf("equal machine/folder locations should match")
	}
	if SameScope(MentionScope{Workspace: here, Location: code}, MentionScope{Workspace: "ws:b", Location: code}) {
		t.Fatalf("different workspaces must not match")
	}
	elsewhere := ScopeLocationAt(Location{Machine: "m1", Folder: "/x"})
	if SameScope(MentionScope{Workspace: here, Location: code}, MentionScope{Workspace: here, Location: elsewhere}) {
		t.Fatalf("different folders must not match")
	}
}
