package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The callback sites differ upstream: SDK withResponse paths expose success
// only (openai-completions.ts:378, openai-responses.ts:177, anthropic-messages.ts:595,
// azure-openai-responses.ts:130), raw fetch exposes errors too (pi-messages.ts:404,
// mistral-conversations.ts:311, openai-codex-responses.ts:414). Bedrock's
// deserialize middleware observes successful raw responses (lines 516-525).
func TestProviderResponseBoundaries(t *testing.T) {
	clearAnthropicAuthEnv(t)
	cases := []struct {
		name          string
		errorsVisible bool
		make          func(string) Provider
	}{
		{"completions", true, func(url string) Provider {
			return NewOpenAIProvider(OpenAIConfig{APIKey: "key", Model: "probe", BaseURL: url})
		}},
		{"responses", true, func(url string) Provider {
			return NewOpenAIResponsesProvider(OpenAIResponsesConfig{APIKey: "key", Model: "probe", BaseURL: url})
		}},
		{"azure", true, func(url string) Provider {
			return NewAzureOpenAIResponsesProvider(AzureOpenAIResponsesConfig{APIKey: "key", Model: "probe", BaseURL: url})
		}},
		{"anthropic", true, func(url string) Provider {
			return NewAnthropicProvider(AnthropicConfig{APIKey: "key", Model: "probe", BaseURL: url})
		}},
		{"mistral", true, func(url string) Provider {
			return newMistralTestProvider(MistralConfig{APIKey: "key", Model: "probe", BaseURL: url}, nil)
		}},
		{"pi-messages", true, func(url string) Provider {
			return NewPiMessagesProvider(PiMessagesConfig{APIKey: "key", Model: "probe", BaseURL: url})
		}},
		{"codex-sse", true, func(url string) Provider {
			return NewOpenAICodexResponsesProvider(OpenAICodexResponsesConfig{APIKey: codexTestToken(t, "acct"), Model: "probe", BaseURL: url})
		}},
		{"bedrock", false, func(url string) Provider { return NewBedrockTestProvider("probe", "", url) }},
	}
	// A build with a pig_strip_<api> tag has no provider for that API's row.
	strippable := map[string]API{"mistral": APIMistralConversations, "bedrock": APIBedrockConverseStream}
	for _, test := range cases {
		if api, ok := strippable[test.name]; ok && !BuiltAPI(api) {
			continue
		}
		for _, status := range []int{200, 403} {
			t.Run(fmt.Sprintf("%s/%d", test.name, status), func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/vnd.amazon.eventstream")
					w.Header().Add("X-Probe", "first")
					w.Header().Add("X-Probe", "second")
					w.Header().Add("Set-Cookie", "a=1")
					w.Header().Add("Set-Cookie", "b=2")
					w.WriteHeader(status)
					_, _ = io.WriteString(w, `{"message":"probe"}`)
				}))
				defer server.Close()
				provider := test.make(server.URL)
				defer func() { _ = provider.Close() }()
				var observations []ProviderResponse
				sentinel := errors.New("response observer rejected")
				options := StreamOptions{Transport: TransportSSE, Env: ProviderEnv{"AWS_BEDROCK_SKIP_AUTH": "1", "AWS_REGION": "us-east-1"}, OnResponse: func(ctx context.Context, response ProviderResponse, model *Model) error {
					if ctx == nil || model == nil || model.ID != "probe" {
						t.Errorf("callback context/model = %v/%#v", ctx, model)
					}
					observations = append(observations, response)
					return sentinel
				}}
				stream, err := provider.Stream(WithProviderMaxRetries(t.Context(), 0), piMessagesTestContext(), options)
				if stream != nil {
					result := stream.Result()
					if result != nil && result.StopReason == StopReasonError {
						err = errors.New(result.ErrorMessage)
					}
				}
				wantObserved := status == 200 || test.errorsVisible
				if !wantObserved {
					if len(observations) != 0 {
						t.Fatalf("error response observed: %v", observations)
					}
					return
				}
				if len(observations) != 1 || observations[0].Status != status || observations[0].Headers["x-probe"] != "first, second" || observations[0].Headers["set-cookie"] != "b=2" {
					t.Fatalf("response metadata = %#v", observations)
				}
				if err == nil || !strings.Contains(err.Error(), sentinel.Error()) {
					t.Fatalf("observer rejection = %v", err)
				}
			})
		}
	}
}

