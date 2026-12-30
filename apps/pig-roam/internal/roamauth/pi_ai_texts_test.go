package roamauth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

const (
	testProvider = "Anthropic"
	testSecret   = "tok-SECRET"
)

func keyOfSite(kind, text string, pasted Pasted) string {
	switch kind {
	case "question":
		if msg, ok := QuestionOf(text, testProvider); ok {
			return msg.Key
		}
		return ""
	case "option":
		if msg, ok := OptionOf(text); ok {
			return msg.Key
		}
		return ""
	case "note":
		note := NoteOf(text, testProvider)
		if !note.Matched {
			return ""
		}
		if note.Hidden {
			return "hidden"
		}
		return note.Message.Key
	case "failure":
		if f, ok := FailureOf(text, testProvider, pasted); ok {
			return f.Message.Key
		}
		return ""
	default:
		return ""
	}
}

// Ports apps/p4/plugins/auth/test/pi-ai-texts.test.ts: site-by-site, outside texts, provider params,
// unmapped flow texts, and placeholder filtering.
func TestPiAITextsSiteBySite(t *testing.T) {
	t.Run("every site maps to its Auth key", func(t *testing.T) {
		for _, site := range piAISites {
			pasted := site.pasted
			if pasted == "" {
				pasted = PastedAddress
			}
			got := keyOfSite(site.kind, site.said, pasted)
			if got != site.key {
				t.Errorf("%s %q (pasted=%s): got key %q, want %q", site.file, site.said, pasted, got, site.key)
			}
		}
	})

	t.Run("outside texts map to expected keys", func(t *testing.T) {
		for _, text := range piAIOutsideTexts {
			got := keyOfSite(text.kind, text.said, PastedAddress)
			if got != text.key {
				t.Errorf("outside %q: got key %q, want %q", text.said, got, text.key)
			}
		}
	})

	t.Run("names the provider the form signs in to", func(t *testing.T) {
		q, ok := QuestionOf("Paste the code Anthropic shows after you sign in:", "Claude")
		if !ok || !reflect.DeepEqual(q.Params, []any{"Claude"}) {
			t.Fatalf("QuestionOf = (%+v, %v), want params=[Claude]", q, ok)
		}
		f, ok := FailureOf("Missing authorization code", "Claude", PastedCode)
		if !ok || !reflect.DeepEqual(f.Message.Params, []any{"Claude"}) {
			t.Fatalf("FailureOf = (%+v, %v), want params=[Claude]", f, ok)
		}
	})

	t.Run("leaves texts no table lists as the flow said them", func(t *testing.T) {
		if _, ok := QuestionOf("Paste the address your browser ended on.", testProvider); ok {
			t.Errorf("expected unmapped question")
		}
		if _, ok := OptionOf("Bearer token"); ok {
			t.Errorf("expected unmapped option")
		}
		if res := NoteOf("Finishing the sign-in…", testProvider); res.Matched {
			t.Errorf("expected unmapped note, got %+v", res)
		}
		if _, ok := FailureOf(
			"Pi couldn't complete the server's sign-in. A pasted address must be the whole address.",
			testProvider,
			PastedAddress,
		); ok {
			t.Errorf("expected unmapped failure")
		}
	})

	t.Run("leaves out technical placeholders, keeps examples the person reads", func(t *testing.T) {
		if got := PlaceholderOf("Paste the code Anthropic shows after you sign in:", "code#state"); got != "" {
			t.Errorf("expected technical code#state placeholder dropped, got %q", got)
		}
		if got := PlaceholderOf(
			"Complete login in your browser, or paste the final redirect URL here:",
			"http://127.0.0.1:1455/auth/callback",
		); got != "" {
			t.Errorf("expected loopback placeholder dropped, got %q", got)
		}
		if got := PlaceholderOf("GitHub Enterprise URL/domain (blank for github.com)", "company.ghe.com"); got != "company.ghe.com" {
			t.Errorf("expected company.ghe.com kept, got %q", got)
		}
		if got := PlaceholderOf("Paste the address your browser ended on.", "https://…"); got != "https://…" {
			t.Errorf("expected https://… kept, got %q", got)
		}
	})
}

