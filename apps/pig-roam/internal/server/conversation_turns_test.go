// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// fakePig keeps its session as pig does. It saves the session it was given as <log>/<prompt>.jsonl before it answers.
const fakePig = `#!/bin/sh
all="$*"
while [ $# -gt 1 ]; do [ "$1" = --session ] && s=$2; shift; done
p=$1
printf '%s\n' "$all" > "$LOGDIR/$p.args"
pwd > "$LOGDIR/$p.pwd"
case $p in fail*) echo 'Model not found' >&2; exit 1;; esac
[ -f "$s" ] || printf '%s\n' '{"type":"session","version":3,"cwd":"/w","id":"x"}' > "$s"
cp "$s" "$LOGDIR/$p.jsonl"
add() {
  last=$(tail -n 1 "$s" | sed -n 's/.*"type":"message".*/&/p' | sed 's/.*"id":"\([0-9a-z-]*\)".*/\1/')
  parent=null; [ -n "$last" ] && parent="\"$last\""
  printf '{"type":"message","parentId":%s,"message":{"role":"%s","content":[{"type":"text","text":"%s"}]},"id":"%s"}\n' "$parent" "$1" "$2" "$p-$1" >> "$s"
}
add user "$p"
case $p in
tool*) printf '%s\n' '{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":"sleep"}}'; exec sleep 20;;
flood*) x=$(printf '%08000d' 0); yes "{\"type\":\"notice\",\"text\":\"$x\"}" | head -n 2500; : > "$LOGDIR/$p.flooded"; exec sleep 20;;
mix*) for e in '"text_delta","delta":"before"' '"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{}' \
  '"message_end","message":{"role":"assistant","stopReason":"toolUse"}' '"tool_execution_end","toolCallId":"c1","toolName":"bash","result":"ok"' \
  '"message_end","message":{"role":"assistant","stopReason":"error","errorMessage":"503 busy"}' \
  '"auto_retry_start","attempt":1,"maxAttempts":3,"delayMs":10,"errorMessage":"503 busy"' '"auto_retry_end","success":true,"attempt":1'; do
  printf '{"type":%s}\n' "$e"; done;;
held*) printf '%s\n' '{"type":"text_delta","delta":"s"}'; until [ -f "$LOGDIR/$p.go" ]; do sleep 0.05; done;;
slow*) printf '%s\n' '{"type":"text_delta","delta":"s"}'; sleep 1;;
esac
add assistant "re $p"
printf '{"type":"text_delta","delta":"re %s"}\n{"type":"message_end","message":{"role":"assistant","stopReason":"stop"}}\n' "$p"
`

type turns struct {
	t         *testing.T
	ts        *httptest.Server
	srv       *Server
	rt        *runtime.Runtime
	logs, dir string
	id        string
}

func startTurns(t *testing.T, change ...func(*runtime.Options)) *turns {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("the fake agent is a shell script")
	}
	iso, logs := t.TempDir(), t.TempDir()
	bin := filepath.Join(iso, "home", ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "pig"), []byte(strings.ReplaceAll(fakePig, "$LOGDIR", logs)), 0o755); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	opts := runtime.Options{Name: "turns", DataDir: filepath.Join(iso, "data"), IsolatedRoot: iso, CWD: cwd, DisableChord: true}
	for _, each := range change {
		each(&opts)
	}
	rt, err := runtime.Start(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.Close(context.Background()) })
	srv, err := New(Config{Host: "127.0.0.1", CWD: cwd, IsolatedRoot: iso, BinDirs: []string{bin}, Runtime: rt})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	t.Cleanup(srv.cancelAllRuns) // a run that a failed test still holds would keep ts open for good
	c := &turns{t: t, ts: ts, srv: srv, rt: rt, logs: logs}
	c.dir = srv.conversationSessions().dir
	var made struct{ Conversation struct{ ID string } }
	c.call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "t"}, http.StatusCreated, &made)
	c.id = made.Conversation.ID
	return c
}

func (c *turns) call(method, path string, body any, want int, out any) {
	c.t.Helper()
	resp, raw := doJSONRequest(c.t, c.ts.Client(), method, c.ts.URL+path, body)
	if resp.StatusCode != want {
		c.t.Fatalf("%s %s = %d %s", method, path, resp.StatusCode, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.t.Fatal(err)
		}
	}
}

// send starts a turn; the channel gives the status and the whole stream when it is over.
func (c *turns) send(id, prompt string) <-chan string {
	done := make(chan string, 1)
	go func() {
		body := `{"harness":"pig","prompt":"` + prompt + `","durableConversationId":"` + id + `"}`
		resp, err := c.ts.Client().Post(c.ts.URL+"/api/chat/stream", "application/json", strings.NewReader(body))
		if err != nil {
			done <- err.Error()
			return
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		done <- resp.Status + "\n" + string(raw)
	}()
	return done
}

func (c *turns) started(prompt string) bool {
	_, err := os.Stat(filepath.Join(c.logs, prompt+".args"))
	return err == nil
}

func (c *turns) until(what string, ok func() bool) {
	c.t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			c.t.Fatalf("never: %s", what)
		}
	}
}

func (c *turns) entries() []runtime.DurableEntryView {
	c.t.Helper()
	entries, err := c.rt.DurableConversationEntries(context.Background(), c.id, 0)
	if err != nil {
		c.t.Fatal(err)
	}
	return entries
}

func (c *turns) knew(prompt string, want ...string) {
	c.t.Helper()
	wantTexts(c.t, filepath.Join(c.logs, prompt+".jsonl"), want...)
}