type unreadResponseBody struct{ reads, closes atomic.Int32 }

func (b *unreadResponseBody) Read([]byte) (int, error) { b.reads.Add(1); return 0, io.EOF }
func (b *unreadResponseBody) Close() error             { b.closes.Add(1); return nil }

// Rejection and cancellation happen while the body is still unread. There is no
// detached observer task or body-reader goroutine to outlive the request.
func TestProviderResponseAwaitCancellationAndCleanup(t *testing.T) {
	body := &unreadResponseBody{}
	provider := &openAIProvider{cfg: OpenAIConfig{Model: "probe", BaseURL: "http://probe.invalid"}, client: &http.Client{Transport: openAITestRoundTripperFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: body}, nil
	})}}
	entered := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		stream, err := provider.Stream(ctx, piMessagesTestContext(), StreamOptions{OnResponse: func(ctx context.Context, _ ProviderResponse, _ *Model) error {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		}})
		finished <- awaitProviderFailure(t, stream, err)
	}()
	<-entered
	if body.reads.Load() != 0 {
		t.Fatal("body consumed before observer completion")
	}
	select {
	case err := <-finished:
		t.Fatalf("terminal result completed before observer: %v", err)
	default:
	}
	cancel()
	if err := <-finished; err == nil || err.Error() != context.Canceled.Error() {
		t.Fatalf("cancel = %v", err)
	}
	if body.reads.Load() != 0 || body.closes.Load() != 1 {
		t.Fatalf("body reads/closes = %d/%d", body.reads.Load(), body.closes.Load())
	}
}

func TestCodexResponseObservesEachRetry(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "0")
		if attempts.Add(1) == 1 {
			w.WriteHeader(429)
			return
		}
		w.WriteHeader(200)
	}))
	defer server.Close()
	provider := NewOpenAICodexResponsesProvider(OpenAICodexResponsesConfig{APIKey: codexTestToken(t, "acct"), Model: "probe", BaseURL: server.URL})
	defer func() { _ = provider.Close() }()
	var statuses []int
	stream, err := provider.Stream(WithProviderMaxRetries(t.Context(), 1), piMessagesTestContext(), StreamOptions{Transport: TransportSSE, OnResponse: func(_ context.Context, r ProviderResponse, _ *Model) error {
		statuses = append(statuses, r.Status)
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	_ = stream.Result()
	if !reflect.DeepEqual(statuses, []int{429, 200}) {
		t.Fatalf("responses = %v", statuses)
	}
}

func BenchmarkProviderResponseObserver(b *testing.B) {
	response := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}, "X-Request-Id": {"probe"}, "X-RateLimit-Remaining": {"120"}, "Set-Cookie": {"a=1", "b=2"}}}
	model := &Model{ID: "probe"}
	options := StreamOptions{OnResponse: func(context.Context, ProviderResponse, *Model) error { return nil }}
	b.ReportAllocs()
	for b.Loop() {
		if err := observeProviderResponse(b.Context(), options, response, model); err != nil {
			b.Fatal(err)
		}
	}
}