func TestPiAITextsPastedAndRetry(t *testing.T) {
	t.Run("is code alone after Anthropic copy-code note, address after any other", func(t *testing.T) {
		if got := PastedOf([]string{"Complete login in your browser, then copy the code Anthropic shows and paste it here."}); got != PastedCode {
			t.Errorf("PastedOf(copy-code) = %q, want code", got)
		}
		for _, site := range piAISites {
			if site.kind == "note" && site.key == "hidden" && strings.Contains(site.said, "redirect URL") {
				if got := PastedOf([]string{site.said}); got != PastedAddress {
					t.Errorf("%s: PastedOf = %q, want address", site.file, got)
				}
			}
		}
		if got := PastedOf(nil); got != PastedAddress {
			t.Errorf("PastedOf(nil) = %q, want address", got)
		}
	})

	t.Run("says ChatGPT old or code-less return address in address words", func(t *testing.T) {
		var notes []string
		for _, site := range piAISites {
			if site.kind == "note" && site.file == "auth/oauth/openai-chatgpt.ts" && site.key == "hidden" {
				notes = append(notes, site.said)
			}
		}
		chatGPT := PastedOf(notes)
		if chatGPT != PastedAddress {
			t.Fatalf("chatGPT pasted = %q, want address", chatGPT)
		}
		if f, ok := FailureOf("OAuth state mismatch", "OpenAI", chatGPT); !ok || f.Message.Key != "olderAddress" {
			t.Errorf("OAuth state mismatch -> (%+v, %v), want olderAddress", f, ok)
		}
		if f, ok := FailureOf("Missing authorization code", "OpenAI", chatGPT); !ok || f.Message.Key != "noCodeInAddress" {
			t.Errorf("Missing authorization code -> (%+v, %v), want noCodeInAddress", f, ok)
		}
		if f, ok := FailureOf("Paste the full callback URL from the browser", "OpenAI", chatGPT); !ok || f.Message.Key != "wholeAddress" {
			t.Errorf("Paste the full callback URL -> (%+v, %v), want wholeAddress", f, ok)
		}
	})

	t.Run("says Anthropic copy-code failures in code words", func(t *testing.T) {
		if f, ok := FailureOf("OAuth state mismatch", testProvider, PastedCode); !ok || f.Message.Key != "olderCode" {
			t.Errorf("got (%+v, %v), want olderCode", f, ok)
		}
		if f, ok := FailureOf("Missing authorization code", testProvider, PastedCode); !ok || f.Message.Key != "noCode" {
			t.Errorf("got (%+v, %v), want noCode", f, ok)
		}
	})

	t.Run("retry same vs choose", func(t *testing.T) {
		for _, said := range []string{
			"OAuth state mismatch",
			"Missing authorization code",
			"Device flow timed out",
			"Login cancelled",
		} {
			f, ok := FailureOf(said, testProvider, PastedCode)
			if !ok || f.Retry != RetrySame {
				t.Errorf("%q: retry=(%q, %v), want same", said, f.Retry, ok)
			}
		}
		for _, said := range []string{
			"OpenAI Codex device code login is not enabled for this server. Use browser login or verify the server URL.",
			"OAuth callback did not complete.",
			"OpenRouter sign-in timed out",
			"OpenAI Codex device code request failed with status 500",
			"fetch failed",
		} {
			f, ok := FailureOf(said, testProvider, PastedAddress)
			if !ok || f.Retry != RetryChoose {
				t.Errorf("%q: retry=(%q, %v), want choose", said, f.Retry, ok)
			}
		}
	})
}

