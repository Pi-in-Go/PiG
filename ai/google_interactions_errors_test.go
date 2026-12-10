// SPDX-License-Identifier: MIT

package ai

// Ports packages/ai/test/google-interactions-errors.test.ts.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	googleInteractionsAllowanceMessage = "You've reached your monthly Google AI Ultra allowance in third-party apps. Switch to a Gemini API key (https://aistudio.google.com/apikey) or wait for it to reset."
	googleInteractionsLearnMore        = "Learn more: https://ai.dev/connect"
	googleInteractionsAllowanceHint    = "Use a Gemini API key until then. " + googleInteractionsLearnMore
)

func googleInteractionsAllowanceBody() string {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": "too_many_requests", "message": googleInteractionsAllowanceMessage}})
	return string(b)
}

func googleInteractionsQuotaBody(quotaID, quotaValue string) string {
	b, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"message": "Resource exhausted.",
			"details": []any{
				map[string]any{
					"@type":      "type.googleapis.com/google.rpc.QuotaFailure",
					"violations": []any{map[string]any{"quotaId": quotaID, "quotaValue": quotaValue}},
				},
			},
		},
	})
	return string(b)
}

func googleInteractionsZeroLimitBody() string {
	b, _ := json.Marshal(map[string]any{
		"error": map[string]any{"message": "Rate limit exceeded for model gemini-4-argon (limit: 0 tokens per day)"},
	})
	return string(b)
}

func classifyInteractionsTest(status int, body string, headers map[string]string) GoogleInteractionsError {
	h := make(http.Header, len(headers))
	for k, v := range headers {
		h.Set(k, v)
	}
	return ClassifyGoogleInteractionsError(GoogleInteractionsErrorInput{
		Status:  status,
		Headers: h,
		Body:    body,
		ModelID: "gemini-4-hydrogen",
	})
}

