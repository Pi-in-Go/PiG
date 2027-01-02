// SPDX-License-Identifier: MIT

package bark_notify

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPayloadShape(t *testing.T) {
	cfg := config{Sound: "minuet", Level: "critical", Group: "pig", Volume: "10"}
	got := cfg.payload("PiG: demo", "done")

	want := map[string]any{
		"title":  "PiG: demo",
		"body":   "done",
		"group":  "pig",
		"sound":  "minuet",
		"level":  "critical",
		"volume": 10,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("payload[%q] = %v, want %v", k, got[k], v)
		}
	}
	if _, ok := got["call"]; ok {
		t.Error("call must be absent unless requested")
	}
}

func TestPayloadOmitsEmptyFields(t *testing.T) {
	cfg := config{Group: "pig"} // quiet: no sound, no volume
	got := cfg.payload("t", "b")
	for _, k := range []string{"sound", "level", "volume"} {
		if _, ok := got[k]; ok {
			t.Errorf("%q must be omitted when empty", k)
		}
	}
}

func TestPayloadCall(t *testing.T) {
	got := config{Group: "pig", Call: true}.payload("t", "b")
	if got["call"] != "1" {
		t.Errorf("call = %v, want \"1\"", got["call"])
	}
}

func TestSummarise(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		elapsed time.Duration
		aborted bool
		want    string
	}{
		{"empty run", "", 0, false, "run finished"},
		{"aborted", "", 0, true, "run aborted"},
		{"collapses whitespace", "  done\n\n in   two lines ", 0, false, "done in two lines"},
		{"adds duration", "done", 91 * time.Second, false, "done (1m31s)"},
		{"sub-second duration hidden", "done", 200 * time.Millisecond, false, "done"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := summarise(tt.text, tt.elapsed, tt.aborted); got != tt.want {
				t.Errorf("summarise() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSummariseTruncates(t *testing.T) {
	long := ""
	for i := 0; i < 400; i++ {
		long += "a"
	}
	got := summarise(long, 0, false)
	if n := len([]rune(got)); n > 281 {
		t.Errorf("len = %d runes, want <= 281", n)
	}
	if got[len(got)-3:] != "…" {
		t.Errorf("want ellipsis suffix, got %q", got[len(got)-5:])
	}
}

func TestMessageText(t *testing.T) {
	arr := map[string]any{
		"role": "assistant",
		"content": []any{
			map[string]any{"type": "thinking", "thinking": "ignore me"},
			map[string]any{"type": "text", "text": "first"},
			map[string]any{"type": "toolCall", "name": "read"},
			map[string]any{"type": "text", "text": "second"},
		},
	}
	if got := messageText(arr); got != "first second" {
		t.Errorf("messageText() = %q, want %q", got, "first second")
	}
	if got := messageText(map[string]any{"role": "assistant", "content": "plain"}); got != "plain" {
		t.Errorf("string content = %q, want %q", got, "plain")
	}
	if got := messageText(map[string]any{"role": "user", "content": "hi"}); got != "" {
		t.Errorf("non-assistant role = %q, want empty", got)
	}
	if got := messageText(nil); got != "" {
		t.Errorf("nil = %q, want empty", got)
	}
}

func TestKeyFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".bark.env")
	content := "# comment\nGMAIL_APP_PASSWORD=x\nBARK_KEY=\"abc123\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := keyFromFile(path); got != "abc123" {
		t.Errorf("keyFromFile() = %q, want %q", got, "abc123")
	}
	if got := keyFromFile(filepath.Join(dir, "missing")); got != "" {
		t.Errorf("missing file = %q, want empty", got)
	}
}

func TestEnvName(t *testing.T) {
	if got := envName("bark-min-seconds"); got != "PIG_BARK_MIN_SECONDS" {
		t.Errorf("envName() = %q", got)
	}
}

func TestTruthy(t *testing.T) {
	for _, s := range []string{"1", "true", "YES", "on"} {
		if !truthy(s, false) {
			t.Errorf("truthy(%q) = false", s)
		}
	}
	for _, s := range []string{"0", "false", "no", "off"} {
		if truthy(s, true) {
			t.Errorf("truthy(%q) = true", s)
		}
	}
	if !truthy("nonsense", true) {
		t.Error("invalid value must keep the fallback")
	}
}

func TestNotifyPostsPayload(t *testing.T) {
	var gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body := make([]byte, r.ContentLength)
		if _, err := r.Body.Read(body); err != nil && err.Error() != "EOF" {
			t.Error(err)
		}
		gotBody = string(body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"message":"success"}`))
	}))
	defer srv.Close()

	cfg := config{Key: "device-key", URL: srv.URL, Sound: "minuet", Level: "critical", Group: "pig", Volume: "10"}
	if err := notify(cfg, "PiG: demo", "done"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/device-key" {
		t.Errorf("path = %q, want /device-key", gotPath)
	}
	if !strings.Contains(gotBody, `"sound":"minuet"`) || !strings.Contains(gotBody, `"volume":10`) {
		t.Errorf("body = %q", gotBody)
	}
}

func TestNotifyErrors(t *testing.T) {
	if err := notify(config{}, "t", "b"); err == nil {
		t.Error("want an error without a key")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":400,"message":"bad key"}`))
	}))
	defer srv.Close()
	if err := notify(config{Key: "k", URL: srv.URL, Group: "pig"}, "t", "b"); err == nil {
		t.Error("want an error for HTTP 400")
	}
}
