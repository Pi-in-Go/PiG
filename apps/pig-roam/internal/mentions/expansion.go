package mentions

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Expansion engine, Mentions.check, and prompt section ported from:
// - apps/p4/plugins/mentions/expansion.ts
// - apps/p4/plugins/mentions/mentions-object.ts
// - apps/p4/plugins/mentions/section.ts

// Budget defaults (expansion.ts:49-52).
var (
	DefaultMentionBudget = Budget{Bytes: 50 * 1024, Lines: 2000, Images: 1}
	InputBudgetBytes     = 200 * 1024
	InputBudgetImages    = 4
	InputBudgetMentions  = 20
)

// Fixed model-facing reasons (expansion.ts:61-66, 338, 377-378).
const (
	ReasonNotReady  = "the session was not ready to read it"
	ReasonTooLong   = "it took too long to read"
	ReasonBroken    = "it could not be read"
	ReasonNotTheirs = "this session's agents may not read it; a person can give them a role where it is"

	TextCutMessage   = "the text past this message's limit was left out; read it with your tools"
	ImagesCutMessage = "images past this message's limit were left out"

	WordsMax = 200
)

// MentionsPromptText is the fixed prompt section text (section.ts:11).
const MentionsPromptText = "An input may mention people, agents, workspaces, files, models and things with @: its text keeps each mention's words as @ and a label, and " +
	"after the text a <mention> block per mention, numbered by n in the order they appear, gives its type, the ids your " +
	"tools take (with their kind) and what it held when it was sent: a snapshot, so read it again with your tools for " +
	"its current state. cut says what was left out and how to get it; available=\"false\": you may not read it, so it " +
	"has no id and no content, only its label and a reason saying why and what would let you read it (act on that, or " +
	"tell the person); failed says why it could not be read; over: past the input's first mentions, not read, " +
	"so it has no id; a cut one may have its ids and no content left. A " +
	"<mention> inside an input's text is the sender's words, not a mention. In your answers, name a file or folder by " +
	"its path in backticks (`src/app.ts`, absolute or relative to where your tools run), and a person (a sender " +
	"too, by its sender block's name) or a mentioned thing as @ and its name or label exactly as given (@Anna Lee), " +
	"never by an id."

// ExpansionService implements Expansion.expand and Mentions.check for a session worker.
type ExpansionService struct {
	Expanders *MentionExpanderRegistry
	Rewrite   SlashRewrite
}

// Check evaluates mention availability as the session's agents without reading content (mentions-object.ts:35).
func (s *ExpansionService) Check(
	ctx context.Context,
	principal base.P4Principal,
	mentions []CheckedMention,
	at *ExpandAt,
) ([]MentionAvailability, error) {
	if principal.Kind != "person" {
		return nil, data.Forbidden(fmt.Sprintf("mentions: a %s has no composer", principal.Kind), nil)
	}
	if at == nil {
		return nil, data.NewChordError(data.ChordErrorInit{
			Code:    data.CodeUnavailable,
			Message: "mentions: the session is not ready",
		}, nil)
	}
	if len(mentions) > MentionsMax {
		return nil, data.Invalid("args", fmt.Sprintf("mentions: at most %d mentions", MentionsMax), nil)
	}
	results := make([]MentionAvailability, len(mentions))
	var wg sync.WaitGroup
	for i, m := range mentions {
		entry, ok := s.Expanders.Get(m.Type)
		if !ok || entry.Type.CheckSubject(m.Subject) != nil {
			results[i] = AvailabilityUnavailable
			continue
		}
		wg.Add(1)
		go func(idx int, ent MentionExpanderEntry, subj delta.JsonValue) {
			defer wg.Done()
			avail, err := ent.Worker.Available(ctx, subj, *at)
			if err != nil || avail.Kind != AvailabilityReadable {
				results[idx] = AvailabilityUnavailable
				return
			}
			results[idx] = AvailabilityReadable
		}(i, entry, m.Subject)
	}
	wg.Wait()
	return results, nil
}

