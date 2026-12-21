package transcript

// The figures below the composer, derived from a conversation's committed state (apps/p4/plugins/transcript/conversation-figures.ts):
// how full the context is, the newest request's usage (prompt by source and answer cost), and what the conversation
// spent across every bucket of its ledger.

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"unicode/utf16"
)

// UsageCost is the cost breakdown in dollars of a Usage value.
type UsageCost struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cacheRead"`
	CacheWrite float64 `json:"cacheWrite"`
	Total      float64 `json:"total"`
}

// Usage is pi-ai's Usage: tokens by kind and their cost in dollars.
type Usage struct {
	Input       float64   `json:"input"`
	Output      float64   `json:"output"`
	CacheRead   float64   `json:"cacheRead"`
	CacheWrite  float64   `json:"cacheWrite"`
	TotalTokens float64   `json:"totalTokens"`
	Cost        UsageCost `json:"cost"`
}

// UsageLedger is a conversation's spend ledger (Durable's UsageState): models' responses and tools' results summed per key.
type UsageLedger struct {
	Models map[string]Usage `json:"models"`
	Tools  map[string]Usage `json:"tools"`
}

// ConversationFigures holds the derived figures of a conversation.
type ConversationFigures struct {
	// Context is the context's size in tokens: 0 before anything was said.
	Context int
	// Last is the newest request's usage; nil before the first answer reported a prompt.
	Last *Usage
	// Spent is what the conversation spent across all ledger buckets; nil when no ledger is given.
	Spent *Usage
}

// ConversationFiguresOf computes the figures of a conversation from its committed transcript items and optional ledger.
func ConversationFiguresOf(items []TranscriptItem, ledger *UsageLedger) ConversationFigures {
	var spent *Usage
	if ledger != nil {
		spent = figSpentOf(ledger)
	}
	return ConversationFigures{
		Context: figContextOf(items),
		Last:    figNewestRequest(items),
		Spent:   spent,
	}
}

// CacheHitRate returns the share of usage's prompt read from the cache (0 to 1), or (0, false) for an empty prompt.
func CacheHitRate(usage Usage) (float64, bool) {
	prompt := PromptOf(usage)
	if prompt == 0 {
		return 0, false
	}
	return usage.CacheRead / prompt, true
}

// PromptOf returns a usage's prompt tokens: input + cacheRead + cacheWrite.
func PromptOf(usage Usage) float64 {
	return usage.Input + usage.CacheRead + usage.CacheWrite
}

const (
	figCharsPerToken = 3.5
	figImageChars    = 4800
)

func figExcludedStopReason(reason string) bool {
	return reason == "aborted" || reason == "error" || reason == "deferred"
}

func figContextOf(items []TranscriptItem) int {
	after := 0
	for index := len(items) - 1; index >= 0; index-- {
		item := items[index]
		if item.Kind != ItemEntry || item.Entry == nil {
			break
		}
		messages := figContributed(item.Entry.Model)
		if item.Entry.Head != 0 {
			return after + figEstimate(messages) + figKeptOf(items, index, item.Entry.Head)
		}
		measured := -1
		var measuredTokens float64
		for i := len(messages) - 1; i >= 0; i-- {
			msg := messages[i]
			if Str(msg["role"]) == "assistant" {
				if u, ok := figUsageOf(msg["usage"]); ok {
					if ct := figContextTokens(u); ct > 0 {
						measured = i
						measuredTokens = ct
						break
					}
				}
			}
		}
		if measured != -1 {
			return int(measuredTokens) + figEstimate(messages[measured+1:]) + after
		}
		after += figEstimate(messages)
	}
	return after
}

func figContributed(messages []JSONObject) []JSONObject {
	if len(messages) == 0 {
		return nil
	}
	hasExcluded := false
	for _, msg := range messages {
		if Str(msg["role"]) == "assistant" && figExcludedStopReason(Str(msg["stopReason"])) {
			hasExcluded = true
			break
		}
	}
	if !hasExcluded {
		return messages
	}
	out := make([]JSONObject, 0, len(messages))
	for _, msg := range messages {
		if Str(msg["role"]) != "assistant" || !figExcludedStopReason(Str(msg["stopReason"])) {
			out = append(out, msg)
		}
	}
	return out
}

func figNewestRequest(items []TranscriptItem) *Usage {
	for index := len(items) - 1; index >= 0; index-- {
		item := items[index]
		if item.Kind != ItemEntry || item.Entry == nil {
			break
		}
		messages := item.Entry.Model
		for i := len(messages) - 1; i >= 0; i-- {
			msg := messages[i]
			if Str(msg["role"]) == "assistant" {
				if u, ok := figUsageOf(msg["usage"]); ok && PromptOf(u) > 0 {
					return &u
				}
			}
		}
	}
	return nil
}

func figKeptOf(items []TranscriptItem, marker int, head int64) int {
	tokens := 0
	for index := marker - 1; index >= 0; index-- {
		item := items[index]
		if item.Kind != ItemEntry || item.Entry == nil || item.Entry.ID < head {
			break
		}
		if item.Entry.Head == 0 {
			tokens += figEstimate(figContributed(item.Entry.Model))
		}
	}
	return tokens
}

func figContextTokens(u Usage) float64 {
	if u.TotalTokens != 0 {
		return u.TotalTokens
	}
	return u.Input + u.Output + u.CacheRead + u.CacheWrite
}

