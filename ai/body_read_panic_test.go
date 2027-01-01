package ai

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type issue759PanicBody struct {
	prefix    string
	sentChunk bool
	panicVal  any
	closeOnce sync.Once
	closed    chan struct{}
}

func newIssue759PanicBody(prefix string, panicVal any) *issue759PanicBody {
	return &issue759PanicBody{prefix: prefix, panicVal: panicVal, closed: make(chan struct{})}
}

func (b *issue759PanicBody) Read(p []byte) (int, error) {
	if b.prefix != "" && !b.sentChunk {
		b.sentChunk = true
		return copy(p, b.prefix), nil
	}
	panic(b.panicVal)
}

func (b *issue759PanicBody) Close() error {
	b.closeOnce.Do(func() { close(b.closed) })
	return nil
}

type issue759ClosingBody struct {
	reader    *strings.Reader
	closeOnce sync.Once
	closed    chan struct{}
}

func newIssue759ClosingBody(body string) *issue759ClosingBody {
	return &issue759ClosingBody{reader: strings.NewReader(body), closed: make(chan struct{})}
}

func (b *issue759ClosingBody) Read(p []byte) (int, error) {
	return b.reader.Read(p)
}

func (b *issue759ClosingBody) Close() error {
	b.closeOnce.Do(func() { close(b.closed) })
	return nil
}

type issue759SequencedTransport struct {
	bodies []io.ReadCloser
	calls  atomic.Int32
}

func (tr *issue759SequencedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	}
	idx := int(tr.calls.Add(1)) - 1
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     http.Header{"Content-Type": {"text/event-stream"}},
		Request:    r,
		Body:       tr.bodies[idx],
	}, nil
}

func waitBodyClosed(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s body was not closed", label)
	}
}

func assertAssistantText(t *testing.T, msg *AssistantMessage, want string) {
	t.Helper()
	var got strings.Builder
	for _, block := range msg.Content {
		if text, ok := block.(TextContent); ok {
			got.WriteString(text.Text)
		}
	}
	if got.String() != want {
		t.Fatalf("assistant text = %q, want %q (content=%#v)", got.String(), want, msg.Content)
	}
}

type issue759ProviderCase struct {
	name      string
	api       API
	model     *Model
	headers   ProviderHeaders
	midPrefix string
	okSSE     string
}