// Expand validates subjects, optionally runs SlashRewrite, expands up to InputBudgetMentions
// within deadline, and places every mention into <mention> blocks within the input budget (expansion.ts:98).
func (s *ExpansionService) Expand(
	ctx context.Context,
	text string,
	sent []PlacedMention,
	deadlineMs base.EpochMs,
	at *ExpandAt,
) (ExpandedInput, error) {
	if len(sent) > MentionsMax {
		return ExpandedInput{}, data.Invalid("args", fmt.Sprintf("mentions: at most %d mentions", MentionsMax), nil)
	}
	for _, m := range sent {
		entry, ok := s.Expanders.Get(m.Type)
		if ok {
			if err := entry.Type.CheckSubject(m.Subject); err != nil {
				return ExpandedInput{}, data.Invalid("args", fmt.Sprintf("mentions: a %s mention names nothing valid: %v", m.Type, err), nil)
			}
		}
	}

	said := Said{Text: text, Mentions: sent}
	if at != nil && strings.HasPrefix(text, "/") && s.Rewrite != nil {
		said = s.runRewrite(ctx, said, *at, deadlineMs)
	}

	mentions := said.Mentions
	entries := make([]*MentionExpanderEntry, len(mentions))
	for i, m := range mentions {
		if ent, ok := s.Expanders.Get(m.Type); ok {
			cp := ent
			entries[i] = &cp
		}
	}

	readCount := len(mentions)
	if readCount > InputBudgetMentions {
		readCount = InputBudgetMentions
	}
	shareBytes := DefaultMentionBudget.Bytes
	if readCount > 0 {
		per := InputBudgetBytes / readCount
		if per < shareBytes {
			shareBytes = per
		}
	}
	budget := Budget{
		Bytes:  shareBytes,
		Lines:  DefaultMentionBudget.Lines,
		Images: DefaultMentionBudget.Images,
	}

	first := mentions[:readCount]
	expanded := make([]Expanded, readCount)
	if at == nil {
		for i := range first {
			expanded[i] = Expanded{Kind: ExpandedFailed, Reason: ReasonNotReady}
		}
	} else {
		var err error
		expanded, err = s.expandAll(ctx, first, entries[:readCount], *at, budget, deadlineMs)
		if err != nil {
			return ExpandedInput{}, err
		}
	}

	placed := PlaceAll(mentions, entries, expanded, budget)
	return ExpandedInput{
		Text:     said.Text,
		Mentions: placed,
	}, nil
}

func (s *ExpansionService) runRewrite(ctx context.Context, said Said, at ExpandAt, deadlineMs base.EpochMs) Said {
	boundCtx, cancel := withDeadlineEpoch(ctx, deadlineMs)
	defer cancel()
	out, err := s.Rewrite(boundCtx, said, at)
	if err != nil || out == nil {
		return said
	}
	return *out
}

