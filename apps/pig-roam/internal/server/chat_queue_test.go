// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type steered struct {
	Mode  string    `json:"mode"`
	Queue chatState `json:"queue"`
}

func (c *turns) live() chatState {
	c.t.Helper()
	var got struct {
		Live chatState `json:"live"`
	}
	c.call(http.MethodGet, "/api/durable/conversations/"+c.id+"/entries", nil, http.StatusOK, &got)
	return got.Live
}

// steer sends a message to a working agent and returns what then waits in its chat.
func (c *turns) steer(run, text string, status int) steered {
	c.t.Helper()
	var got steered
	out := any(&got)
	if status != http.StatusOK {
		out = nil
	}
	c.call(http.MethodPost, "/api/chat/steer", map[string]any{"runId": run, "text": text, "mode": "steer"}, status, out)
	return got
}

func (c *turns) take(what string) []queuedMessage {
	c.t.Helper()
	var got struct {
		Taken []queuedMessage `json:"taken"`
	}
	c.call(http.MethodPost, "/api/chat/queue", map[string]any{"conversationId": c.id, "take": what}, http.StatusOK, &got)
	return got.Taken
}

// hold starts a run that goes on until release, and returns its id and its stream.
func (c *turns) hold(prompt string) (id string, stream <-chan string) {
	c.t.Helper()
	stream = c.send(c.id, prompt)
	c.until("the run is under way", func() bool { id = c.live().RunID; return id != "" && c.started(prompt) })
	return id, stream
}

func (c *turns) release(prompt string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.logs, prompt+".go"), nil, 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func texts(items []queuedMessage) []string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.Text)
	}
	return out
}

func (c *turns) said() []string {
	c.t.Helper()
	var out []string
	for _, entry := range c.entries() {
		out = append(out, entry.Role+":"+entry.Text)
	}
	return out
}

func TestMessagesWaitForTheRunAndFollowItInOrder(t *testing.T) {
	c := startTurns(t)
	run, stream := c.hold("held")
	if got := c.steer(run, "two", http.StatusOK); got.Mode != "queue" || !slices.Equal(texts(got.Queue.Queued), []string{"two"}) {
		t.Fatalf("the message is held as %+v", got)
	}
	c.steer(run, "three", http.StatusOK)
	c.steer(run, "unwanted", http.StatusOK)
	// A page that opens the chat now sees them; one of them is taken back, once.
	state := c.live()
	if !slices.Equal(texts(state.Queued), []string{"two", "three", "unwanted"}) || c.started("two") {
		t.Fatalf("a reload shows %+v", state)
	}
	if got := texts(c.take(state.Queued[2].ID)); !slices.Equal(got, []string{"unwanted"}) {
		t.Fatalf("took %q", got)
	}
	if got := c.take(state.Queued[2].ID); len(got) != 0 {
		t.Fatalf("took it twice: %+v", got)
	}
	c.release("held")
	if got := <-stream; !strings.Contains(got, `event: next`) || !strings.Contains(got, `"message":"two"`) {
		t.Fatalf("the page is not told what follows: %s", got)
	}
	c.until("both messages are answered", func() bool { return len(c.entries()) == 6 })
	want := []string{"user:held", "assistant:sre held", "user:two", "assistant:re two", "user:three", "assistant:re three"}
	if got := c.said(); !slices.Equal(got, want) {
		t.Fatalf("the chat is %q", got)
	}
	c.until("nothing runs", func() bool { return c.live().RunID == "" })
	c.steer(run, "late", http.StatusNotFound)
}

func TestStopReturnsWhatWaited(t *testing.T) {
	c := startTurns(t)
	run, stream := c.hold("held")
	c.steer(run, "two", http.StatusOK)
	c.steer(run, "three", http.StatusOK)
	c.call(http.MethodPost, "/api/chat/stop", map[string]any{"runId": run}, http.StatusOK, nil)
	if got := <-stream; strings.Contains(got, "event: next") {
		t.Fatalf("Stop started a waiting message: %s", got)
	}
	if state := c.live(); state.Returned != 2 || len(state.Queued) != 0 {
		t.Fatalf("after Stop the chat holds %+v", state)
	}
	if got := texts(c.take("returned")); !slices.Equal(got, []string{"two", "three"}) {
		t.Fatalf("Stop returned %q", got)
	}
	if got := c.take("returned"); len(got) != 0 {
		t.Fatalf("returned twice: %+v", got)
	}
	if got := c.said(); len(got) != 2 || c.started("two") {
		t.Fatalf("the chat is %q", got)
	}
}