func TestPiAITextsPublicTextRedaction(t *testing.T) {
	t.Run("passes on every failure site without server answer, still mapped to same key", func(t *testing.T) {
		for _, site := range piAISites {
			if site.kind != "failure" {
				continue
			}
			sent := PublicText(site.said)
			if strings.Contains(sent, testSecret) {
				t.Errorf("%s: PublicText(%q) leaked secret: %q", site.file, site.said, sent)
			}
			pasted := site.pasted
			if pasted == "" {
				pasted = PastedAddress
			}
			failure, ok := FailureOf(sent, testProvider, pasted)
			if !ok || failure.Message.Key != site.key {
				t.Errorf("%s: FailureOf(PublicText(%q)) = (%+v, %v), want key %q", site.file, site.said, failure, ok, site.key)
			}
			if strings.Contains(failure.Detail, testSecret) {
				t.Errorf("%s: failure.Detail leaked secret: %q", site.file, failure.Detail)
			}
		}
	})

	t.Run("keeps token endpoint response on the server", func(t *testing.T) {
		said := "OpenAI Codex token exchange response missing fields: {}"
		if got := PublicText(said); got != "OpenAI Codex token exchange response missing fields" {
			t.Errorf("PublicText = %q", got)
		}
		if f, ok := FailureOf(said, "OpenAI Codex", PastedAddress); !ok || f.Detail != "OpenAI Codex token exchange response missing fields" {
			t.Errorf("FailureOf = (%+v, %v)", f, ok)
		}
	})

	t.Run("keeps Kimi poll serialized answer on the server", func(t *testing.T) {
		said := "Kimi Code token poll response missing fields: {}"
		if got := PublicText(said); got != "Kimi Code token poll response missing fields" {
			t.Errorf("PublicText = %q", got)
		}
		if f, ok := FailureOf(PublicText(said), "Kimi For Coding", PastedAddress); !ok || f.Message.Key != "notUnderstood" {
			t.Errorf("FailureOf = (%+v, %v)", f, ok)
		}
	})

	t.Run("keeps GitHub status whatever its reason phrase", func(t *testing.T) {
		said := "418 I'm a teapot: {}"
		if got := PublicText(said); got != "418" {
			t.Errorf("PublicText = %q, want 418", got)
		}
		if f, ok := FailureOf(PublicText(said), "GitHub Copilot", PastedAddress); !ok || f.Message.Key != "notCompleted" {
			t.Errorf("FailureOf = (%+v, %v)", f, ok)
		}
	})

	t.Run("unknown pi-ai failure keeps at most HTTP status", func(t *testing.T) {
		cases := []struct {
			said string
			want string
		}{
			{"418 I'm a teapot " + testSecret, "HTTP 418"},
			{"Something failed. status=502; body=" + testSecret, "HTTP 502"},
			{"Something failed (HTTP 503): " + testSecret, "HTTP 503"},
			{"Something failed (status 400): " + testSecret, "HTTP 400"},
			{"Unexpected end of JSON input", ""},
			{"Token " + testSecret + " is 12345 long", ""},
		}
		for _, tc := range cases {
			if got := PublicText(tc.said); got != tc.want {
				t.Errorf("PublicText(%q) = %q, want %q", tc.said, got, tc.want)
			}
		}

		f, ok := FailureOf("HTTP 418", testProvider, PastedAddress)
		want := Failure{
			Message: contracts.MessageData{Namespace: PluginName, Key: "failedTo", Params: []any{testProvider}},
			Detail:  "HTTP 418",
			Retry:   RetryChoose,
		}
		if !ok || !reflect.DeepEqual(f, want) {
			t.Errorf("FailureOf(HTTP 418) = (%+v, %v), want %+v", f, ok, want)
		}
	})

	t.Run("every text and pattern in tables is made by at least one site", func(t *testing.T) {
		texts := make([]string, 0, len(piAISites)+len(piAIOutsideTexts))
		for _, s := range piAISites {
			texts = append(texts, s.said)
		}
		for _, s := range piAIOutsideTexts {
			texts = append(texts, s.said)
		}
		checkSaid := func(table string, known Said) {
			for _, text := range texts {
				if known.matches(text) {
					return
				}
			}
			label := known.Exact
			if known.Pattern != nil {
				label = known.Pattern.String()
			}
			t.Errorf("%s rule %q matches no site", table, label)
		}
		for _, r := range Questions {
			for _, s := range r.Said {
				checkSaid("Questions", s)
			}
		}
		for _, r := range Options {
			for _, s := range r.Said {
				checkSaid("Options", s)
			}
		}
		for _, r := range Notes {
			for _, s := range r.Said {
				checkSaid("Notes", s)
			}
		}
		for _, r := range Failures {
			for _, s := range r.Said {
				checkSaid("Failures", s)
			}
		}
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonHTTPResponse(status int, statusText string, body any) *http.Response {
	var raw []byte
	if s, ok := body.(string); ok {
		raw = []byte(s)
	} else {
		raw, _ = json.Marshal(body)
	}
	return &http.Response{
		StatusCode: status,
		Status:     statusText,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(raw)),
	}
}

func runCopilotFailure(t *testing.T, answers func(path string) *http.Response) string {
	t.Helper()
	var errMsg string
	synctest.Test(t, func(t *testing.T) {
		prev := http.DefaultClient
		http.DefaultClient = &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return answers(r.URL.Path), nil
			}),
		}
		defer func() { http.DefaultClient = prev }()

		_, err := ai.LoginGitHubCopilot(context.Background(), ai.CopilotLoginCallbacks{
			OnPrompt:     func(context.Context) (string, error) { return "", nil },
			OnDeviceCode: func(ai.OAuthDeviceCodeInfo) {},
		})
		if err == nil {
			t.Fatal("expected Copilot login to fail")
		}
		errMsg = err.Error()
	})
	return errMsg
}

