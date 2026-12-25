// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// maxQueued is how many messages can wait in one chat.
const maxQueued = 50

// queuedMessage is a message sent while the agent works, held until its run ends.
type queuedMessage struct {
	ID          string           `json:"id"`
	Text        string           `json:"text"`   // as it was written
	Prompt      string           `json:"prompt"` // with its quote and files written in
	Quote       *chatQuote       `json:"quote,omitempty"`
	Attachments []chatAttachment `json:"attachments,omitempty"`
	turn        chatTurn
}

// chatLine is what runs and waits in one chat.
type chatLine struct {
	runs   []*chatRun
	queued []queuedMessage
	// returned messages were waiting when their run was stopped. They never start: a page puts them back in its field.
	returned []queuedMessage
	rev      int64 // grows with every change, also from one server to the next
}

type chatLines struct {
	mu    sync.Mutex
	lines map[string]*chatLine
	ended map[string]string // the last run that ended in each chat
	moved chan struct{}     // closed with the next change, for watchChat
	file  string            // empty when nothing can be kept
}

// chatState is a chat's line as pages get it.
type chatState struct {
	RunID    string          `json:"runId,omitempty"`
	EntryID  string          `json:"entryId,omitempty"` // the saved message the run answers
	Queued   []queuedMessage `json:"queued"`
	Returned int             `json:"returned"`
	// LastRunID is the run that ended last here since the server started: what it saved is in the chat.
	LastRunID string `json:"lastRunId,omitempty"`
	Rev       int64  `json:"rev"`
}

func conversationKey(id string) string {
	if n, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64); err == nil {
		return "conversation:" + strconv.FormatUint(n, 10)
	}
	return ""
}

func sessionKey(path string) string {
	if path = strings.TrimSpace(path); path != "" {
		return "session:" + filepath.Clean(path)
	}
	return ""
}

// chat names the line a turn belongs to. A turn in no saved chat has none.
func (t chatTurn) chat() string {
	if t.conversation != "" {
		return conversationKey(t.conversation)
	}
	return sessionKey(t.sessionPath)
}

// chats returns the lines, locked. What waited when the last server ended comes back as returned.
func (s *Server) chats() *chatLines {
	c := &s.chatLines
	c.mu.Lock()
	if c.lines != nil {
		return c
	}
	c.lines, c.ended = map[string]*chatLine{}, map[string]string{}
	dir, err := s.skinDataDir()
	if err != nil {
		return c
	}
	c.file = filepath.Join(dir, "chat-queue.json")
	raw, err := os.ReadFile(c.file)
	if err != nil {
		return c
	}
	var kept map[string][]queuedMessage
	if err := json.Unmarshal(raw, &kept); err != nil {
		s.recordLog("error", "chat", "could not read the waiting messages: "+err.Error())
		return c
	}
	for key, items := range kept {
		for i := range items {
			items[i].Attachments = nil // uploads end with their server
		}
		c.lines[key] = &chatLine{returned: items, rev: time.Now().UnixMilli()}
	}
	return c
}

func (c *chatLines) line(key string) *chatLine {
	line := c.lines[key]
	if line == nil {
		line = &chatLine{}
		c.lines[key] = line
	}
	return line
}

func (l *chatLine) state() chatState {
	state := chatState{Queued: slices.Clone(l.queued), Returned: len(l.returned), Rev: l.rev}
	if state.Queued == nil {
		state.Queued = []queuedMessage{}
	}
	if len(l.runs) > 0 {
		state.RunID, state.EntryID = l.runs[0].id, l.runs[0].said
	}
	return state
}

func (l *chatLine) giveBack() {
	l.returned = append(l.returned, l.queued...)
	l.queued = nil
}

// changed keeps a line's messages and tells the pages that follow its runs.
func (s *Server) changed(c *chatLines, line *chatLine) {
	line.rev = max(line.rev+1, time.Now().UnixMilli())
	c.tell()
	for _, run := range line.runs {
		run.log.addPayload("queue", struct {
			Type string `json:"type"`
			chatState
		}{"queue", line.state()})
	}
	if c.file == "" {
		return
	}
	kept := map[string][]queuedMessage{}
	for key, each := range c.lines {
		if items := slices.Concat(each.returned, each.queued); len(items) > 0 {
			kept[key] = items
		}
	}
	if err := writeJSONFileAtomic(c.file, kept); err != nil {
		s.recordLog("error", "chat", "could not save the waiting messages: "+err.Error())
	}
}

// chatStateOf returns what runs and waits in a chat.
func (s *Server) chatStateOf(key string) chatState {
	c := s.chats()
	defer c.mu.Unlock()
	return c.state(key)
}

