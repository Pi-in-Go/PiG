package export

import (
	"encoding/json"
	"math"
	"os/exec"
	"testing"
)

type exportStatsResult struct {
	Tokens struct {
		Input      float64 `json:"input"`
		Output     float64 `json:"output"`
		CacheRead  float64 `json:"cacheRead"`
		CacheWrite float64 `json:"cacheWrite"`
	} `json:"tokens"`
	Cost struct {
		Input      float64 `json:"input"`
		Output     float64 `json:"output"`
		CacheRead  float64 `json:"cacheRead"`
		CacheWrite float64 `json:"cacheWrite"`
		Total      float64 `json:"total"`
	} `json:"cost"`
}

func runComputeExportStats(t *testing.T, entries string) (exportStatsResult, []byte) {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "node", "testdata/compute_stats_cost.cjs", "assets/src/template.js", entries).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var stats exportStatsResult
	if err := json.Unmarshal(out, &stats); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return stats, out
}

// packages/coding-agent/test/export-html-cost.test.ts (Pi #9980, #10286): the exported header uses the recorded cost.total, which can
// differ from the catalog-estimated components, and falls back to the component sum for sessions written before cost.total was
// recorded.
func TestExportHTMLCostUsesRecordedTotals(t *testing.T) {
	entries := `[
		{"type":"message","message":{"role":"assistant","content":[],"usage":{"cost":{"input":0.1,"output":0.2,"cacheRead":0,"cacheWrite":0,"total":0.9}}}},
		{"type":"message","message":{"role":"assistant","content":[],"usage":{"cost":{"input":0.4,"output":0.1,"cacheRead":0,"cacheWrite":0}}}}
	]`
	stats, out := runComputeExportStats(t, entries)
	for name, got := range map[string][2]float64{"input": {stats.Cost.Input, 0.5}, "output": {stats.Cost.Output, 0.3}, "total": {stats.Cost.Total, 1.4}} {
		if math.Abs(got[0]-got[1]) > 1e-9 {
			t.Errorf("cost.%s = %v, want %v (%s)", name, got[0], got[1], out)
		}
	}
}

// packages/coding-agent/test/export-html-cost.test.ts (Pi #12762, #12763): the exported header counts every usage /session counts:
// assistant replies, tool results, usage entries (cache warming), compactions and branch summaries.
func TestExportHTMLCountsAllSessionUsage(t *testing.T) {
	entries := `[
		{"type":"message","message":{"role":"assistant","content":[],"usage":{"input":1000,"output":100,"cacheRead":0,"cacheWrite":0,"cost":{"input":0.05,"output":0.05,"cacheRead":0,"cacheWrite":0,"total":0.1}}}},
		{"type":"message","message":{"role":"toolResult","content":[],"usage":{"input":300,"output":30,"cacheRead":0,"cacheWrite":0,"cost":{"input":0.005,"output":0.005,"cacheRead":0,"cacheWrite":0,"total":0.01}}}},
		{"type":"usage","usage":{"input":2000,"output":10,"cacheRead":0,"cacheWrite":0,"cost":{"input":0.01,"output":0.01,"cacheRead":0,"cacheWrite":0,"total":0.02}}},
		{"type":"compaction","usage":{"input":4000,"output":400,"cacheRead":0,"cacheWrite":0,"cost":{"input":0.025,"output":0.025,"cacheRead":0,"cacheWrite":0,"total":0.05}}},
		{"type":"branch_summary","usage":{"input":500,"output":50,"cacheRead":0,"cacheWrite":0,"cost":{"input":0.002,"output":0.002,"cacheRead":0,"cacheWrite":0,"total":0.004}}},
		{"type":"compaction"},
		{"type":"message","message":{"role":"toolResult","content":[]}}
	]`
	stats, out := runComputeExportStats(t, entries)
	if stats.Tokens.Input != 7800 {
		t.Errorf("tokens.input = %v, want 7800 (%s)", stats.Tokens.Input, out)
	}
	if stats.Tokens.Output != 590 {
		t.Errorf("tokens.output = %v, want 590 (%s)", stats.Tokens.Output, out)
	}
	if math.Abs(stats.Cost.Total-0.184) > 1e-9 {
		t.Errorf("cost.total = %v, want 0.184 (%s)", stats.Cost.Total, out)
	}
}
