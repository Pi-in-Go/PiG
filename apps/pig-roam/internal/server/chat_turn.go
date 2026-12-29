// SPDX-License-Identifier: MIT

package server

import (
	"cmp"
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
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/providers"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// chatAttachment names an uploaded file. The server reads only the id: the path is its own.
type chatAttachment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Mime string `json:"mime"`
	Size int64  `json:"size,omitempty"`
}

type chatSnippet struct {
	Path      string `json:"path"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Text      string `json:"text"`
}

type chatQuote struct {
	MessageID string `json:"messageId,omitempty"`
	Text      string `json:"text"`
}

// chatTurn is one message to an agent and where it runs, ready to start.
type chatTurn struct {
	harness       fleet.Harness
	prompt        string // with its quote, snippets and files written in
	images        []string
	conversation  string // a saved conversation's id, or empty
	cwd           string // as asked; empty for the conversation's own
	sessionPath   string
	model         string
	thinkingLevel string
	interactive   bool
	told          []string      // what this turn's agent must know besides its instructions
	signIn        base.SignInId // whose sign-in runs it: revoked, its runs end
	by            writer
	nonOwner      bool
}

// chatRun is one turn being run.
type chatRun struct {
	id     string
	turn   chatTurn
	log    *runLog
	done   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	chat   string // its line in chatLines, which guards the fields below
	said   string // the saved message it answers
	after  string // the run it followed
	// stopped is set by Stop before the run ends: what waits behind it must not start.
	stopped bool
	// ending is set once its answer is saved and what waits behind it starts.
	ending bool
}

func safeAttachmentDisplayName(raw string) string {
	name := filepath.Base(strings.TrimSpace(raw))
	if name == "" || name == "." || name == ".." || name == "/" || name == `\` {
		return "attachment"
	}
	return name
}

// composePrompt writes what a message brings with it into its text, which is what the agent gets and what is saved.
func (s *Server) composePrompt(text string, quote *chatQuote, snippets []chatSnippet, files []chatAttachment, owner bool, personID string) (prompt string, images []string) {
	var out strings.Builder
	if quote != nil && strings.TrimSpace(quote.Text) != "" {
		for line := range strings.SplitSeq(strings.TrimSpace(quote.Text), "\n") {
			out.WriteString("> " + line + "\n")
		}
		out.WriteString("\n")
	}
	for _, sn := range snippets {
		if strings.TrimSpace(sn.Text) == "" {
			continue
		}
		loc := strings.TrimSpace(sn.Path)
		if sn.StartLine > 0 {
			if sn.EndLine >= sn.StartLine {
				loc = fmt.Sprintf("%s:%d-%d", loc, sn.StartLine, sn.EndLine)
			} else {
				loc = fmt.Sprintf("%s:%d", loc, sn.StartLine)
			}
		}
		out.WriteString("Context (" + loc + "):\n```\n" + sn.Text + "\n```\n\n")
	}
	if len(files) > 0 {
		ex := s.ensureSkinExtras()
		ex.mu.Lock()
		added := false
		for _, file := range files {
			id := strings.TrimSpace(file.ID)
			if rec, ok := ex.attachments[id]; ok && rec.Path != "" {
				if recOwner := ex.attachOwners[id]; !owner && recOwner != "" && recOwner != "person:"+personID {
					continue
				}
				if owner {
					fmt.Fprintf(&out, "[Attachment: %s (%s)]\n", rec.Name, rec.Path)
				} else {
					fmt.Fprintf(&out, "[Attachment: %s]\n", safeAttachmentDisplayName(rec.Name))
				}
				added = true
				if strings.HasPrefix(strings.ToLower(rec.Mime), "image/") {
					images = append(images, rec.Path)
				}
			}
		}
		ex.mu.Unlock()
		if added {
			out.WriteString("\n")
		}
	}
	out.WriteString(text)
	return out.String(), images
}

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.handleRunStream(w, r)
		return
	}
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Harness               string           `json:"harness"`
		Prompt                string           `json:"prompt"`
		CWD                   string           `json:"cwd"`
		SessionPath           string           `json:"sessionPath"`
		Model                 string           `json:"model"`
		ThinkingLevel         string           `json:"thinkingLevel"`
		DurableConversationID string           `json:"durableConversationId"`
		Interactive           bool             `json:"interactive"`
		Attachments           []chatAttachment `json:"attachments"`
		ContextSnippets       []chatSnippet    `json:"contextSnippets"`
		Quote                 *chatQuote       `json:"quote"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	owner, ok := s.mayIn(w, r, strings.TrimSpace(req.DurableConversationID), runtime.MaySend)
	if !ok {
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeJSONError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if !owner { // where and with what the agent runs is the chat's
		req.CWD, req.SessionPath, req.Model, req.ThinkingLevel = "", "", "", ""
		req.Harness = s.harnessOfChat(r.Context(), strings.TrimSpace(req.DurableConversationID))
	}
	turn := chatTurn{
		conversation:  strings.TrimSpace(req.DurableConversationID),
		cwd:           strings.TrimSpace(req.CWD),
		sessionPath:   strings.TrimSpace(req.SessionPath),
		model:         strings.TrimSpace(req.Model),
		thinkingLevel: strings.TrimSpace(req.ThinkingLevel),
		interactive:   req.Interactive,
		by:            s.writerOf(r),
		nonOwner:      !owner,
	}
	turn.prompt, turn.images = s.composePrompt(req.Prompt, req.Quote, req.ContextSnippets, req.Attachments, owner, turn.by.person)
	if p := s.principalOf(r); p != nil {
		turn.signIn = p.SignIn
	}
	harnessID := strings.TrimSpace(req.Harness)
	ok = false
	if harnessID != "" {
		turn.harness, ok = s.resolveHarness(harnessID)
	} else if all := s.discoverHarnesses(); len(all) > 0 {
		turn.harness, ok = all[0], true
	}
	if !ok {
		writeJSONError(w, http.StatusNotFound, fmt.Sprintf("harness %q not found", harnessID))
		return
	}
	if _, ok := w.(http.Flusher); !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	run, err := s.beginTurn(r.Context(), turn, "")
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, errStopping) {
			status = http.StatusServiceUnavailable
		}
		writeJSONError(w, status, err.Error())
		return
	}
	s.streamRun(w, r, run)
}

