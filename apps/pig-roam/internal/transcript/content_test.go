package transcript

import (
	"reflect"
	"testing"
)

func TestThoughtWords(t *testing.T) {
	t.Run("takes out Markdown markers and blank lines, keeping single line breaks", func(t *testing.T) {
		thinking := "\n## Plan\n\nRead **build.mjs** and `theme.css`, then *fix* the [import](https://x.y/z).\n- run the tests\n> a quote\n\n\n```ts\nconst x = 1;\n```\n"
		want := "Plan\nRead build.mjs and theme.css, then fix the import.\nrun the tests\na quote\nconst x = 1;"
		if got := ThoughtWords(thinking); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("never shows the marker of a span still open as it streams", func(t *testing.T) {
		cases := []struct{ in, want string }{
			{"The **theme", "The theme"},
			{"Read `build.mjs", "Read build.mjs"},
			{"struck ~~out", "struck out"},
		}
		for _, tc := range cases {
			if got := ThoughtWords(tc.in); got != tc.want {
				t.Fatalf("ThoughtWords(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})

	t.Run("keeps words that only look like markers", func(t *testing.T) {
		if got, want := ThoughtWords("snake_case and 2 * 3"), "snake_case and 2 * 3"; got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestContentHelpers(t *testing.T) {
	t.Run("SaidOf strips sender block and trailing mention expansions for input entries", func(t *testing.T) {
		entry := &EntryRecord{
			ID:   1,
			Kind: InputEntryKind,
			Data: map[string]any{
				"author": map[string]any{"kind": "person", "person": "p1", "name": "Ann"},
				"mentions": []any{
					map[string]any{"type": "file", "label": "foo.go", "at": 0, "end": 7, "blocks": 2, "outcome": "expanded"},
				},
			},
		}
		raw := []any{
			map[string]any{"type": "text", "text": "<sender kind=\"person\" name=\"Ann\"/>"},
			map[string]any{"type": "text", "text": "@foo.go look"},
			map[string]any{"type": "image", "ref": "img:abc", "mimeType": "image/png", "width": 10, "height": 20},
			map[string]any{"type": "text", "text": "expanded 1"},
			map[string]any{"type": "text", "text": "expanded 2"},
		}
		said := SaidOf(entry, raw)
		if said.Author == nil || said.Author.Name != "Ann" || said.Author.Person != "p1" {
			t.Fatalf("author = %+v", said.Author)
		}
		if len(said.Mentions) != 1 || said.Mentions[0].Blocks != 2 {
			t.Fatalf("mentions = %+v", said.Mentions)
		}
		if got := TextOf(said.Content); got != "@foo.go look" {
			t.Fatalf("TextOf = %q, want %q", got, "@foo.go look")
		}
		imgs := ImagesOf(said.Content)
		if len(imgs) != 1 || imgs[0].Ref != "img:abc" {
			t.Fatalf("ImagesOf = %+v", imgs)
		}
	})

	t.Run("SaidOf keeps plain user content verbatim", func(t *testing.T) {
		entry := &EntryRecord{
			ID:    2,
			Kind:  KindUser,
			Model: []JSONObject{{"role": "user", "content": "hello", "timestamp": 42}},
		}
		said := SaidOf(entry, ContentOf(entry))
		if said.Author != nil {
			t.Fatalf("expected nil author, got %+v", said.Author)
		}
		if TextOf(said.Content) != "hello" {
			t.Fatalf("TextOf = %q", TextOf(said.Content))
		}
		if EntryTime(entry) != 42 {
			t.Fatalf("EntryTime = %v", EntryTime(entry))
		}
	})

	t.Run("AnswerOf joins text and thinking parts", func(t *testing.T) {
		msg := &AssistantMessage{
			Content: []Part{
				{Type: "thinking", Thinking: "a"},
				{Type: "text", Text: "one"},
				{Type: "thinking", Thinking: "b"},
				{Type: "text", Text: "two"},
			},
		}
		text, thinking := AnswerOf(msg)
		if !reflect.DeepEqual([]string{text, thinking}, []string{"one\n\ntwo", "a\n\nb"}) {
			t.Fatalf("got (%q, %q)", text, thinking)
		}
	})
}
