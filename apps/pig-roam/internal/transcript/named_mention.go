// Package transcript ports apps/p4/plugins/transcript/named-mention.ts:
// determines which mention item the text after a trigger names (so the composer can turn it into
// a chip without an explicit pick), and replaces the trigger text in a message value.
package transcript

import (
	"maps"
	"strings"
	"unicode/utf16"
)

// Naming identifies a mention item by its unique key, its display label, and optional typed text.
type Naming struct {
	Key   string
	Label string
	Typed string
}

// MentionNaming satisfies MentionNamer for Naming values directly.
func (n Naming) MentionNaming() Naming {
	return n
}

// MentionNamer is implemented by any mention item that exposes Naming metadata.
type MentionNamer interface {
	MentionNaming() Naming
}

type nmSeenSlot[T MentionNamer] struct {
	item      T
	ambiguous bool
}

// Seen tracks the mention items seen across trigger queries, indexed by exact text
// (label or typed) and by folder text without its trailing slash.
type Seen[T MentionNamer] struct {
	exact  map[string]nmSeenSlot[T]
	folder map[string]nmSeenSlot[T]
}

// NoneSeen returns an empty Seen index.
func NoneSeen[T MentionNamer]() *Seen[T] {
	return &Seen[T]{
		exact:  make(map[string]nmSeenSlot[T]),
		folder: make(map[string]nmSeenSlot[T]),
	}
}

// SeenWith returns seen with items added, or the exact same *Seen[T] pointer if nothing changed.
func SeenWith[T MentionNamer](seen *Seen[T], items []T) *Seen[T] {
	if seen == nil {
		seen = NoneSeen[T]()
	}
	var exact map[string]nmSeenSlot[T]
	var folder map[string]nmSeenSlot[T]

	for _, item := range items {
		naming := item.MentionNaming()
		texts := []string{naming.Label}
		if naming.Typed != "" {
			texts = append(texts, naming.Typed)
		}
		for _, text := range texts {
			curExact := seen.exact
			if exact != nil {
				curExact = exact
			}
			if nmAdds(curExact, text, item) {
				if exact == nil {
					exact = maps.Clone(seen.exact)
				}
				nmPut(exact, text, item)
			}
			if !strings.HasSuffix(text, "/") || len(text) == 1 {
				continue
			}
			bare := text[:len(text)-1]
			curFolder := seen.folder
			if folder != nil {
				curFolder = folder
			}
			if nmAdds(curFolder, bare, item) {
				if folder == nil {
					folder = maps.Clone(seen.folder)
				}
				nmPut(folder, bare, item)
			}
		}
	}

	if exact == nil && folder == nil {
		return seen
	}
	nextExact := seen.exact
	if exact != nil {
		nextExact = exact
	}
	nextFolder := seen.folder
	if folder != nil {
		nextFolder = folder
	}
	return &Seen[T]{exact: nextExact, folder: nextFolder}
}

func nmAdds[T MentionNamer](m map[string]nmSeenSlot[T], text string, item T) bool {
	known, ok := m[text]
	if !ok {
		return true
	}
	return !known.ambiguous && known.item.MentionNaming().Key != item.MentionNaming().Key
}

func nmPut[T MentionNamer](m map[string]nmSeenSlot[T], text string, item T) {
	known, ok := m[text]
	if !ok || (!known.ambiguous && known.item.MentionNaming().Key == item.MentionNaming().Key) {
		m[text] = nmSeenSlot[T]{item: item}
		return
	}
	m[text] = nmSeenSlot[T]{ambiguous: true}
}

// NamedBy returns the unique item named by text in seen (exact match first, else folder without trailing slash).
func NamedBy[T MentionNamer](seen *Seen[T], text string) (T, bool) {
	var zero T
	if seen == nil {
		return zero, false
	}
	if slot, ok := seen.exact[text]; ok {
		if slot.ambiguous {
			return zero, false
		}
		return slot.item, true
	}
	if slot, ok := seen.folder[text]; ok && !slot.ambiguous {
		return slot.item, true
	}
	return zero, false
}

// NamedAtSpace returns the item named by query once a trailing space was typed, unless an exact
// item seen continues past the space.
func NamedAtSpace[T MentionNamer](seen *Seen[T], query string) (T, bool) {
	var zero T
	if seen == nil || !strings.HasSuffix(query, " ") {
		return zero, false
	}
	text := query[:len(query)-1]
	if text == "" || strings.HasSuffix(text, " ") {
		return zero, false
	}
	prefix := text + " "
	for label := range seen.exact {
		if strings.HasPrefix(label, prefix) {
			return zero, false
		}
	}
	return NamedBy(seen, text)
}

// TriggerText locates a trigger's text in a ComposerMessage using UTF-16 offsets (a chip counts as 1).
type TriggerText struct {
	Start int
	End   int
	Text  string
}

// WithChipAt replaces the trigger text at at in value with chip if value still holds at.Text at that range.
func WithChipAt(value ComposerMessage, at TriggerText, chip ComposerChip) (ComposerMessage, bool) {
	if at.Start < 0 || at.End < at.Start {
		return nil, false
	}
	segments := make(ComposerMessage, 0, len(value)+2)
	offset := 0
	placed := false
	for _, seg := range value {
		if seg.IsChip {
			segments = append(segments, seg)
			offset++
			continue
		}
		units := utf16.Encode([]rune(seg.Text))
		end := offset + len(units)
		if !placed && at.Start >= offset && at.End <= end {
			from := at.Start - offset
			to := at.End - offset
			if string(utf16.Decode(units[from:to])) != at.Text {
				return nil, false
			}
			if from > 0 {
				segments = append(segments, TextSegment(string(utf16.Decode(units[:from]))))
			}
			segments = append(segments, ChipSegment(chip))
			if to < len(units) {
				segments = append(segments, TextSegment(string(utf16.Decode(units[to:]))))
			}
			placed = true
		} else {
			segments = append(segments, seg)
		}
		offset = end
	}
	if !placed {
		return nil, false
	}
	return segments, true
}
