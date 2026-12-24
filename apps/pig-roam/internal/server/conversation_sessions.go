// SPDX-License-Identifier: MIT

package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

// maxConversationEntries bounds the transcript read to bring an agent session up to date.
const maxConversationEntries = 20000

var errConversationDeleted = errors.New("this conversation was deleted")

// conversationSession names the agent session file of a saved conversation and the last transcript entry it holds.
type conversationSession struct {
	File      string `json:"file"`
	CWD       string `json:"cwd"`
	LastEntry string `json:"lastEntry"`
	LastAt    int64  `json:"lastAt"`
	// Size is the file's size when LastEntry was recorded. Another size means a turn that was never recorded (the server
	// stopped in the middle of it) or an edit from outside.
	Size int64 `json:"size"`
	// Compaction is the last compaction the session starts from.
	Compaction string `json:"compaction,omitempty"`
}

// conversationSessions gives every saved conversation one agent session, so a turn sees the turns before it. The
// transcript is the record of truth: a session that no longer matches it (a fork, a rewind, a compaction, a
// conversation from before this file existed) is written again from the transcript.
type conversationSessions struct {
	dir string

	mu    sync.Mutex
	turns map[string]chan struct{} // one slot per conversation: two agents must not write one session file
}

func newConversationSessions(dataDir string) *conversationSessions {
	return &conversationSessions{dir: filepath.Join(dataDir, "conversation-sessions"), turns: map[string]chan struct{}{}}
}