func issue759ProviderCases() []issue759ProviderCase {
	return []issue759ProviderCase{
		{
			name: "anthropic",
			api:  APIAnthropicMessages,
			model: &Model{
				ID:           "claude-haiku-4-5",
				DisplayName:  "Claude Haiku",
				Input:        []string{"text"},
				Capabilities: ModelCapabilities{ContextWindow: 200000, MaxOutputTokens: 8192},
				ProviderMeta: ProviderMetadata{API: APIAnthropicMessages, ProviderID: "anthropic", BaseURL: "http://panic-test.invalid"},
			},
			midPrefix: "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_mid\",\"usage\":{\"input_tokens\":10,\"output_tokens\":0}}}\n\n" +
				"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
				"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"partial\"}}\n\n",
			okSSE: "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_ok\",\"usage\":{\"input_tokens\":10,\"output_tokens\":0}}}\n\n" +
				"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
				"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n" +
				"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
				"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"input_tokens\":10,\"output_tokens\":1}}\n\n" +
				"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		},
		{
			name: "openai-completions",
			api:  APIOpenAICompletions,
			model: &Model{
				ID:           "gpt-4o-mini",
				DisplayName:  "GPT-4o mini",
				Input:        []string{"text"},
				Capabilities: ModelCapabilities{ContextWindow: 128000, MaxOutputTokens: 8192},
				ProviderMeta: ProviderMetadata{API: APIOpenAICompletions, ProviderID: "openai", BaseURL: "http://panic-test.invalid/v1"},
			},
			midPrefix: "data: {\"id\":\"chatcmpl_mid\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"partial\"}}]}\n\n",
			okSSE: "data: {\"id\":\"chatcmpl_ok\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\n" +
				"data: {\"id\":\"chatcmpl_ok\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":1,\"total_tokens\":11}}\n\n" +
				"data: [DONE]\n\n",
		},
		{
			name: "openai-responses",
			api:  APIOpenAIResponses,
			model: &Model{
				ID:           "gpt-5.4",
				DisplayName:  "GPT-5.4",
				Input:        []string{"text"},
				Capabilities: ModelCapabilities{ContextWindow: 200000, MaxOutputTokens: 8192},
				ProviderMeta: ProviderMetadata{API: APIOpenAIResponses, ProviderID: "openai", BaseURL: "http://panic-test.invalid/v1"},
			},
			midPrefix: "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_mid\"}}\n\n" +
				"data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"message\",\"id\":\"msg_mid\",\"role\":\"assistant\",\"content\":[]}}\n\n" +
				"data: {\"type\":\"response.content_part.added\",\"output_index\":0,\"item_id\":\"msg_mid\",\"content_index\":0,\"part\":{\"type\":\"output_text\",\"text\":\"\"}}\n\n" +
				"data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"item_id\":\"msg_mid\",\"content_index\":0,\"delta\":\"partial\"}\n\n",
			okSSE: "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_ok\"}}\n\n" +
				"data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"message\",\"id\":\"msg_ok\",\"role\":\"assistant\",\"content\":[]}}\n\n" +
				"data: {\"type\":\"response.content_part.added\",\"output_index\":0,\"item_id\":\"msg_ok\",\"content_index\":0,\"part\":{\"type\":\"output_text\",\"text\":\"\"}}\n\n" +
				"data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"item_id\":\"msg_ok\",\"content_index\":0,\"delta\":\"ok\"}\n\n" +
				"data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"type\":\"message\",\"id\":\"msg_ok\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ok\",\"status\":\"completed\",\"usage\":{\"input_tokens\":10,\"output_tokens\":1,\"total_tokens\":11}}}\n\n",
		},
		{
			name: "google-interactions",
			api:  APIGoogleInteractions,
			model: &Model{
				ID:           "gemini-4-hydrogen",
				DisplayName:  "Gemini 4 Hydrogen",
				Input:        []string{"text"},
				Capabilities: ModelCapabilities{ContextWindow: 200000, MaxOutputTokens: 8192},
				ProviderMeta: ProviderMetadata{API: APIGoogleInteractions, ProviderID: "google-ai-ultra", BaseURL: "http://panic-test.invalid"},
			},
			headers: ProviderHeaders{"Authorization": new("Bearer token")},
			midPrefix: "event: step.start\ndata: {\"event_type\":\"step.start\",\"index\":0,\"step\":{\"type\":\"model_output\"}}\n\n" +
				"event: step.delta\ndata: {\"event_type\":\"step.delta\",\"index\":0,\"delta\":{\"type\":\"text\",\"text\":\"partial\"}}\n\n",
			okSSE: "event: step.start\ndata: {\"event_type\":\"step.start\",\"index\":0,\"step\":{\"type\":\"model_output\"}}\n\n" +
				"event: step.delta\ndata: {\"event_type\":\"step.delta\",\"index\":0,\"delta\":{\"type\":\"text\",\"text\":\"ok\"}}\n\n" +
				"event: step.stop\ndata: {\"event_type\":\"step.stop\",\"index\":0}\n\n" +
				"event: interaction.completed\ndata: {\"event_type\":\"interaction.completed\",\"interaction\":{\"status\":\"completed\",\"usage\":{\"total_tokens\":11,\"total_input_tokens\":10,\"total_output_tokens\":1}}}\n\n",
		},
	}
}

// Regression test for issue #759: a caller-supplied RoundTripper returning a body whose Read panics must terminate StreamSimple with an ordinary error, close the body, and allow subsequent turns on the same client in-process to succeed.
func TestStreamSimpleBodyReadPanicContainedAndClientRemainsUsable(t *testing.T) {
	transcript := NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("hello")}}})
	for _, provider := range issue759ProviderCases() {
		t.Run(provider.name, func(t *testing.T) {
			if !BuiltAPI(provider.api) {
				t.Skipf("%s not built", provider.api)
			}
			for _, mode := range []struct {
				name        string
				prefix      string
				drainEvents bool
			}{
				{name: "first-read-result-only", drainEvents: false},
				{name: "first-read-events", drainEvents: true},
				{name: "mid-stream-events", prefix: provider.midPrefix, drainEvents: true},
			} {
				t.Run(mode.name, func(t *testing.T) {
					panicBody := newIssue759PanicBody(mode.prefix, "body read")
					okBody := newIssue759ClosingBody(provider.okSSE)
					transport := &issue759SequencedTransport{bodies: []io.ReadCloser{panicBody, okBody}}
					client := &http.Client{Transport: transport}
					opts := StreamOptions{APIKey: "test", Fetch: client, MaxRetries: new(0), Headers: provider.headers}

					ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
					defer cancel()

					firstStream, err := StreamSimple(ctx, provider.model, transcript, opts)
					if err != nil {
						t.Fatalf("first StreamSimple() error = %v", err)
					}
					var firstEvents []AssistantMessageEvent
					if mode.drainEvents {
						firstEvents = slices.Collect(firstStream.Events(ctx))
					}
					firstResult, err := firstStream.ResultContext(ctx)
					if err != nil {
						t.Fatalf("first ResultContext() error = %v", err)
					}
					if firstResult == nil {
						t.Fatal("first ResultContext() returned nil message")
					}
					if firstResult.StopReason != StopReasonError {
						t.Fatalf("first StopReason = %q, want %q (error=%q)", firstResult.StopReason, StopReasonError, firstResult.ErrorMessage)
					}
					if !strings.Contains(firstResult.ErrorMessage, "body read panicked: body read") {
						t.Fatalf("first ErrorMessage = %q, want panic message", firstResult.ErrorMessage)
					}
					if mode.drainEvents {
						if len(firstEvents) == 0 {
							t.Fatal("first stream emitted no events")
						}
						errEv, ok := firstEvents[len(firstEvents)-1].(ErrorEvent)
						if !ok || errEv.Reason != StopReasonError || errEv.Error != firstResult {
							t.Fatalf("first terminal event = %#v, want ErrorEvent referencing result", firstEvents[len(firstEvents)-1])
						}
					}
					waitBodyClosed(t, panicBody.closed, "panicking")

					secondStream, err := StreamSimple(ctx, provider.model, transcript, opts)
					if err != nil {
						t.Fatalf("second StreamSimple() error = %v", err)
					}
					secondEvents := slices.Collect(secondStream.Events(ctx))
					secondResult, err := secondStream.ResultContext(ctx)
					if err != nil {
						t.Fatalf("second ResultContext() error = %v", err)
					}
					if secondResult == nil {
						t.Fatal("second ResultContext() returned nil message")
					}
					if secondResult.StopReason != StopReasonStop {
						t.Fatalf("second StopReason = %q, want %q (error=%q)", secondResult.StopReason, StopReasonStop, secondResult.ErrorMessage)
					}
					if secondResult.ErrorMessage != "" {
						t.Fatalf("second ErrorMessage = %q, want empty", secondResult.ErrorMessage)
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
		})
	}
}

type issue759StatusTransport struct {
	status int
	header http.Header
	body   io.ReadCloser
	calls  atomic.Int32
}

func (tr *issue759StatusTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	}
	tr.calls.Add(1)
	header := tr.header
	if header == nil {
		header = http.Header{"Content-Type": {"application/json"}}
	}
	status := "500 Internal Server Error"
	if tr.status == http.StatusOK {
		status = "200 OK"
	}
	return &http.Response{
		StatusCode: tr.status,
		Status:     status,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     header,
		Request:    r,
		Body:       tr.body,
	}, nil
}

// Regression test for issue #759 on error bodies read by readWebText and the Google Interactions error path inside provider stream goroutines.
func TestStreamSimpleErrorBodyReadPanicContained(t *testing.T) {
	transcript := NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("hello")}}})
	for _, provider := range issue759ProviderCases() {
		t.Run(provider.name, func(t *testing.T) {
			if !BuiltAPI(provider.api) {
				t.Skipf("%s not built", provider.api)
			}
			panicBody := newIssue759PanicBody("", "body read")
			transport := &issue759StatusTransport{status: http.StatusInternalServerError, body: panicBody}
			opts := StreamOptions{APIKey: "test", Fetch: &http.Client{Transport: transport}, MaxRetries: new(0), Headers: provider.headers}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()

			stream, err := StreamSimple(ctx, provider.model, transcript, opts)
			if err != nil {
				t.Fatalf("StreamSimple() error = %v", err)
			}
			events := slices.Collect(stream.Events(ctx))
			result, err := stream.ResultContext(ctx)
			if err != nil {
				t.Fatalf("ResultContext() error = %v", err)
			}
			if result.StopReason != StopReasonError || result.ErrorMessage == "" {
				t.Fatalf("result = stop %q error %q, want error with message", result.StopReason, result.ErrorMessage)
			}
			if len(events) == 0 {
				t.Fatal("stream emitted no events")
			}
			if _, ok := events[len(events)-1].(ErrorEvent); !ok {
				t.Fatalf("terminal event = %#v, want ErrorEvent", events[len(events)-1])
			}
			waitBodyClosed(t, panicBody.closed, "panicking")
			if got := transport.calls.Load(); got != 1 {
				t.Fatalf("RoundTrip called %d times, want 1", got)
			}
		})
	}

	t.Run("pi-messages", func(t *testing.T) {
		panicBody := newIssue759PanicBody("", "body read")
		transport := &issue759StatusTransport{status: http.StatusInternalServerError, body: panicBody}
		provider := NewPiMessagesProvider(PiMessagesConfig{APIKey: "test", Model: "model", ProviderID: "pi-messages", BaseURL: "http://panic-test.invalid"})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		stream, err := provider.Stream(ctx, transcript, StreamOptions{Fetch: &http.Client{Transport: transport}, MaxRetries: new(0)})
		if err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
		events := slices.Collect(stream.Events(ctx))
		result, err := stream.ResultContext(ctx)
		if err != nil {
			t.Fatalf("ResultContext() error = %v", err)
		}
		if result.StopReason != StopReasonError || !strings.Contains(result.ErrorMessage, "body read panicked: body read") {
			t.Fatalf("result = stop %q error %q, want body read panic error", result.StopReason, result.ErrorMessage)
		}
		if len(events) == 0 {
			t.Fatal("stream emitted no events")
		}
		if _, ok := events[len(events)-1].(ErrorEvent); !ok {
			t.Fatalf("terminal event = %#v, want ErrorEvent", events[len(events)-1])
		}
		waitBodyClosed(t, panicBody.closed, "panicking")
	})
}