func TestFauxResponseObservationPrecedesFactoryAndEmptyQueue(t *testing.T) {
	provider := NewFauxProvider(FauxConfig{})
	var order []string
	provider.SetResponses([]FauxResponseStep{FauxFactoryStep(func(TranscriptContext, StreamOptions, *FauxProviderState, *Model) (AssistantMessage, error) {
		order = append(order, "factory")
		return FauxResponse{}.AssistantMessage(), nil
	})})
	for range 2 {
		stream, err := provider.Stream(t.Context(), piMessagesTestContext(), StreamOptions{OnResponse: func(_ context.Context, r ProviderResponse, _ *Model) error {
			if r.Status != 200 || r.Headers == nil || len(r.Headers) != 0 {
				t.Errorf("faux response = %#v", r)
			}
			order = append(order, "response")
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		_ = stream.Result()
	}
	if !reflect.DeepEqual(order, []string{"response", "factory", "response"}) {
		t.Fatalf("order = %v", order)
	}
}

type trackingTransport struct {
	roundTrip func(*http.Request) (*http.Response, error)
}

func (t trackingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.roundTrip(req)
}

type trackedReadCloser struct {
	reads, closes atomic.Int32
	data          string
}

func (b *trackedReadCloser) Read(p []byte) (int, error) {
	b.reads.Add(1)
	if len(b.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	return n, nil
}

func (b *trackedReadCloser) Close() error {
	b.closes.Add(1)
	return nil
}

func TestProviderResponseWillRetryAndAwaitResponse(t *testing.T) {
	clearAnthropicAuthEnv(t)
	type providerFactory struct {
		name string
		make func(baseURL string) Provider
		sse  string
	}
	factories := []providerFactory{
		{
			name: "openai-completions",
			make: func(baseURL string) Provider {
				return NewOpenAIProvider(OpenAIConfig{APIKey: "key", Model: "probe", BaseURL: baseURL})
			},
			sse: "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n",
		},
		{
			name: "openai-responses",
			make: func(baseURL string) Provider {
				return NewOpenAIResponsesProvider(OpenAIResponsesConfig{APIKey: "key", Model: "probe", BaseURL: baseURL})
			},
			sse: "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"status\":\"completed\"}}\n\n",
		},
		{
			name: "anthropic",
			make: func(baseURL string) Provider {
				return NewAnthropicProvider(AnthropicConfig{APIKey: "key", Model: "probe", BaseURL: baseURL})
			},
			sse: "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"probe\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":1}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		},
	}

	for _, pf := range factories {
		t.Run(pf.name+"/http_413_sync_interception", func(t *testing.T) {
			body := &trackedReadCloser{data: `{"error":"payload too large"}`}
			rt := trackingTransport{roundTrip: func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusRequestEntityTooLarge, Status: "413 Payload Too Large", Header: http.Header{"X-Limit": {"1mb"}}, Body: body}, nil
			}}
			provider := pf.make("http://probe.invalid")
			defer func() { _ = provider.Close() }()

			beforeGoroutines := runtime.NumGoroutine()
			sentinel := errors.New("request entity too large intercepted")
			var seen []ProviderResponse
			stream, err := provider.Stream(WithProviderMaxRetries(t.Context(), 1), piMessagesTestContext(), StreamOptions{
				Fetch:         &http.Client{Transport: rt},
				AwaitResponse: true,
				OnResponse: func(_ context.Context, r ProviderResponse, _ *Model) error {
					seen = append(seen, r)
					if r.Status == http.StatusRequestEntityTooLarge && !r.WillRetry {
						return sentinel
					}
					return nil
				},
			})
			if stream != nil || !errors.Is(err, sentinel) {
				t.Fatalf("Stream() = (%v, %v), want (nil, %v)", stream, err, sentinel)
			}
			if len(seen) != 1 || seen[0].Status != 413 || seen[0].WillRetry || seen[0].Headers["x-limit"] != "1mb" {
				t.Fatalf("seen = %#v", seen)
			}
			if body.reads.Load() != 0 || body.closes.Load() != 1 {
				t.Fatalf("body reads/closes = %d/%d, want 0/1", body.reads.Load(), body.closes.Load())
			}
			deadline := time.Now().Add(200 * time.Millisecond)
			for runtime.NumGoroutine() > beforeGoroutines && time.Now().Before(deadline) {
				runtime.Gosched()
			}
			if after := runtime.NumGoroutine(); after > beforeGoroutines {
				t.Fatalf("goroutines leaked: before=%d after=%d", beforeGoroutines, after)
			}
		})

		t.Run(pf.name+"/will_retry_true_then_final_false", func(t *testing.T) {
			var attempts atomic.Int32
			body1 := &trackedReadCloser{data: `{"error":"rate limited"}`}
			body2 := &trackedReadCloser{data: pf.sse}
			rt := trackingTransport{roundTrip: func(*http.Request) (*http.Response, error) {
				if attempts.Add(1) == 1 {
					return &http.Response{
						StatusCode: http.StatusTooManyRequests,
						Status:     "429 Too Many Requests",
						Header:     http.Header{"Retry-After-Ms": {"0"}},
						Body:       body1,
					}, nil
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Status:     "200 OK",
					Header:     http.Header{"Content-Type": {"text/event-stream"}},
					Body:       body2,
				}, nil
			}}
			provider := pf.make("http://probe.invalid")
			defer func() { _ = provider.Close() }()

			var seen []ProviderResponse
			stream, err := provider.Stream(WithProviderMaxRetries(t.Context(), 1), piMessagesTestContext(), StreamOptions{
				Fetch:         &http.Client{Transport: rt},
				AwaitResponse: true,
				OnResponse: func(_ context.Context, r ProviderResponse, _ *Model) error {
					seen = append(seen, r)
					return nil
				},
			})
			if err != nil || stream == nil {
				t.Fatalf("Stream() = (%v, %v)", stream, err)
			}
			if len(seen) != 2 || seen[0].Status != 429 || !seen[0].WillRetry || seen[1].Status != 200 || seen[1].WillRetry {
				t.Fatalf("seen before consuming stream = %#v, want [{429 WillRetry:true}, {200 WillRetry:false}]", seen)
			}
			if res := stream.Result(); res == nil || res.StopReason != StopReasonStop {
				t.Fatalf("Result() = %#v, want StopReasonStop", res)
			}
		})

		t.Run(pf.name+"/will_retry_exhausted_final_false", func(t *testing.T) {
			var attempts atomic.Int32
			rt := trackingTransport{roundTrip: func(*http.Request) (*http.Response, error) {
				attempts.Add(1)
				return &http.Response{
					StatusCode: http.StatusTooManyRequests,
					Status:     "429 Too Many Requests",
					Header:     http.Header{"Retry-After-Ms": {"0"}},
					Body:       &trackedReadCloser{data: `{"error":"still limited"}`},
				}, nil
			}}
			provider := pf.make("http://probe.invalid")
			defer func() { _ = provider.Close() }()

			sentinel := errors.New("exhausted 429 rejected")
			var seen []ProviderResponse
			stream, err := provider.Stream(WithProviderMaxRetries(t.Context(), 1), piMessagesTestContext(), StreamOptions{
				Fetch:         &http.Client{Transport: rt},
				AwaitResponse: true,
				OnResponse: func(_ context.Context, r ProviderResponse, _ *Model) error {
					seen = append(seen, r)
					if !r.WillRetry {
						return sentinel
					}
					return nil
				},
			})
			if stream != nil || !errors.Is(err, sentinel) {
				t.Fatalf("Stream() = (%v, %v), want (nil, %v)", stream, err, sentinel)
			}
			if len(seen) != 2 || !seen[0].WillRetry || seen[1].WillRetry {
				t.Fatalf("seen = %#v, want [WillRetry:true, WillRetry:false]", seen)
			}
		})

		t.Run(pf.name+"/pre_stream_http_setup_failure", func(t *testing.T) {
			setupErr := errors.New("dial failed")
			rt := trackingTransport{roundTrip: func(*http.Request) (*http.Response, error) {
				return nil, setupErr
			}}
			provider := pf.make("http://probe.invalid")
			defer func() { _ = provider.Close() }()

			stream, err := provider.Stream(WithProviderMaxRetries(t.Context(), 0), piMessagesTestContext(), StreamOptions{
				Fetch:         &http.Client{Transport: rt},
				AwaitResponse: true,
			})
			if stream != nil || !errors.Is(err, setupErr) {
				t.Fatalf("Stream() = (%v, %v), want (nil, %v)", stream, err, setupErr)
			}
		})

		t.Run(pf.name+"/cancellation_during_await", func(t *testing.T) {
			body := &trackedReadCloser{data: pf.sse}
			rt := trackingTransport{roundTrip: func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Body: body}, nil
			}}
			provider := pf.make("http://probe.invalid")
			defer func() { _ = provider.Close() }()

			ctx, cancel := context.WithCancel(t.Context())
			entered := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				stream, err := provider.Stream(ctx, piMessagesTestContext(), StreamOptions{
					Fetch:         &http.Client{Transport: rt},
					AwaitResponse: true,
					OnResponse: func(cbCtx context.Context, _ ProviderResponse, _ *Model) error {
						close(entered)
						<-cbCtx.Done()
						return cbCtx.Err()
					},
				})
				if stream != nil {
					done <- errors.New("expected nil stream on cancellation")
					return
				}
				done <- err
			}()
			<-entered
			cancel()
			err := <-done
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel err = %v, want context.Canceled", err)
			}
			if body.reads.Load() != 0 || body.closes.Load() != 1 {
				t.Fatalf("body reads/closes = %d/%d, want 0/1", body.reads.Load(), body.closes.Load())
			}
		})

		t.Run(pf.name+"/default_await_false_async_unchanged", func(t *testing.T) {
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-release:
					w.WriteHeader(http.StatusRequestEntityTooLarge)
					_, _ = io.WriteString(w, `{"error":"too large"}`)
				case <-r.Context().Done():
				}
			}))
			defer server.Close()
			provider := pf.make(server.URL)
			defer func() { _ = provider.Close() }()

			sentinel := errors.New("async rejection")
			stream, err := provider.Stream(WithProviderMaxRetries(t.Context(), 0), piMessagesTestContext(), StreamOptions{
				AwaitResponse: false,
				OnResponse: func(_ context.Context, r ProviderResponse, _ *Model) error {
					if r.Status == http.StatusRequestEntityTooLarge {
						return sentinel
					}
					return nil
				},
			})
			if err != nil || stream == nil {
				t.Fatalf("AwaitResponse=false should return stream before headers: (%v, %v)", stream, err)
			}
			unblock()
			res := stream.Result()
			if res == nil || res.StopReason != StopReasonError || !strings.Contains(res.ErrorMessage, sentinel.Error()) {
				t.Fatalf("Result() = %#v, want StopReasonError(%v)", res, sentinel)
			}
		})
	}

	t.Run("retry_provider_request_will_retry", func(t *testing.T) {
		var attempts atomic.Int32
		var seen []ProviderResponse
		_, err := RetryProviderRequest(t.Context(), func() (struct{}, error) {
			if attempts.Add(1) == 1 {
				return struct{}{}, providerTestReqErr{status: 429, headers: http.Header{"Retry-After-Ms": {"0"}}}
			}
			return struct{}{}, providerTestReqErr{status: 413, headers: http.Header{}}
		}, ProviderRetryOptions{
			MaxRetries: new(1),
			OnErrorResponse: func(r ProviderResponse) error {
				seen = append(seen, r)
				return nil
			},
		})
		if err == nil {
			t.Fatal("expected error from RetryProviderRequest")
		}
		if len(seen) != 2 || seen[0].Status != 429 || !seen[0].WillRetry || seen[1].Status != 413 || seen[1].WillRetry {
			t.Fatalf("seen = %#v, want [{429 WillRetry:true}, {413 WillRetry:false}]", seen)
		}
	})
}

type providerTestReqErr struct {
	status  int
	headers http.Header
}

func (e providerTestReqErr) Error() string                { return fmt.Sprintf("HTTP %d", e.status) }
func (e providerTestReqErr) ProviderStatus() *int         { return &e.status }
func (e providerTestReqErr) ProviderHeaders() http.Header { return e.headers }
