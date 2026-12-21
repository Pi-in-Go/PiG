package mentions

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// TriggerConfig configures mention trigger detection in composer text
// (mirrors apps/p4/plugins/mentions/web.tsx:29 and files/file-source.ts:130).
type TriggerConfig struct {
	Character rune
	MaxSpaces int
}

// DefaultAtTrigger is the default `@` trigger allowing up to 2 single spaces
// (matching apps/p4/plugins/mentions/web.tsx:29).
var DefaultAtTrigger = TriggerConfig{
	Character: '@',
	MaxSpaces: 2,
}

// TriggerMatch describes an active mention trigger at a cursor position.
type TriggerMatch struct {
	Character  rune   `json:"character"`
	Query      string `json:"query"`
	Start      int    `json:"start"`      // byte offset of trigger character
	End        int    `json:"end"`        // byte offset of cursor (replacement end)
	UTF16Start int    `json:"utf16Start"` // UTF-16 offset of trigger character
	UTF16End   int    `json:"utf16End"`   // UTF-16 offset of cursor
}

// MentionToken represents a parsed `@<label>` mention occurrence in text.
type MentionToken struct {
	Raw        string `json:"raw"`
	Label      string `json:"label"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	UTF16Start int    `json:"utf16Start"`
	UTF16End   int    `json:"utf16End"`
}

// endsMatchChar reports whether r terminates a mention query (other than a single space).
// Matches apps/p4/plugins/files/file-source.ts:130 (`[\s,;:!?"]`).
func endsMatchChar(r rune) bool {
	if r == ' ' {
		return false
	}
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case ',', ';', ':', '!', '?', '"':
		return true
	default:
		return false
	}
}

// ExtractAtTrigger detects an active `@` mention trigger ending at cursorByte in text.
// Returns (match, true) when a valid trigger span is active at cursorByte.
func ExtractAtTrigger(text string, cursorByte int, cfgs ...TriggerConfig) (TriggerMatch, bool) {
	cfg := DefaultAtTrigger
	if len(cfgs) > 0 {
		cfg = cfgs[0]
		if cfg.Character == 0 {
			cfg.Character = '@'
		}
		if cfg.MaxSpaces < 0 {
			cfg.MaxSpaces = 0
		}
	}
	if cursorByte < 0 {
		cursorByte = 0
	}
	if cursorByte > len(text) {
		cursorByte = len(text)
	}
	// Snap cursorByte back to a valid rune boundary if mid-rune.
	for cursorByte > 0 && cursorByte < len(text) && !utf8.RuneStart(text[cursorByte]) {
		cursorByte--
	}

	prefix := text[:cursorByte]
	spaces := 0
	prevSpace := false

	// Walk backwards rune by rune looking for cfg.Character.
	for pos := len(prefix); pos > 0; {
		r, size := utf8.DecodeLastRuneInString(prefix[:pos])
		if r == utf8.RuneError && size == 1 {
			return TriggerMatch{}, false
		}
		runeStart := pos - size
		if r == cfg.Character {
			// Must be at start of text or not preceded by a word character (so email addresses don't trigger).
			if runeStart > 0 {
				prev, _ := utf8.DecodeLastRuneInString(prefix[:runeStart])
				if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == cfg.Character {
					return TriggerMatch{}, false
				}
			}
			query := prefix[pos:]
			if strings.HasPrefix(query, " ") {
				return TriggerMatch{}, false
			}
			return TriggerMatch{
				Character:  cfg.Character,
				Query:      query,
				Start:      runeStart,
				End:        cursorByte,
				UTF16Start: utf16Len(text[:runeStart]),
				UTF16End:   utf16Len(text[:cursorByte]),
			}, true
		}
		if endsMatchChar(r) {
			return TriggerMatch{}, false
		}
		if r == ' ' {
			if prevSpace {
				return TriggerMatch{}, false
			}
			spaces++
			if spaces > cfg.MaxSpaces {
				return TriggerMatch{}, false
			}
			prevSpace = true
		} else {
			prevSpace = false
		}
		pos = runeStart
	}
	return TriggerMatch{}, false
}

// ReplaceTriggerSpan replaces match in text with replacement, returning the new text
// and the new cursor byte offset right after replacement.
func ReplaceTriggerSpan(text string, match TriggerMatch, replacement string) (string, int) {
	start := match.Start
	end := match.End
	if start < 0 {
		start = 0
	}
	if end > len(text) {
		end = len(text)
	}
	if start > end {
		start = end
	}
	next := text[:start] + replacement + text[end:]
	return next, start + len(replacement)
}

// TokenizeMentions scans text for `@<label>` tokens (single-word / path tokens without spaces).
func TokenizeMentions(text string) []MentionToken {
	var tokens []MentionToken
	i := 0
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r != '@' {
			i += size
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:i])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '@' {
				i += size
				continue
			}
		}
		start := i
		j := i + size
		for j < len(text) {
			nr, nsize := utf8.DecodeRuneInString(text[j:])
			if unicode.IsSpace(nr) || endsMatchChar(nr) {
				break
			}
			j += nsize
		}
		// Strip trailing sentence punctuation like `.` or `)` if not part of a path segment? Keep `.` inside paths/files,
		// only end on whitespace or ENDS_MATCH chars.
		if j > start+size {
			label := text[start+size : j]
			tokens = append(tokens, MentionToken{
				Raw:        text[start:j],
				Label:      label,
				Start:      start,
				End:        j,
				UTF16Start: utf16Len(text[:start]),
				UTF16End:   utf16Len(text[:j]),
			})
		}
		i = j
	}
	return tokens
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// NamedCandidate is an item resolvable by its label or typed text without picking from the list
// (apps/p4/plugins/transcript/named-mention.ts:12).
type NamedCandidate struct {
	Item  SourceItem
	Typed string
}

