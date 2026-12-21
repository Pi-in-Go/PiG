package transcript

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

type figTestBuilder struct {
	id int64
}

func (b *figTestBuilder) entry(kind string, model []JSONObject, head int64) TranscriptItem {
	b.id++
	return TranscriptItem{
		Kind: ItemEntry,
		Entry: &EntryRecord{
			ID:    b.id,
			Head:  head,
			Kind:  kind,
			Model: model,
		},
	}
}

func figTestUsage(cacheRead, cacheWrite, input, output, total float64) Usage {
	return Usage{
		Input:       input,
		Output:      output,
		CacheRead:   cacheRead,
		CacheWrite:  cacheWrite,
		TotalTokens: input + output + cacheRead + cacheWrite,
		Cost:        UsageCost{Total: total},
	}
}

func figTestText(chars int) string {
	return strings.Repeat("x", chars)
}

func (b *figTestBuilder) user(chars int) TranscriptItem {
	return b.entry(KindUser, []JSONObject{
		{"role": "user", "content": figTestText(chars), "timestamp": b.id + 1},
	}, 0)
}

func (b *figTestBuilder) answer(spent Usage, chars int, stopReason string) TranscriptItem {
	if stopReason == "" {
		stopReason = "stop"
	}
	return b.entry(KindAssistant, []JSONObject{
		{
			"role":       "assistant",
			"content":    []JSONObject{{"type": "text", "text": figTestText(chars)}},
			"usage":      spent,
			"stopReason": stopReason,
			"timestamp":  b.id + 1,
		},
	}, 0)
}

func (b *figTestBuilder) result(chars int) TranscriptItem {
	return b.entry(KindToolResult, []JSONObject{
		{
			"role":       "toolResult",
			"toolCallId": "c",
			"toolName":   "read",
			"content":    []JSONObject{{"type": "text", "text": figTestText(chars)}},
		},
	}, 0)
}

func TestConversationFiguresContextSize(t *testing.T) {
	none := figTestUsage(0, 0, 0, 0, 0)

	t.Run("empty transcript", func(t *testing.T) {
		got := ConversationFiguresOf(nil, nil)
		if got.Context != 0 || got.Last != nil || got.Spent != nil {
			t.Fatalf("got %#v, want zero figures", got)
		}
	})

	t.Run("before first answer estimates at 3.5 chars per token rounded up", func(t *testing.T) {
		b := &figTestBuilder{}
		got := ConversationFiguresOf([]TranscriptItem{b.user(7), b.user(8)}, nil).Context
		if got != 2+3 {
			t.Fatalf("got %d, want 5", got)
		}
	})

	t.Run("newest measured request plus estimates after it", func(t *testing.T) {
		b := &figTestBuilder{}
		items := []TranscriptItem{
			b.user(70),
			b.answer(figTestUsage(900, 50, 10, 40, 0), 7, ""),
			b.result(35),
			b.result(7),
		}
		if got := ConversationFiguresOf(items, nil).Context; got != 1000+10+2 {
			t.Fatalf("got %d, want 1012", got)
		}
	})

	t.Run("skips excluded stop reasons", func(t *testing.T) {
		b := &figTestBuilder{}
		items := []TranscriptItem{
			b.answer(figTestUsage(500, 0, 0, 0, 0), 7, ""),
			b.user(7),
			b.answer(figTestUsage(900, 0, 0, 0, 0), 70, "aborted"),
		}
		if got := ConversationFiguresOf(items, nil).Context; got != 500+2 {
			t.Fatalf("got %d, want 502", got)
		}
	})

	t.Run("head marker stops before prior measures and estimates kept entries", func(t *testing.T) {
		b := &figTestBuilder{}
		items := []TranscriptItem{
			b.user(7),
			b.answer(figTestUsage(5000, 0, 0, 0, 0), 35, ""),
			b.entry(KindCompaction, []JSONObject{{"role": "user", "content": figTestText(70), "timestamp": 3}}, 1),
			b.user(14),
		}
		if got := ConversationFiguresOf(items, nil).Context; got != 4+20+2+10 {
			t.Fatalf("got %d, want 36", got)
		}
	})

	t.Run("ends at earlier page or gap", func(t *testing.T) {
		b := &figTestBuilder{}
		items := []TranscriptItem{{Kind: ItemEarlier}, b.user(7), b.user(7)}
		if got := ConversationFiguresOf(items, nil).Context; got != 4 {
			t.Fatalf("got %d, want 4", got)
		}
	})

	t.Run("counts emptied mention expansion as what it held", func(t *testing.T) {
		b := &figTestBuilder{}
		emptied := func(held any) JSONObject {
			return JSONObject{"type": "text", "text": "", "emptied": held}
		}
		input := b.entry("pi.harness.input", []JSONObject{
			{
				"role": "user",
				"content": []JSONObject{
					{"type": "text", "text": figTestText(7)},
					emptied(JSONObject{"type": "text", "chars": 35000}),
					emptied(JSONObject{"type": "image"}),
					emptied(JSONObject{"type": "text", "chars": "many"}),
					emptied("35000"),
				},
				"timestamp": 2,
			},
		}, 0)
		items := []TranscriptItem{b.answer(figTestUsage(1000, 0, 0, 0, 0), 7, ""), input}
		want := 1000 + int(math.Ceil(float64(7+35000+4800)/3.5))
		if got := ConversationFiguresOf(items, nil).Context; got != want {
			t.Fatalf("got %d, want %d", got, want)
		}
	})

	t.Run("counts thinking, tool call name+args, and image as 4800 chars", func(t *testing.T) {
		b := &figTestBuilder{}
		items := []TranscriptItem{
			b.entry(KindAssistant, []JSONObject{
				{
					"role": "assistant",
					"content": []JSONObject{
						{"type": "thinking", "thinking": figTestText(7)},
						{"type": "toolCall", "id": "c", "name": "read", "arguments": JSONObject{"p": "x"}},
					},
					"usage":      none,
					"stopReason": "toolUse",
					"timestamp":  1,
				},
			}, 0),
			b.entry(KindToolResult, []JSONObject{
				{
					"role":       "toolResult",
					"toolCallId": "c",
					"toolName":   "read",
					"content":    []JSONObject{{"type": "image", "data": "", "mimeType": ""}},
				},
			}, 0),
		}
		if got := ConversationFiguresOf(items, nil).Context; got != 6+1372 {
			t.Fatalf("got %d, want %d", got, 6+1372)
		}
	})
}

