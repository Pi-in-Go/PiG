// SPDX-License-Identifier: MIT

//go:build unix

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// keyedPig lists a model of "box" while it holds that endpoint's key, and Anthropic's while it holds Anthropic's, as pig
// does. A turn answers whether each key reached it, never the key.
const keyedPig = `#!/bin/sh
if [ "$1" = "--list-models" ]; then
echo 'provider  model  context  max-out  thinking  images'
[ -n "$PIG_ROAM_KEY_BOX" ] && echo 'box  m1  128K  16.4K  no  no'
[ -n "$ANTHROPIC_API_KEY" ] && echo 'anthropic  claude  200K  64K  yes  yes'
exit 0
fi
[ "$PIG_ROAM_KEY_BOX" = "sk-box-canary-1234567" ] && said="BOX_KEY_HERE"
[ -n "$UNRELATED_SECRET" ] && said="$said LEAK"
echo '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"'"$said"'"}}'
`

func setupProviderSetupServer(t *testing.T) (http.Handler, *runtime.Runtime, string) {
	t.Helper()
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_OAUTH_TOKEN"} {
		t.Setenv(name, "")
	}
	root, home, bin := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pig"), []byte(keyedPig), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	rt, err := runtime.Start(ctx, runtime.Options{Name: "provider-setup", IsolatedRoot: root, CWD: root, URL: "http://127.0.0.1:18831"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	srv, err := New(Config{Host: "127.0.0.1", CWD: root, HomeDir: home, IsolatedRoot: root, BinDirs: []string{bin}, Runtime: rt})
	if err != nil {
		t.Fatal(err)
	}
	return srv.Handler(), rt, filepath.Join(home, ".pig", "agent", "models.json")
}

func askSetup(t *testing.T, h http.Handler, path string, body any) (int, string) {
	t.Helper()
	method, text := http.MethodGet, ""
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		method, text = http.MethodPost, string(raw)
	}
	req := newLoopbackRequest(method, path, strings.NewReader(text))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "canary") {
		t.Errorf("%s answered with a key: %s", path, rec.Body.String())
	}
	return rec.Code, rec.Body.String()
}

func TestCompatibleEndpointReachesTheAgentWithItsKey(t *testing.T) {
	h, rt, models := setupProviderSetupServer(t)
	const key = "sk-box-canary-1234567"
	if code, body := askSetup(t, h, "/api/providers/setup/make", map[string]any{"address": "http://127.0.0.1:9/v1", "api": "openai-completions", "name": "Box", "key": key}); code != http.StatusOK || !strings.Contains(body, `"id":"box"`) {
		t.Fatalf("make = %d %s", code, body)
	}
	if raw, _ := os.ReadFile(models); strings.Contains(string(raw), "canary") || !strings.Contains(string(raw), "$PIG_ROAM_KEY_BOX") {
		t.Errorf("models.json = %s", raw)
	}
	if code, body := askSetup(t, h, "/api/providers/setup/model", map[string]any{"provider": "box", "model": "m1", "definition": map[string]any{"id": "m1", "name": "Model One"}}); code != http.StatusOK || !strings.Contains(body, `"name":"Model One"`) {
		t.Fatalf("model = %d %s", code, body)
	}
	if _, body := askSetup(t, h, "/api/models", nil); !strings.Contains(body, `"box/m1"`) {
		t.Errorf("the endpoint's model is not offered: %s", body)
	}
	if _, err := rt.SetSecret("UNRELATED_SECRET", "x"); err != nil {
		t.Fatal(err)
	}
	if _, body := askSetup(t, h, "/api/chat/stream", map[string]any{"harness": "pig", "prompt": "hi", "model": "box/m1"}); !strings.Contains(body, "BOX_KEY_HERE") || strings.Contains(body, "LEAK") {
		t.Errorf("the turn = %s", body)
	}
	if code, body := askSetup(t, h, "/api/providers/setup/rename", map[string]any{"provider": "box", "name": "My box"}); code != http.StatusOK || !strings.Contains(body, `"name":"My box"`) {
		t.Errorf("rename = %d %s", code, body)
	}
	if code, body := askSetup(t, h, "/api/providers/setup/disconnect", map[string]any{"provider": "box"}); code != http.StatusOK {
		t.Fatalf("disconnect = %d %s", code, body)
	}
	if _, body := askSetup(t, h, "/api/providers/setup", nil); strings.Contains(body, `"box"`) {
		t.Errorf("still listed: %s", body)
	}
	if _, ok, _ := rt.ResolveSecret("PIG_ROAM_KEY_BOX"); ok {
		t.Error("the key stayed in the vault")
	}
	if raw, _ := os.ReadFile(models); strings.Contains(string(raw), `"box"`) {
		t.Errorf("the entry stayed: %s", raw)
	}
}

