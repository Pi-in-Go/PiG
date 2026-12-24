// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// What an edit changed reaches the page while the turn runs and again when the chat is loaded; so do a long call's
// whole arguments.
func TestAnswerKeepsWhatItsEditsChanged(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("shell script fake harness runs on Unix")
	}
	work, bin, root := t.TempDir(), t.TempDir(), t.TempDir()
	args, _ := json.Marshal(map[string]any{"path": "a.go", "edits": []any{map[string]any{"oldText": strings.Repeat("old\n", 1500), "newText": "new"}}})
	script := `#!/bin/sh
printf '%s\n' '{"type":"tool_execution_start","toolCallId":"t1","toolName":"edit","args":` + string(args) + `}'
printf '%s\n' '{"type":"tool_execution_end","toolCallId":"t1","toolName":"edit","isError":false,"result":{"content":[{"type":"text","text":"Successfully replaced 1 block(s)"}],"details":{"diff":" 1 a\n-2 b\n+2 c","patch":"--- a"}}}'
printf '%s\n' '{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"done"}}'
`
	if err := os.WriteFile(filepath.Join(bin, "pig-edits"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rt, err := runtime.Start(ctx, runtime.Options{Name: "edits", IsolatedRoot: root, CWD: work, DisableChord: true})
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
	body, _ := json.Marshal(map[string]any{"harness": "pig-edits", "prompt": "hi", "durableConversationId": conv.ID})
	resp, err := ts.Client().Post(ts.URL+"/api/chat/stream", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	stream, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	const want = " 1 a\n-2 b\n+2 c"
	live := ""
	for line := range strings.Lines(string(stream)) {
		var ev struct {
			Type    string
			Details struct{ Diff string }
		}
		if data, ok := strings.CutPrefix(line, "data: "); ok && json.Unmarshal([]byte(data), &ev) == nil && ev.Type == "tool_end" {
			live = ev.Details.Diff
		}
	}
	if live != want {
		t.Errorf("the stream says the edit changed %q\n%s", live, stream)
	}
	got, err := ts.Client().Get(ts.URL + "/api/durable/conversations/" + conv.ID + "/entries")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = got.Body.Close() }()
	var saved struct {
		Entries []struct {
			Tools []struct {
				Args    string
				Details map[string]string
			}
		}
	}
	if err := json.NewDecoder(got.Body).Decode(&saved); err != nil || len(saved.Entries) != 2 || len(saved.Entries[1].Tools) != 1 {
		t.Fatalf("loaded %+v (%v)", saved, err)
	}
	tool := saved.Entries[1].Tools[0]
	if len(tool.Details) != 1 || tool.Details["diff"] != want {
		t.Errorf("loaded again, the edit changed %q", tool.Details)
	}
	if !json.Valid([]byte(tool.Args)) || len(tool.Args) < 6000 {
		t.Errorf("the arguments were cut: %d bytes ending in %q", len(tool.Args), tool.Args[max(0, len(tool.Args)-20):])
	}
}