func TestConversationFiguresNewestRequest(t *testing.T) {
	none := figTestUsage(0, 0, 0, 0, 0)

	t.Run("newest answer with prompt and cache hit rate", func(t *testing.T) {
		b := &figTestBuilder{}
		newest := figTestUsage(990, 5, 5, 20, 0.01)
		items := []TranscriptItem{
			b.answer(figTestUsage(100, 0, 0, 0, 0), 7, ""),
			b.answer(newest, 7, ""),
			b.answer(none, 7, "aborted"),
		}
		got := ConversationFiguresOf(items, nil)
		if got.Last == nil || !reflect.DeepEqual(*got.Last, newest) {
			t.Fatalf("Last = %#v, want %#v", got.Last, newest)
		}
		if p := PromptOf(newest); p != 1000 {
			t.Fatalf("PromptOf = %v, want 1000", p)
		}
		if rate, ok := CacheHitRate(newest); !ok || rate != 0.99 {
			t.Fatalf("CacheHitRate = (%v, %v), want (0.99, true)", rate, ok)
		}
		if _, ok := CacheHitRate(none); ok {
			t.Fatalf("expected CacheHitRate(none) to be false")
		}
	})

	t.Run("found across a compaction", func(t *testing.T) {
		b := &figTestBuilder{}
		measured := figTestUsage(990, 5, 5, 20, 0.01)
		items := []TranscriptItem{
			b.answer(measured, 7, ""),
			b.entry(KindCompaction, []JSONObject{{"role": "user", "content": figTestText(70), "timestamp": 2}}, 1),
		}
		got := ConversationFiguresOf(items, nil)
		if got.Last == nil || !reflect.DeepEqual(*got.Last, measured) {
			t.Fatalf("Last = %#v, want %#v", got.Last, measured)
		}
		if got.Context != 2+20 {
			t.Fatalf("Context = %d, want 22", got.Context)
		}
	})
}