// Regression test for issue #759 on the classifier request body read running inside runJoined's goroutine.
func TestClassifierBodyReadPanicContained(t *testing.T) {
	panicBody := newIssue759PanicBody("", "body read")
	transport := &issue759StatusTransport{status: http.StatusOK, body: panicBody}
	options := ClassifierOptions{Fetch: &http.Client{Transport: transport}}
	err := runJoined(t.Context(), func(ctx context.Context) error {
		_, err := classifierPost(ctx, options, "classifier", "http://panic-test.invalid/classify", nil, []byte(`{}`), nil)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "body read panicked: body read") {
		t.Fatalf("runJoined() error = %v, want body read panic error", err)
	}
	waitBodyClosed(t, panicBody.closed, "panicking")
}

type issue759RetryPanicTransport struct {
	firstBody  io.ReadCloser
	secondBody io.ReadCloser
	calls      atomic.Int32
}

func (tr *issue759RetryPanicTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = r.Body.Close()
	}
	response := &http.Response{
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Request:    r,
	}
	if tr.calls.Add(1) == 1 {
		response.StatusCode = http.StatusTooManyRequests
		response.Status = "429 Too Many Requests"
		response.Header = http.Header{"Retry-After-Ms": {"0"}}
		response.Body = tr.firstBody
		return response, nil
	}
	response.StatusCode = http.StatusOK
	response.Status = "200 OK"
	response.Header = http.Header{"Content-Type": {"text/event-stream"}}
	response.Body = tr.secondBody
	return response, nil
}