// NamedMentionIndex resolves typed text after a trigger to a unique SourceItem
// (apps/p4/plugins/transcript/named-mention.ts).
type NamedMentionIndex struct {
	exact  map[string]*SourceItem // nil value means ambiguous (2+ distinct keys)
	folder map[string]*SourceItem // folder label without trailing '/'
}

// NewNamedMentionIndex builds an empty NamedMentionIndex.
func NewNamedMentionIndex() *NamedMentionIndex {
	return &NamedMentionIndex{
		exact:  make(map[string]*SourceItem),
		folder: make(map[string]*SourceItem),
	}
}

// Add records items into the index. If two items with different Keys share a text, that text resolves to nothing.
func (idx *NamedMentionIndex) Add(items []SourceItem) {
	for i := range items {
		item := items[i]
		texts := []string{item.Label}
		if item.Typed != "" {
			texts = append(texts, item.Typed)
		}
		for _, text := range texts {
			if text == "" {
				continue
			}
			putNamed(idx.exact, text, item)
			if strings.HasSuffix(text, "/") && len(text) > 1 {
				bare := text[:len(text)-1]
				putNamed(idx.folder, bare, item)
			}
		}
	}
}

func putNamed(m map[string]*SourceItem, text string, item SourceItem) {
	known, exists := m[text]
	if !exists {
		cp := item
		m[text] = &cp
		return
	}
	if known != nil && known.Key == item.Key {
		return
	}
	m[text] = nil // ambiguous
}

// NamedBy returns the unique item named by text (exact label/typed first, else folder without trailing '/').
func (idx *NamedMentionIndex) NamedBy(text string) (SourceItem, bool) {
	if item, exists := idx.exact[text]; exists {
		if item == nil {
			return SourceItem{}, false
		}
		return *item, true
	}
	if item := idx.folder[text]; item != nil {
		return *item, true
	}
	return SourceItem{}, false
}

// NamedAtSpace resolves query once a trailing space was typed after its text, unless a known item
// continues past that space (e.g. "@Anna" stays text while "Anna Smith" was seen).
func (idx *NamedMentionIndex) NamedAtSpace(query string) (SourceItem, bool) {
	if !strings.HasSuffix(query, " ") {
		return SourceItem{}, false
	}
	text := query[:len(query)-1]
	if text == "" || strings.HasSuffix(text, " ") {
		return SourceItem{}, false
	}
	prefix := text + " "
	for label := range idx.exact {
		if strings.HasPrefix(label, prefix) {
			return SourceItem{}, false
		}
	}
	return idx.NamedBy(text)
}