func TestFailedStartsAreToldOnce(t *testing.T) {
	c := startTurns(t)
	for _, p := range []string{"one", "fail1", "fail2", "two", "three"} {
		<-c.send(c.id, p)
	}
	c.knew("two", "user:one", "assistant:re one", "user:fail1", "user:fail2")
	c.knew("three", "user:one", "assistant:re one", "user:fail1", "user:fail2", "user:two", "assistant:re two")
}

func TestStoppedToolLeavesNoDataInTheAnswer(t *testing.T) {
	c := startTurns(t)
	turn := c.send(c.id, "tool")
	c.until("the tool is saved as running", func() bool { return c.started("tool") })
	time.Sleep(200 * time.Millisecond)
	c.call(http.MethodPost, "/api/chat/stop", map[string]any{}, http.StatusOK, nil)
	<-turn
	entries := c.entries()
	last := entries[len(entries)-1]
	if last.Role != "assistant" || last.Text != "" || !last.Stopped {
		t.Fatalf("saved answer %+v", last)
	}
	if len(last.Tools) != 1 || last.Tools[0].Status != "err" {
		t.Fatalf("a tool that never finished is saved as %+v", last.Tools)
	}
}

func TestAnswerKeepsTheOrderItHappenedIn(t *testing.T) {
	c := startTurns(t)
	stream := <-c.send(c.id, "mix")
	if !strings.Contains(stream, `"retry":{"attempt":1,"maxAttempts":3,"nextAt":"`) {
		t.Fatalf("the retry is not streamed: %s", stream)
	}
	<-c.send(c.id, "plain")
	entries := c.entries()
	got, err := json.Marshal(entries[1].Parts)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"kind":"text","text":"before"},{"kind":"tool","tool":0},{"kind":"failed","text":"503 busy"},{"kind":"text","text":"re mix"}]`
	if string(got) != want || entries[1].Error != "" || entries[1].Text != "beforere mix" {
		t.Fatalf("saved %s in %+v", got, entries[1])
	}
	if entries[3].Parts != nil {
		t.Fatalf("an answer in one piece is saved in parts: %+v", entries[3].Parts)
	}
}

func TestCompactionDuringATurnReachesTheAgent(t *testing.T) {
	c := startTurns(t)
	<-c.send(c.id, "one")
	turn := c.send(c.id, "slow")
	c.until("the turn runs", func() bool { return c.started("slow") })
	c.call(http.MethodPost, "/api/durable/conversations/"+c.id+"/compact", map[string]any{"summary": "SUMMARY"}, http.StatusOK, nil)
	<-turn
	<-c.send(c.id, "two")
	got := sessionTexts(t, filepath.Join(c.logs, "two.jsonl"))
	if len(got) == 0 || !strings.Contains(got[0], "SUMMARY") || slices.Contains(got, "user:one") {
		t.Fatalf("after a compaction the agent knew %q", got)
	}
}

func TestDeleteEndsTheConversationsTurns(t *testing.T) {
	c := startTurns(t)
	running := c.send(c.id, "tool")
	c.until("the first turn runs", func() bool { return c.started("tool") })
	waiting := c.send("0"+c.id, "waiting")
	c.until("the second message is saved", func() bool { return len(c.entries()) == 2 })
	c.call(http.MethodDelete, "/api/durable/conversations/"+c.id, nil, http.StatusOK, nil)
	<-running
	<-waiting
	if c.started("waiting") {
		t.Fatal("a waiting message ran after its conversation was deleted")
	}
	if left, _ := os.ReadDir(c.dir); len(left) != 0 {
		t.Fatalf("%d session files are left", len(left))
	}
	if got := <-c.send(c.id, "late"); !strings.HasPrefix(got, "409") || c.started("late") {
		t.Fatalf("a deleted conversation took a message: %s", got)
	}
}

func TestStopWithoutARunEndsWaitingMessages(t *testing.T) {
	c := startTurns(t)
	running := c.send(c.id, "tool")
	c.until("the first turn runs", func() bool { return c.started("tool") })
	waiting := c.send(c.id, "waiting")
	c.until("the second message is saved", func() bool { return len(c.entries()) == 2 })
	c.call(http.MethodPost, "/api/chat/stop", map[string]any{}, http.StatusOK, nil)
	<-running
	<-waiting
	if c.started("waiting") {
		t.Fatal("the waiting message ran")
	}
}

func TestToolSwitchesReachTheAgent(t *testing.T) {
	c := startTurns(t)
	c.call(http.MethodPut, "/api/tools", map[string]any{"ticks": map[string]any{"bash": false, "mcp": false}}, http.StatusOK, nil)
	<-c.send(c.id, "one")
	raw, err := os.ReadFile(filepath.Join(c.logs, "one.args"))
	if err != nil || !strings.Contains(string(raw), "--no-mcp --exclude-tools bash ") {
		t.Fatalf("the agent ran with %q (%v)", raw, err)
	}
}

// The server can stop between the agent's last write and its own record of it.
func TestSessionWithUnrecordedTurnIsWrittenAgain(t *testing.T) {
	s := newConversationSessions(t.TempDir())
	q, a := said("1", "user", "q1"), said("2", "assistant", "a1")
	path, err := s.open("7", "/work", []runtime.DurableEntryView{q, a})
	if err != nil {
		t.Fatal(err)
	}
	q2 := said("3", "user", "q2")
	leaf, err := lastSessionEntryID(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := appendTranscript(path, leaf, []runtime.DurableEntryView{q2}); err != nil {
		t.Fatal(err)
	}
	path, err = s.open("7", "/work", []runtime.DurableEntryView{q, a, q2})
	if err != nil {
		t.Fatal(err)
	}
	wantTexts(t, path, "user:q1", "assistant:a1", "user:q2")
}
