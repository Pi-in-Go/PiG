package daemon

import (
	"slices"
	"strings"
	"testing"
)

func TestParseSearchPatternSyntaxAndEscapes(t *testing.T) {
	type expected struct {
		plain               bool
		needle              string
		kind                atomKind
		negative, normalize bool
	}
	tests := []struct {
		query string
		want  []expected
	}{
		{
			query: "",
			want:  nil,
		},
		{
			query: "   ",
			want:  nil,
		},
		{
			query: "^ $ ! ' ^$",
			want:  nil,
		},
		{
			query: "Foo bar",
			want: []expected{
				{plain: true, needle: "foo", kind: atomFuzzy, negative: false, normalize: true},
				{plain: true, needle: "bar", kind: atomFuzzy, negative: false, normalize: true},
			},
		},
		{
			query: `'sub ^pre post$ ^exact$`,
			want: []expected{
				{plain: false, needle: "sub", kind: atomSubstring, negative: false, normalize: true},
				{plain: false, needle: "pre", kind: atomPrefix, negative: false, normalize: true},
				{plain: false, needle: "post", kind: atomPostfix, negative: false, normalize: true},
				{plain: false, needle: "exact", kind: atomExact, negative: false, normalize: true},
			},
		},
		{
			query: `!neg !^npre !npost$ !^nexact$`,
			want: []expected{
				{plain: false, needle: "neg", kind: atomSubstring, negative: true, normalize: true},
				{plain: false, needle: "npre", kind: atomPrefix, negative: true, normalize: true},
				{plain: false, needle: "npost", kind: atomPostfix, negative: true, normalize: true},
				{plain: false, needle: "nexact", kind: atomExact, negative: true, normalize: true},
			},
		},
		{
			query: `foo\ bar \!foo \'foo \^foo foo\$ ^foo\$ \^foo\$ \!^foo\$ !\^foo\$`,
			want: []expected{
				{plain: true, needle: "foo bar", kind: atomFuzzy, negative: false, normalize: true},
				{plain: true, needle: "!foo", kind: atomFuzzy, negative: false, normalize: true},
				{plain: true, needle: "'foo", kind: atomFuzzy, negative: false, normalize: true},
				{plain: true, needle: "^foo", kind: atomFuzzy, negative: false, normalize: true},
				{plain: true, needle: "foo$", kind: atomFuzzy, negative: false, normalize: true},
				{plain: false, needle: "foo$", kind: atomPrefix, negative: false, normalize: true},
				{plain: true, needle: "^foo$", kind: atomFuzzy, negative: false, normalize: true},
				{plain: true, needle: "!^foo$", kind: atomFuzzy, negative: false, normalize: true},
				{plain: false, needle: "^foo$", kind: atomSubstring, negative: true, normalize: true},
			},
		},
		{
			query: "Äxx Ⲽxx 你xx",
			want: []expected{
				{plain: true, needle: "äxx", kind: atomFuzzy, negative: false, normalize: false},
				{plain: true, needle: "ⲽxx", kind: atomFuzzy, negative: false, normalize: true},
				{plain: true, needle: "你xx", kind: atomFuzzy, negative: false, normalize: true},
			},
		},
	}

	for _, tc := range tests {
		p := parseSearchPattern(tc.query)
		if len(p.atoms) != len(tc.want) {
			t.Fatalf("parseSearchPattern(%q): got %d atoms, want %d", tc.query, len(p.atoms), len(tc.want))
		}
		for i, want := range tc.want {
			got := p.atoms[i]
			if got.plain != want.plain || got.needle != want.needle || got.kind != want.kind || got.negative != want.negative || got.normalize != want.normalize {
				t.Errorf("parseSearchPattern(%q) atom[%d] = %+v, want %+v", tc.query, i, got, want)
			}
		}
	}
}

