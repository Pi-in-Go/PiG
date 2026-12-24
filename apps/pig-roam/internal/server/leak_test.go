// SPDX-License-Identifier: MIT
package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	goruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// serverGoroutines lists the running goroutines started by this package or the terminal emulator.
func serverGoroutines() []string {
	buf := make([]byte, 4<<20)
	buf = buf[:goruntime.Stack(buf, true)]
	var ours []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		at := strings.LastIndex(g, "created by ")
		if at >= 0 && (strings.Contains(g[at:], "pig-roam/internal/server.(") || strings.Contains(g[at:], "net/http.(*Server).Serve")) {
			ours = append(ours, g)
		}
	}
	return ours
}

func TestConcurrentBrowsersLeaveNothingRunning(t *testing.T) {
	_, srv, _, _ := setupSkinExtrasTestServer(t, false)
	before := len(serverGoroutines())
	base := listenAndServe(t, srv)
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 32}, Timeout: 30 * time.Second}

	do := func(method, path, body string, want int) []byte {
		req, err := http.NewRequest(method, base+path, strings.NewReader(body))
		if err != nil {
			t.Error(err)
			return nil
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		resp, err := client.Do(req)
		if err != nil {
			t.Errorf("%s %s: %v", method, path, err)
			return nil
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Errorf("%s %s = %d %s, want %d", method, path, resp.StatusCode, raw, want)
		}
		return raw
	}

	var wg sync.WaitGroup
	for browser := range 6 {
		wg.Go(func() {
			// Stays open until Shutdown.
			stream, err := http.Get(base + "/api/logs/stream")
			if err != nil {
				t.Error(err)
				return
			}
			t.Cleanup(func() { _ = stream.Body.Close() })

			for round := range 4 {
				for _, path := range []string{"/", "/api/health", "/api/runtime", "/api/plugins", "/api/sessions", "/api/durable/conversations", "/api/workspace/status", "/api/runs", "/api/prefs"} {
					do(http.MethodGet, path, "", http.StatusOK)
				}
				do(http.MethodPost, "/api/durable/conversations", fmt.Sprintf(`{"title":"b%d-%d"}`, browser, round), http.StatusCreated)
			}
			if !ptySupported {
				return
			}
			var opened struct{ ID, WsURL string }
			if raw := do(http.MethodPost, "/api/terminals", `{}`, http.StatusCreated); json.Unmarshal(raw, &opened) != nil {
				return
			}
			conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(base, "http")+opened.WsURL+"&format=cells", http.Header{"Origin": {base}})
			if err != nil {
				t.Error(err)
				return
			}
			if _, _, err := conn.ReadMessage(); err != nil {
				t.Errorf("first frame: %v", err)
			}
			switch browser % 3 {
			case 0: // The tab is closed.
				_ = conn.Close()
			case 1: // The terminal is closed.
				do(http.MethodDelete, "/api/terminals/"+opened.ID, "", http.StatusOK)
				_ = conn.Close()
			default: // Left open for Shutdown.
				t.Cleanup(func() { _ = conn.Close() })
			}
		})
	}
	wg.Wait()
	shutdownPromptly(t, srv)
	client.CloseIdleConnections()
	http.DefaultClient.CloseIdleConnections()

	if left := srv.terminals.list(); len(left) != 0 {
		t.Errorf("terminals left: %+v", left)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		left := serverGoroutines()
		if len(left) <= before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines left, %d before:\n%s", len(left), before, strings.Join(left, "\n\n"))
		}
		time.Sleep(10 * time.Millisecond)
	}
}
