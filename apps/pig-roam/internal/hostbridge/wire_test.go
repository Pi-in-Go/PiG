package hostbridge

import (
	"strings"
	"testing"
)

func TestPluginID(t *testing.T) {
	if PluginName != "pi.host-bridge" {
		t.Fatalf("PluginName = %q, want %q", PluginName, "pi.host-bridge")
	}
	if got := PluginID("bridge"); got != "pi.host-bridge.bridge" {
		t.Fatalf("PluginID(bridge) = %q, want pi.host-bridge.bridge", got)
	}
}

func TestInThisVersion(t *testing.T) {
	if !InThisVersion(map[string]any{"version": Version}) {
		t.Fatalf("expected version %d to match", Version)
	}
	if !InThisVersion(map[string]any{"version": Version, "anything": []any{}}) {
		t.Fatalf("expected object with extra fields to match version")
	}
	refused := []any{
		map[string]any{"version": Version + 1},
		map[string]any{"version": "1"},
		map[string]any{"version": 1.5},
		map[string]any{},
		nil,
		Version,
		"1",
	}
	for i, val := range refused {
		if InThisVersion(val) {
			t.Errorf("case %d (%#v): InThisVersion = true, want false", i, val)
		}
	}
}

func TestCodePointsEndAndCut(t *testing.T) {
	// Upstream: apps/p4/plugins/host-bridge/test/wire.test.ts
	whole := strings.Repeat("x", 255) + "\U0001F642"
	if got := CutCodePoints(whole, TitleMax); got != whole {
		t.Fatalf("whole cut mismatch: len=%d, want %d", len(got), len(whole))
	}
	if got := CutCodePoints(whole+"tail", TitleMax); got != whole {
		t.Fatalf("whole+tail cut mismatch: got %q, want %q", got, whole)
	}
	if got := CutCodePoints(strings.Repeat("\U0001F642", 300), TitleMax); got != strings.Repeat("\U0001F642", 256) {
		t.Fatalf("supplementary cut mismatch: count=%d", CountCodePoints(got))
	}
	// A lone surrogate counts as one code point, as JSON Schema counts it.
	if got := CutCodePoints(strings.Repeat(wtf8HighSurrogate, 300), TitleMax); got != strings.Repeat(wtf8HighSurrogate, 256) {
		t.Fatalf("lone surrogate cut mismatch: count=%d", CountCodePoints(got))
	}
	if got := CutCodePoints("short", TitleMax); got != "short" {
		t.Fatalf("short cut mismatch: got %q", got)
	}
	cut := CutCodePoints(strings.Repeat("x", 255)+"\U0001F642\U0001F642", TitleMax)
	r := ReadPageMessage(map[string]any{"kind": "route", "version": Version, "key": "/", "title": cut, "entry": "push"})
	if r.Kind != ReadingTake {
		t.Fatalf("ReadPageMessage(cut title) = %s (%s), want take", r.Kind, r.Why)
	}
}

func TestCodePointsEndUTF16(t *testing.T) {
	// 255 'x' + 1 surrogate pair (2 units) = 257 UTF-16 units, 256 code points.
	units := make([]uint16, 0, 260)
	for i := 0; i < 255; i++ {
		units = append(units, 'x')
	}
	units = append(units, 0xD83D, 0xDE42, 0xD83D, 0xDE42)
	if end := CodePointsEndUTF16(units, TitleMax); end != 257 {
		t.Fatalf("CodePointsEndUTF16(surrogate pair) = %d, want 257", end)
	}

	// Lone surrogates each count as 1 code point.
	lone := make([]uint16, 300)
	for i := range lone {
		lone[i] = 0xD800
	}
	if end := CodePointsEndUTF16(lone, TitleMax); end != 256 {
		t.Fatalf("CodePointsEndUTF16(lone surrogates) = %d, want 256", end)
	}
}