// joinChat puts a run in its chat's line.
func (s *Server) joinChat(run *chatRun) {
	if run.chat == "" {
		return
	}
	c := s.chats()
	defer c.mu.Unlock()
	line := c.line(run.chat)
	line.runs = append(line.runs, run)
	c.tell()
}

// findRun returns the run with an id, or the one that followed it.
func (c *chatLines) findRun(id string) (*chatLine, *chatRun) {
	var after *chatRun
	var afterLine *chatLine
	for _, line := range c.lines {
		for _, run := range line.runs {
			if run.id == id {
				return line, run
			}
			if run.after == id {
				after, afterLine = run, line
			}
		}
	}
	return afterLine, after
}

// followUp takes an ended run off its chat's line and starts the message that waited for it. What waited behind a
// stopped run goes back to its writer.
func (s *Server) followUp(run *chatRun) {
	if run.chat == "" {
		return
	}
	c := s.chats()
	line := c.line(run.chat)
	leave := func() {
		line.runs = slices.DeleteFunc(line.runs, func(each *chatRun) bool { return each == run })
		if len(line.runs)+len(line.queued)+len(line.returned) == 0 && c.lines[run.chat] == line {
			delete(c.lines, run.chat)
		}
		c.ended[run.chat] = run.id
		c.tell()
		c.mu.Unlock()
	}
	stopped := func() bool { return run.stopped || run.ctx.Err() != nil || s.life.Err() != nil }
	if stopped() && len(line.queued) > 0 {
		line.giveBack()
		s.changed(c, line)
	}
	run.ending = true
	if len(line.queued) == 0 || slices.ContainsFunc(line.runs, func(each *chatRun) bool { return !each.ending }) {
		leave()
		return
	}
	item := line.queued[0]
	line.queued = slices.Delete(line.queued, 0, 1)
	s.changed(c, line)
	c.mu.Unlock()

	// The ended run stays in the line meanwhile, so a Stop and a further message still find it.
	next, err := s.beginTurn(context.WithoutCancel(run.ctx), item.turn, run.id)

	c.mu.Lock()
	switch {
	case err != nil:
		s.recordLog("error", "chat", "could not start a waiting message: "+err.Error())
		line.queued = slices.Insert(line.queued, 0, item)
		line.giveBack()
		s.changed(c, line)
	case stopped():
		next.stopped = true
		next.cancel()
		fallthrough
	default:
		run.log.addPayload("next", map[string]string{
			"type": "next", "runId": next.id, "entryId": next.said, "message": item.Prompt, "harness": item.turn.harness.ID,
		})
	}
	leave()
}

var errRunOver = errors.New("that run is over")

// queueBehind holds a message until the given run ends.
func (s *Server) queueBehind(runID string, item queuedMessage, change func(*chatTurn)) (chatState, error) {
	c := s.chats()
	defer c.mu.Unlock()
	line, run := c.findRun(runID)
	if run == nil || run.stopped || run.ctx.Err() != nil {
		return chatState{}, errRunOver
	}
	if len(line.queued) >= maxQueued {
		return chatState{}, errors.New("too many messages wait in this chat")
	}
	item.ID = randomHexID("q-")
	item.turn = run.turn
	item.turn.prompt, item.turn.told = item.Prompt, nil // what the running turn was told goes with its own message
	change(&item.turn)
	line.queued = append(line.queued, item)
	s.changed(c, line)
	return line.state(), nil
}

// stopQueue takes the messages behind a run that is about to be stopped, or behind every run, off their line, and names
// the run to stop: the one asked for, or the one that has just followed it. With take the messages are the caller's;
// otherwise they go back to the page that asks for them.
func (s *Server) stopQueue(runID string, take bool) (string, []queuedMessage) {
	c := s.chats()
	defer c.mu.Unlock()
	var taken []queuedMessage
	stop := func(line *chatLine, runs ...*chatRun) {
		for _, run := range runs {
			run.stopped = true
		}
		if len(line.queued) == 0 {
			return
		}
		if take {
			taken = append(taken, line.queued...)
			line.queued = nil
		} else {
			line.giveBack()
		}
		s.changed(c, line)
	}
	if runID == "" {
		for _, line := range c.lines {
			stop(line, line.runs...)
		}
		return "", taken
	}
	if line, run := c.findRun(runID); run != nil {
		stop(line, run)
		return run.id, taken
	}
	return runID, nil
}

// dropChat forgets what waits in a deleted chat.
func (s *Server) dropChat(key string) {
	c := s.chats()
	defer c.mu.Unlock()
	if line := c.lines[key]; line != nil {
		for _, run := range line.runs {
			run.stopped = true
		}
		line.queued, line.returned = nil, nil
		s.changed(c, line)
	}
}

