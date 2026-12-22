package coding

import (
	"slices"
	"testing"
)

// Mirrors upstream apps/p4/plugins/coding/test/app-route.test.ts.
func TestCodingRoute(t *testing.T) {
	t.Run("parses main area, hosted view piece, settings, plugins, start; formats back", func(t *testing.T) {
		got, ok := ParseCodingRoute(nil)
		if !ok || got.Value != MainRoute || len(got.Inner) != 0 {
			t.Fatalf("empty: got (%+v, %v)", got, ok)
		}
		got, ok = ParseCodingRoute([]string{"checklist", "x"})
		if !ok || got.Value != MainRoute || !slices.Equal(got.Inner, []string{"checklist", "x"}) {
			t.Fatalf("hosted piece: got (%+v, %v)", got, ok)
		}
		got, ok = ParseCodingRoute([]string{"~settings"})
		if !ok || got.Value != SettingsRoute || len(got.Inner) != 0 {
			t.Fatalf("settings: got (%+v, %v)", got, ok)
		}
		got, ok = ParseCodingRoute([]string{"~plugins"})
		if !ok || got.Value != PluginsRoute || len(got.Inner) != 0 {
			t.Fatalf("plugins: got (%+v, %v)", got, ok)
		}
		got, ok = ParseCodingRoute([]string{"~new", "ws-1"})
		if !ok || got.Value != (CodingRoute{Kind: RouteStart, Place: "ws-1"}) || len(got.Inner) != 0 {
			t.Fatalf("start: got (%+v, %v)", got, ok)
		}

		if !slices.Equal(FormatCodingRoute(MainRoute), []string{}) {
			t.Fatalf("format main: %v", FormatCodingRoute(MainRoute))
		}
		if !slices.Equal(FormatCodingRoute(SettingsRoute), []string{"~settings"}) {
			t.Fatalf("format settings: %v", FormatCodingRoute(SettingsRoute))
		}
		if !slices.Equal(FormatCodingRoute(PluginsRoute), []string{"~plugins"}) {
			t.Fatalf("format plugins: %v", FormatCodingRoute(PluginsRoute))
		}
		if !slices.Equal(FormatCodingRoute(CodingRoute{Kind: RouteStart, Place: "ws-1"}), []string{"~new", "ws-1"}) {
			t.Fatalf("format start: %v", FormatCodingRoute(CodingRoute{Kind: RouteStart, Place: "ws-1"}))
		}
	})

	t.Run("refuses anything after ~settings, ~plugins, or wrong arity for ~new", func(t *testing.T) {
		malformed := [][]string{
			{"~settings", "pi.tools.tools"},
			{"~settings", ""},
			{"~plugins", "extra"},
			{"~new"},
			{"~new", "ws-1", "extra"},
		}
		for _, segs := range malformed {
			if _, ok := ParseCodingRoute(segs); ok {
				t.Errorf("expected malformed for %v", segs)
			}
		}
	})

	t.Run("parses side entry with piece; refuses ~side alone; formats back", func(t *testing.T) {
		got, ok := ParseCodingRoute([]string{"~side", "pi.files.pane", "m1", "src", "app.ts"})
		want := CodingRoute{Kind: RouteSide, Part: "pi.files.pane"}
		if !ok || got.Value != want || !slices.Equal(got.Inner, []string{"m1", "src", "app.ts"}) {
			t.Fatalf("side with piece: got (%+v, %v)", got, ok)
		}
		got, ok = ParseCodingRoute([]string{"~side", "pi.files.pane"})
		if !ok || got.Value != want || len(got.Inner) != 0 {
			t.Fatalf("side bare: got (%+v, %v)", got, ok)
		}
		if _, ok := ParseCodingRoute([]string{"~side"}); ok {
			t.Errorf("expected ~side alone malformed")
		}
		if _, ok := ParseCodingRoute([]string{"~side", ""}); ok {
			t.Errorf("expected ~side empty part malformed")
		}
		if !slices.Equal(FormatCodingRoute(want), []string{"~side", "pi.files.pane"}) {
			t.Fatalf("format side: %v", FormatCodingRoute(want))
		}
	})

	t.Run("parses thing with piece; refuses ~thing alone or empty; formats back", func(t *testing.T) {
		got, ok := ParseCodingRoute([]string{"~thing", "t1", "notes", "2"})
		want := CodingRoute{Kind: RouteThing, Thing: "t1"}
		if !ok || got.Value != want || !slices.Equal(got.Inner, []string{"notes", "2"}) {
			t.Fatalf("thing with piece: got (%+v, %v)", got, ok)
		}
		if _, ok := ParseCodingRoute([]string{"~thing"}); ok {
			t.Errorf("expected ~thing alone malformed")
		}
		if _, ok := ParseCodingRoute([]string{"~thing", ""}); ok {
			t.Errorf("expected ~thing empty malformed")
		}
		if !slices.Equal(FormatCodingRoute(want), []string{"~thing", "t1"}) {
			t.Fatalf("format thing: %v", FormatCodingRoute(want))
		}
	})

	t.Run("parses subagent area: transcript or focused view with piece; formats back", func(t *testing.T) {
		got, ok := ParseCodingRoute([]string{"~c", "7"})
		if !ok || got.Value != (CodingRoute{Kind: RouteConversation, Conversation: "7"}) || len(got.Inner) != 0 {
			t.Fatalf("subagent transcript: got (%+v, %v)", got, ok)
		}
		got, ok = ParseCodingRoute([]string{"~c", "7", "~side", "pi.files.pane", "m1", "src"})
		wantSide := CodingRoute{Kind: RouteSide, Part: "pi.files.pane", Conversation: "7"}
		if !ok || got.Value != wantSide || !slices.Equal(got.Inner, []string{"m1", "src"}) {
			t.Fatalf("subagent side: got (%+v, %v)", got, ok)
		}
		got, ok = ParseCodingRoute([]string{"~c", "7", "~thing", "t1", "notes"})
		wantThing := CodingRoute{Kind: RouteThing, Thing: "t1", Conversation: "7"}
		if !ok || got.Value != wantThing || !slices.Equal(got.Inner, []string{"notes"}) {
			t.Fatalf("subagent thing: got (%+v, %v)", got, ok)
		}

		malformed := [][]string{
			{"~c"},
			{"~c", "07"},
			{"~c", "x"},
			{"~c", "123456789012345678901"}, // 21 digits > max 20
			{"~c", "7", "more"},
			{"~c", "7", "~side"},
			{"~c", "7", "~settings"},
			{"~c", "7", "~c", "8"},
		}
		for _, segs := range malformed {
			if _, ok := ParseCodingRoute(segs); ok {
				t.Errorf("expected malformed for %v", segs)
			}
		}

		if !slices.Equal(FormatCodingRoute(CodingRoute{Kind: RouteConversation, Conversation: "7"}), []string{"~c", "7"}) {
			t.Errorf("format conversation mismatch")
		}
		if !slices.Equal(FormatCodingRoute(wantSide), []string{"~c", "7", "~side", "pi.files.pane"}) {
			t.Errorf("format subagent side mismatch")
		}
		if !slices.Equal(FormatCodingRoute(wantThing), []string{"~c", "7", "~thing", "t1"}) {
			t.Errorf("format subagent thing mismatch")
		}
	})
}
