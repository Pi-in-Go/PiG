package mentions

import (
	"testing"
)

func TestExtractAtTrigger(t *testing.T) {
	// Bare @ at start
	m, ok := ExtractAtTrigger("@", 1)
	if !ok || m.Query != "" || m.Start != 0 || m.End != 1 {
		t.Fatalf("bare @: got (%+v, %v)", m, ok)
	}

	// Query after space
	text := "hello @src/ap"
	m, ok = ExtractAtTrigger(text, len(text))
	if !ok || m.Query != "src/ap" || m.Start != 6 || m.End != len(text) {
		t.Fatalf("after space: got (%+v, %v)", m, ok)
	}

	// Allows up to 2 single spaces (e.g. "@Anna Smith")
	multi := "hi @Anna Marie Smith"
	m, ok = ExtractAtTrigger(multi, len(multi))
	if !ok || m.Query != "Anna Marie Smith" {
		t.Fatalf("two spaces: got (%+v, %v)", m, ok)
	}

	// Third space closes trigger
	tooMany := "hi @Anna Marie Smith Jr"
	if _, ok := ExtractAtTrigger(tooMany, len(tooMany)); ok {
		t.Fatalf("expected 3 spaces to close trigger")
	}

	// Double space closes trigger
	doubleSpace := "hi @Anna  Smith"
	if _, ok := ExtractAtTrigger(doubleSpace, len(doubleSpace)); ok {
		t.Fatalf("expected double space to close trigger")
	}

	// Leading space right after @ does not trigger
	if _, ok := ExtractAtTrigger("@ foo", 5); ok {
		t.Fatalf("expected space right after @ to not trigger")
	}

	// Email address does not trigger
	if _, ok := ExtractAtTrigger("user@example.com", 16); ok {
		t.Fatalf("expected email @ to not trigger")
	}

	// Stop punctuation terminates query
	if _, ok := ExtractAtTrigger("@foo,bar", 8); ok {
		t.Fatalf("expected comma to terminate trigger")
	}

	// UTF-16 offsets with non-BMP emoji before trigger
	emojiText := "😀 @app"
	m, ok = ExtractAtTrigger(emojiText, len(emojiText))
	if !ok || m.UTF16Start != 3 || m.UTF16End != 7 {
		t.Fatalf("UTF16 offsets: got (%+v, %v), want UTF16Start=3 UTF16End=7", m, ok)
	}

	// ReplaceTriggerSpan
	replaced, cursor := ReplaceTriggerSpan(text, m2Must(t, text, len(text)), "@src/app.ts ")
	if replaced != "hello @src/app.ts " || cursor != len(replaced) {
		t.Fatalf("ReplaceTriggerSpan = (%q, %d)", replaced, cursor)
	}
}

func m2Must(t *testing.T, text string, pos int) TriggerMatch {
	t.Helper()
	m, ok := ExtractAtTrigger(text, pos)
	if !ok {
		t.Fatalf("expected trigger in %q at %d", text, pos)
	}
	return m
}

func TestTokenizeMentions(t *testing.T) {
	tokens := TokenizeMentions("hi @Leo and @src/app.ts, skip user@example.com!")
	if len(tokens) != 2 {
		t.Fatalf("got %d tokens: %+v", len(tokens), tokens)
	}
	if tokens[0].Label != "Leo" || tokens[1].Label != "src/app.ts" {
		t.Fatalf("unexpected tokens: %+v", tokens)
	}
}

func TestNamedMentionIndex(t *testing.T) {
	idx := NewNamedMentionIndex()
	idx.Add([]SourceItem{
		{Key: "f1", Label: "src/"},
		{Key: "f2", Label: "/home/anna/notes/", Typed: "../notes/"},
		{Key: "p1", Label: "Anna"},
		{Key: "p2", Label: "Anna Smith"},
		{Key: "dup1", Label: "dup"},
		{Key: "dup2", Label: "dup"},
	})

	if item, ok := idx.NamedBy("src/"); !ok || item.Key != "f1" {
		t.Fatalf("exact folder match failed: %+v, %v", item, ok)
	}
	if item, ok := idx.NamedBy("src"); !ok || item.Key != "f1" {
		t.Fatalf("bare folder match failed: %+v, %v", item, ok)
	}
	if item, ok := idx.NamedBy("../notes"); !ok || item.Key != "f2" {
		t.Fatalf("typed bare folder match failed: %+v, %v", item, ok)
	}
	if _, ok := idx.NamedBy("dup"); ok {
		t.Fatalf("expected ambiguous text to return false")
	}
	if _, ok := idx.NamedAtSpace("Anna "); ok {
		t.Fatalf("expected Anna  not to resolve while Anna Smith exists")
	}
	if item, ok := idx.NamedAtSpace("Anna Smith "); !ok || item.Key != "p2" {
		t.Fatalf("expected Anna Smith  to resolve: %+v, %v", item, ok)
	}
}
