// Code generated from tui/widthx/grapheme_iter.go by tui/sdk_tui_copy_test.go; DO NOT EDIT.

package widthx

// Ports packages/tui/src/utils.ts (the grapheme walk behind visibleWidth, sliceByColumn and wrapTextWithAnsi)

import (
	"unicode/utf8"
)

// graphemeIter walks the extended grapheme clusters of a string (FirstGrapheme, Intl.Segmenter's boundaries) for the per-frame width, slice and wrap paths. It computes only grapheme boundaries and widths and lives on the caller's stack.
//
// A printable ASCII byte followed by another ASCII byte, or by the end of the
// string, is always a complete one-cell cluster: every rule that can join a
// following code point (Extend, ZWJ, SpacingMark, Prepend, regional-indicator
// and emoji sequences) involves only non-ASCII code points, and CR LF starts
// with a control byte. Those bytes skip the Unicode property lookups entirely.
// The boundary state after such a cluster equals the start-of-text state, so
// the walk resumes with state -1.
type graphemeIter struct {
	remaining string
	cluster   string
	width     int
	state     int
}

func newGraphemeIter(s string) graphemeIter {
	return graphemeIter{remaining: s, state: -1}
}

// startsWithStandaloneWidth1 reports whether s starts with a 2-byte UTF-8 rune
// in the standalone single-cell Latin, Greek, or Cyrillic ranges (excluding
// soft hyphen U+00AD and Cyrillic combining marks U+0483..U+0489).
// Mirrors upstream isStandaloneGraphemeUnit (utils.ts, #12990) for 1-cell 2-byte UTF-8 runs.
func startsWithStandaloneWidth1(s string) bool {
	if len(s) < 2 { //portlint:allow utf16units UTF-8 byte length check for 2-byte BMP runes (U+00A0..U+052F)
		return false
	}
	b0, b1 := s[0], s[1]
	if b0 < 0xC2 || b0 > 0xD4 || b1&0xC0 != 0x80 {
		return false
	}
	r := rune(b0&0x1F)<<6 | rune(b1&0x3F)
	if r >= 0xA0 && r <= 0x2FF {
		return r != 0xAD
	}
	return r >= 0x370 && r <= 0x52F && (r < 0x483 || r > 0x489)
}

// Next advances to the next cluster and reports whether there was one.
func (g *graphemeIter) Next() bool {
	s := g.remaining
	if s == "" {
		g.cluster = ""
		g.width = 0
		return false
	}
	if c := s[0]; c >= 0x20 && c <= 0x7E {
		if len(s) == 1 || s[1] < utf8.RuneSelf || startsWithStandaloneWidth1(s[1:]) {
			g.cluster, g.remaining, g.width, g.state = s[:1], s[1:], 1, -1
			return true
		}
	} else if startsWithStandaloneWidth1(s) {
		if len(s) == 2 || s[2] < utf8.RuneSelf || startsWithStandaloneWidth1(s[2:]) { //portlint:allow utf16units UTF-8 byte indexing/slicing for 2-byte BMP runes (U+00A0..U+052F)
			g.cluster, g.remaining, g.width, g.state = s[:2], s[2:], 1, -1 //portlint:allow utf16units UTF-8 byte slicing for 2-byte BMP runes (U+00A0..U+052F)
			return true
		}
	}
	g.cluster, g.remaining = FirstGrapheme(s)
	g.width, g.state = GraphemeWidth(g.cluster), -1
	return true
}

// Str returns the current cluster.
func (g *graphemeIter) Str() string { return g.cluster }

// Width returns upstream graphemeWidth of the current cluster.
func (g *graphemeIter) Width() int { return g.width }