// Regression test for issue #759 on the retry transport draining a failed response body inside a provider stream goroutine.
func TestAnthropicRetryDrainBodyReadPanicContained(t *testing.T) {
	var provider issue759ProviderCase
	for _, candidate := range issue759ProviderCases() {
		if candidate.name == "anthropic" {
			provider = candidate
			break
		}
	}
	if provider.model == nil {
		t.Fatal("missing anthropic provider case")
	}
	panicBody := newIssue759PanicBody("", "body read")
	okBody := newIssue759ClosingBody(provider.okSSE)
	transport := &issue759RetryPanicTransport{firstBody: panicBody, secondBody: okBody}
	transcript := NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("hello")}}})
	opts := StreamOptions{APIKey: "test", Fetch: &http.Client{Transport: transport}, MaxRetries: new(1), MaxRetryDelayMs: new(0), Headers: provider.headers}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	stream, err := StreamSimple(ctx, provider.model, transcript, opts)
	if err != nil {
		t.Fatalf("StreamSimple() error = %v", err)
	}
	events := slices.Collect(stream.Events(ctx))
	result, err := stream.ResultContext(ctx)
	if err != nil {
		t.Fatalf("ResultContext() error = %v", err)
	}
	if result.StopReason != StopReasonStop || result.ErrorMessage != "" {
		t.Fatalf("result = stop %q error %q, want stop with no error", result.StopReason, result.ErrorMessage)
	}
	assertAssistantText(t, result, "ok")
	if len(events) == 0 {
		t.Fatal("stream emitted no events")
	}
	if _, ok := events[len(events)-1].(DoneEvent); !ok {
		t.Fatalf("terminal event = %#v, want DoneEvent", events[len(events)-1])
	}
	waitBodyClosed(t, panicBody.closed, "panicking")
	waitBodyClosed(t, okBody.closed, "second")
	if got := transport.calls.Load(); got != 2 {
		t.Fatalf("RoundTrip called %d times, want 2", got)
	}
}
