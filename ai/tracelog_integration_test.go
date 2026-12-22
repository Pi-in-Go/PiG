// SPDX-License-Identifier: MIT

package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Pi-in-Go/PiG/internal/tracelog"
)

func TestStreamingHTTPClientLogsRequestsAndRetriesWhenEnabled(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "ai-trace.jsonl")
	cleanup := tracelog.ConfigureForTest(logPath)
	defer cleanup()

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	prevJitter := providerRetryJitter
	providerRetryJitter = func() float64 { return 0 }
	defer func() { providerRetryJitter = prevJitter }()

	ctx := WithProviderRequestRetry(t.Context(), 1, new(1000))
	ctx = withProviderTraceMeta(ctx, "test-prov", "test-model", new(5000))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/chat?api_key=secret", strings.NewReader(`{"hello":"world"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer top-secret")

	resp, err := streamingHTTPClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "api_key=secret") || strings.Contains(text, "top-secret") || strings.Contains(text, "hello") {
		t.Fatalf("trace log leaked sensitive data:\n%s", text)
	}

	var events []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(text), "\n") {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		events = append(events, row)
	}
	if len(events) != 3 {
		t.Fatalf("got %d events, want 3 (503 request, retry.attempt, 200 request):\n%s", len(events), text)
	}
	if events[0]["event"] != "http.request" || events[0]["status"] != float64(503) {
		t.Errorf("events[0] = %#v", events[0])
	}
	if events[1]["event"] != "retry.attempt" || events[1]["provider"] != "test-prov" || events[1]["model"] != "test-model" {
		t.Errorf("events[1] = %#v", events[1])
	}
	if events[2]["event"] != "http.request" || events[2]["status"] != float64(200) {
		t.Errorf("events[2] = %#v", events[2])
	}
}