// streamRun answers with what the run streams. A run in a saved conversation goes on without its page, as upstream's
// does: its answer is saved, and a page that opens the conversation follows it from the start. Any other run ends with
// the last page that follows it, unless it was moved to the background.
func (s *Server) streamRun(w http.ResponseWriter, r *http.Request, run *chatRun) {
	ctx, cancel := context.WithCancel(r.Context())
	ctx, cancel = s.whileSignedIn(r, ctx, cancel) // before the answer, which a sign-out may follow at once
	defer cancel()
	s.whileShared(ctx, cancel, r, run.turn.conversation)
	reader := run.log.join() // before the answer, which another page of the run may leave at once
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Pig-Roam-Run-ID", run.id)
	w.WriteHeader(http.StatusOK)
	_ = http.NewResponseController(w).Flush()
	behind := s.follow(ctx, w, run.log, reader)
	select {
	case <-run.done:
	default:
		// A page cut off for being far behind has not left: it opens the run again.
		if !behind && run.turn.conversation == "" && !s.runner.IsBackgrounded(run.id) && !run.log.followed() {
			run.cancel()
			<-run.done
		}
	}
}

var errStopping = errors.New("server is stopping")

// handleRunStream follows a run that is under way, from its start.
func (s *Server) handleRunStream(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("runId"))
	if !s.mayInRun(w, r, id, runtime.MayRead) {
		return
	}
	c := s.chats()
	_, run := c.findRun(id)
	c.mu.Unlock()
	if run == nil || run.id != id {
		writeJSONError(w, http.StatusNotFound, "that run is over")
		return
	}
	s.streamRun(w, r, run)
}

func validateSharedTurnCWD(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("conversation working directory is missing")
	}
	if !filepath.IsAbs(trimmed) {
		return "", errors.New("conversation working directory must be an absolute path")
	}
	if slices.Contains(strings.Split(filepath.ToSlash(trimmed), "/"), "..") || filepath.Clean(trimmed) != trimmed {
		return "", errors.New("conversation working directory must be clean without traversal")
	}
	resolved, err := filepath.EvalSymlinks(trimmed)
	if err != nil {
		return "", fmt.Errorf("conversation working directory unavailable: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", errors.New("conversation working directory does not exist")
	}
	return filepath.Clean(resolved), nil
}