// acquire waits for the conversation's earlier turn. waiting is called once when there is one.
func (c *conversationSessions) acquire(ctx context.Context, convID string, waiting func()) (release func(), err error) {
	c.mu.Lock()
	slot := c.turns[convID]
	if slot == nil {
		slot = make(chan struct{}, 1)
		c.turns[convID] = slot
	}
	c.mu.Unlock()
	release = func() { <-slot }
	select {
	case slot <- struct{}{}:
		return release, nil
	default:
	}
	waiting()
	select {
	case slot <- struct{}{}:
		return release, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// conversationSessions returns nil when the server has nowhere to keep them.
func (s *Server) conversationSessions() *conversationSessions {
	s.convOnce.Do(func() {
		if dir, err := s.skinDataDir(); err == nil {
			s.convSessions = newConversationSessions(dir)
		}
	})
	return s.convSessions
}

// openConversationSession takes the conversation's turn and returns the session file to run it in. finish gives the turn
// back; it takes the last transcript entry of the turn.
func (s *Server) openConversationSession(ctx context.Context, convID, cwd string, prompt runtime.DurableEntryView, waiting func()) (path string, finish func(runtime.DurableEntryView), err error) {
	sessions := s.conversationSessions()
	if sessions == nil {
		return "", func(runtime.DurableEntryView) {}, nil
	}
	release, err := sessions.acquire(ctx, convID, waiting)
	if err != nil {
		return "", nil, err
	}
	defer func() {
		if err != nil {
			release()
		}
	}()
	if s.cfg.Runtime.DurableConversationDeleted(ctx, convID) {
		return "", nil, errConversationDeleted
	}
	entries, err := s.cfg.Runtime.DurableConversationEntries(ctx, convID, maxConversationEntries)
	if err != nil {
		return "", nil, err
	}
	entries = entriesBefore(entries, prompt.ID)
	path, err = sessions.open(convID, cwd, entries)
	if err != nil {
		return "", nil, err
	}
	before := fileSize(path)
	return path, func(last runtime.DurableEntryView) {
		defer release()
		// An agent that never started wrote nothing: the next turn adds what this one said.
		if fileSize(path) == before {
			return
		}
		if err := sessions.settle(convID, last); err != nil {
			s.recordLog("error", "chat", fmt.Sprintf("conversation %s: %v", convID, err))
		}
	}, nil
}

func (c *conversationSessions) recordPath(convID string) (string, error) {
	if convID == "" || strings.Trim(convID, "0123456789") != "" {
		return "", fmt.Errorf("invalid conversation id %q", convID)
	}
	return filepath.Join(c.dir, convID+".json"), nil
}

func (c *conversationSessions) read(convID string) (conversationSession, bool) {
	path, err := c.recordPath(convID)
	if err != nil {
		return conversationSession{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return conversationSession{}, false
	}
	var rec conversationSession
	if json.Unmarshal(raw, &rec) != nil || rec.File == "" || filepath.Base(rec.File) != rec.File {
		return conversationSession{}, false
	}
	return rec, true
}

// open returns the session file for a turn in cwd, holding exactly the given earlier entries.
func (c *conversationSessions) open(convID, cwd string, earlier []runtime.DurableEntryView) (string, error) {
	recPath, err := c.recordPath(convID)
	if err != nil {
		return "", err
	}
	rec, ok := c.read(convID)
	if ok && rec.CWD == cwd {
		path := filepath.Join(c.dir, rec.File)
		if at := entryIndex(earlier, rec); at >= 0 && rec.Size == fileSize(path) && rec.Compaction == lastCompaction(earlier) {
			if at == len(earlier)-1 {
				return path, nil
			}
			if leaf, err := lastSessionEntryID(path); err == nil {
				if err := appendTranscript(path, leaf, earlier[at+1:]); err != nil {
					return "", err
				}
				return path, c.settle(convID, earlier[len(earlier)-1])
			}
		}
	}
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return "", err
	}
	if ok {
		_ = os.Remove(filepath.Join(c.dir, rec.File))
	}
	next := conversationSession{File: convID + "-" + randomHex(6) + ".jsonl", CWD: cwd, Compaction: lastCompaction(earlier)}
	path := filepath.Join(c.dir, next.File)
	if len(earlier) > 0 {
		if err := writeTranscript(path, cwd, earlier); err != nil {
			return "", err
		}
		last := earlier[len(earlier)-1]
		next.LastEntry, next.LastAt = last.ID, last.Timestamp
	}
	next.Size = fileSize(path)
	return path, writeJSONFileAtomic(recPath, next)
}

// settle records the last transcript entry a finished turn put in the session.
func (c *conversationSessions) settle(convID string, last runtime.DurableEntryView) error {
	rec, ok := c.read(convID)
	if !ok {
		return nil
	}
	path, err := c.recordPath(convID)
	if err != nil {
		return err
	}
	rec.LastEntry, rec.LastAt, rec.Size = last.ID, last.Timestamp, fileSize(filepath.Join(c.dir, rec.File))
	return writeJSONFileAtomic(path, rec)
}

// removeSession stops the turns of a deleted conversation and deletes its session once the running one is over.
func (s *Server) removeSession(ctx context.Context, convID string) error {
	s.dropChat(conversationKey(convID))
	s.cancelConversationRuns(convID)
	sessions := s.conversationSessions()
	if sessions == nil {
		return nil
	}
	release, err := sessions.acquire(ctx, convID, func() {})
	if err != nil {
		return err
	}
	defer release()
	sessions.remove(convID)
	return nil
}

// remove deletes the session of a deleted conversation.
func (c *conversationSessions) remove(convID string) {
	path, err := c.recordPath(convID)
	if err != nil {
		return
	}
	if rec, ok := c.read(convID); ok {
		_ = os.Remove(filepath.Join(c.dir, rec.File))
	}
	_ = os.Remove(path)
}

// entryIndex finds the recorded entry. The time is compared too: a recreated database starts its ids over.
func entryIndex(entries []runtime.DurableEntryView, rec conversationSession) int {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].ID == rec.LastEntry && entries[i].Timestamp == rec.LastAt {
			return i
		}
	}
	return -1
}

// entriesBefore returns what a turn's agent should already know: all but its own prompt and the prompts waiting behind it.
func entriesBefore(entries []runtime.DurableEntryView, promptID string) []runtime.DurableEntryView {
	out := make([]runtime.DurableEntryView, 0, len(entries))
	seen := false
	for _, e := range entries {
		if e.ID == promptID {
			seen = true
		} else if !seen || e.Role != "user" {
			out = append(out, e)
		}
	}
	return out
}