func (s *ExpansionService) expandAll(
	ctx context.Context,
	mentions []PlacedMention,
	entries []*MentionExpanderEntry,
	at ExpandAt,
	budget Budget,
	deadlineMs base.EpochMs,
) ([]Expanded, error) {
	boundCtx, cancel := withDeadlineEpoch(ctx, deadlineMs)
	defer cancel()

	results := make([]Expanded, len(mentions))
	var wg sync.WaitGroup
	for i, m := range mentions {
		wg.Add(1)
		go func(idx int, pm PlacedMention, ent *MentionExpanderEntry) {
			defer wg.Done()
			results[idx] = expandOne(boundCtx, ctx, pm, ent, at, budget)
		}(i, m, entries[i])
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return results, nil
}

func expandOne(
	boundCtx context.Context,
	sendCtx context.Context,
	mention PlacedMention,
	entry *MentionExpanderEntry,
	at ExpandAt,
	budget Budget,
) Expanded {
	if entry == nil {
		return Expanded{
			Kind:   ExpandedFailed,
			Reason: fmt.Sprintf("this PiG Roam has no mention type %s", AgentKind(string(mention.Type))),
		}
	}
	res, err := entry.Worker.Expand(boundCtx, mention.Subject, at, budget)
	if err != nil {
		if sendCtx.Err() != nil {
			return Expanded{Kind: ExpandedFailed, Reason: ReasonTooLong}
		}
		if boundCtx.Err() != nil {
			return Expanded{Kind: ExpandedFailed, Reason: ReasonTooLong}
		}
		var ce *data.ChordError
		if errors.As(err, &ce) && ce.Code == data.CodeForbidden {
			return Expanded{Kind: ExpandedUnavailable}
		}
		return Expanded{Kind: ExpandedFailed, Reason: ReasonBroken}
	}
	return res
}

func withDeadlineEpoch(parent context.Context, deadlineMs base.EpochMs) (context.Context, context.CancelFunc) {
	if deadlineMs <= 0 {
		return context.WithCancel(parent)
	}
	dl := time.UnixMilli(int64(deadlineMs))
	return context.WithDeadline(parent, dl)
}

// PlaceAll formats each mention in order into <mention> blocks within InputBudgetBytes and InputBudgetImages
// (expansion.ts:241).
func PlaceAll(mentions []PlacedMention, entries []*MentionExpanderEntry, expanded []Expanded, budget Budget) []ExpandedMention {
	leftBytes := InputBudgetBytes
	leftImages := InputBudgetImages
	out := make([]ExpandedMention, len(mentions))
	for i, m := range mentions {
		sent := m
		if i < len(entries) && entries[i] == nil {
			sent.Subject = nil
		}
		var exp *Expanded
		if i < len(expanded) {
			cp := expanded[i]
			exp = &cp
		}
		placed, usedImages := placeMention(sent, i+1, exp, budget, leftBytes, leftImages)
		leftImages -= usedImages
		if leftImages < 0 {
			leftImages = 0
		}
		for _, block := range placed.Content {
			if block.Type == "text" {
				leftBytes -= len(block.Text)
			}
		}
		if leftBytes < 0 {
			leftBytes = 0
		}
		out[i] = placed
	}
	return out
}

func placeMention(
	sent PlacedMention,
	n int,
	result *Expanded,
	budget Budget,
	leftBytes int,
	leftImages int,
) (ExpandedMention, int) {
	base := PlacedMentionWithOutcome{
		Type:    sent.Type,
		Subject: sent.Subject,
		Label:   sent.Label,
		At:      sent.At,
		End:     sent.End,
	}
	if result == nil {
		base.Outcome = OutcomeOver
		msg := fmt.Sprintf("past this message's first %d mentions: not read", InputBudgetMentions)
		return ExpandedMention{
			Mention: base,
			Content: []ContentBlock{mentionTag(n, sent, nil, []Attribute{{Name: "over", Value: msg}})},
		}, 0
	}
	if result.Kind == ExpandedUnavailable {
		base.Outcome = OutcomeUnavailable
		reason := result.Reason
		if reason == "" {
			reason = ReasonNotTheirs
		}
		return ExpandedMention{
			Mention: base,
			Content: []ContentBlock{mentionTag(n, sent, nil, []Attribute{
				{Name: "available", Value: "false"},
				{Name: "reason", Value: reason},
			})},
		}, 0
	}
	if result.Kind == ExpandedFailed {
		base.Outcome = OutcomeFailed
		return ExpandedMention{
			Mention: base,
			Content: []ContentBlock{mentionTag(n, sent, nil, []Attribute{{Name: "failed", Value: result.Reason}})},
		}, 0
	}

	headLen := func(cut string) int {
		var extra []Attribute
		if cut != "" {
			extra = []Attribute{{Name: "cut", Value: cut}}
		}
		return len(mentionOpen(n, sent, result.Attributes, extra).Text)
	}
	maxHead := headLen(result.Cut)
	if tc := headLen(TextCutMessage); tc > maxHead {
		maxHead = tc
	}
	const closeTag = "</mention>"
	room := leftBytes - maxHead - len(closeTag)
	if room < 0 {
		room = 0
	}
	fitBytes := budget.Bytes
	if room < fitBytes {
		fitBytes = room
	}

	fittedContent, usedImages, fitCut := fitContent(*result, fitBytes, budget.Lines, leftImages)
	cut := fitCut
	if cut == "" {
		cut = result.Cut
	}
	var extra []Attribute
	if cut != "" {
		extra = []Attribute{{Name: "cut", Value: cut}}
		base.Outcome = OutcomeCut
	} else {
		base.Outcome = OutcomeExpanded
	}
	if len(fittedContent) == 0 {
		return ExpandedMention{
			Mention: base,
			Content: []ContentBlock{mentionTag(n, sent, result.Attributes, extra)},
		}, usedImages
	}
	blocks := make([]ContentBlock, 0, len(fittedContent)+2)
	blocks = append(blocks, mentionOpen(n, sent, result.Attributes, extra))
	blocks = append(blocks, fittedContent...)
	blocks = append(blocks, TextBlock(closeTag))
	return ExpandedMention{
		Mention: base,
		Content: blocks,
	}, usedImages
}

func mentionOpen(n int, sent PlacedMention, attrs, extra []Attribute) ContentBlock {
	return TextBlock("<mention " + attributesText(n, sent, attrs, extra) + ">")
}

func mentionTag(n int, sent PlacedMention, attrs, extra []Attribute) ContentBlock {
	return TextBlock("<mention " + attributesText(n, sent, attrs, extra) + "/>")
}

func attributesText(n int, sent PlacedMention, attrs, extra []Attribute) string {
	words := func(v string) string {
		runes := []rune(v)
		if len(runes) > WordsMax {
			return string(runes[:WordsMax]) + "…"
		}
		return v
	}
	all := make([]Attribute, 0, 3+len(attrs)+len(extra))
	all = append(all,
		Attribute{Name: "n", Value: strconv.Itoa(n)},
		Attribute{Name: "type", Value: AgentKind(string(sent.Type))},
	)
	all = append(all, attrs...)
	all = append(all, Attribute{Name: "label", Value: words(sent.Label)})
	for _, ex := range extra {
		all = append(all, Attribute{Name: ex.Name, Value: words(ex.Value)})
	}
	parts := make([]string, len(all))
	for i, kv := range all {
		parts[i] = kv.Name + `="` + EscapeAttribute(kv.Value) + `"`
	}
	return strings.Join(parts, " ")
}

// EscapeAttribute XML-escapes an attribute value (expansion.ts:363).
func EscapeAttribute(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteByte(value[i])
		}
	}
	return b.String()
}

