// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	pigroamrt "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// The owner's link led to "404 page not found" on a computer without Node.js.
func TestOwnerLinkSaysWhenNodeIsMissing(t *testing.T) {
	missing := t.TempDir() + "/node"
	t.Setenv("PIG_NODE", missing)
	home := t.TempDir()
	rt, err := pigroamrt.Start(context.Background(), pigroamrt.Options{DataDir: t.TempDir(), HomeDir: home})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	if !rt.NeedsNode() {
		t.Fatal("PiG's words for a missing Node.js changed: NeedsNode does not know them")
	}
	srv, err := New(Config{Host: "127.0.0.1", HomeDir: home, Runtime: rt})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/_p4/sign-in/owner/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	srv.Handler().ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(body, "pig-roam setup") {
		t.Errorf("the owner's link answers %d %q", w.Code, body)
	}
	if strings.Contains(body, missing) {
		t.Errorf("it names a folder of this computer: %q", body)
	}
}