// handleChatQueue tells what waits in a chat (GET), and takes a waiting message or the returned ones off its line
// (POST). Whoever takes one has it: it does not run any more, and nobody else gets it.
func (s *Server) handleChatQueue(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ConversationID string `json:"conversationId"`
		SessionPath    string `json:"sessionPath"`
		Take           string `json:"take"` // a message's id, or "returned"
	}
	switch r.Method {
	case http.MethodGet:
		req.ConversationID, req.SessionPath = r.URL.Query().Get("conversationId"), r.URL.Query().Get("sessionPath")
	case http.MethodPost:
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil {
			writeDecodeError(w, err)
			return
		}
	default:
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	access := runtime.MayRead
	if r.Method == http.MethodPost {
		access = runtime.MaySend
	}
	if _, ok := s.mayIn(w, r, strings.TrimSpace(req.ConversationID), access); !ok {
		return
	}
	key := chatTurn{conversation: strings.TrimSpace(req.ConversationID), sessionPath: req.SessionPath}.chat()
	if key == "" || r.Method == http.MethodPost && req.Take == "" {
		writeJSONError(w, http.StatusBadRequest, "conversationId or sessionPath is required, and take to take a message")
		return
	}
	taken := []queuedMessage{}
	if r.Method == http.MethodPost {
		c := s.chats()
		if line := c.lines[key]; line != nil {
			if req.Take == "returned" {
				taken = append(taken, line.returned...)
				line.returned = nil
			} else if at := slices.IndexFunc(line.queued, func(item queuedMessage) bool { return item.ID == req.Take }); at >= 0 {
				taken = append(taken, line.queued[at])
				line.queued = slices.Delete(line.queued, at, at+1)
			}
			if len(taken) > 0 {
				s.changed(c, line)
			}
		}
		c.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, struct {
		chatState
		Taken []queuedMessage `json:"taken"`
	}{s.chatStateOf(key), taken})
}

// handleChatSteer passes a message to a working agent. An agent that takes none while it works gets it as the next
// message, when its run ends.
func (s *Server) handleChatSteer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.requireMutationGuard(w, r) {
		return
	}
	var req struct {
		RunID         string           `json:"runId"`
		Text          string           `json:"text"`
		Mode          string           `json:"mode"` // steer, queue, interrupt
		Quote         *chatQuote       `json:"quote"`
		Attachments   []chatAttachment `json:"attachments"`
		Model         *string          `json:"model"`
		ThinkingLevel *string          `json:"thinkingLevel"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	runID := strings.TrimSpace(req.RunID)
	if runID == "" {
		writeJSONError(w, http.StatusBadRequest, "runId is required")
		return
	}
	if !s.mayInRun(w, r, runID, runtime.MaySend) {
		return
	}
	canSend, person, _, _ := s.callerCanSend(r)
	if !canSend {
		req.Model, req.ThinkingLevel = nil, nil // the chat's own
	}
	if req.Mode == "interrupt" && strings.TrimSpace(req.Text) == "" {
		if stopped, _ := s.stopRun(runID, false); stopped == 0 {
			writeJSONError(w, http.StatusNotFound, fmt.Sprintf("active run %q not found", runID))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runId": runID, "mode": req.Mode})
		return
	}
	prompt, images := s.composePrompt(req.Text, req.Quote, nil, req.Attachments, canSend, person)
	err := s.runner.Steer(runID, prompt, req.Mode)
	if err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runId": runID, "mode": req.Mode})
		return
	}
	over := strings.Contains(err.Error(), "not found")
	if (over || errors.Is(err, harness.ErrNoMidTurnInput)) && req.Mode != "interrupt" && strings.TrimSpace(req.Text) != "" {
		item := queuedMessage{Text: req.Text, Prompt: prompt, Quote: req.Quote, Attachments: req.Attachments}
		state, qerr := s.queueBehind(runID, item, func(turn *chatTurn) {
			turn.images, turn.signIn, turn.by, turn.nonOwner = images, "", s.writerOf(r), !canSend
			if turn.nonOwner {
				turn.cwd = ""
			}
			if p := s.principalOf(r); p != nil {
				turn.signIn = p.SignIn
			}
			if req.Model != nil {
				turn.model = strings.TrimSpace(*req.Model)
			}
			if req.ThinkingLevel != nil {
				turn.thinkingLevel = strings.TrimSpace(*req.ThinkingLevel)
			}
		})
		if qerr == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runId": runID, "mode": "queue", "queue": state})
			return
		}
		if !errors.Is(qerr, errRunOver) {
			writeJSONError(w, http.StatusConflict, qerr.Error())
			return
		}
	}
	status := http.StatusBadRequest
	if over {
		status = http.StatusNotFound
	}
	s.writeError(w, status, err)
}
