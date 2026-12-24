// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
)

// A session keeps the model it was made with or given later (upstream apps/p4 sessions/session.ts); what one chat uses
// is not what the next one starts with.
func TestAChatKeepsItsModel(t *testing.T) {
	c := startTurns(t)
	type chat struct{ ID, Title, Model string }
	var made struct{ Conversation chat }
	c.call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": "a", "model": "acme/one"}, http.StatusCreated, &made)
	a := made.Conversation.ID
	if made.Conversation.Model != "acme/one" {
		t.Fatalf("made with %+v", made.Conversation)
	}
	models := func() map[string]string {
		t.Helper()
		var list struct{ Conversations []chat }
		c.call(http.MethodGet, "/api/durable/conversations", nil, http.StatusOK, &list)
		out := map[string]string{}
		for _, conv := range list.Conversations {
			out[conv.ID] = conv.Model
		}
		return out
	}
	if got := models(); got[a] != "acme/one" || got[c.id] != "" {
		t.Fatalf("listed %v", got)
	}

	c.call(http.MethodPatch, "/api/durable/conversations/"+a, map[string]any{"model": "acme/two"}, http.StatusOK, &made)
	if made.Conversation.Model != "acme/two" || made.Conversation.Title != "a" {
		t.Fatalf("changed to %+v", made.Conversation)
	}
	c.call(http.MethodPatch, "/api/durable/conversations/"+a, map[string]any{}, http.StatusBadRequest, nil)
	c.call(http.MethodPatch, "/api/durable/conversations/999", map[string]any{"model": "acme/two"}, http.StatusNotFound, nil)

	args := func(prompt string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(c.logs, prompt+".args"))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	// A turn that names no model runs on the chat's.
	<-c.send(a, "one")
	if got := args("one"); !strings.Contains(got, "--model acme/two") {
		t.Fatalf("ran %s", got)
	}
	// One that does changes it, as the page may not have reached the server when the person chose.
	c.call(http.MethodPost, "/api/chat/stream", map[string]any{"harness": "pig", "prompt": "two", "model": "acme/three", "durableConversationId": a}, http.StatusOK, nil)
	if got := models(); got[a] != "acme/three" || got[c.id] != "" {
		t.Fatalf("after a turn %v", got)
	}

	// The first message written again starts a new chat, which goes on with the model.
	entries, err := c.rt.DurableConversationEntries(context.Background(), a, 0)
	if err != nil {
		t.Fatal(err)
	}
	again, err := c.rt.RewindDurableConversation(context.Background(), a, entries[0].ID, "again")
	if err != nil {
		t.Fatal(err)
	}
	if got := models()[again.ID]; again.ID == a || got != "acme/three" {
		t.Fatalf("written again on %q", got)
	}
}

func TestANewChatTakesTheDefaultOfTheMoment(t *testing.T) {
	c := startTurns(t)
	bin := filepath.Join(filepath.Dir(filepath.Dir(c.dir)), "home", ".local", "bin", "pig")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf 'provider model\\nacme one\\nacme two\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fleet.ResetModelCache()
	t.Cleanup(fleet.ResetModelCache)
	if err := os.MkdirAll(c.srv.agentDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, model := range []string{"two", "one"} {
		if err := os.WriteFile(filepath.Join(c.srv.agentDir(), "settings.json"), []byte(`{"defaultProvider":"acme","defaultModel":"`+model+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var made struct{ Conversation struct{ ID, Model string } }
		c.call(http.MethodPost, "/api/durable/conversations", map[string]any{"title": model}, http.StatusCreated, &made)
		if made.Conversation.Model != "acme/"+model {
			t.Fatalf("made with %q, want %q", made.Conversation.Model, model)
		}
		ids = append(ids, made.Conversation.ID)
	}
	first, err := c.rt.SetDurableConversationModel(context.Background(), ids[0], "")
	if err != nil || first.Model != "acme/two" {
		t.Fatalf("the first chat runs on %q (%v)", first.Model, err)
	}
}

func TestADeliveredMessageRunsOnTheChatsModel(t *testing.T) {
	a := startAgents(t)
	a.call(http.MethodPatch, "/api/durable/conversations/"+a.b, map[string]any{"model": "acme/two"}, http.StatusOK, nil)
	a.sendTo(a.id, a.b, "hello", http.StatusCreated)
	a.until("the answer", a.answered(a.b, "hello"))
	if got := a.args("hello"); !strings.Contains(got, "--model acme/two") {
		t.Fatalf("ran %s", got)
	}
}
