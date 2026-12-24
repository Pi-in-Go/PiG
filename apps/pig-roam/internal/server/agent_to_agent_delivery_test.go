// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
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

// a2aFakePig answers with the last line of its prompt, which names the files it leaves.
const a2aFakePig = `#!/bin/sh
all="$*"
[ "$1" = --list-models ] && exit 0
for a in "$@"; do last=$a; done
p=$(printf '%s\n' "$last" | tail -n 1)
printf '%s\n' "$all" > "$LOGDIR/$p.args"
printf '%s\n' "$p" >> "$LOGDIR/order"
case $p in hold*) while [ ! -f "$LOGDIR/release" ]; do sleep 0.02; done;; esac
printf '{"type":"text_delta","delta":"re %s"}\n' "$p"
`

type agents struct {
	*turns
	srv *Server
	b   string // a second conversation
}

func startAgents(t *testing.T) *agents {
	t.Helper()
	c := startTurns(t)
	bin := filepath.Join(filepath.Dir(filepath.Dir(c.dir)), "home", ".local", "bin", "pig")
	if err := os.WriteFile(bin, []byte(strings.ReplaceAll(a2aFakePig, "$LOGDIR", c.logs)), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &agents{turns: c, srv: c.srv}
	a.b = a.conversation("Builder")
	return a
}

func (a *agents) conversation(title string) string {
	a.t.Helper()
	var made struct{ Conversation struct{ ID string } }
	a.call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": title}, http.StatusCreated, &made)
	return made.Conversation.ID
}

func (a *agents) write(path string, body map[string]string, want int) AgentToAgentMessage {
	a.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		a.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Host, req.RemoteAddr = "127.0.0.1:8080", "127.0.0.1:4567"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	rec := httptest.NewRecorder()
	a.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != want {
		a.t.Fatalf("POST %s %s = %d %s, want %d", path, raw, rec.Code, rec.Body, want)
	}
	var out struct{ Message AgentToAgentMessage }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out.Message
}

func (a *agents) sendTo(from, to, text string, want int) AgentToAgentMessage {
	a.t.Helper()
	return a.write("/api/agent-to-agent/send", map[string]string{"from": from, "to": to, "body": text}, want)
}

func (a *agents) entriesOf(id string) []runtime.DurableEntryView {
	a.t.Helper()
	entries, err := a.rt.DurableConversationEntries(context.Background(), id, 0)
	if err != nil {
		a.t.Fatal(err)
	}
	return entries
}

func (a *agents) answered(id, text string) func() bool {
	return func() bool {
		entries := a.entriesOf(id)
		return len(entries) > 0 && entries[len(entries)-1].Role == "assistant" && entries[len(entries)-1].Text == "re "+text
	}
}

func (a *agents) stored(id string) AgentToAgentMessage {
	a.t.Helper()
	agentToAgentStoreMu.Lock()
	defer agentToAgentStoreMu.Unlock()
	_, st, err := a.srv.loadA2AStoreLocked()
	if err != nil {
		a.t.Fatal(err)
	}
	for _, m := range st.Messages {
		if m.ID == id {
			return m
		}
	}
	a.t.Fatalf("message %s is not stored", id)
	return AgentToAgentMessage{}
}

func (a *agents) args(prompt string) string {
	a.t.Helper()
	raw, err := os.ReadFile(filepath.Join(a.logs, prompt+".args"))
	if err != nil {
		a.t.Fatal(err)
	}
	return string(raw)
}

func (a *agents) release() {
	a.t.Helper()
	if err := os.WriteFile(filepath.Join(a.logs, "release"), nil, 0o600); err != nil {
		a.t.Fatal(err)
	}
}

func TestAMessageToAnotherAgentRunsItsChat(t *testing.T) {
	a := startAgents(t)
	msg := a.sendTo(a.b, a.id, "ping", http.StatusCreated)
	a.until("the receiving chat answers", a.answered(a.id, "ping"))

	entries := a.entriesOf(a.id)
	if len(entries) != 2 || entries[0].Text != "ping" || entries[0].Sender == nil ||
		entries[0].Sender.Session != a.b || entries[0].Sender.Name != "Builder" {
		t.Fatalf("the receiving chat holds %+v", entries)
	}
	args := a.args("ping")
	if !strings.Contains(args, `<sender kind="agent" session="`+a.b+`" name="Builder"/>`+"\nping") {
		t.Fatalf("the agent was not told who wrote: %s", args)
	}
	if got := a.stored(msg.ID); got.Delivery != a2aDelivered || got.Status != a2aStatusOpen {
		t.Fatalf("stored message %+v", got)
	}
	// The answer stays in that chat: a run never writes back by itself, so two agents can't keep each other busy.
	a.srv.bgRunsWg.Wait()
	if got := a.entriesOf(a.b); len(got) != 0 {
		t.Fatalf("the sender's chat got %+v by itself", got)
	}

	a.sendTo("", a.id, "person", http.StatusCreated)
	a.until("the owner's message is answered", a.answered(a.id, "person"))
	if strings.Contains(a.args("person"), "<sender") {
		t.Fatal("the owner's own message was given another agent's name")
	}
	// The next turn's agent still knows who wrote the first one.
	entries = a.entriesOf(a.id)
	if msgs := transcriptMessages(entries[0]); len(msgs) != 1 || !strings.Contains(marshal(t, msgs[0]), `session=\"`+a.b) {
		t.Fatalf("the agent's session says %v", msgs)
	}
}

func marshal(t *testing.T, v any) string {
	t.Helper()
	var out strings.Builder
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestAnAnswerReachesTheSendersChat(t *testing.T) {
	a := startAgents(t)
	msg := a.sendTo(a.b, a.id, "question", http.StatusCreated)
	a.until("the question is answered", a.answered(a.id, "question"))
	a.write("/api/agent-to-agent/answer", map[string]string{"exchangeId": msg.ExchangeID, "body": "result"}, http.StatusCreated)
	a.until("the sender's chat runs with the answer", a.answered(a.b, "result"))
	if got := a.entriesOf(a.b)[0].Sender; got == nil || got.Session != a.id {
		t.Fatalf("the answer came from %+v", got)
	}
}

func TestMessagesWaitForTheChatAndEachOther(t *testing.T) {
	a := startAgents(t)
	turn := a.send(a.id, "hold")
	a.until("the chat runs", func() bool { return a.started("hold") })
	a.sendTo(a.b, a.id, "first", http.StatusCreated)
	a.sendTo(a.b, a.id, "second", http.StatusCreated)
	if len(a.entriesOf(a.id)) != 1 {
		t.Fatal("a waiting message is in the chat before its turn")
	}
	a.release()
	<-turn
	a.until("the second message is answered", a.answered(a.id, "second"))
	raw, err := os.ReadFile(filepath.Join(a.logs, "order"))
	if err != nil || string(raw) != "hold\nfirst\nsecond\n" {
		t.Fatalf("ran %q %v", raw, err)
	}
}

func TestStoppingAnExchangeWithdrawsIt(t *testing.T) {
	a := startAgents(t)
	turn := a.send(a.id, "hold")
	a.until("the chat runs", func() bool { return a.started("hold") })
	waiting := a.sendTo(a.b, a.id, "never", http.StatusCreated)
	a.write("/api/agent-to-agent/stop", map[string]string{"exchangeId": waiting.ExchangeID}, http.StatusOK)
	a.release()
	<-turn
	a.srv.bgRunsWg.Wait()
	if a.started("never") || len(a.entriesOf(a.id)) != 2 {
		t.Fatalf("a stopped message ran: %+v", a.entriesOf(a.id))
	}
	if got := a.stored(waiting.ID); got.Status != a2aStatusStopped {
		t.Fatalf("stored %+v", got)
	}

	if err := os.Remove(filepath.Join(a.logs, "release")); err != nil {
		t.Fatal(err)
	}
	running := a.sendTo(a.b, a.id, "hold2", http.StatusCreated)
	a.until("the message's run starts", func() bool { return a.started("hold2") })
	a.write("/api/agent-to-agent/stop", map[string]string{"exchangeId": running.ExchangeID}, http.StatusOK)
	a.srv.bgRunsWg.Wait()
	entries := a.entriesOf(a.id)
	if last := entries[len(entries)-1]; !last.Stopped {
		t.Fatalf("the stopped run is saved as %+v", last)
	}
}

// A person's Stop withdraws the peers' queued messages (upstream receiver.ts: the only loop guard beyond words).
func TestStoppingAChatWithdrawsWaitingMessages(t *testing.T) {
	a := startAgents(t)
	turn := a.send(a.id, "hold")
	a.until("the chat runs", func() bool { return a.started("hold") })
	one := a.sendTo(a.b, a.id, "one", http.StatusCreated)
	two := a.sendTo(a.b, a.id, "two", http.StatusCreated)
	a.call(http.MethodPost, "/api/chat/stop", map[string]any{"runId": a.srv.runner.ListRuns()[0].ID}, http.StatusOK, nil)
	<-turn
	a.srv.bgRunsWg.Wait()
	if a.started("one") || a.started("two") {
		t.Fatal("a waiting message ran after Stop")
	}
	for _, m := range []AgentToAgentMessage{one, two} {
		if got := a.stored(m.ID); got.Status != a2aStatusStopped {
			t.Fatalf("stored %+v", got)
		}
	}
}

func TestAMessageGoesOnlyWhereItCanBeRead(t *testing.T) {
	a := startAgents(t)
	a.sendTo(a.b, "999", "lost", http.StatusNotFound)
	a.sendTo("999", a.id, "ghost", http.StatusForbidden)
	a.sendTo(a.id, "0"+a.id, "self", http.StatusBadRequest)
	a.call(http.MethodPost, "/api/durable/conversations/"+a.id+"/archive", map[string]any{"archived": true}, http.StatusOK, nil)
	a.sendTo(a.b, a.id, "archived", http.StatusNotFound)

	quiet := a.conversation("Quiet")
	raw := `{"session":"` + quiet + `","inbox":"replies"}`
	rec := httptest.NewRecorder()
	a.srv.Handler().ServeHTTP(rec, newSameOriginJSONRequest(http.MethodPut, "/api/agent-to-agent/inbox", raw))
	if rec.Code != http.StatusOK {
		t.Fatalf("inbox = %d %s", rec.Code, rec.Body)
	}
	a.sendTo(a.b, quiet, "uninvited", http.StatusForbidden)
	// It wrote, so it takes one reply and no answer to that reply.
	msg := a.sendTo(quiet, a.b, "ask", http.StatusCreated)
	a.write("/api/agent-to-agent/answer", map[string]string{"exchangeId": msg.ExchangeID, "body": "told"}, http.StatusCreated)
	a.until("the reply arrives", a.answered(quiet, "told"))
	a.write("/api/agent-to-agent/answer", map[string]string{"exchangeId": msg.ExchangeID, "body": "thanks"}, http.StatusCreated)
	a.write("/api/agent-to-agent/answer", map[string]string{"exchangeId": msg.ExchangeID, "body": "welcome"}, http.StatusForbidden)
	a.srv.bgRunsWg.Wait()
	for _, never := range []string{"lost", "ghost", "self", "archived", "uninvited", "welcome"} {
		if a.started(never) {
			t.Fatalf("%q ran", never)
		}
	}
}

func TestAMessageWaitingAtShutdownIsDeliveredAtTheNextStart(t *testing.T) {
	a := startAgents(t)
	turn := a.send(a.id, "hold")
	a.until("the chat runs", func() bool { return a.started("hold") })
	waiting := a.sendTo(a.b, a.id, "later", http.StatusCreated)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.srv.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	<-turn
	if got := a.stored(waiting.ID); a.started("later") || got.Status != a2aStatusOpen || got.Delivery != a2aQueued {
		t.Fatalf("after the stop the message is %+v", got)
	}
	next, err := New(a.srv.cfg)
	if err != nil {
		t.Fatal(err)
	}
	listenAndServe(t, next)
	a.until("the message is answered", a.answered(a.id, "later"))
	next.bgRunsWg.Wait()
}
