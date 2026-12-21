// Package i18n provides unified multi-language translation catalogs for PiG Roam
// across German (de), Japanese (ja), Simplified Chinese (zh-Hans), Traditional
// Chinese (zh-Hant), Korean (ko), Spanish (es), and French (fr), together with
// built-in plugin titles/descriptions and Sentence/Slot whole-message helpers.
//
// Upstream: apps/p4/plugins/translations/ and apps/p4/src/api/v1/web/sentence.ts
// at commit 8c9aa787aa.
package i18n

import (
	"regexp"
	"strconv"
	"strings"
)

// SlotMarkStart and SlotMarkEnd wrap a slot index using private-use characters
// that do not appear in normal translated messages.
// Upstream: apps/p4/src/api/v1/web/sentence.ts:43-45.
const (
	SlotMarkStart = "\uE000"
	SlotMarkEnd   = "\uE001"
)

var slotPattern = regexp.MustCompile(`\x{E000}(\d+)\x{E001}`)

// SentencePartKind discriminates literal text fragments from indexed widget slots.
type SentencePartKind string

const (
	// SentencePartText is a literal run of translated text.
	SentencePartText SentencePartKind = "text"
	// SentencePartSlot is a placeholder standing for a widget/part at Index.
	SentencePartSlot SentencePartKind = "slot"
)

// SentencePart is one piece of a translated sentence cut at its slot markers:
// either its own words or a slot standing for the part at Index.
// Upstream: apps/p4/src/api/v1/web/sentence.ts:9-11.
type SentencePart struct {
	Kind  SentencePartKind `json:"kind"`
	Text  string           `json:"text,omitempty"`
	Index int              `json:"index,omitempty"`
}

// Slot returns the marker value passed to a translated message for the part at
// index. Private-use characters wrap the index so translators can move it freely.
// Upstream: apps/p4/src/api/v1/web/sentence.ts:43-45.
func Slot(index int) string {
	return SlotMarkStart + strconv.Itoa(index) + SlotMarkEnd
}

// SentenceParts splits a message rendered with Slot(index) values into ordered
// literal text and slot parts, dropping empty literal segments.
// Upstream: apps/p4/src/api/v1/web/sentence.ts:35-40.
func SentenceParts(text string) []SentencePart {
	if text == "" {
		return nil
	}
	matches := slotPattern.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return []SentencePart{{Kind: SentencePartText, Text: text}}
	}
	parts := make([]SentencePart, 0, len(matches)*2+1)
	pos := 0
	for _, m := range matches {
		if m[0] > pos {
			parts = append(parts, SentencePart{Kind: SentencePartText, Text: text[pos:m[0]]})
		}
		idx, err := strconv.Atoi(text[m[2]:m[3]])
		if err == nil {
			parts = append(parts, SentencePart{Kind: SentencePartSlot, Index: idx})
		}
		pos = m[1]
	}
	if pos < len(text) {
		parts = append(parts, SentencePart{Kind: SentencePartText, Text: text[pos:]})
	}
	return parts
}

// FormatSentence replaces every Slot(index) marker in text with slots[index],
// preserving the order the target language placed the slots in. Out-of-range
// slot indices are left empty.
func FormatSentence(text string, slots ...string) string {
	parts := SentenceParts(text)
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(text))
	for _, part := range parts {
		if part.Kind == SentencePartText {
			b.WriteString(part.Text)
			continue
		}
		if part.Index >= 0 && part.Index < len(slots) {
			b.WriteString(slots[part.Index])
		}
	}
	return b.String()
}
