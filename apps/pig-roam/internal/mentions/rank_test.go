package mentions

import (
	"fmt"
	"testing"

	"github.com/Pi-in-Go/PiG/chord/delta"
)

func TestRankLabel(t *testing.T) {
	// Orders exact, prefix, word start, substring, in order, none (rank.test.ts:11).
	if got := RankLabel("release", "Release"); got != 100 {
		t.Fatalf("exact = %d, want 100", got)
	}
	if got := RankLabel("rel", "Release checklist"); got != 80 {
		t.Fatalf("prefix = %d, want 80", got)
	}
	if got := RankLabel("check", "Release checklist"); got != 60 {
		t.Fatalf("word start = %d, want 60", got)
	}
	if got := RankLabel("lease", "Release checklist"); got != 50 {
		t.Fatalf("substring = %d, want 50", got)
	}
	fuzzy := RankLabel("rck", "Release checklist")
	if fuzzy < 1 || fuzzy > 20 {
		t.Fatalf("in order = %d, want 1..20", fuzzy)
	}
	if got := RankLabel("xyz", "Release checklist"); got != 0 {
		t.Fatalf("none = %d, want 0", got)
	}

	// Closer characters score higher (rank.test.ts:21).
	if !(RankLabel("dpl", "deploy") > RankLabel("dpl", "d is p and then l")) {
		t.Fatalf("expected closer characters to score higher")
	}

	// Folds case and accents, empty query keeps every label (rank.test.ts:25).
	if got := RankLabel("ARGER", "Ärger"); got != 100 {
		t.Fatalf("folded exact = %d, want 100", got)
	}
	if got := RankLabel("  ", "anything"); got != 1 {
		t.Fatalf("empty query = %d, want 1", got)
	}

	// Punctuation alone matches only where label has it (rank.test.ts:31).
	if got := RankLabel("...", "Release checklist"); got != 0 {
		t.Fatalf("punctuation word match = %d, want 0", got)
	}
	if got := RankLabel("...", "Wait..."); got != 50 {
		t.Fatalf("punctuation substring = %d, want 50", got)
	}

	// Non-BMP characters scored in UTF-16 code units (rank.test.ts:37).
	if got := RankLabel("😀", "a😀b"); got != 50 {
		t.Fatalf("emoji substring = %d, want 50", got)
	}
	if got := RankLabel("😀b", "a😀xb"); got != 15 {
		t.Fatalf("emoji+b in a😀xb = %d, want 15", got)
	}
	if got := RankLabel("ab", "a😀b"); got != 10 {
		t.Fatalf("ab in a😀b = %d, want 10", got)
	}
}

func TestRankPathQuery(t *testing.T) {
	// Path-shaped query matches only labels that are paths (rank.test.ts:45).
	if got := RankLabel("./pi", "pi"); got != 0 {
		t.Fatalf("./pi vs pi = %d, want 0", got)
	}
	if got := RankLabel("src/ap", "src/app.ts"); got <= 0 {
		t.Fatalf("src/ap vs src/app.ts = %d, want > 0", got)
	}
}

func TestGroupOrderAndTopItems(t *testing.T) {
	items := []SourceItem{
		{Key: "b", Label: "b", Score: 50},
		{Key: "a", Label: "a", Score: 50},
		{Key: "c", Label: "c", Score: 80},
	}
	SortByRank(items)
	if items[0].Label != "c" || items[1].Label != "a" || items[2].Label != "b" {
		t.Fatalf("unexpected sort order: %+v", items)
	}

	many := make([]SourceItem, 30)
	for i := range many {
		many[i] = SourceItem{Key: fmt.Sprintf("n%02d", i), Label: fmt.Sprintf("n%02d", i), Score: float64(i)}
	}
	top := TopItems(many)
	if len(top) != 20 {
		t.Fatalf("TopItems len = %d, want 20", len(top))
	}
	if top[0].Label != "n29" {
		t.Fatalf("TopItems[0] = %q, want n29", top[0].Label)
	}
}

func TestDeduplicateAndResolveCandidates(t *testing.T) {
	candidates := []SourceItem{
		{Key: "k1", Label: "alpha", Subject: delta.JsonObjectOf("id", "1")},
		{Key: "k1", Label: "alpha", Subject: delta.JsonObjectOf("id", "1"), Score: 90},
		{Key: "k2", Label: "alpine", Subject: delta.JsonObjectOf("id", "2")},
		{Key: "k3", Label: "beta", Subject: delta.JsonObjectOf("id", "3")},
	}
	deduped := DeduplicateItems(candidates)
	if len(deduped) != 3 {
		t.Fatalf("DeduplicateItems len = %d, want 3", len(deduped))
	}
	resolved := ResolveAndRankCandidates("alp", candidates, 10)
	if len(resolved) != 2 {
		t.Fatalf("ResolveAndRankCandidates len = %d, want 2", len(resolved))
	}
	if resolved[0].Key != "k1" || resolved[0].Score != 90 {
		t.Fatalf("expected highest score kept for k1, got %+v", resolved[0])
	}
}
