// SPDX-License-Identifier: MIT

package tracelog

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type stubRoundTripper struct{}

func (stubRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestDisabledReturnsExactBaseTransportAndNoOps(t *testing.T) {
	cleanup := ConfigureForTest("")
	defer cleanup()

	if Enabled() {
		t.Fatal("Enabled() = true when unconfigured")
	}
	base := &stubRoundTripper{}
	if got := WrapTransport(base); got != base {
		t.Fatalf("WrapTransport(base) = %p, want exact pointer %p", got, base)
	}
	if got := WrapTransport(nil); got != nil {
		t.Fatalf("WrapTransport(nil) = %v, want nil", got)
	}
	ctx := context.Background()
	if got := WithRequestMeta(ctx, RequestMeta{Provider: "openai", Model: "gpt-4o"}); got != ctx {
		t.Fatal("WithRequestMeta mutated context when disabled")
	}
	LogProcessStart(ProcessInfo{Mode: "print"})
	LogHTTPRequest(HTTPEvent{Method: "POST", URL: "https://api.example.com/v1/chat"})
	LogRetryAttempt(RetryAttemptInfo{Provider: "openai", Attempt: 1})
	LogProcessExit(0)
}

func BenchmarkDisabledZeroAlloc(b *testing.B) {
	cleanup := ConfigureForTest("")
	defer cleanup()

	base := &stubRoundTripper{}
	ctx := context.Background()
	timeout := 5000
	meta := RequestMeta{Provider: "openai", Model: "gpt-4o", TimeoutMs: &timeout}
	procInfo := ProcessInfo{Mode: "print", Provider: "openai", Model: "gpt-4o", BaseURL: "https://api.openai.com/v1", ConfigRoot: "/tmp/.pig"}
	httpEv := HTTPEvent{Method: "POST", URL: "https://api.openai.com/v1/responses", Status: 200, DurationMs: 42}
	retryInfo := RetryAttemptInfo{Provider: "openai", Model: "gpt-4o", Attempt: 1, MaxAttempts: 3, DelayMs: 500, Reason: "429"}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if Enabled() {
			b.Fatal("unexpectedly enabled")
		}
		if WrapTransport(base) != base {
			b.Fatal("WrapTransport did not return base unchanged")
		}
		if WithRequestMeta(ctx, meta) != ctx {
			b.Fatal("WithRequestMeta modified ctx")
		}
		LogProcessStart(procInfo)
		LogHTTPRequest(httpEv)
		LogRetryAttempt(retryInfo)
		LogProcessExit(0)
	}
}

func TestSanitizeURLStripsQueryFragmentUserinfoAndOpaque(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"query and fragment", "https://api.openai.com/v1/chat/completions?api-version=2025&key=sk-secret#frag", "https://api.openai.com/v1/chat/completions"},
		{"userinfo", "https://user:secret-pass@example.com/v1/messages?beta=true", "https://example.com/v1/messages"},
		{"no path", "https://api.anthropic.com?token=abc", "https://api.anthropic.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(tc.raw)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.raw, err)
			}
			if got := SanitizeURL(u); got != tc.want {
				t.Errorf("SanitizeURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
			if got := SanitizeURLString(tc.raw); got != tc.want {
				t.Errorf("SanitizeURLString(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}

	opaqueURL := &url.URL{
		Scheme: "https",
		Host:   "api.example.com",
		Opaque: "//api.example.com/v1/models?key=supersecret#h",
	}
	if got, want := SanitizeURL(opaqueURL), "https://api.example.com/v1/models"; got != want {
		t.Errorf("SanitizeURL(opaque) = %q, want %q", got, want)
	}
}

func TestTraceLogEventsAndCorrelation(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "trace.jsonl")
	cleanup := ConfigureForTest(logPath)
	defer cleanup()

	if !Enabled() {
		t.Fatal("Enabled() = false")
	}
	traceID := TraceID()
	spanID := SpanID()
	if traceID == "" || spanID == "" {
		t.Fatalf("missing trace/span IDs: trace=%q span=%q", traceID, spanID)
	}
	if got := os.Getenv(EnvTraceLog); got != logPath {
		t.Fatalf("PIG_TRACE_LOG = %q, want %q", got, logPath)
	}
	if got := os.Getenv(EnvTraceID); got != traceID {
		t.Fatalf("PIG_TRACE_ID = %q, want %q", got, traceID)
	}
	if got := os.Getenv(EnvTraceParentID); got != spanID {
		t.Fatalf("PIG_TRACE_PARENT_ID = %q, want %q", got, spanID)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limit"}`))
	}))
	defer srv.Close()

	LogProcessStart(ProcessInfo{
		Mode:       "print",
		Provider:   "openai",
		Model:      "gpt-4o",
		BaseURL:    srv.URL + "/v1?secret=nope",
		ConfigRoot: filepath.Join(dir, "cfg"),
		UsePiDirs:  false,
	})

	timeout := 2500
	ctx := WithRequestMeta(t.Context(), RequestMeta{Provider: "openai", Model: "gpt-4o", TimeoutMs: &timeout})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/v1/chat/completions?apiKey=secret123#anchor", strings.NewReader(`{"prompt":"top-secret-prompt"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer sk-secret-token")

	client := &http.Client{Transport: WrapTransport(http.DefaultTransport)}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	LogRetryAttempt(RetryAttemptInfo{
		Provider:    "openai",
		Model:       "gpt-4o",
		Attempt:     1,
		MaxAttempts: 2,
		DelayMs:     500,
		Reason:      "HTTP 429",
	})
	LogProcessExit(0)

	info, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("trace log mode = %o, want 0600", perm)
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, forbidden := range []string{"secret123", "sk-secret-token", "top-secret-prompt", "secret=nope", "anchor", "Authorization"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("trace log leaked sensitive token %q:\n%s", forbidden, text)
		}
	}

	var events []map[string]any
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		var row map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			t.Fatalf("invalid JSONL line %q: %v", scanner.Text(), err)
		}
		events = append(events, row)
	}
	if len(events) != 4 {
		t.Fatalf("got %d events, want 4:\n%s", len(events), text)
	}
	if events[0]["event"] != "process.start" || events[0]["baseUrl"] != srv.URL+"/v1" {
		t.Errorf("process.start = %#v", events[0])
	}
	if events[1]["event"] != "http.request" || events[1]["url"] != srv.URL+"/v1/chat/completions" || events[1]["status"] != float64(429) {
		t.Errorf("http.request = %#v", events[1])
	}
	if events[1]["timeoutMs"] != float64(2500) || events[1]["durationMs"] == nil {
		t.Errorf("http.request missing timeoutMs/durationMs: %#v", events[1])
	}
	if events[2]["event"] != "retry.attempt" || events[2]["attempt"] != float64(1) {
		t.Errorf("retry.attempt = %#v", events[2])
	}
	if events[3]["event"] != "process.exit" || events[3]["exitCode"] != float64(0) {
		t.Errorf("process.exit = %#v", events[3])
	}

	failed, err := ReadRecentFailedHTTPRequests(logPath, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(failed) != 1 || failed[0].Status != 429 {
		t.Fatalf("ReadRecentFailedHTTPRequests = %+v", failed)
	}
}