func TestStoredKeyOfABuiltInProviderReachesTheAgent(t *testing.T) {
	h, rt, _ := setupProviderSetupServer(t)
	if _, body := askSetup(t, h, "/api/models", nil); strings.Contains(body, "anthropic/claude") {
		t.Fatalf("offered without a key: %s", body)
	}
	if _, err := rt.SetSecret("ANTHROPIC_API_KEY", "sk-ant-canary-1234567"); err != nil {
		t.Fatal(err)
	}
	if _, body := askSetup(t, h, "/api/models", nil); !strings.Contains(body, "anthropic/claude") {
		t.Errorf("signed in, and its models are not offered: %s", body)
	}
	_, body := askSetup(t, h, "/api/providers/setup", nil)
	if !strings.Contains(body, `"id":"anthropic"`) || !strings.Contains(body, `"key":{"kind":"stored"}`) || !strings.Contains(body, `"disconnect":true`) {
		t.Errorf("setup = %s", body)
	}
	if code, body := askSetup(t, h, "/api/providers/setup/disconnect", map[string]any{"provider": "anthropic"}); code != http.StatusOK {
		t.Fatalf("disconnect = %d %s", code, body)
	}
	if _, body := askSetup(t, h, "/api/models", nil); strings.Contains(body, "anthropic/claude") {
		t.Errorf("disconnected, and still offered: %s", body)
	}
}

// A sign-in made from an older view of the provider is refused, and the key in use stays.
func TestARefusedSignInKeepsTheKey(t *testing.T) {
	h, rt, _ := setupProviderSetupServer(t)
	if code, body := askSetup(t, h, "/api/providers/setup/make", map[string]any{"address": "http://127.0.0.1:9/v1", "api": "openai-completions", "name": "Box", "key": "first"}); code != http.StatusOK {
		t.Fatalf("make = %d %s", code, body)
	}
	if code, body := askSetup(t, h, "/api/providers/setup/sign-in", map[string]any{"provider": "box", "key": "second", "revision": "older"}); code != http.StatusConflict {
		t.Fatalf("sign-in = %d %s", code, body)
	}
	if key, _, _ := rt.ResolveSecret("PIG_ROAM_KEY_BOX"); key != "first" {
		t.Errorf("the key is %q", key)
	}
	if code, body := askSetup(t, h, "/api/providers/setup/sign-in", map[string]any{"provider": "box", "key": "second"}); code != http.StatusOK {
		t.Fatalf("sign-in = %d %s", code, body)
	}
	if key, _, _ := rt.ResolveSecret("PIG_ROAM_KEY_BOX"); key != "second" {
		t.Errorf("the key is %q", key)
	}
}

func TestProviderSetupRefusesWithoutSayingValues(t *testing.T) {
	h, rt, models := setupProviderSetupServer(t)
	if err := os.MkdirAll(filepath.Dir(models), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(models, []byte(`{"providers":{"file":{"baseUrl":"http://x/v1","api":"openai-completions","apiKey":"sk-canary","headers":{"A":"canary"},"models":[{"id":"a"}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, each := range []struct {
		change string
		body   map[string]any
		want   string
	}{
		{"make", map[string]any{"address": "localhost", "api": "openai-completions", "key": "k"}, "http://"},
		{"make", map[string]any{"address": "http://x", "api": "openai-completions"}, "key"},
		{"disconnect", map[string]any{"provider": "file"}, "edit the file"},
		{"connection", map[string]any{"provider": "file", "patch": map[string]any{"baseUrl": "http://y"}}, "edit the file"},
		{"values", map[string]any{"provider": "file"}, "edit the file"},
		{"sign-in", map[string]any{"provider": "file", "key": "k"}, "no such change"},
		{"nothing", map[string]any{"provider": "file"}, "no such change"},
	} {
		if code, body := askSetup(t, h, "/api/providers/setup/"+each.change, each.body); code != http.StatusBadRequest || !strings.Contains(body, each.want) {
			t.Errorf("%s = %d %s", each.change, code, body)
		}
	}
	// Its key in the vault is this app's, and can be taken out without the file.
	if _, err := rt.SetSecret("PIG_ROAM_KEY_FILE", "k"); err != nil {
		t.Fatal(err)
	}
	if code, body := askSetup(t, h, "/api/providers/setup/disconnect", map[string]any{"provider": "file"}); code != http.StatusOK {
		t.Errorf("disconnect with a key = %d %s", code, body)
	}
	if _, held, _ := rt.ResolveSecret("PIG_ROAM_KEY_FILE"); held {
		t.Error("the key stayed in the vault")
	}
	if code, body := askSetup(t, h, "/api/providers/setup", nil); code != http.StatusOK || !strings.Contains(body, `"kept":true`) || !strings.Contains(body, `"kind":"set"`) {
		t.Errorf("setup = %d %s", code, body)
	}
}