// beginTurn saves the message in its conversation and starts its run, after another when it waited for that one.
func (s *Server) beginTurn(ctx context.Context, turn chatTurn, after string) (*chatRun, error) {
	if !s.mayStillSend(ctx, turn) {
		return nil, errMayNotSend
	}
	if n, err := strconv.ParseUint(turn.conversation, 10, 64); err == nil {
		turn.conversation = strconv.FormatUint(n, 10) // "02" is conversation 2, and must wait for its turn
	}
	if s.cfg.Runtime == nil {
		turn.conversation = ""
	}
	if turn.nonOwner {
		if s.cfg.Runtime == nil || turn.conversation == "" {
			return nil, errors.New("conversation working directory is unavailable")
		}
		cwdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		rawCWD := s.cfg.Runtime.DurableConversationCWD(cwdCtx, turn.conversation)
		cancel()
		validCWD, err := validateSharedTurnCWD(rawCWD)
		if err != nil {
			return nil, err
		}
		turn.cwd = validCWD
	}
	// Counted before the prompt is saved, so a stopping server does not keep a prompt it never runs.
	if !s.startRun() {
		return nil, errStopping
	}
	var said runtime.DurableEntryView
	if turn.conversation != "" {
		saveCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		chat, err := s.cfg.Runtime.SetDurableConversationModel(saveCtx, turn.conversation, turn.model)
		if err == nil {
			if turn.by.person != "" {
				said, err = s.cfg.Runtime.AppendDurablePersonMessage(saveCtx, turn.conversation, turn.by.person, turn.by.name, turn.prompt)
			} else {
				said, err = s.cfg.Runtime.AppendDurableMessage(saveCtx, turn.conversation, "user", turn.prompt)
			}
		}
		if turn.harness.ID == "pig" {
			turn.model = cmp.Or(turn.model, chat.Model)
		}
		if err != nil {
			s.bgRunsWg.Done()
			return nil, errors.New("could not save prompt to conversation")
		}
	}
	runCtx, cancel := context.WithCancel(context.Background())
	run := newChatRun(runCtx, cancel, s.runner.NextRunID(), turn, said.ID)
	run.after = after
	s.recordLog("info", "chat", fmt.Sprintf("start run %s harness=%s", run.id, turn.harness.ID))
	s.registerRunCancelForPerson(run.id, turn.conversation, turn.by.person, cancel)
	dropSignInLink := func() {}
	if turn.signIn != "" {
		if links := s.cfg.Runtime.SignInLinks(); links != nil {
			dropSignInLink = links.Record(turn.signIn, cancel)
			if !s.cfg.Runtime.SignInController().IsSignInActive(ctx, turn.signIn) {
				cancel()
			}
		}
	}
	if !turn.nonOwner {
		if turn.cwd == "" && turn.conversation != "" {
			cwdCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			turn.cwd = s.cfg.Runtime.DurableConversationCWD(cwdCtx, turn.conversation)
			cancel()
		}
		run.turn.cwd = s.resolveRequestCWD(turn.cwd)
	} else {
		run.turn.cwd = turn.cwd
	}
	label := run.turn.harness.ID
	if label == "" {
		label = filepath.Base(run.turn.harness.BinaryPath)
	}
	s.runner.RegisterPending(harness.RunInfo{
		ID:             run.id,
		ConversationID: run.turn.conversation,
		Label:          label,
		Kind:           "agent",
		Harness:        run.turn.harness.ID,
		CWD:            run.turn.cwd,
		Status:         "running",
		StartedAt:      time.Now().UTC().Format(time.RFC3339),
	})
	s.joinChat(run)
	go func() {
		defer s.bgRunsWg.Done()
		defer s.unregisterRunCancel(run.id)
		defer s.runner.DropPending(run.id)
		defer dropSignInLink()
		s.finishTurn(run, said)
	}()
	return run, nil
}

func newChatRun(ctx context.Context, cancel context.CancelFunc, id string, turn chatTurn, said string) *chatRun {
	return &chatRun{id: id, turn: turn, log: newRunLog(), done: make(chan struct{}), ctx: ctx, cancel: cancel, chat: turn.chat(), said: said}
}

// finishTurn runs a turn that has joined its chat to its end, and starts what waited for it.
func (s *Server) finishTurn(run *chatRun, said runtime.DurableEntryView) {
	defer close(run.done)
	defer run.log.end()
	defer run.cancel()
	s.runTurn(run.ctx, run, said)
	s.followUp(run)
}

// thinkingLevelFor returns the level as the harness spells it, or none when the harness doesn't have it.
func thinkingLevelFor(h fleet.Harness, level string) string {
	for _, each := range h.ThinkingLevels {
		if level != "" && strings.EqualFold(each, level) {
			return each
		}
	}
	return ""
}