func TestChildProcessInheritsCorrelation(t *testing.T) {
	if os.Getenv("TRACELOG_CHILD_HELPER") == "1" {
		Init()
		LogProcessStart(ProcessInfo{Mode: "child"})
		LogProcessExit(0)
		return
	}

	dir := t.TempDir()
	logPath := filepath.Join(dir, "correlated.jsonl")
	cleanup := ConfigureForTest(logPath)
	defer cleanup()

	parentTrace := TraceID()
	parentSpan := SpanID()
	LogProcessStart(ProcessInfo{Mode: "parent"})

	cmd := exec.Command(os.Args[0], "-test.run=^TestChildProcessInheritsCorrelation$")
	cmd.Env = append(os.Environ(), "TRACELOG_CHILD_HELPER=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child failed: %v\n%s", err, out)
	}
	LogProcessExit(0)

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var childStart map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		if row["event"] == "process.start" && row["mode"] == "child" {
			childStart = row
		}
	}
	if childStart == nil {
		t.Fatalf("missing child process.start in:\n%s", raw)
	}
	if childStart["traceId"] != parentTrace {
		t.Errorf("child traceId = %v, want %q", childStart["traceId"], parentTrace)
	}
	if childStart["parentId"] != parentSpan {
		t.Errorf("child parentId = %v, want %q", childStart["parentId"], parentSpan)
	}
	if childStart["spanId"] == "" || childStart["spanId"] == parentSpan {
		t.Errorf("child spanId = %v, want distinct non-empty spanId", childStart["spanId"])
	}
}

func TestConcurrentWritesRemainValidJSONL(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "concurrent.jsonl")
	cleanup := ConfigureForTest(logPath)
	defer cleanup()

	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			LogHTTPRequest(HTTPEvent{
				Method:     "GET",
				URL:        "https://api.example.com/v1/test",
				Status:     200 + id%2,
				DurationMs: int64(id),
			})
		}(i)
	}
	wg.Wait()

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 20 {
		t.Fatalf("got %d lines, want 20", len(lines))
	}
	for _, line := range lines {
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("corrupted line %q: %v", line, err)
		}
	}
}

func TestClassifyErrorStripsURLWrapper(t *testing.T) {
	uErr := &url.Error{
		Op:  "Post",
		URL: "https://api.example.com/v1/chat?apiKey=secret",
		Err: errors.New("connection reset by peer"),
	}
	code, cause := ClassifyError(uErr)
	if code == "" || strings.Contains(cause, "secret") || strings.Contains(cause, "api.example.com") {
		t.Fatalf("ClassifyError leaked URL: code=%q cause=%q", code, cause)
	}
}
