package hostbridge

import (
	"strings"
	"testing"
)

func macValuesMap() map[string]any {
	return map[string]any{
		"insets":       map[string]any{"top": 32, "right": 0, "bottom": 0, "left": 0},
		"titlebarArea": map[string]any{"x": 77, "y": 0, "width": 1023, "height": 32},
		"regions": []any{
			map[string]any{"id": "window-controls", "x": 9, "y": 9, "width": 60, "height": 14},
		},
	}
}

func TestValuesSchemaValidation(t *testing.T) {
	// Upstream: apps/p4/plugins/host-bridge/test/schemas.test.ts
	if why := CheckValues(macValuesMap()); why != "" {
		t.Fatalf("CheckValues(valid) = %q, want empty", why)
	}
	withBase := macValuesMap()
	withBase["linkBase"] = "https://radius.example/pi/acme/p1"
	if why := CheckValues(withBase); why != "" {
		t.Fatalf("CheckValues(with linkBase) = %q, want empty", why)
	}

	seventeen := make([]any, 17)
	for i := range seventeen {
		seventeen[i] = map[string]any{"id": "window-controls", "x": 9, "y": 9, "width": 60, "height": 14}
	}

	refused := []struct {
		name string
		val  any
	}{
		{"version on values", func() any { m := macValuesMap(); m["version"] = Version; return m }()},
		{"negative inset", func() any {
			m := macValuesMap()
			m["insets"] = map[string]any{"top": -1, "right": 0, "bottom": 0, "left": 0}
			return m
		}()},
		{"huge inset", func() any {
			m := macValuesMap()
			m["insets"] = map[string]any{"top": 1e9, "right": 0, "bottom": 0, "left": 0}
			return m
		}()},
		{"string width", func() any {
			m := macValuesMap()
			m["titlebarArea"] = map[string]any{"x": 77, "y": 0, "width": "wide", "height": 32}
			return m
		}()},
		{"extra field", func() any { m := macValuesMap(); m["extra"] = true; return m }()},
		{"missing insets", func() any { m := macValuesMap(); delete(m, "insets"); return m }()},
		{"empty region id", func() any {
			m := macValuesMap()
			m["regions"] = []any{map[string]any{"id": "", "x": 9, "y": 9, "width": 60, "height": 14}}
			return m
		}()},
		{"17 regions", func() any { m := macValuesMap(); m["regions"] = seventeen; return m }()},
		{"empty linkBase", func() any { m := macValuesMap(); m["linkBase"] = ""; return m }()},
		{"overlong linkBase", func() any { m := macValuesMap(); m["linkBase"] = strings.Repeat("x", 2049); return m }()},
		{"null linkBase", func() any { m := macValuesMap(); m["linkBase"] = nil; return m }()},
		{"null values", nil},
	}

	for _, tc := range refused {
		if why := CheckValues(tc.val); why == "" {
			t.Errorf("%s: CheckValues accepted invalid value", tc.name)
		}
	}
}

func TestVersionForeignAndReportWhy(t *testing.T) {
	r := ReadPageMessage(map[string]any{"kind": "hello", "version": 3})
	if r.Kind != ReadingForeign || r.Version != 3 {
		t.Fatalf("got %+v, want foreign v3", r)
	}
	r2 := ReadPageMessage(map[string]any{"kind": "hello", "version": 1.5})
	if r2.Kind != ReadingIgnore {
		t.Fatalf("got %+v, want ignore", r2)
	}
	hr := ReadHostMessage(map[string]any{"kind": "values", "version": Version, "sequence": -1, "values": macValuesMap()})
	if hr.Kind != ReadingReport || !strings.Contains(hr.Why, "sequence") {
		t.Fatalf("got %+v, want report mentioning sequence", hr)
	}
}