func TestSearchPatternScoresMatchNucleoPathConfig(t *testing.T) {
	// Calibration cases directly from nucleo-matcher 0.3.1 docs with Config::DEFAULT.match_paths().
	p := parseSearchPattern("foo bar")
	for _, tc := range []struct {
		text  string
		score uint32
	}{
		{"foo/bar", 168},
		{"bar/foo", 168},
		{"foobar", 140},
	} {
		got, ok := p.score(tc.text)
		if !ok || got != tc.score {
			t.Errorf("score(%q, %q) = (%d, %v), want (%d, true)", "foo bar", tc.text, got, ok, tc.score)
		}
	}

	// Prefix + multi-atom rejection.
	prefixPat := parseSearchPattern("^foo bar")
	if _, ok := prefixPat.score("bar/foo"); ok {
		t.Errorf("^foo bar should reject bar/foo")
	}
	if s, ok := prefixPat.score("foo/bar"); !ok || s != 168 {
		t.Errorf("^foo bar on foo/bar = (%d, %v), want (168, true)", s, ok)
	}
	if s, ok := prefixPat.score("foobar"); !ok || s != 140 {
		t.Errorf("^foo bar on foobar = (%d, %v), want (140, true)", s, ok)
	}

	// Word boundary / camelCase / path delimiter ranking calibration from search.rs.
	vm := parseSearchPattern("vm")
	if got := vm.indices("ChatViewModel.kt"); !slices.Equal(got, []int{4, 8}) {
		t.Errorf("indices(vm, ChatViewModel.kt) = %v, want [4 8]", got)
	}
	devpi := parseSearchPattern("devpi")
	pathScore, ok1 := devpi.score("Development/pi")
	scatteredScore, ok2 := devpi.score("DataModelVersion.plist")
	if !ok1 || !ok2 || pathScore <= scatteredScore {
		t.Errorf("expected Development/pi (%d,%v) > DataModelVersion.plist (%d,%v)", pathScore, ok1, scatteredScore, ok2)
	}
}

func TestSearchPatternAtomModesAndNegation(t *testing.T) {
	// Substring requires contiguous characters.
	sub := parseSearchPattern("'abc")
	if _, ok := sub.score("a_b_c"); ok {
		t.Errorf("'abc should reject a_b_c")
	}
	if got := sub.indices("x/ABC/y"); !slices.Equal(got, []int{2, 3, 4}) {
		t.Errorf("indices('abc, x/ABC/y) = %v, want [2 3 4]", got)
	}

	// Exact and prefix/postfix trim non-matching outer whitespace.
	exact := parseSearchPattern("^foo$")
	if _, ok := exact.score("foobar"); ok {
		t.Errorf("^foo$ should reject foobar")
	}
	if got := exact.indices("  Foo "); !slices.Equal(got, []int{2, 3, 4}) {
		t.Errorf("indices(^foo$, '  Foo ') = %v, want [2 3 4]", got)
	}

	post := parseSearchPattern(".ts$")
	if _, ok := post.score("index.tsx"); ok {
		t.Errorf(".ts$ should reject index.tsx")
	}
	if got := post.indices("src/index.ts"); !slices.Equal(got, []int{9, 10, 11}) {
		t.Errorf("indices(.ts$, src/index.ts) = %v, want [9 10 11]", got)
	}

	// Negated atom rejects matching candidates and emits no indices on passing candidates.
	neg := parseSearchPattern("foo !bar")
	if _, ok := neg.score("foo/bar"); ok {
		t.Errorf("foo !bar should reject foo/bar")
	}
	// The daemon computes highlights against Unicode scalar values after ranking. A final substring can rank a path but supply no positions; earlier atoms retain theirs.
	partial := parseSearchPattern("foo 'go")
	if score, ok := partial.score("foo.go"); !ok || score != 140 || !slices.Equal(partial.indices("foo.go"), []int{0, 1, 2}) {
		t.Errorf("foo 'go on foo.go: score %d (%v), marks %v", score, ok, partial.indices("foo.go"))
	}
	if got := neg.indices("foo/b_a_r"); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("indices(foo !bar, foo/b_a_r) = %v, want [0 1 2]", got)
	}

	// Empty pattern matches everything with score 0 and no indices.
	empty := parseSearchPattern("   ")
	if s, ok := empty.score("anything"); !ok || s != 0 {
		t.Errorf("empty pattern score = (%d, %v), want (0, true)", s, ok)
	}
	if got := empty.indices("anything"); got != nil {
		t.Errorf("empty pattern indices = %v, want nil", got)
	}
}