func TestClassifyGoogleInteractionsError(t *testing.T) {
	t.Run("keeps Google's allowance text, adding only the reset (for Retry-After >= 5m) and guide", func(t *testing.T) {
		got := classifyInteractionsTest(429, googleInteractionsAllowanceBody(), map[string]string{"retry-after": "1050000"})
		want := GoogleInteractionsError{
			Message: "429 " + googleInteractionsAllowanceMessage + " Resets in 12d 3h. " + googleInteractionsLearnMore,
			Final:   true,
		}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		gotShort := classifyInteractionsTest(429, googleInteractionsAllowanceBody(), map[string]string{"retry-after": "30"})
		wantShort := GoogleInteractionsError{
			Message: "429 " + googleInteractionsAllowanceMessage + " " + googleInteractionsLearnMore,
			Final:   true,
		}
		if gotShort != wantShort {
			t.Fatalf("got %+v, want %+v", gotShort, wantShort)
		}
	})

	t.Run("explains the allowance itself when Google's text does not", func(t *testing.T) {
		const reached = "Monthly Google AI Ultra allowance reached"
		gotQuota := classifyInteractionsTest(429, googleInteractionsQuotaBody("GenerateTokensPer30DaysPerUser", "1000000"), nil)
		wantQuota := "429 Resource exhausted. " + reached + ". " + googleInteractionsAllowanceHint
		if gotQuota.Message != wantQuota || !gotQuota.Final {
			t.Fatalf("got %+v, want message %q final=true", gotQuota, wantQuota)
		}

		sanitized := `{"error":{"message":"Rate limit exceeded (usage per month)"}}`
		gotSanitized := classifyInteractionsTest(429, sanitized, nil)
		if !strings.Contains(gotSanitized.Message, reached) || !gotSanitized.Final {
			t.Fatalf("got %+v, want message containing %q final=true", gotSanitized, reached)
		}

		plain := `{"error":{"message":"Too many requests."}}`
		gotPlain := classifyInteractionsTest(429, plain, map[string]string{"retry-after": "19104"})
		wantPlain := GoogleInteractionsError{
			Message: "429 Too many requests. " + reached + " (resets in 5h 19m). " + googleInteractionsAllowanceHint,
			Final:   true,
		}
		if gotPlain != wantPlain {
			t.Fatalf("got %+v, want %+v", gotPlain, wantPlain)
		}
	})

	t.Run("reports a limit of zero as a model the plan does not include", func(t *testing.T) {
		const hint = "gemini-4-hydrogen is not available on the Google AI Ultra plan. Choose another model."
		got1 := classifyInteractionsTest(429, googleInteractionsQuotaBody("GenerateRequestsPerMinutePerUserPerModel", "0"), nil)
		want1 := GoogleInteractionsError{Message: "429 Resource exhausted. " + hint, Final: true}
		if got1 != want1 {
			t.Fatalf("got %+v, want %+v", got1, want1)
		}
		got2 := classifyInteractionsTest(429, googleInteractionsZeroLimitBody(), nil)
		want2 := GoogleInteractionsError{Message: "429 Rate limit exceeded for model gemini-4-argon (limit: 0 tokens per day) " + hint, Final: true}
		if got2 != want2 {
			t.Fatalf("got %+v, want %+v", got2, want2)
		}
		upgrade := `{"error":{"message":"Quota exceeded. Please upgrade your tier."}}`
		got3 := classifyInteractionsTest(429, upgrade, nil)
		want3 := GoogleInteractionsError{Message: "429 Quota exceeded. Please upgrade your tier. " + hint, Final: true}
		if got3 != want3 {
			t.Fatalf("got %+v, want %+v", got3, want3)
		}
	})

	t.Run("leaves a per-minute 429 to the shared retry rules", func(t *testing.T) {
		body := `{"error":{"message":"Too many requests."}}`
		got := classifyInteractionsTest(429, body, nil)
		want := GoogleInteractionsError{Message: "429 Too many requests.", Final: false}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		if gotShort := classifyInteractionsTest(429, body, map[string]string{"retry-after": "30"}); gotShort.Final {
			t.Fatalf("got final=true for 30s retry-after")
		}
	})

	t.Run("reports models outside the plan on 400", func(t *testing.T) {
		classify400 := func(msg string) string {
			b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": msg, "code": "invalid_request"}})
			return ClassifyGoogleInteractionsError(GoogleInteractionsErrorInput{
				Status:  400,
				Headers: http.Header{},
				Body:    string(b),
				ModelID: "gemini-4-argon",
			}).Message
		}
		const hint = "gemini-4-argon is not available on the Google AI Ultra plan. Choose another model."
		if got := classify400("Model gemini-4-argon is not supported for per-user quota requests."); got != "400 Model gemini-4-argon is not supported for per-user quota requests. "+hint {
			t.Fatalf("got %q", got)
		}
		if got := classify400("Model gemini-4-argon isn't supported for this request."); got != "400 Model gemini-4-argon isn't supported for this request. "+hint {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("asks to sign in again on 401 bodies sent as JSON arrays", func(t *testing.T) {
		body := `[{"error":{"code":401,"message":"Request had invalid authentication credentials.","status":"UNAUTHENTICATED"}}]`
		got := classifyInteractionsTest(401, body, nil)
		want := "401 Request had invalid authentication credentials. Run /login to sign in again."
		if got.Message != want {
			t.Fatalf("got %q, want %q", got.Message, want)
		}
	})

	t.Run("tells scope, disabled-service and plan errors apart", func(t *testing.T) {
		errorInfo := func(reason string) string {
			b, _ := json.Marshal([]any{
				map[string]any{
					"error": map[string]any{
						"code":    403,
						"message": "Permission denied.",
						"details": []any{map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": reason}},
					},
				},
			})
			return string(b)
		}
		if got := classifyInteractionsTest(403, errorInfo("ACCESS_TOKEN_SCOPE_INSUFFICIENT"), nil).Message; got != "403 Permission denied. Run /login to sign in again." {
			t.Fatalf("got %q", got)
		}
		if got := classifyInteractionsTest(403, `{"error":{"message":"Request had insufficient authentication scopes."}}`, nil).Message; got != "403 Request had insufficient authentication scopes. Run /login to sign in again." {
			t.Fatalf("got %q", got)
		}
		if got := classifyInteractionsTest(403, errorInfo("SERVICE_DISABLED"), nil).Message; got != "403 Permission denied. The Google AI Ultra plan is currently unavailable in Pi." {
			t.Fatalf("got %q", got)
		}
		if got := classifyInteractionsTest(403, `{"error":{"message":"Permission denied."}}`, nil).Message; got != "403 Permission denied. Your Google account does not have an eligible Google AI Ultra plan. Upgrade at https://ai.dev/ultra, or use a Gemini API key." {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("reads the message from an SSE error frame", func(t *testing.T) {
		body := "event: error\ndata: {\"error\":{\"message\":\"Function call is missing a thought_signature.\",\"code\":\"invalid_request\"},\"event_type\":\"error\"}\n\n"
		got := classifyInteractionsTest(400, body, nil)
		want := GoogleInteractionsError{Message: "400 Function call is missing a thought_signature.", Final: false}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestGoogleInteractionsStreamErrors(t *testing.T) {
	model, ok := GoogleAIUltraModels().Get("gemini-4-hydrogen")
	if !ok || model == nil {
		t.Fatal("missing gemini-4-hydrogen in GoogleAIUltraModels")
	}
	transcript := NormalizeContext(Context{Messages: []Message{UserMessage{Content: UserText("hi")}}})

	type respSpec struct {
		status  int
		body    string
		headers map[string]string
	}

	run := func(t *testing.T, specs []respSpec) (AssistantMessage, int) {
		t.Helper()
		calls := 0
		client := &http.Client{
			Transport: FetchFunction(func(_ *http.Request) (*http.Response, error) {
				spec := specs[calls]
				calls++
				h := make(http.Header, len(spec.headers))
				for k, v := range spec.headers {
					h.Set(k, v)
				}
				return &http.Response{
					StatusCode: spec.status,
					Header:     h,
					Body:       io.NopCloser(bytes.NewBufferString(spec.body)),
				}, nil
			}),
		}
		stream, err := StreamGoogleInteractions(t.Context(), model, transcript, StreamOptions{
			Headers:    ProviderHeaders{"Authorization": new("Bearer token")},
			Fetch:      client,
			MaxRetries: new(2),
		})
		if err != nil {
			t.Fatalf("StreamGoogleInteractions: %v", err)
		}
		result := stream.Result()
		if result == nil {
			t.Fatal("stream.Result returned nil")
		}
		return *result, calls
	}

	t.Run("does not retry the monthly allowance, at request or agent level", func(t *testing.T) {
		res, calls := run(t, []respSpec{
			{status: 429, body: googleInteractionsAllowanceBody()},
			{status: 429, body: googleInteractionsAllowanceBody()},
		})
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
		if res.StopReason != StopReasonError {
			t.Fatalf("stopReason = %q, want error", res.StopReason)
		}
		if !strings.Contains(res.ErrorMessage, googleInteractionsAllowanceMessage) {
			t.Fatalf("errorMessage = %q", res.ErrorMessage)
		}
		if IsRetryableAssistantError(res) {
			t.Fatal("expected IsRetryableAssistantError to be false")
		}
	})

	t.Run("does not retry a model the plan does not include, at request or agent level", func(t *testing.T) {
		res, calls := run(t, []respSpec{
			{status: 429, body: googleInteractionsZeroLimitBody()},
			{status: 429, body: googleInteractionsZeroLimitBody()},
		})
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
		if !strings.Contains(res.ErrorMessage, "is not available on the Google AI Ultra plan") {
			t.Fatalf("errorMessage = %q", res.ErrorMessage)
		}
		if IsRetryableAssistantError(res) {
			t.Fatal("expected IsRetryableAssistantError to be false")
		}
	})

	t.Run("retries a per-minute 429 and then streams the answer", func(t *testing.T) {
		sse := strings.Join([]string{
			`event: step.start` + "\n" + `data: {"event_type":"step.start","index":0,"step":{"type":"model_output"}}` + "\n\n",
			`event: step.delta` + "\n" + `data: {"event_type":"step.delta","index":0,"delta":{"type":"text","text":"hello"}}` + "\n\n",
			`event: step.stop` + "\n" + `data: {"event_type":"step.stop","index":0}` + "\n\n",
			`event: interaction.completed` + "\n" + `data: {"event_type":"interaction.completed","interaction":{"id":"i1","status":"completed"}}` + "\n\n",
		}, "")
		res, calls := run(t, []respSpec{
			{status: 429, body: `{"error":{"message":"Too many requests."}}`, headers: map[string]string{"retry-after": "0"}},
			{status: 200, body: sse, headers: map[string]string{"content-type": "text/event-stream"}},
		})
		if calls != 2 {
			t.Fatalf("calls = %d, want 2", calls)
		}
		if res.StopReason != StopReasonStop {
			t.Fatalf("stopReason = %q, want stop (err: %s)", res.StopReason, res.ErrorMessage)
		}
		if len(res.Content) != 1 {
			t.Fatalf("content len = %d, want 1", len(res.Content))
		}
		if tc, ok := res.Content[0].(TextContent); !ok || tc.Text != "hello" {
			t.Fatalf("content[0] = %#v, want TextContent{Text: hello}", res.Content[0])
		}
	})
}
