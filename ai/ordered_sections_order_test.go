package ai

import (
	"encoding/json"
	"testing"
)

// Sections are a JavaScript object in Pi: JSON.parse and JSON.stringify enumerate integer-like keys first, in ascending order, then the others in insertion order (prompt.ts replaySections reads Object.entries of them).
func TestOrderedSectionsEnumerateIntegerKeysFirst(t *testing.T) {
	var sections OrderedSections
	if err := json.Unmarshal([]byte(`{"b":"x","10":"y","a":null,"2":"z"}`), &sections); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, section := range sections {
		names = append(names, section.Name)
	}
	if got, want := names, []string{"2", "10", "b", "a"}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] {
		t.Fatalf("decoded order %q, want %q", got, want)
	}
	value := "v"
	encoded, err := json.Marshal(OrderedSections{{Name: "z", Value: &value}, {Name: "3", Value: &value}, {Name: "1"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"1":null,"3":"v","z":"v"}`; string(encoded) != want {
		t.Fatalf("encoded %s, want %s", encoded, want)
	}
}

func TestOrderedSectionsPreservesLoneSurrogateValueAndMatchesV1(t *testing.T) {
	data := []byte(`{"":"\ud800"}`)
	var got, want OrderedSections
	if err := got.UnmarshalJSON(data); err != nil {
		t.Fatalf("UnmarshalJSON: %v", err)
	}
	if err := want.UnmarshalJSONV1(data); err != nil {
		t.Fatalf("UnmarshalJSONV1: %v", err)
	}
	if len(got) != 1 || got[0].Name != "" || got[0].Value == nil || *got[0].Value != "\xed\xa0\x80" {
		t.Fatalf("got = %#v, want single empty-named section holding lone surrogate WTF-8", got)
	}
	if len(want) != 1 || want[0].Name != got[0].Name || want[0].Value == nil || *want[0].Value != *got[0].Value {
		t.Fatalf("got = %#v, wantV1 = %#v", got, want)
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if string(encoded) != `{"":"\ud800"}` {
		t.Fatalf("encoded = %s, want %s", encoded, `{"":"\ud800"}`)
	}
}