func lastCompaction(entries []runtime.DurableEntryView) string {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Kind == "compaction" {
			return entries[i].ID
		}
	}
	return ""
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return info.Size()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// lastSessionEntryID returns the id the next entry of a session file hangs from.
func lastSessionEntryID(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReader(f)
	id := ""
	for {
		line, readErr := r.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			var entry struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			}
			if err := json.Unmarshal(line, &entry); err != nil {
				return "", fmt.Errorf("read agent session: %w", err)
			}
			if entry.Type != "session" {
				id = entry.ID
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if id == "" {
		return "", errors.New("agent session has no entries")
	}
	return id, nil
}

func writeTranscript(path, cwd string, entries []runtime.DurableEntryView) error {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Kind == "compaction" {
			entries = entries[i:]
			break
		}
	}
	id := randomHex(16)
	header, err := json.Marshal(map[string]any{
		"type": "session", "version": 3, "cwd": cwd, "timestamp": isoTime(time.Now().UnixMilli()),
		"id": id[:8] + "-" + id[8:12] + "-7" + id[13:16] + "-8" + id[17:20] + "-" + id[20:],
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(header, '\n'), 0o600); err != nil {
		return err
	}
	return appendTranscript(path, "", entries)
}

// appendTranscript adds transcript entries to a session file as the messages an agent would have written.
func appendTranscript(path, parent string, entries []runtime.DurableEntryView) error {
	var out bytes.Buffer
	for _, e := range entries {
		for _, msg := range transcriptMessages(e) {
			id := randomHex(4)
			row := map[string]any{"type": "message", "id": id, "parentId": nil, "timestamp": isoTime(e.Timestamp), "message": msg}
			if parent != "" {
				row["parentId"] = parent
			}
			raw, err := json.Marshal(row)
			if err != nil {
				return err
			}
			out.Write(raw)
			out.WriteByte('\n')
			parent = id
		}
	}
	if out.Len() == 0 {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(out.Bytes())
	return errors.Join(err, f.Close())
}

func isoTime(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z") }

// transcriptMessages turns one transcript entry into agent messages. Shell entries are left out: their output is never
// given to the model as a person's words.
func transcriptMessages(e runtime.DurableEntryView) []map[string]any {
	text := func(s string) []any { return []any{map[string]any{"type": "text", "text": s}} }
	if e.Kind == "compaction" {
		if strings.TrimSpace(e.Text) == "" {
			return nil
		}
		return []map[string]any{{"role": "user", "content": text("Summary of the conversation so far:\n\n" + e.Text), "timestamp": e.Timestamp}}
	}
	assistant := func(content []any, stop string) map[string]any {
		return map[string]any{
			"role": "assistant", "content": content, "stopReason": stop, "timestamp": e.Timestamp,
			// The model that answered is not in the transcript. The agent falls back to its own choice with a warning.
			"api": "openai-completions", "provider": "pig-roam", "model": "transcript",
			"usage": map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "totalTokens": 0,
				"cost": map[string]any{"input": 0, "output": 0, "cacheRead": 0, "cacheWrite": 0, "total": 0}},
		}
	}
	switch e.Role {
	case "user":
		if e.Kind == "pig-roam.shell" || strings.TrimSpace(e.Text) == "" {
			return nil
		}
		return []map[string]any{{"role": "user", "content": text(e.Sender.Tagged(e.Text)), "timestamp": e.Timestamp}}
	case "assistant":
		var out []map[string]any
		if len(e.Tools) > 0 {
			calls := make([]any, 0, len(e.Tools))
			results := make([]map[string]any, 0, len(e.Tools))
			for i, t := range e.Tools {
				id := t.ID
				if id == "" {
					id = fmt.Sprintf("call_%s_%d", e.ID, i)
				}
				args := map[string]any{}
				_ = json.Unmarshal([]byte(t.Args), &args)
				if args == nil {
					args = map[string]any{}
				}
				calls = append(calls, map[string]any{"type": "toolCall", "id": id, "name": t.Name, "arguments": args})
				results = append(results, map[string]any{
					"role": "toolResult", "toolCallId": id, "toolName": t.Name, "content": text(t.Result),
					"isError": t.Status == "err", "timestamp": e.Timestamp,
				})
			}
			out = append(append(out, assistant(calls, "toolUse")), results...)
		}
		if strings.TrimSpace(e.Text) != "" {
			out = append(out, assistant(text(e.Text), "stop"))
		}
		return out
	}
	return nil
}
