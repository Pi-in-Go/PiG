package agent

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

func imageCount(msgs []ai.Message) (images int, text []string) {
	for _, msg := range msgs {
		switch m := msg.(type) {
		case ai.UserMessage:
			if blocks, ok := m.Content.(ai.UserContentBlocks); ok {
				for _, b := range blocks {
					switch b := b.(type) {
					case ai.ImageContent:
						images++
					case ai.TextContent:
						text = append(text, b.Text)
					}
				}
			}
		case ai.ToolResultMessage:
			for _, b := range m.Content {
				switch b := b.(type) {
				case ai.ImageContent:
					images++
				case ai.TextContent:
					text = append(text, b.Text)
				}
			}
		}
	}
	return images, text
}

// Pi #10162: a long run that reads many images sends every image on each request until the provider answers
// "Too many images in request: 31 > 30". The catalog and models.json carry inputLimits.images.maxPerRequest but nothing enforced it.
// PiG (D137) keeps the newest images and replaces the older ones with a text placeholder.
func TestLimitImagesPerRequestKeepsTheNewestImages(t *testing.T) {
	img := func(n int) ai.ImageContent { return ai.ImageContent{Data: fmt.Sprint("img", n), MimeType: "image/png"} }
	history := []ai.Message{
		ai.UserMessage{Content: ai.UserContentBlocks{ai.TextContent{Text: "look"}, img(1)}},
		ai.ToolResultMessage{ToolCallID: "a", ToolName: "read", Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "Read image"}, img(2)}},
		ai.ToolResultMessage{ToolCallID: "b", ToolName: "read", Content: []ai.ToolResultMessageContent{img(3), img(4)}},
		ai.UserMessage{Content: ai.UserText("plain")},
	}
	model := &ai.Model{InputLimits: &ai.ModelInputLimits{Images: &ai.ModelImageInputLimits{MaxPerRequest: 2}}}
	got := limitImagesPerRequest(history, model)
	if images, _ := imageCount(got); images != 2 {
		t.Fatalf("images after limit = %d, want 2", images)
	}
	if last := got[2].(ai.ToolResultMessage); len(last.Content) != 2 || last.Content[0].(ai.ImageContent).Data != "img3" || last.Content[1].(ai.ImageContent).Data != "img4" {
		t.Errorf("newest images were not kept: %+v", last.Content)
	}
	if first := got[0].(ai.UserMessage).Content.(ai.UserContentBlocks); len(first) != 2 || first[1].(ai.TextContent).Text != imageOmittedPlaceholder(2) {
		t.Errorf("oldest image was not replaced in place: %+v", first)
	}
	if images, _ := imageCount(history); images != 4 {
		t.Errorf("the caller's history was mutated: %d images", images)
	}
	for _, unlimited := range []*ai.Model{nil, {}, {InputLimits: &ai.ModelInputLimits{}}, {InputLimits: &ai.ModelInputLimits{Images: &ai.ModelImageInputLimits{}}}} {
		if images, _ := imageCount(limitImagesPerRequest(history, unlimited)); images != 4 {
			t.Errorf("model %+v without a limit lost images: %d", unlimited, images)
		}
	}
	if images, _ := imageCount(limitImagesPerRequest(history, &ai.Model{InputLimits: &ai.ModelInputLimits{Images: &ai.ModelImageInputLimits{MaxPerRequest: 4}}})); images != 4 {
		t.Errorf("a request at the limit lost images: %d", images)
	}
}

func imageProjectionTokens(msgs []ai.Message) []string {
	var out []string
	add := func(block ai.ContentBlock) {
		switch b := block.(type) {
		case ai.ImageContent:
			out = append(out, "I:"+b.Data+"/"+b.MimeType)
		case ai.TextContent:
			out = append(out, "T:"+b.Text)
		default:
			out = append(out, fmt.Sprintf("unexpected %T", b))
		}
	}
	for _, msg := range msgs {
		switch m := msg.(type) {
		case ai.UserMessage:
			if text, ok := m.Content.(ai.UserText); ok {
				out = append(out, "U:"+string(text))
				continue
			}
			out = append(out, "user[")
			for _, b := range m.Content.(ai.UserContentBlocks) {
				add(b)
			}
		case ai.ToolResultMessage:
			out = append(out, m.ToolName+":"+m.ToolCallID+"[")
			for _, b := range m.Content {
				add(b)
			}
		case ai.AssistantMessage:
			out = append(out, "assistant[")
			for _, b := range m.Content {
				add(b)
			}
		}
		out = append(out, "]")
	}
	return out
}

func TestLimitImagesPerRequestProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(137, 10162))
	seq := 0
	nextText := func() ai.TextContent { seq++; return ai.TextContent{Text: fmt.Sprintf("t%d", seq)} }
	nextImg := func() ai.ImageContent {
		seq++
		return ai.ImageContent{Data: fmt.Sprintf("img%d", seq), MimeType: "image/png"}
	}
	for tc := range 40 {
		msgs := make([]ai.Message, 0, 8)
		for range 1 + rng.IntN(8) {
			switch rng.IntN(6) {
			case 0:
				blocks := make(ai.UserContentBlocks, 0, 4)
				for range rng.IntN(5) {
					if rng.IntN(2) == 0 {
						blocks = append(blocks, nextImg())
					} else {
						blocks = append(blocks, nextText())
					}
				}
				msgs = append(msgs, ai.UserMessage{Content: blocks})
			case 1:
				blocks := make([]ai.ToolResultMessageContent, 0, 4)
				for range rng.IntN(5) {
					if rng.IntN(2) == 0 {
						blocks = append(blocks, nextImg())
					} else {
						blocks = append(blocks, nextText())
					}
				}
				msgs = append(msgs, ai.ToolResultMessage{ToolCallID: fmt.Sprintf("c%d", len(msgs)), ToolName: "read", Content: blocks})
			case 2:
				msgs = append(msgs, ai.UserMessage{Content: ai.UserText(fmt.Sprintf("u%d", len(msgs)))})
			case 3:
				msgs = append(msgs, ai.AssistantMessage{Content: []ai.AssistantContentBlock{nextText()}})
			case 4:
				if len(msgs) > 0 {
					msgs = append(msgs, msgs[rng.IntN(len(msgs))])
				} else {
					msgs = append(msgs, ai.UserMessage{Content: ai.UserContentBlocks{nextImg(), nextText(), nextImg()}})
				}
			case 5:
				msgs = append(msgs, ai.ToolResultMessage{
					ToolCallID: fmt.Sprintf("m%d", len(msgs)),
					ToolName:   "read",
					Content:    []ai.ToolResultMessageContent{nextText(), nextImg(), nextImg(), nextText(), nextImg()},
				})
			}
		}
		orig := imageProjectionTokens(msgs)
		total := 0
		for _, tok := range orig {
			if strings.HasPrefix(tok, "I:") {
				total++
			}
		}
		for _, limit := range []int{-2, 0, 1, 2, 3, total - 1, total, total + 1} {
			model := &ai.Model{InputLimits: &ai.ModelInputLimits{Images: &ai.ModelImageInputLimits{MaxPerRequest: limit}}}
			got := imageProjectionTokens(limitImagesPerRequest(msgs, model))
			want := slices.Clone(orig)
			if limit > 0 && total > limit {
				drop, ph := total-limit, fmt.Sprintf("T:[image omitted: this model accepts at most %d images per request]", limit)
				for i, tok := range want {
					if drop > 0 && strings.HasPrefix(tok, "I:") {
						want[i] = ph
						drop--
					}
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("case %d limit %d:\ngot  %v\nwant %v", tc, limit, got, want)
			}
			if !slices.Equal(imageProjectionTokens(msgs), orig) {
				t.Fatalf("case %d limit %d mutated input", tc, limit)
			}
		}
		if !slices.Equal(imageProjectionTokens(limitImagesPerRequest(msgs, nil)), orig) || !slices.Equal(imageProjectionTokens(msgs), orig) {
			t.Fatalf("case %d nil model changed or mutated input", tc)
		}
	}
}

func BenchmarkLimitImagesPerRequest(b *testing.B) {
	model := &ai.Model{InputLimits: &ai.ModelInputLimits{Images: &ai.ModelImageInputLimits{MaxPerRequest: 20}}}
	img := func(n int) ai.ImageContent {
		return ai.ImageContent{Data: fmt.Sprintf("img-%d", n), MimeType: "image/png"}
	}

	noImage := make([]ai.Message, 0, 36)
	for i := range 12 {
		noImage = append(noImage,
			ai.UserMessage{Content: ai.UserContentBlocks{ai.TextContent{Text: fmt.Sprintf("prompt %d", i)}}},
			ai.AssistantMessage{Content: []ai.AssistantContentBlock{ai.TextContent{Text: "reply"}}},
			ai.ToolResultMessage{ToolCallID: fmt.Sprintf("t%d", i), ToolName: "read", Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "tool output"}}},
		)
	}

	within := make([]ai.Message, 0, 12)
	for i := range 4 {
		within = append(within,
			ai.UserMessage{Content: ai.UserContentBlocks{ai.TextContent{Text: "inspect"}, img(i * 3)}},
			ai.AssistantMessage{Content: []ai.AssistantContentBlock{ai.TextContent{Text: "checking"}}},
			ai.ToolResultMessage{ToolCallID: fmt.Sprintf("w%d", i), ToolName: "read", Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "result"}, img(i*3 + 1), img(i*3 + 2)}},
		)
	}

	over := make([]ai.Message, 0, 37)
	largeBlocks := make([]ai.ToolResultMessageContent, 0, 24)
	largeText := strings.Repeat("log line\n", 128)
	for i := range 12 {
		largeBlocks = append(largeBlocks, ai.TextContent{Text: largeText}, img(100+i))
	}
	over = append(over, ai.ToolResultMessage{ToolCallID: "large", ToolName: "read", Content: largeBlocks})
	for i := range 12 {
		over = append(over,
			ai.UserMessage{Content: ai.UserContentBlocks{ai.TextContent{Text: "compare"}, img(i * 2)}},
			ai.AssistantMessage{Content: []ai.AssistantContentBlock{ai.TextContent{Text: "noted"}}},
			ai.ToolResultMessage{ToolCallID: fmt.Sprintf("o%d", i), ToolName: "read", Content: []ai.ToolResultMessageContent{ai.TextContent{Text: "capture"}, img(i*2 + 1)}},
		)
	}

	for _, tc := range []struct {
		name string
		msgs []ai.Message
	}{
		{name: "no_image", msgs: noImage},
		{name: "within", msgs: within},
		{name: "over", msgs: over},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			var out []ai.Message
			for b.Loop() {
				out = limitImagesPerRequest(tc.msgs, model)
			}
			if len(out) != len(tc.msgs) {
				b.Fatalf("len(out) = %d, want %d", len(out), len(tc.msgs))
			}
		})
	}
}