// Ports apps/p4/plugins/auth/test/pi-ai-texts.test.ts: "Copilot's device flow, driven".
func TestPiAITextsCopilotDeviceFlowDriven(t *testing.T) {
	deviceThen := func(token func() *http.Response) func(string) *http.Response {
		return func(path string) *http.Response {
			if path == "/login/device/code" {
				return jsonHTTPResponse(200, "200 OK", map[string]any{
					"device_code":      "device",
					"user_code":        "ABCD-1234",
					"verification_uri": "https://github.com/login/device",
					"expires_in":       30,
					"interval":         1,
				})
			}
			return token()
		}
	}

	t.Run("says a denied device code as declined", func(t *testing.T) {
		said := runCopilotFailure(t, deviceThen(func() *http.Response {
			return jsonHTTPResponse(200, "200 OK", map[string]any{"error": "access_denied"})
		}))
		f, ok := FailureOf(PublicText(said), "GitHub Copilot", PastedAddress)
		if !ok || f.Message.Key != "declined" {
			t.Fatalf("said=%q -> (%+v, %v), want declined", said, f, ok)
		}
	})

	t.Run("says an expired device code as run out", func(t *testing.T) {
		said := runCopilotFailure(t, deviceThen(func() *http.Response {
			return jsonHTTPResponse(200, "200 OK", map[string]any{"error": "expired_token"})
		}))
		f, ok := FailureOf(PublicText(said), "GitHub Copilot", PastedAddress)
		if !ok || f.Message.Key != "codeRanOut" {
			t.Fatalf("said=%q -> (%+v, %v), want codeRanOut", said, f, ok)
		}
	})

	t.Run("keeps GitHub status never its body", func(t *testing.T) {
		said := runCopilotFailure(t, func(string) *http.Response {
			return jsonHTTPResponse(503, "503 Service Unavailable", "upstream sign-in timed out "+testSecret)
		})
		f, ok := FailureOf(PublicText(said), "GitHub Copilot", PastedAddress)
		if !ok || f.Message.Key != "notCompleted" || f.Detail != "503" {
			t.Fatalf("said=%q -> (%+v, %v), want notCompleted/503", said, f, ok)
		}
	})
}