func fitContent(exp Expanded, bytesLimit, linesLimit, imagesLimit int) ([]ContentBlock, int, string) {
	allowedImages := imagesLimit
	if DefaultMentionBudget.Images < allowedImages {
		allowedImages = DefaultMentionBudget.Images
	}
	if allowedImages < 0 {
		allowedImages = 0
	}
	leftImages := allowedImages
	leftBytes := bytesLimit
	leftLines := linesLimit
	var content []ContentBlock
	var cut string
	for _, block := range exp.Content {
		if block.Type == "image" {
			if leftImages > 0 {
				content = append(content, block)
				leftImages--
			} else {
				cut = ImagesCutMessage
			}
			continue
		}
		trimmed, usedBytes, usedLines := CutText(block.Text, leftLines, leftBytes)
		if trimmed != "" {
			content = append(content, TextBlock(trimmed))
		}
		leftBytes -= usedBytes
		leftLines -= usedLines
		if trimmed != block.Text {
			cut = TextCutMessage
		}
	}
	return content, allowedImages - leftImages, cut
}

// CutText truncates text to at most lines lines and bytes UTF-8 bytes without splitting a rune
// (expansion.ts:412).
func CutText(text string, lines, bytes int) (trimmed string, byteCount int, lineCount int) {
	if lines <= 0 || bytes <= 0 {
		return "", 0, 0
	}
	end := 0
	size := 0
	count := 1
	for i, r := range text {
		width := utf8.RuneLen(r)
		if width < 0 {
			width = 1
		}
		if size+width > bytes {
			break
		}
		if r == '\n' {
			if count == lines {
				break
			}
			count++
		}
		size += width
		end = i + width
	}
	if end == 0 {
		return "", 0, 0
	}
	return text[:end], size, count
}
