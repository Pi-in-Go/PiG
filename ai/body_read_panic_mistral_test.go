//go:build !pig_strip_mistral_conversations

package ai

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Regression test for issue #759 on the Mistral provider's unobserved body reader: a body whose Read panics must terminate the stream with an ordinary error, close the body, and leave the client usable.
func TestMistralBodyReadPanicContained(t *testing.T) {
	transcript := NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("hello")}}})
	okSSE := "data: {\"id\":\"resp_ok\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":1,\"total_tokens\":11}}\n\n" +
		"data: [DONE]\n\n"
	for _, mode := range []struct {
		name   string
		prefix string
	}{
		{name: "first-read", prefix: ""},
		{name: "mid-stream-events", prefix: "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"partial\"}}]}\n\n"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			panicBody := newIssue759PanicBody(mode.prefix, "body read")
			okBody := newIssue759ClosingBody(okSSE)
			transport := &issue759SequencedTransport{bodies: []io.ReadCloser{panicBody, okBody}}
			provider := &mistralProvider{
				cfg:    MistralConfig{APIKey: "test", Model: "mistral-large-latest", ProviderID: "mistral", BaseURL: "http://panic-test.invalid"},
				client: &http.Client{Transport: transport},
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			firstStream, err := provider.Stream(ctx, transcript, StreamOptions{MaxRetries: new(0)})
			if err != nil {
				t.Fatalf("first Stream() error = %v", err)
			}
			firstEvents := slices.Collect(firstStream.Events(ctx))
			firstResult, err := firstStream.ResultContext(ctx)
			if err != nil {
				t.Fatalf("first ResultContext() error = %v", err)
			}
			if firstResult.StopReason != StopReasonError {
				t.Fatalf("first StopReason = %q, want %q (error=%q)", firstResult.StopReason, StopReasonError, firstResult.ErrorMessage)
			}
			if !strings.Contains(firstResult.ErrorMessage, "body read panicked: body read") {
				t.Fatalf("first ErrorMessage = %q, want panic message", firstResult.ErrorMessage)
			}
			if len(firstEvents) == 0 {
				t.Fatal("first stream emitted no events")
			}
			errEv, ok := firstEvents[len(firstEvents)-1].(ErrorEvent)
			if !ok || errEv.Reason != StopReasonError || errEv.Error != firstResult {
				t.Fatalf("first terminal event = %#v, want ErrorEvent referencing result", firstEvents[len(firstEvents)-1])
			}
			waitBodyClosed(t, panicBody.closed, "panicking")

			secondStream, err := provider.Stream(ctx, transcript, StreamOptions{MaxRetries: new(0)})
			if err != nil {
				t.Fatalf("second Stream() error = %v", err)
			}
			secondEvents := slices.Collect(secondStream.Events(ctx))
			secondResult, err := secondStream.ResultContext(ctx)
			if err != nil {
				t.Fatalf("second ResultContext() error = %v", err)
			}
			if secondResult.StopReason != StopReasonStop || secondResult.ErrorMessage != "" {
				t.Fatalf("second result = stop %q error %q, want stop with no error", secondResult.StopReason, secondResult.ErrorMessage)
			}
			assertAssistantText(t, secondResult, "ok")
			if len(secondEvents) == 0 {
				t.Fatal("second stream emitted no events")
			}
			doneEv, ok := secondEvents[len(secondEvents)-1].(DoneEvent)
			if !ok || doneEv.Reason != StopReasonStop || doneEv.Message != secondResult {
				t.Fatalf("second terminal event = %#v, want DoneEvent referencing result", secondEvents[len(secondEvents)-1])
			}
			waitBodyClosed(t, okBody.closed, "second")

			if got := transport.calls.Load(); got != 2 {
				t.Fatalf("RoundTrip called %d times, want 2", got)
			}
		})
	}
}
