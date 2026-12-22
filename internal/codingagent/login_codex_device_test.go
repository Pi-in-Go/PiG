package codingagent

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/tui"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func codexTestAccessToken(accountID string) string {
	claims, _ := json.Marshal(map[string]any{
		"https://api.openai.com/auth": map[string]string{"chatgpt_account_id": accountID},
	})
	return "header." + base64.RawURLEncoding.EncodeToString(claims) + ".signature"
}

func TestOpenAICodexLoginDeviceCodeSelectionStartsDeviceFlow(t *testing.T) {
	var browserOpened atomic.Bool
	origBrowser := openBrowser
	t.Cleanup(func() { openBrowser = origBrowser })
	openBrowser = func(string) error {
		browserOpened.Store(true)
		return nil
	}

	releasePoll := make(chan struct{})
	accessToken := codexTestAccessToken("acct-device-666")
	origClient := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = origClient })
	http.DefaultClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			jsonResp := func(status int, body string) *http.Response {
				return &http.Response{
					StatusCode: status,
					Body:       io.NopCloser(strings.NewReader(body)),
					Header:     http.Header{"Content-Type": []string{"application/json"}},
				}
			}
			switch r.URL.Path {
			case "/api/accounts/deviceauth/usercode":
				return jsonResp(http.StatusOK, `{"device_auth_id":"dev-666","user_code":"WXYZ-7890","interval":0}`), nil
			case "/api/accounts/deviceauth/token":
				select {
				case <-releasePoll:
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
				return jsonResp(http.StatusOK, `{"authorization_code":"ac-666","code_verifier":"cv-666"}`), nil
			case "/oauth/token":
				return jsonResp(http.StatusOK, `{"access_token":"`+accessToken+`","refresh_token":"ref-666","expires_in":3600}`), nil
			default:
				t.Errorf("unexpected HTTP request path %q", r.URL.Path)
				return jsonResp(http.StatusNotFound, `{}`), nil
			}
		}),
	}

	m := newPostLoginTestMode(t)
	m.layout = tui.NewContainer(m.chatContainer, m.editorContainer)
	done := make(chan error, 1)
	go func() { done <- m.runLoginOpenAICodex(t.Context()) }()

	waitForRender(t, m.editorContainer, "Select OpenAI Codex login method:")
	// Move to option 2 ("Device code login (headless)") and confirm.
	deliverModalInput(t, m, []byte("\x1b[B"))
	waitForRender(t, m.editorContainer, "Device code login (headless)")
	deliverModalInput(t, m, []byte("\r"))

	waitForRender(t, m.editorContainer, "https://auth.openai.com/codex/device")
	waitForRender(t, m.editorContainer, "WXYZ-7890")
	close(releasePoll)

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("device code login failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("device code login did not complete; dialog:\n%s", plainRender(m.editorContainer))
	}

	if browserOpened.Load() {
		t.Fatal("device code login opened a browser window")
	}

	auth, err := ai.NewAuthStorage(filepath.Join(m.opts.AgentDir, "auth.json"))
	if err != nil {
		t.Fatalf("auth storage: %v", err)
	}
	cred, ok, err := auth.Get("openai-codex")
	if err != nil {
		t.Fatalf("auth.Get: %v", err)
	}
	if !ok {
		t.Fatal("openai-codex credential was not saved")
	}
	if cred.AccountID != "acct-device-666" {
		t.Fatalf("accountId = %q, want %q", cred.AccountID, "acct-device-666")
	}
}
