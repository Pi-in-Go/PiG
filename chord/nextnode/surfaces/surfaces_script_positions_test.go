package surfaces

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins"
	"github.com/Pi-in-Go/PiG/chord/nextnode/plugins/model"
)

func inlineMapComment(t *testing.T, sources, names []string, mappings string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"version":  3,
		"sources":  sources,
		"names":    names,
		"mappings": mappings,
	})
	if err != nil {
		t.Fatal(err)
	}
	return "\n//# sourceMappingURL=data:application/json;base64," + base64.StdEncoding.EncodeToString(raw)
}

func TestPublishedScriptsPagePositionMapsScriptAndCombinedAndNames(t *testing.T) {
	// Line 0 of built output: "function a(){return b()}\n"
	// Mapping: col 0 -> source 0 (sub\web.tsx), line 4, col 2, name 0 ("originalFn")
	//          col 9 ('a') -> source 0, line 4, col 11, name 0 ("originalFn")
	//          col 20 ('b') -> source 0, line 5, col 4, name 1 ("helper")
	// VLQ:
	//   col 0, src 0, line 4 (8->I), col 2 (4->E), name 0 (0->A) => "AAIEA"
	//   col +9 (18->S), src 0, line 0 (A), col +9 (18->S), name +0 (A) => "SASA"
	//   col +11 (22->W), src 0, line +1 (2->C), col -7 (15->P), name +1 (2->C) => "WACPC"
	// Wait: let's encode cleanly with simple segments:
	//   seg1: genCol=0, src=0, origLine=4, origCol=2, name=0 => A,A,I,E,A = "AAIEA"
	//   seg2: genCol=9 (+9 => 18 = S), src=0 (A), origLine=4 (0 => A), origCol=11 (+9 => 18 = S), name=0 (0 => A) => "SAASA"
	//   seg3: genCol=20 (+11 => 22 = W), src=0 (A), origLine=5 (+1 => 2 = C), origCol=4 (-7 => 15 = P), name=1 (+1 => 2 = C) => "WACPC"
	alphaSource := "function a(){return b()}\n" + inlineMapComment(t, []string{`sub\web.tsx`}, []string{"originalFn", "helper"}, "AAIEA,SAASA,WACPC")
	// Beta plugin on line 0: "const x=1;\n" -> source 0 ("beta.ts"), line 0, col 0, name 0 ("betaVal") => "AAAAA"
	betaSource := "const x=1;\n" + inlineMapComment(t, []string{"beta.ts"}, []string{"betaVal"}, "AAAAA")

	pub := NewPublishedScripts(WebPrefix, "base1")
	pub.Publish([]plugins.PluginScript{
		{Plugin: model.Plugin{Name: "alpha"}, Built: model.BuiltFacet{Kind: model.BuiltFacetScript, Digest: "d1", Source: alphaSource}},
		{Plugin: model.Plugin{Name: "beta"}, Built: model.BuiltFacet{Kind: model.BuiltFacetScript, Digest: "d2", Source: betaSource}},
	})
	set := pub.Set()
	alphaURL := set.Plugins[0].URL
	betaURL := set.Plugins[1].URL

	// Find where "return b()" starts on line 1 of alpha's registered script.
	alphaBytes := string(pub.File(alphaURL).Bytes)
	bCol := strings.Index(alphaBytes, "b()") + 1 // 1-based column

	// Without fn: resolves identifier at position ("helper").
	pos, ok := pub.PagePosition("https://example.test"+alphaURL+"?v=1", 1, bCol, "")
	if !ok {
		t.Fatal("PagePosition on alpha script returned false")
	}
	if pos.Plugin != "alpha" || pos.Source != "sub/web.tsx" || pos.Line != 6 || pos.Column != 5 || pos.Name != "helper" {
		t.Fatalf("alpha pos = %+v, want {alpha sub/web.tsx 6 5 helper}", pos)
	}

	// With minified fn "a": finds whole-word "a" before b() and maps it to "originalFn".
	posFn, ok := pub.PagePosition(alphaURL, 1, bCol, "a")
	if !ok || posFn.Name != "originalFn" {
		t.Fatalf("alpha pos with fn='a' = %+v (%v), want Name=originalFn", posFn, ok)
	}

	// Combined file: beta starts after alpha's lines.
	combinedText := string(pub.File(set.Combined).Bytes)
	betaLineIdx := -1
	for i, line := range strings.Split(combinedText, "\n") {
		if strings.Contains(line, "const x=1;") {
			betaLineIdx = i + 1 // 1-based
			break
		}
	}
	if betaLineIdx < 1 {
		t.Fatalf("beta line not found in combined:\n%s", combinedText)
	}
	betaCol := strings.Index(strings.Split(combinedText, "\n")[betaLineIdx-1], "const x=1;") + 1
	posCombined, ok := pub.PagePosition(set.Combined, betaLineIdx, betaCol, "")
	if !ok {
		t.Fatal("PagePosition on combined file for beta returned false")
	}
	if posCombined.Plugin != "beta" || posCombined.Source != "beta.ts" || posCombined.Line != 1 || posCombined.Column != 1 || posCombined.Name != "betaVal" {
		t.Fatalf("combined beta pos = %+v, want {beta beta.ts 1 1 betaVal}", posCombined)
	}

	// Unknown file and out-of-range line return false.
	if _, ok := pub.PagePosition("/_chord/web/plugin/missing.js", 1, 1, ""); ok {
		t.Error("expected false for unknown file")
	}
	if _, ok := pub.PagePosition(set.Combined, 9999, 1, ""); ok {
		t.Error("expected false for line past end")
	}
	_ = betaURL
}