func TestConversationFiguresSpent(t *testing.T) {
	ledger := &UsageLedger{
		Models: map[string]Usage{
			"faux/a": figTestUsage(100, 10, 1, 5, 0.5),
			"faux/b": figTestUsage(50, 0, 2, 1, 0.25),
		},
		Tools: map[string]Usage{
			"generate": figTestUsage(0, 0, 3, 0, 1),
		},
	}
	got := ConversationFiguresOf(nil, ledger).Spent
	if got == nil {
		t.Fatalf("expected non-nil Spent")
	}
	if got.CacheRead != 150 || got.Input != 6 || got.Cost.Total != 1.75 {
		t.Fatalf("Spent = %#v", got)
	}
	if rate, ok := CacheHitRate(*got); !ok || math.Abs(rate-150.0/166.0) > 1e-12 {
		t.Fatalf("CacheHitRate = (%v, %v), want %v", rate, ok, 150.0/166.0)
	}
}

func TestConversationFiguresMatchesDurableEstimateContext(t *testing.T) {
	none := figTestUsage(0, 0, 0, 0, 0)
	cases := []struct {
		name      string
		build     func(b *figTestBuilder) []TranscriptItem
		estimated int
	}{
		{
			name: "inputs only",
			build: func(b *figTestBuilder) []TranscriptItem {
				return []TranscriptItem{b.user(7), b.user(8)}
			},
			estimated: 5,
		},
		{
			name: "a measured answer and results after it",
			build: func(b *figTestBuilder) []TranscriptItem {
				return []TranscriptItem{
					b.user(70),
					b.answer(figTestUsage(900, 50, 10, 40, 0), 7, ""),
					b.result(35),
					b.result(7),
				}
			},
			estimated: 1012,
		},
		{
			name: "a measure without totalTokens",
			build: func(b *figTestBuilder) []TranscriptItem {
				u := figTestUsage(300, 20, 5, 9, 0)
				u.TotalTokens = 0
				return []TranscriptItem{b.answer(u, 7, ""), b.user(10)}
			},
			estimated: 337,
		},
		{
			name: "an aborted answer, left out",
			build: func(b *figTestBuilder) []TranscriptItem {
				return []TranscriptItem{
					b.answer(figTestUsage(500, 0, 0, 0, 0), 7, ""),
					b.user(7),
					b.answer(figTestUsage(900, 0, 0, 0, 0), 70, "aborted"),
				}
			},
			estimated: 502,
		},
		{
			name: "a head marker and the entries it keeps",
			build: func(b *figTestBuilder) []TranscriptItem {
				return []TranscriptItem{
					b.user(7),
					b.answer(figTestUsage(5000, 0, 0, 0, 0), 35, ""),
					b.entry(KindCompaction, []JSONObject{{"role": "user", "content": figTestText(70), "timestamp": 3}}, 1),
					b.user(14),
				}
			},
			estimated: 36,
		},
		{
			name: "thinking, a tool call, an image",
			build: func(b *figTestBuilder) []TranscriptItem {
				return []TranscriptItem{
					b.entry(KindAssistant, []JSONObject{
						{
							"role": "assistant",
							"content": []JSONObject{
								{"type": "thinking", "thinking": figTestText(7)},
								{"type": "text", "text": figTestText(3)},
								{"type": "toolCall", "id": "c", "name": "read", "arguments": JSONObject{"path": "src/index.ts"}},
							},
							"usage":      none,
							"stopReason": "toolUse",
							"timestamp":  1,
						},
					}, 0),
					b.entry(KindToolResult, []JSONObject{
						{
							"role":       "toolResult",
							"toolCallId": "c",
							"toolName":   "read",
							"content": []JSONObject{
								{"type": "text", "text": figTestText(11)},
								{"type": "image", "data": "", "mimeType": "image/png"},
							},
						},
					}, 0),
				}
			},
			estimated: 1386,
		},
		{
			name: "a system message: texts, sections, tools",
			build: func(b *figTestBuilder) []TranscriptItem {
				return []TranscriptItem{
					b.entry(KindSystem, []JSONObject{
						{
							"role": "system",
							"content": []JSONObject{
								{"type": "text", "text": figTestText(5)},
								{"type": "text", "text": figTestText(6)},
							},
							"sections": JSONObject{"a": figTestText(9), "gone": nil, "empty": ""},
							"toolsAdded": []JSONObject{
								{"name": "read", "description": "Reads a file.", "parameters": JSONObject{"type": "object"}},
							},
							"toolsRemoved": []JSONObject{},
							"timestamp":    1,
						},
					}, 0),
					b.user(4),
				}
			},
			estimated: 32,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &figTestBuilder{}
			got := ConversationFiguresOf(tc.build(b), nil).Context
			if got != tc.estimated {
				t.Fatalf("got %d, want %d", got, tc.estimated)
			}
		})
	}
}
