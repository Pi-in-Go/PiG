// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// A turn that asked the model twice keeps what the last request measured, which is the context's size, and both together.
func TestAnswerKeepsWhatItsRequestsMeasured(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}
	work, bin, root := t.TempDir(), t.TempDir(), t.TempDir()
	script := `#!/bin/sh
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","usage":{"input":100,"output":25,"cacheRead":10,"cost":{"input":0.1,"output":0.15,"total":0.25}}}}'
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"done"}}'
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","usage":{"input":40,"output":5,"cacheRead":110,"cost":{"input":0.2,"output":0.1,"cacheRead":0.15,"cacheWrite":0.05,"total":0.5}}}}'
`
	if err := os.WriteFile(filepath.Join(bin, "pig-usage"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rt, err := runtime.Start(ctx, runtime.Options{Name: "usage", IsolatedRoot: root, CWD: work, DisableChord: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(ctx) })
	srv, err := New(Config{Host: "127.0.0.1", CWD: work, IsolatedRoot: root, BinDirs: []string{bin}, Runtime: rt})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	conv, err := rt.CreateDurableConversation(ctx, "c", work)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"harness": "pig-usage", "prompt": "hi", "durableConversationId": conv.ID})
	resp, err := ts.Client().Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	stream, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	entries, err := rt.DurableConversationEntries(ctx, conv.ID, 10)
	if err != nil || len(entries) != 2 {
		t.Fatalf("%d entries (%v) after:\n%s", len(entries), err, stream)
	}
	last, spent := entries[1].Usage, entries[1].Spent
	if last == nil || last.TotalTokens != 155 || last.Input != 40 || last.CacheRead != 110 || last.Cost.Total != 0.5 || last.Cost.CacheRead != 0.15 {
		t.Fatalf("last request = %+v", last)
	}
	if spent == nil || spent.TotalTokens != 290 || spent.Input != 140 || spent.Output != 30 || spent.Cost.Total != 0.75 {
		t.Fatalf("requests together = %+v", spent)
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
	if c := spent.Cost; !near(c.Input, 0.3) || !near(c.Output, 0.25) || !near(c.CacheRead, 0.15) || !near(c.CacheWrite, 0.05) {
		t.Fatalf("cost of each kind of token = %+v", c)
	}
	if !strings.Contains(string(stream), `"cost":{"input":0.2,"output":0.1,"cacheRead":0.15,"cacheWrite":0.05,"total":0.5}`) {
		t.Fatalf("the page isn't told the cost of each kind of token:\n%s", stream)
	}
}