// runTurn runs the agent on a saved message and saves its answer.
func (s *Server) runTurn(ctx context.Context, run *chatRun, said runtime.DurableEntryView) {
	turn, h := run.turn, run.turn.harness
	answer := newTurnAnswer(h, func(raw string) {
		s.recordLog("error", "chat", fmt.Sprintf("run %s error: %s", run.id, providers.ScrubPublicAuthError(raw)))
	})
	var doneEmitted bool
	emit := func(ev harness.StreamEvent) {
		if ev.Type == "done" {
			doneEmitted = true
		}
		run.log.add(answer.take(ev))
	}
	fail := func(why, cause string) {
		if why != "" {
			emit(harness.StreamEvent{Type: "error", RunID: run.id, Harness: h.ID, Error: why})
		}
		emit(harness.StreamEvent{Type: "done", RunID: run.id, Harness: h.ID, Error: cause})
	}
	sessionPath, last := turn.sessionPath, said
	if sessionPath == "" && turn.conversation != "" && harness.SupportsFileArgs(h.ID, h.BinaryPath) {
		path, finish, err := s.openConversationSession(ctx, turn.conversation, turn.cwd, said, func() {
			emit(harness.StreamEvent{Type: "notice", RunID: run.id, Harness: h.ID, EntryKind: "notice", Text: "Waiting for this conversation's earlier message to finish."})
		})
		if err != nil && ctx.Err() != nil {
			fail("", "cancelled")
			return
		}
		if err != nil {
			s.recordLog("error", "chat", fmt.Sprintf("run %s: conversation session: %v", run.id, err))
			fail("Could not open this conversation's agent session: "+err.Error(), "failed")
			return
		}
		sessionPath = path
		defer func() { finish(last) }()
	}
	promptArgs, promptDone, err := s.turnPrompt(ctx, h.ID, h.BinaryPath, turn.cwd, turn.told...)
	defer promptDone()
	if err != nil {
		s.recordLog("error", "chat", fmt.Sprintf("run %s: %v", run.id, err))
		fail("Could not read the agent's instructions: "+err.Error(), "failed")
		return
	}
	var images []string
	if harness.SupportsFileArgs(h.ID, h.BinaryPath) {
		images = turn.images
	}
	var resolveSecret func(key string) (string, bool, error)
	var saveSecret func(key, value string) error
	if s.cfg.Runtime != nil {
		rt := s.cfg.Runtime
		resolveSecret = rt.ResolveSecret
		saveSecret = func(key, value string) error {
			_, err := rt.SetSecret(key, value)
			return err
		}
	}
	if err := s.runner.Run(ctx, harness.RunRequest{
		RunID:                  run.id,
		ConversationID:         turn.conversation,
		HarnessID:              h.ID,
		BinaryPath:             h.BinaryPath,
		InProcess:              h.ID == "pig" && strings.TrimSpace(h.BinaryPath) == "",
		AgentDir:               s.agentDir(),
		ResolveSecret:          resolveSecret,
		SaveSecret:             saveSecret,
		Prompt:                 turn.prompt,
		CWD:                    turn.cwd,
		SessionPath:            sessionPath,
		Model:                  turn.model,
		ThinkingLevel:          thinkingLevelFor(h, turn.thinkingLevel),
		ExtraArgs:              h.Args,
		Env:                    s.agentKeys(),
		ToolsOff:               s.toolsOff(),
		PromptArgs:             promptArgs,
		FileArgs:               images,
		Interactive:            turn.interactive,
		AllowUserCLIExtensions: s.cfg.AllowUserCLIExtensions,
	}, emit); err != nil {
		scrubbed := providers.ScrubPublicAuthError(err.Error())
		s.recordLog("error", "chat", fmt.Sprintf("run %s: %s", run.id, scrubbed))
		if !doneEmitted {
			fail(scrubbed, "failed")
		}
	}
	if turn.conversation == "" {
		return
	}
	saved, ok := answer.turn()
	if !ok {
		return
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if entry, err := s.cfg.Runtime.AppendDurableAssistantTurn(saveCtx, turn.conversation, saved); err != nil {
		s.recordLog("error", "chat", fmt.Sprintf("run %s: append durable assistant turn: %v", run.id, err))
	} else {
		last = entry
	}
}

func (s *Server) handleChatStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		RunID string `json:"runId"`
		// Take asks for the messages that waited behind the run: they are the caller's then, and no other page's.
		Take bool `json:"take"`
	}
	if !decodeOptional(w, r, 64*1024, &req) {
		return
	}
	if !s.mayInRun(w, r, strings.TrimSpace(req.RunID), runtime.MaySend) {
		return
	}
	stopped, taken := s.stopRun(strings.TrimSpace(req.RunID), req.Take)
	if taken == nil {
		taken = []queuedMessage{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stopped": stopped, "taken": taken})
}

// stopRun stops a run, or every run without an id, and what waits behind it. It returns how many runs it stopped, and
// with take the messages that waited, which are the caller's then.
func (s *Server) stopRun(runID string, take bool) (int, []queuedMessage) {
	runID, taken := s.stopQueue(runID, take)
	s.withdrawWaitingA2A(runID)
	stopped := s.runner.Stop(runID)
	if stopped == 0 && runID != "" && s.cancelRun(runID) {
		stopped = 1 // waiting for its conversation's earlier turn, so the runner does not have it yet
	}
	if runID == "" {
		s.cancelAllRuns() // the waiting ones too, or they start now
	}
	return stopped, taken
}