func TestSearchPatternUnicodeSmartNormalizationAndRuneOffsets(t *testing.T) {
	// nucleo-matcher 0.3.1 preserves the Unicode needle variant after reducing the first grapheme to 'a'.
	decomposed := parseSearchPattern("a\u0308M")
	if _, ok := decomposed.score("a33\u0308mM"); ok {
		t.Error("Unicode needle unexpectedly matched an ASCII-only sequence of grapheme heads")
	}
	if score, ok := decomposed.score("čaM"); !ok || score != 37 || !slices.Equal(decomposed.indices("čaM"), []int{1, 2}) {
		t.Errorf("Unicode candidate: %d, %v", score, ok)
	}
	// Smart normalization: ASCII needle matches accented Latin runes.
	dev := parseSearchPattern("dpx")
	if got := dev.indices("Développement/pi/x.md"); !slices.Equal(got, []int{0, 14, 17}) {
		t.Errorf("indices(dpx, Développement/pi/x.md) = %v, want [0 14 17]", got)
	}
	devWord := parseSearchPattern("dev")
	if got := devWord.indices("Développement"); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("indices(dev, Développement) = %v, want [0 1 2]", got)
	}

	// Smart normalization disabled when needle itself has an accented rune: 'ä' matches 'Ä' and 'ä', not 'a'.
	umlaut := parseSearchPattern("Ä")
	if _, ok := umlaut.score("a"); ok {
		t.Errorf("Ä should not match ASCII a under Normalization::Smart")
	}
	if got := umlaut.indices("x/ä/y"); !slices.Equal(got, []int{2}) {
		t.Errorf("indices(Ä, x/ä/y) = %v, want [2]", got)
	}
	if got := umlaut.indices("x/Ä/y"); !slices.Equal(got, []int{2}) {
		t.Errorf("indices(Ä, x/Ä/y) = %v, want [2]", got)
	}

	// Zero-based rune offsets across non-BMP runes (emoji takes 4 UTF-8 bytes, 1 rune).
	by := parseSearchPattern("by")
	if got := by.indices("a😀b/y.md"); !slices.Equal(got, []int{2, 4}) {
		t.Errorf("indices(by, a😀b/y.md) = %v, want [2 4]", got)
	}

	// Multi-atom indices are sorted and deduplicated rune positions.
	multi := parseSearchPattern("foo bar")
	if got := multi.indices("bar/foo"); !slices.Equal(got, []int{0, 1, 2, 4, 5, 6}) {
		t.Errorf("indices(foo bar, bar/foo) = %v, want [0 1 2 4 5 6]", got)
	}
}

func TestSearchPatternTieBreaksAndGreedyFallback(t *testing.T) {
	// Optimal DP tie-break matches nucleo-matcher's max_by_key (last equal max score) and boundary bonuses.
	nts := parseSearchPattern("nts")
	if got := nts.indices("a/notes.md"); !slices.Equal(got, []int{2, 4, 6}) {
		t.Errorf("indices(nts, a/notes.md) = %v, want [2 4 6]", got)
	}

	// Single-char early exit on bonus >= bonusBoundaryWhite (8): '-' gives 8, '/' gives 9.
	single := parseSearchPattern("b")
	if got := single.indices("a-b/b"); !slices.Equal(got, []int{2}) {
		t.Errorf("indices(b, a-b/b) = %v, want [2]", got)
	}

	// Greedy fallback when hLen*nLen exceeds maxMatrixSize (100*1024): must stay bounded and match.
	needle := strings.Repeat("a", 120)
	haystack := needle + strings.Repeat("x", 1000) + "a"
	p := parseSearchPattern(needle)
	s, ok := p.score(haystack)
	if !ok || s == 0 {
		t.Fatalf("greedy fallback score = (%d, %v), want positive match", s, ok)
	}
	idx := p.indices(haystack)
	if len(idx) != len(needle) || idx[0] != 0 || idx[len(idx)-1] != 119 {
		t.Fatalf("greedy fallback indices = %v, want [0..119]", idx)
	}
}