func TestRepeatedRegionIDs(t *testing.T) {
	twice := macValuesMap()
	twice["regions"] = []any{
		map[string]any{"id": "window-controls", "x": 9, "y": 9, "width": 60, "height": 14},
		map[string]any{"id": "window-controls", "x": 100, "y": 9, "width": 60, "height": 14},
	}
	distinct := macValuesMap()
	distinct["regions"] = []any{
		map[string]any{"id": "window-controls", "x": 9, "y": 9, "width": 60, "height": 14},
		map[string]any{"id": "pi-switcher", "x": 100, "y": 9, "width": 60, "height": 14},
	}

	msgs := []map[string]any{
		{"kind": "hello", "version": Version, "sequence": 1, "capabilities": []any{}},
		{"kind": "values", "version": Version, "sequence": 2},
	}
	for _, base := range msgs {
		bad := map[string]any{}
		for k, v := range base {
			bad[k] = v
		}
		bad["values"] = twice
		r := ReadHostMessage(bad)
		if r.Kind != ReadingReport || !strings.Contains(r.Why, "window-controls") {
			t.Errorf("%s repeated: got %+v, want report mentioning window-controls", base["kind"], r)
		}

		good := map[string]any{}
		for k, v := range base {
			good[k] = v
		}
		good["values"] = distinct
		r2 := ReadHostMessage(good)
		if r2.Kind != ReadingTake {
			t.Errorf("%s distinct: got %+v, want take", base["kind"], r2)
		}
	}
}

func TestRouteKeyCodePoints(t *testing.T) {
	key := "/" + strings.Repeat("x", 2_046) + "\U0001F642"
	if got := CountCodePoints(key); got != 2_048 {
		t.Fatalf("CountCodePoints = %d, want 2048", got)
	}
	r := ReadHostMessage(map[string]any{"kind": "navigate", "version": Version, "key": key, "entry": "replace"})
	if r.Kind != ReadingTake {
		t.Fatalf("ReadHostMessage(2048 cp key) = %+v, want take", r)
	}
	if !IsRouteKey(key) {
		t.Fatalf("IsRouteKey(2048 cp) = false, want true")
	}
	if IsRouteKey(key + "x") {
		t.Fatalf("IsRouteKey(2049 cp) = true, want false")
	}
	if !IsRouteKey("/" + strings.Repeat("\U0001F642", 2_047)) {
		t.Fatalf("IsRouteKey(2048 supplementary) = false, want true")
	}
	if IsRouteKey("/" + strings.Repeat("\U0001F642", 2_048)) {
		t.Fatalf("IsRouteKey(2049 supplementary) = true, want false")
	}
}

func TestSequenceStartsAtOneAndTitlebarAreaInsetRight(t *testing.T) {
	if r := ReadHostMessage(map[string]any{"kind": "values", "version": Version, "sequence": 0, "values": macValuesMap()}); r.Kind != ReadingReport {
		t.Fatalf("values seq=0: got %+v, want report", r)
	}
	if r := ReadPageMessage(map[string]any{"kind": "ready", "version": Version, "sequence": 0}); r.Kind != ReadingReport {
		t.Fatalf("ready seq=0: got %+v, want report", r)
	}
	withInset := macValuesMap()
	withInset["titlebarAreaInsetRight"] = 140
	if why := CheckValues(withInset); why != "" {
		t.Fatalf("CheckValues(titlebarAreaInsetRight=140) = %q, want empty", why)
	}
	badInset := macValuesMap()
	badInset["titlebarAreaInsetRight"] = -5
	if why := CheckValues(badInset); why == "" {
		t.Fatalf("CheckValues(titlebarAreaInsetRight=-5) accepted invalid value")
	}
}

func TestFileDragSchemas(t *testing.T) {
	if !IsValidFileName("notes.md") || !IsValidFileName("a b.txt") {
		t.Fatal("expected valid filenames to pass")
	}
	for _, bad := range []string{"", ".", "..", "a/b", "../evil", "a\x00b", strings.Repeat("x", 256)} {
		if IsValidFileName(bad) {
			t.Errorf("IsValidFileName(%q) = true, want false", bad)
		}
	}
	dragMsg := ReadPageMessage(map[string]any{
		"kind":    "drag",
		"version": Version,
		"files":   []any{map[string]any{"file": "1.1", "name": "report.pdf"}},
	})
	if dragMsg.Kind != ReadingTake || len(dragMsg.Message.Files) != 1 || dragMsg.Message.Files[0].Name != "report.pdf" {
		t.Fatalf("unexpected drag parse result: %+v", dragMsg)
	}
	dlHost := ReadHostMessage(map[string]any{"kind": "download", "version": Version, "ask": 3, "file": "1.1"})
	if dlHost.Kind != ReadingTake || dlHost.Message.Ask != 3 || dlHost.Message.File != "1.1" {
		t.Fatalf("unexpected host download parse result: %+v", dlHost)
	}
	if r := ReadHostMessage(map[string]any{"kind": "download", "version": Version, "ask": 0, "file": "1.1"}); r.Kind != ReadingReport {
		t.Fatalf("host download ask=0: got %+v, want report", r)
	}
}
