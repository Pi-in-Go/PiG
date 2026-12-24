// SPDX-License-Identifier: MIT

package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// What is open when its sign-in is ended closes with it.
func TestAnOpenStreamEndsWithItsSignIn(t *testing.T) {
	ts, srv, _, _ := setupSkinExtrasTestServer(t, false)
	rt := srv.cfg.Runtime
	link, err := rt.NewOwnerLink()
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(link, "#")
	_, body := call(t, ts, http.MethodPost, "/_p4/sign-in/owner/", "", `{"token":"`+secret+`"}`)
	token, _ := body["token"].(string)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+"/api/logs/stream", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	logs, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = logs.Body.Close() }()
	if logs.StatusCode != http.StatusOK {
		t.Fatalf("the logs: %d", logs.StatusCode)
	}
	ended := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, logs.Body)
		close(ended)
	}()
	rt.SignInLinks().Close(srv.principalOf(req).SignIn)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the logs stay open after their sign-in ended")
	}
}
