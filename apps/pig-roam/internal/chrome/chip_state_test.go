package chrome

import (
	"reflect"
	"testing"
)

// Mirrors apps/p4/plugins/chrome/test/chip-state.test.ts.
func TestChipState(t *testing.T) {
	marks := PluginMarks{}
	clean := []HostFailures{
		{Host: HostRef{Kind: "server"}},
		{Host: HostRef{Kind: "web"}},
	}
	failing := []HostFailures{
		{Host: HostRef{Kind: "server"}},
		{
			Host: HostRef{Kind: "web"},
			Failed: []PluginFailure{
				{Plugin: "coding", Lines: []string{`plugin "coding": its web facet failed to build:`}},
			},
		},
	}

	t.Run("is none when nothing changed, failed or needs a restart", func(t *testing.T) {
		got := ChipStateOf(marks, clean)
		want := ChipState{Kind: ChipNone}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("counts changed plugins and those needing install, each once", func(t *testing.T) {
		got := ChipStateOf(PluginMarks{
			Dirty:   []string{"a", "b"},
			Install: []string{"b", "c"},
		}, clean)
		want := ChipState{Kind: ChipChanged, Count: 3}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("says a restart is needed over changed plugins", func(t *testing.T) {
		got := ChipStateOf(PluginMarks{
			Dirty: []string{"a"},
			Base:  []string{"src/server.ts"},
		}, clean)
		want := ChipState{Kind: ChipRestart}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("says the apply failed while a running host has a failing plugin, over restart needed and changes", func(t *testing.T) {
		got := ChipStateOf(PluginMarks{
			Dirty: []string{"coding"},
			Base:  []string{"src/server.ts"},
		}, failing)
		if !reflect.DeepEqual(got, ChipState{Kind: ChipFailed}) {
			t.Fatalf("got %+v, want failed", got)
		}
		got2 := ChipStateOf(PluginMarks{Dirty: []string{"coding"}}, clean)
		if !reflect.DeepEqual(got2, ChipState{Kind: ChipChanged, Count: 1}) {
			t.Fatalf("got %+v, want changed(1)", got2)
		}
	})
}
