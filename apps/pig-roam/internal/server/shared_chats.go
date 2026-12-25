// SPDX-License-Identifier: MIT

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
)

// What a person who is not an owner does in a chat that is shared with them: a member of its project sends to its agent,
// stops it and answers what it asks, and everybody the chat is shared with watches it work. The chat decides where and
// with what its agent runs; the person does not. The agent works on this computer as its owner's does, so who may send
// may do what the owner's agent may.

const readOnlyMsg = "read-only callers cannot send prompts"

// accessRecheck is how often what stays open asks whether its reader may still see it. A variable, for the tests.
var accessRecheck = 5 * time.Second

// writer is who sent a message. The zero one is the owner of this computer.
type writer struct{ person, name string }

// writerOf returns who sends r.
func (s *Server) writerOf(r *http.Request) writer {
	caller, _, ok := s.callerForRequest(r)
	if !ok || caller.Person == s.cfg.Runtime.ThingsWorld().MachineOwner() {
		return writer{}
	}
	me := s.meForRequest(r)
	if me == nil {
		return writer{}
	}
	return writer{person: caller.Person, name: me.Name}
}

// mayIn says whether the caller has access in a chat, and answers the request itself when not. An owner has it
// everywhere, also where there is no chat; for anybody else a chat that is not shared does not exist.
func (s *Server) mayIn(w http.ResponseWriter, r *http.Request, conversation string, access runtime.SharedAccess) (owner, ok bool) {
	canSend, _, status, msg := s.callerCanSend(r)
	if canSend {
		return true, true
	}
	if status == http.StatusUnauthorized {
		writeJSONError(w, status, msg)
		return false, false
	}
	if conversation == "" { // what is in no chat is the owner's
		writeJSONError(w, http.StatusForbidden, readOnlyMsg)
		return false, false
	}
	switch has := s.sharedAccess(r.Context(), r, conversation); {
	case has == runtime.NotShared:
		writeJSONError(w, http.StatusNotFound, runtime.ErrNotShared.Error())
	case has < access:
		writeJSONError(w, http.StatusForbidden, readOnlyMsg)
	default:
		return false, true
	}
	return false, false
}

func (s *Server) sharedAccess(ctx context.Context, r *http.Request, conversation string) runtime.SharedAccess {
	caller, _, ok := s.callerForRequest(r)
	if !ok || conversation == "" {
		return runtime.NotShared
	}
	_, access, err := s.cfg.Runtime.SharedConversation(ctx, caller, conversation)
	if err != nil {
		return runtime.NotShared
	}
	return access
}

// mayInRun is mayIn for the chat of a run. One in a chat that is not shared answers as one that is over does.
func (s *Server) mayInRun(w http.ResponseWriter, r *http.Request, runID string, access runtime.SharedAccess) bool {
	conversation := ""
	if runID != "" {
		c := s.chats()
		if _, run := c.findRun(runID); run != nil {
			conversation = run.turn.conversation
		}
		c.mu.Unlock()
	}
	if s.sharedAccess(r.Context(), r, conversation) == runtime.NotShared {
		conversation = ""
	}
	_, ok := s.mayIn(w, r, conversation, access)
	return ok
}

// mayStillSend says whether the writer of a turn may send it now: one that waited may have lost its chat meanwhile.
func (s *Server) mayStillSend(ctx context.Context, turn chatTurn) bool {
	if turn.by.person == "" || s.cfg.Runtime.ThingsWorld().IsOwner(turn.by.person) {
		return true
	}
	_, access, err := s.cfg.Runtime.SharedConversation(ctx, things.PersonCaller(turn.by.person), turn.conversation)
	return err == nil && access >= runtime.MaySend
}

// harnessOfChat names the agent that answered last in a chat, or pig.
func (s *Server) harnessOfChat(ctx context.Context, conversation string) string {
	entries, err := s.cfg.Runtime.DurableConversationEntries(ctx, conversation, 100)
	if err == nil {
		for _, entry := range slices.Backward(entries) {
			if entry.Role == "assistant" && entry.Harness != "" {
				return entry.Harness
			}
		}
	}
	return "pig"
}

// whileShared cancels ctx when the chat is no longer shared with who sent r.
func (s *Server) whileShared(ctx context.Context, cancel context.CancelFunc, r *http.Request, conversation string) {
	if canSend, _, _, _ := s.callerCanSend(r); canSend {
		return
	}
	go func() {
		tick := time.NewTicker(accessRecheck)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if s.sharedAccess(ctx, r, conversation) == runtime.NotShared {
					cancel()
					return
				}
			}
		}
	}()
}

// nameWriters says of each user entry who wrote it, as reader sees it: nobody for their own, and the owner of this
// computer for one that names nobody.
func (s *Server) nameWriters(entries []runtime.DurableEntryView, reader things.Caller) {
	w := s.cfg.Runtime.ThingsWorld()
	owner := w.MachineOwner()
	var ownerName string
	for i, entry := range entries {
		switch {
		case entry.Role != "user":
		case entry.Sender == nil && reader.Person != owner:
			if ownerName == "" {
				if me, err := w.Me(things.PersonCaller(owner)); err == nil {
					ownerName = me.Name
				}
			}
			entries[i].Sender = &runtime.DurableSender{Person: owner, Name: ownerName}
		case entry.Sender != nil && entry.Sender.Person == reader.Person && reader.Person != "":
			entries[i].Sender = nil
		}
	}
}

// handleChatLive tells what runs and waits in a chat, now and at every change, to whoever may read it. A page that shows
// the chat learns from it that somebody else has sent, and that a run it did not follow is over.
func (s *Server) handleChatLive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if s.cfg.Runtime == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "durable runtime not attached")
		return
	}
	conversation := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.mayIn(w, r, conversation, runtime.MayRead); !ok {
		return
	}
	key := conversationKey(conversation)
	if key == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid conversation id")
		return
	}
	ctx, cancel := s.untilSignedOut(r)
	defer cancel()
	s.whileShared(ctx, cancel, r, conversation)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	conn := http.NewResponseController(w)
	alive := time.NewTicker(20 * time.Second)
	defer alive.Stop()
	var told []byte
	for {
		state, moved := s.watchChat(key)
		now, err := json.Marshal(state)
		if err != nil {
			return
		}
		if !bytes.Equal(now, told) {
			told = now
			if writeRunEvent(w, runEvent{kind: "chat", payload: now}) != nil || conn.Flush() != nil {
				return
			}
		}
		select {
		case <-moved:
		case <-ctx.Done():
			return
		case <-alive.C:
			if _, err := w.Write([]byte(": ping\n\n")); err != nil || conn.Flush() != nil {
				return
			}
		}
	}
}

// watchChat returns what runs and waits in a chat, and a channel that closes with the next change in any chat.
func (s *Server) watchChat(key string) (chatState, <-chan struct{}) {
	c := s.chats()
	defer c.mu.Unlock()
	if c.moved == nil {
		c.moved = make(chan struct{})
	}
	return c.state(key), c.moved
}

// state is what runs and waits in a chat. c.mu is held.
func (c *chatLines) state(key string) chatState {
	line := c.lines[key]
	if line == nil {
		line = &chatLine{}
	}
	state := line.state()
	state.LastRunID = c.ended[key]
	return state
}

// tell wakes who watches the chats. c.mu is held.
func (c *chatLines) tell() {
	if c.moved != nil {
		close(c.moved)
		c.moved = nil
	}
}

var errMayNotSend = errors.New("whoever wrote this may no longer send here")
