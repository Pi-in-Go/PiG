package mobilechat

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
)

func openChat(t *testing.T, dir string) *Chat {
	t.Helper()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return c
}

func reply(text string) *ai.AssistantMessage {
	return &ai.AssistantMessage{StopReason: ai.StopReasonStop, Content: []ai.AssistantContentBlock{ai.TextContent{Text: text}}}
}

// Use the initial choices in mobilehost/web/app.js so both requests reach their provider on the released and working catalogs.
const openAIModel = "gpt-4.1-mini"

func TestReopenAndContinue(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	c := openChat(t, dir)
	c.complete = func(_ context.Context, model *ai.Model, req ai.Context, opts ...ai.StreamOptions) (*ai.AssistantMessage, error) {
		if model.ID != openAIModel || model.ProviderMeta.ProviderID != "openai" || opts[0].APIKey != "first-key" || len(req.Messages) != 1 {
			t.Fatal("bad first request")
		}
		return reply("Paris"), nil
	}
	got, err := c.Send(ctx, "openai", openAIModel, "first-key", "Capital of France?")
	if err != nil || got != (Message{"assistant", "Paris"}) {
		t.Fatalf("first reply: %+v, %v", got, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}

	c = openChat(t, dir)
	c.complete = func(_ context.Context, model *ai.Model, req ai.Context, opts ...ai.StreamOptions) (*ai.AssistantMessage, error) {
		if model.ID != "claude-sonnet-4-6" || opts[0].APIKey != "second-key" || len(req.Messages) != 3 || req.Messages[1].MessageRole() != "assistant" {
			t.Fatal("missing prior exchange or wrong provider request")
		}
		return reply("Rome"), nil
	}
	if _, err := c.Send(ctx, "anthropic", "claude-sonnet-4-6", "second-key", "And Italy?"); err != nil {
		t.Fatal(err)
	}
	want := []Message{{"user", "Capital of France?"}, {"assistant", "Paris"}, {"user", "And Italy?"}, {"assistant", "Rome"}}
	history, err := c.History(ctx)
	if err != nil || !slices.Equal(history, want) {
		t.Fatalf("history: %+v, %v", history, err)
	}
}

func TestNoPartialTurns(t *testing.T) {
	c := openChat(t, t.TempDir())
	var reached bool
	c.complete = func(context.Context, *ai.Model, ai.Context, ...ai.StreamOptions) (*ai.AssistantMessage, error) {
		reached = true
		return &ai.AssistantMessage{StopReason: ai.StopReasonError, ErrorMessage: "rejected secret-key"}, nil
	}
	if _, err := c.Send(t.Context(), "openai", openAIModel, "secret-key", "hi"); !reached || err == nil || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("unsafe provider failure: %v", err)
	}
	started := make(chan struct{})
	c.complete = func(ctx context.Context, _ *ai.Model, _ ai.Context, _ ...ai.StreamOptions) (*ai.AssistantMessage, error) {
		close(started)
		<-ctx.Done()
		return reply("late answer"), nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := c.Send(ctx, "openai", openAIModel, "key", "wait"); done <- err }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("send exited early: %v", err)
	}
	queued, stop := context.WithCancel(t.Context())
	stop()
	if _, err := c.Send(queued, "openai", openAIModel, "key", "queued"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if history, err := c.History(t.Context()); err != nil || len(history) != 0 {
		t.Fatalf("partial transcript: %+v, %v", history, err)
	}
}