func figEstimate(messages []JSONObject) int {
	tokens := 0
	for _, msg := range messages {
		tokens += figMessageTokens(msg)
	}
	return tokens
}

func figMessageTokens(msg JSONObject) int {
	switch Str(msg["role"]) {
	case "system":
		return figTokensOf(figStrLen(figSystemText(msg))) +
			figToolsTokens(msg["toolsAdded"]) +
			figToolsTokens(msg["toolsRemoved"])
	case "user", "toolResult":
		return figTokensOf(figContentChars(msg["content"]))
	case "assistant":
		chars := 0
		for _, block := range figBlockSlice(msg["content"]) {
			switch Str(block["type"]) {
			case "text":
				chars += figStrLen(Str(block["text"]))
			case "thinking":
				chars += figStrLen(Str(block["thinking"]))
			default:
				chars += figStrLen(Str(block["name"])) + figStrLen(figJSONOf(block["arguments"]))
			}
		}
		return figTokensOf(chars)
	default:
		return 0
	}
}

func figTokensOf(chars int) int {
	return int(math.Ceil(float64(chars) / figCharsPerToken))
}

func figSystemText(msg JSONObject) string {
	var content string
	if s, ok := msg["content"].(string); ok {
		content = s
	} else {
		blocks := figBlockSlice(msg["content"])
		texts := make([]string, 0, len(blocks))
		for _, block := range blocks {
			texts = append(texts, Str(block["text"]))
		}
		content = strings.Join(texts, "\n")
	}
	var parts []string
	if len(content) > 0 {
		parts = append(parts, content)
	}
	if sections, ok := msg["sections"].(map[string]any); ok && len(sections) > 0 {
		keys := make([]string, 0, len(sections))
		for k := range sections {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s, ok := sections[k].(string); ok && len(s) > 0 {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

func figToolsTokens(tools any) int {
	if tools == nil {
		return 0
	}
	switch list := tools.(type) {
	case []any:
		if len(list) == 0 {
			return 0
		}
	case []JSONObject:
		if len(list) == 0 {
			return 0
		}
	}
	return figTokensOf(figStrLen(figJSONOf(tools)))
}

func figJSONOf(value any) string {
	if value == nil {
		return "null"
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return "[unserializable]"
	}
	// json.Encoder.Encode appends a trailing newline.
	return strings.TrimSuffix(buf.String(), "\n")
}

func figContentChars(content any) int {
	if s, ok := content.(string); ok {
		return figStrLen(s)
	}
	chars := 0
	for _, block := range figBlockSlice(content) {
		if Str(block["type"]) == "text" {
			if held, ok := figHeldChars(block); ok {
				chars += held
			} else {
				chars += figStrLen(Str(block["text"]))
			}
		} else {
			chars += figImageChars
		}
	}
	return chars
}

func figHeldChars(block JSONObject) (int, bool) {
	held, ok := block["emptied"].(map[string]any)
	if !ok || held == nil {
		return 0, false
	}
	t, hasType := held["type"]
	if !hasType {
		return 0, false
	}
	if Str(t) == "image" {
		return figImageChars, true
	}
	if charsVal, hasChars := held["chars"]; hasChars && IsNumber(charsVal) {
		return int(Num(charsVal)), true
	}
	return 0, false
}

func figSpentOf(ledger *UsageLedger) *Usage {
	var sum Usage
	for _, bucket := range []map[string]Usage{ledger.Models, ledger.Tools} {
		for _, usage := range bucket {
			sum.Input += usage.Input
			sum.Output += usage.Output
			sum.CacheRead += usage.CacheRead
			sum.CacheWrite += usage.CacheWrite
			sum.TotalTokens += usage.TotalTokens
			sum.Cost.Input += usage.Cost.Input
			sum.Cost.Output += usage.Cost.Output
			sum.Cost.CacheRead += usage.Cost.CacheRead
			sum.Cost.CacheWrite += usage.Cost.CacheWrite
			sum.Cost.Total += usage.Cost.Total
		}
	}
	return &sum
}

func figUsageOf(v any) (Usage, bool) {
	switch u := v.(type) {
	case Usage:
		return u, true
	case *Usage:
		if u == nil {
			return Usage{}, false
		}
		return *u, true
	case map[string]any:
		out := Usage{
			Input:       Num(u["input"]),
			Output:      Num(u["output"]),
			CacheRead:   Num(u["cacheRead"]),
			CacheWrite:  Num(u["cacheWrite"]),
			TotalTokens: Num(u["totalTokens"]),
		}
		if c, ok := u["cost"].(map[string]any); ok {
			out.Cost = UsageCost{
				Input:      Num(c["input"]),
				Output:     Num(c["output"]),
				CacheRead:  Num(c["cacheRead"]),
				CacheWrite: Num(c["cacheWrite"]),
				Total:      Num(c["total"]),
			}
		}
		return out, true
	default:
		return Usage{}, false
	}
}

func figBlockSlice(v any) []JSONObject {
	switch list := v.(type) {
	case []JSONObject:
		return list
	case []any:
		out := make([]JSONObject, 0, len(list))
		for _, raw := range list {
			if m, ok := raw.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func figStrLen(s string) int {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return len(s)
	}
	return len(utf16.Encode([]rune(s)))
}