// A page may still name the run that just ended.
func TestStopReachesTheRunThatFollowed(t *testing.T) {
	c := startTurns(t)
	run, _ := c.hold("held")
	c.steer(run, "held2", http.StatusOK)
	c.release("held")
	c.until("the waiting message runs", func() bool { return c.started("held2") && c.live().RunID != run })
	c.call(http.MethodPost, "/api/chat/stop", map[string]any{"runId": run}, http.StatusOK, nil)
	c.until("it is stopped", func() bool { entries := c.entries(); return len(entries) == 4 && entries[3].Stopped })
}

func TestAPageThatLeftFollowsTheRunFromItsStart(t *testing.T) {
	c := startTurns(t)
	ctx, leave := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ts.URL+"/api/chat/stream",
		strings.NewReader(`{"harness":"pig","prompt":"held","durableConversationId":"`+c.id+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	c.until("the run is under way", func() bool { return c.started("held") })
	leave()
	_ = resp.Body.Close()
	state := c.live()
	if entries := c.entries(); state.EntryID != entries[0].ID {
		t.Fatalf("the run answers %q, not %q", state.EntryID, entries[0].ID)
	}
	follow, err := c.ts.Client().Get(c.ts.URL + "/api/chat/stream?runId=" + url.QueryEscape(state.RunID))
	if err != nil {
		t.Fatal(err)
	}
	defer follow.Body.Close()
	c.release("held")
	raw, err := io.ReadAll(follow.Body)
	if err != nil || strings.Count(string(raw), "event: start") != 1 || !strings.Contains(string(raw), `"text":"re held"`) {
		t.Fatalf("the page that came back got %s (%v)", raw, err)
	}
	c.call(http.MethodGet, "/api/chat/stream?runId="+url.QueryEscape(state.RunID), nil, http.StatusNotFound, nil)
}

func TestWaitingMessagesOutliveTheirServerAndDoNotStart(t *testing.T) {
	c := startTurns(t)
	run, _ := c.hold("held")
	c.steer(run, "two", http.StatusOK)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	again, err := New(c.srv.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if state := again.chatStateOf(conversationKey(c.id)); state.Returned != 1 || len(state.Queued) != 0 {
		t.Fatalf("the next server holds %+v", state)
	}
}

func TestDeletedChatForgetsWhatWaited(t *testing.T) {
	c := startTurns(t)
	run, stream := c.hold("held")
	c.steer(run, "two", http.StatusOK)
	c.call(http.MethodDelete, "/api/durable/conversations/"+c.id, nil, http.StatusOK, nil)
	<-stream
	if state := c.srv.chatStateOf(conversationKey(c.id)); state.Returned+len(state.Queued) != 0 || c.started("two") {
		t.Fatalf("a deleted chat holds %+v", state)
	}
}

// The run of a session file ends with its page, so what waited for it is there when the file is opened again.
func TestSessionFileReturnsWhatWaitedWhenItsPageLeaves(t *testing.T) {
	c := startTurns(t)
	path := filepath.Join(c.logs, "own")
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ts.URL+"/api/chat/stream",
		strings.NewReader(`{"harness":"pig","prompt":"held","sessionPath":"`+path+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	c.until("the run is under way", func() bool { return c.started("held") })
	c.steer(c.srv.chatStateOf(sessionKey(path)).RunID, "two", http.StatusOK)
	leave()
	c.until("the message is returned", func() bool { return c.srv.chatStateOf(sessionKey(path)).Returned == 1 })
	if c.started("two") {
		t.Fatal("it was sent")
	}
}
