package transcript

// A message's content as rows draw it: its text, its images, an input's author, its mentions and what its sender
// said (without the sender block and the mentions' expansions), an answer's text and thinking (a thought as plain lines
// below its run's line), and an entry's time (apps/p4/plugins/transcript/content.ts).

import (
	"regexp"
	"strings"
)

// ImageReference is a reference to an image stored in a session (sessions/contract.ts ImageReference).
type ImageReference struct {
	Type     string // "image"
	Ref      string // "img:<sha256>"
	MimeType string
	Width    int
	Height   int
}

// ContentPart is one part of a user message's or result's content: text or an image reference.
type ContentPart struct {
	Type     string // "text" | "image"
	Text     string
	Ref      string
	MimeType string
	Width    int
	Height   int
}

// Content is a user message's or a result's content: either a plain string (`HasText`) or a slice of ContentPart.
type Content struct {
	IsString bool
	Text     string
	Parts    []ContentPart
}

// SentMention is a mention stored in an input entry (harness/contract.ts SentMention).
type SentMention struct {
	Type    string
	Subject any
	Label   string
	At      int
	End     int
	Blocks  int
	Outcome string
}

// Said is an input as a row draws it: who sent it (nil for Durable's own pi.user), what they said, and its mentions.
type Said struct {
	Author   *InputAuthor
	Content  *Content
	Mentions []SentMention
}

// InputMentionsOf returns the mentions recorded by an input entry (`kind == InputEntryKind`), or nil for any other entry.
func InputMentionsOf(kind string, data any) []SentMention {
	if kind != InputEntryKind {
		return nil
	}
	d, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	raw, ok := d["mentions"]
	if !ok || raw == nil {
		return nil
	}
	var out []SentMention
	switch items := raw.(type) {
	case []SentMention:
		return items
	case []any:
		for _, item := range items {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			out = append(out, SentMention{
				Type:    Str(m["type"]),
				Subject: m["subject"],
				Label:   Str(m["label"]),
				At:      int(Num(m["at"])),
				End:     int(Num(m["end"])),
				Blocks:  int(Num(m["blocks"])),
				Outcome: Str(m["outcome"]),
			})
		}
	case []map[string]any:
		for _, m := range items {
			out = append(out, SentMention{
				Type:    Str(m["type"]),
				Subject: m["subject"],
				Label:   Str(m["label"]),
				At:      int(Num(m["at"])),
				End:     int(Num(m["end"])),
				Blocks:  int(Num(m["blocks"])),
				Outcome: Str(m["outcome"]),
			})
		}
	}
	return out
}

// SaidPartsOf returns the parts of a user message after the leading sender block and before its mentions' expansion
// blocks (harness/contract.ts saidParts).
func SaidPartsOf(parts []ContentPart, kind string, data any) []ContentPart {
	expansions := 0
	for _, m := range InputMentionsOf(kind, data) {
		expansions += m.Blocks
	}
	end := len(parts) - expansions
	if end <= 1 || len(parts) <= 1 {
		return []ContentPart{}
	}
	return parts[1:end]
}

// ParseContent decodes raw decoded JSON content (string or slice of content part maps) into *Content (nil when nil).
func ParseContent(raw any) *Content {
	if raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case *Content:
		return v
	case string:
		return &Content{IsString: true, Text: v}
	case []ContentPart:
		return &Content{Parts: v}
	case []any:
		parts := make([]ContentPart, 0, len(v))
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				parts = append(parts, parseContentPart(m))
			}
		}
		return &Content{Parts: parts}
	case []map[string]any:
		parts := make([]ContentPart, 0, len(v))
		for _, m := range v {
			parts = append(parts, parseContentPart(m))
		}
		return &Content{Parts: parts}
	}
	return nil
}

func parseContentPart(m map[string]any) ContentPart {
	return ContentPart{
		Type:     Str(m["type"]),
		Text:     Str(m["text"]),
		Ref:      Str(m["ref"]),
		MimeType: Str(m["mimeType"]),
		Width:    int(Num(m["width"])),
		Height:   int(Num(m["height"])),
	}
}

// SaidOf returns the input recorded by `entry` with `rawContent` (content.ts saidOf).
func SaidOf(entry *EntryRecord, rawContent any) Said {
	if entry == nil {
		return Said{Content: ParseContent(rawContent)}
	}
	author := InputAuthorOf(entry.Kind, entry.Data)
	mentions := InputMentionsOf(entry.Kind, entry.Data)
	content := ParseContent(rawContent)
	if author == nil {
		return Said{Author: nil, Content: content, Mentions: mentions}
	}
	var parts []ContentPart
	if content != nil {
		parts = content.Parts
	}
	saidParts := SaidPartsOf(parts, entry.Kind, entry.Data)
	return Said{
		Author:   author,
		Content:  &Content{Parts: saidParts},
		Mentions: mentions,
	}
}

// TextOf returns the text of `content`: the string, or its text parts joined by blank lines (content.ts textOf).
func TextOf(content *Content) string {
	if content == nil {
		return ""
	}
	if content.IsString {
		return content.Text
	}
	var texts []string
	for _, part := range content.Parts {
		if part.Type == "text" {
			texts = append(texts, part.Text)
		}
	}
	return strings.Join(texts, "\n\n")
}

// ImagesOf returns the image references of `content` (content.ts imagesOf).
func ImagesOf(content *Content) []ImageReference {
	if content == nil || content.IsString {
		return nil
	}
	var imgs []ImageReference
	for _, part := range content.Parts {
		if part.Type == "image" {
			imgs = append(imgs, ImageReference{
				Type:     part.Type,
				Ref:      part.Ref,
				MimeType: part.MimeType,
				Width:    part.Width,
				Height:   part.Height,
			})
		}
	}
	return imgs
}

// ContentOf returns the content of `entry`'s first model message (content.ts contentOf).
func ContentOf(entry *EntryRecord) *Content {
	first := entry.First()
	if first == nil {
		return nil
	}
	return ParseContent(first["content"])
}

// EntryTime returns an entry's model message's timestamp, or 0 without one (content.ts entryTime).
func EntryTime(entry *EntryRecord) float64 {
	first := entry.First()
	if first == nil {
		return 0
	}
	return Num(first["timestamp"])
}

// AnswerOf returns an assistant message's text and thinking parts, each joined by blank lines (content.ts answerOf).
func AnswerOf(msg *AssistantMessage) (text, thinking string) {
	if msg == nil {
		return "", ""
	}
	var texts, thoughts []string
	for _, part := range msg.Content {
		switch part.Type {
		case "text":
			texts = append(texts, part.Text)
		case "thinking":
			thoughts = append(thoughts, part.Thinking)
		}
	}
	return strings.Join(texts, "\n\n"), strings.Join(thoughts, "\n\n")
}

var openMarkersRE = regexp.MustCompile(`\*\*|__|~~|` + "`+")

// ThoughtWords returns a thought's words as the line shows them below it: plain words, each line's Markdown markers
// taken out (`PlainText`), also those of an emphasis or code span still open as it streams, blank lines gone, single
// line breaks kept (content.ts thoughtWords).
func ThoughtWords(thinking string) string {
	var lines []string
	for _, line := range strings.Split(thinking, "\n") {
		plain := openMarkersRE.ReplaceAllString(PlainText(line), "")
		if plain != "" {
			lines = append(lines, plain)
		}
	}
	return strings.Join(lines, "\n")
}
