package widthx

import (
	"slices"
	"testing"
)

// Ports packages/tui/test/slice-graphemes.test.ts of Pi b7bb7ca905b8 (#9549: slicing splits standalone characters without
// Intl.Segmenter; clusters must stay intact). Same inputs and expected results as upstream.

func TestSliceWithWidthSplitsBoxDrawingArrowsAndCJKByCell(t *testing.T) {
	line := "│ a → 中文 ✓ │"
	for _, c := range []struct {
		start, length int
		text          string
		width         int
	}{
		{0, 6, "│ a → ", 6},
		{6, 4, "中文", 4},
		{7, 3, "文", 2},
	} {
		if got := SliceWithWidth(line, c.start, c.length, true); got != (SliceResult{Text: c.text, Width: c.width}) {
			t.Errorf("SliceWithWidth(%q, %d, %d, true) = %+v, want {%q %d}", line, c.start, c.length, got, c.text, c.width)
		}
	}
	if start, end, ok := GraphemeCellRange(line, 7); !ok || start != 6 || end != 8 {
		t.Errorf("GraphemeCellRange(%q, 7) = %d, %d, %v, want 6, 8, true", line, start, end, ok)
	}
}

func TestSliceWithWidthKeepsClustersThatJoinStandaloneCharacters(t *testing.T) {
	// A ZWJ joins the heart to the preceding emoji; the combining accent joins its base letter.
	family := "x👨\u200d❤y"
	if got := SliceWithWidth(family, 1, 2, true).Text; got != "👨\u200d❤" {
		t.Errorf("SliceWithWidth(family, 1, 2, true).Text = %q, want %q", got, "👨\u200d❤")
	}
	accented := "→e\u0301→"
	if got := SliceWithWidth(accented, 1, 1, true); got != (SliceResult{Text: "e\u0301", Width: 1}) {
		t.Errorf("SliceWithWidth(accented, 1, 1, true) = %+v, want {e\\u0301 1}", got)
	}
	if start, end, ok := GraphemeCellRange(accented, 2); !ok || start != 2 || end != 3 {
		t.Errorf("GraphemeCellRange(accented, 2) = %d, %d, %v, want 2, 3, true", start, end, ok)
	}
}

// #6665 (Pi 70c123c53 / #12990): Greek and Cyrillic are standalone, except the Cyrillic combining marks U+0483..U+0489.
func TestSliceWithWidthGreekAndCyrillic(t *testing.T) {
	if got := SliceWithWidth("привет αβγ", 2, 6, true); got != (SliceResult{Text: "ивет α", Width: 6}) {
		t.Errorf("SliceWithWidth(привет αβγ, 2, 6, true) = %+v, want {ивет α 6}", got)
	}
	titlo := "→ж\u0483→"
	if got := SliceWithWidth(titlo, 1, 1, true); got != (SliceResult{Text: "ж\u0483", Width: 1}) {
		t.Errorf("SliceWithWidth(titlo, 1, 1, true) = %+v, want {ж\\u0483 1}", got)
	}
	if start, end, ok := GraphemeCellRange(titlo, 2); !ok || start != 2 || end != 3 {
		t.Errorf("GraphemeCellRange(titlo, 2) = %d, %d, %v, want 2, 3, true", start, end, ok)
	}
}

// #6665 (Pi 70c123c53 / #12990): wrapping, truncation and overlay compositing use the same split as slicing.
func TestWrapTruncateAndCompositeKeepClustersIntact(t *testing.T) {
	if got, want := WrapTextWithAnsi("привет мир", 6), []string{"привет", "мир"}; !slices.Equal(got, want) {
		t.Errorf("WrapTextWithAnsi(привет мир, 6) = %q, want %q", got, want)
	}
	if got, want := WrapTextWithAnsi("ае\u0301бвгд", 3), []string{"ае\u0301б", "вгд"}; !slices.Equal(got, want) {
		t.Errorf("WrapTextWithAnsi(ае\\u0301бвгд, 3) = %q, want %q", got, want)
	}
	if got, want := TruncateToWidth("Ελληνικά κείμενο", 8, "…", false), "Ελληνικ\x1b[0m…\x1b[0m"; got != want {
		t.Errorf("TruncateToWidth(Greek, 8, …) = %q, want %q", got, want)
	}
	if got, want := TruncateToWidth("ж\u0483ж\u0483ж\u0483", 2, "", false), "ж\u0483ж\u0483\x1b[0m"; got != want {
		t.Errorf("TruncateToWidth(titlo, 2, '') = %q, want %q", got, want)
	}
	if got, want := ExtractSegments("абв\u0301гдежз", 2, 5, 3, true), (SegmentsResult{Before: "аб", BeforeWidth: 2, After: "ежз", AfterWidth: 3}); got != want {
		t.Errorf("ExtractSegments(абв\\u0301гдежз, 2, 5, 3, true) = %+v, want %+v", got, want)
	}
	if got := ExtractSegments("абв\u0301гд", 3, 4, 2, true).Before; got != "абв\u0301" {
		t.Errorf("ExtractSegments(абв\\u0301гд, 3, 4, 2, true).Before = %q, want %q", got, "абв\u0301")
	}
}
