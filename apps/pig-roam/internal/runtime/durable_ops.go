package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablesqlite "github.com/Pi-in-Go/PiG/durable/storage/sqlite"
)

const (
	defaultDurableTitle      = "Durable conversation"
	durableMetaEntryKind     = "pig-roam.meta"
	durableMessageEntryKind  = "message"
	maxDurableTitleRunes     = 80
	defaultDurableEntryLimit = 500
)

// DurableConversationSummary is the JSON summary of one Durable conversation in durable.sqlite.
type DurableConversationSummary struct {
	ID          string `json:"id"`
	ParentID    string `json:"parentId,omitempty"`
	ForkEntryID string `json:"forkEntryId,omitempty"`
	CWD         string `json:"cwd,omitempty"`
	Title       string `json:"title"`
	EntryCount  int    `json:"entryCount"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	Active      bool   `json:"active"`
	Archived    bool   `json:"archived,omitempty"`
	Pinned      bool   `json:"pinned,omitempty"`
}

// DurableToolCallView is one persisted tool call on a Durable assistant entry.
type DurableToolCallView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Args       string `json:"args,omitempty"`
	Result     string `json:"result,omitempty"`
	Status     string `json:"status,omitempty"` // ok, err, running
	DurationMs *int64 `json:"durationMs,omitempty"`
	StartedAt  string `json:"startedAt,omitempty"`
	EndedAt    string `json:"endedAt,omitempty"`
}

// DurableAssistantTurn carries the full structured payload of an assistant turn for durable storage.
type DurableAssistantTurn struct {
	Text     string                `json:"text"`
	Thinking string                `json:"thinking,omitempty"`
	Tools    []DurableToolCallView `json:"tools,omitempty"`
	Error    string                `json:"error,omitempty"`
	Stopped  bool                  `json:"stopped,omitempty"`
	Harness  string                `json:"harness,omitempty"`
}

// DurableEntryView is the JSON view of one Durable transcript entry.
type DurableEntryView struct {
	ID        string                `json:"id"`
	Kind      string                `json:"kind"`
	Role      string                `json:"role,omitempty"`
	Text      string                `json:"text"`
	Thinking  string                `json:"thinking,omitempty"`
	Tools     []DurableToolCallView `json:"tools,omitempty"`
	Error     string                `json:"error,omitempty"`
	Stopped   bool                  `json:"stopped,omitempty"`
	Harness   string                `json:"harness,omitempty"`
	Timestamp int64                 `json:"timestamp"`
	ParentID  string                `json:"parentId,omitempty"`
}

func (r *Runtime) durableHandles() (durableharness.Harness, *durablesqlite.SqliteStorage, error) {
	if r == nil {
		return nil, nil, errors.New("durable runtime not initialized")
	}
	r.mu.Lock()
	h := r.durableSession
	storage := r.durableStorage
	active := r.durableActive
	r.mu.Unlock()
	if !active || h == nil || storage == nil {
		return nil, nil, errors.New("durable runtime is not active")
	}
	return h, storage, nil
}

// ListDurableConversations scans all Durable conversations in durable.sqlite,
// returning summaries with fork ancestry, title, entry count, and timestamps sorted newest-first.
func (r *Runtime) ListDurableConversations(ctx context.Context) ([]DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return nil, err
	}

	records := []durable.ConversationRecord{}
	var cursor durable.Cursor
	for {
		page, err := storage.ScanConversations(ctx, durable.ConversationQuery{}, 200, cursor)
		if err != nil {
			return nil, fmt.Errorf("scan durable conversations: %w", err)
		}
		records = append(records, page.Items...)
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		cursor = *page.Next
	}

	out := make([]DurableConversationSummary, 0, len(records))
	for _, rec := range records {
		summary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
		if err != nil {
			return nil, err
		}
		if deleted {
			continue
		}
		out = append(out, summary)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedAt != out[j].UpdatedAt {
			return out[i].UpdatedAt > out[j].UpdatedAt
		}
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		idI, _ := strconv.ParseInt(out[i].ID, 10, 64)
		idJ, _ := strconv.ParseInt(out[j].ID, 10, 64)
		return idI > idJ
	})

	return out, nil
}

// CreateDurableConversation creates a new ownerless Durable conversation in durable.sqlite
// and records optional title/cwd metadata.
func (r *Runtime) CreateDurableConversation(ctx context.Context, title, cwd string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}

	title = strings.TrimSpace(title)
	cwd = strings.TrimSpace(cwd)
	nowMs := time.Now().UnixMilli()

	opts := durableharness.ConversationCreateOptions{
		Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
	}
	if title != "" || cwd != "" {
		meta := map[string]any{"createdAt": nowMs}
		if title != "" {
			meta["title"] = title
		}
		if cwd != "" {
			meta["cwd"] = cwd
		}
		opts.Init = func(tx durable.Tx, convID durable.ConversationId) error {
			_, err := tx.AppendEntry(convID, durable.EntryDraft{
				Kind: durableMetaEntryKind,
				Data: meta,
			})
			return err
		}
	}

	conv, err := h.CreateConversation(ctx, opts)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("create durable conversation: %w", err)
	}

	rec := durable.ConversationRecord{Id: conv.Id()}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	if summary.CreatedAt == 0 {
		summary.CreatedAt = nowMs
	}
	if summary.UpdatedAt == 0 {
		summary.UpdatedAt = summary.CreatedAt
	}
	if title != "" && summary.Title == defaultDurableTitle {
		summary.Title = truncateDurableTitle(title)
	}
	return summary, nil
}

// DurableConversationCWD returns the stored working directory for a Durable conversation, if any.
func (r *Runtime) DurableConversationCWD(ctx context.Context, convID string) string {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return ""
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return ""
	}
	summary, deleted, err := r.buildDurableConversationSummary(ctx, h, durable.ConversationRecord{Id: id})
	if err != nil || deleted {
		return ""
	}
	return strings.TrimSpace(summary.CWD)
}

// DurableConversationEntries returns the fork-aware chronological transcript entries of a Durable conversation.
func (r *Runtime) DurableConversationEntries(ctx context.Context, convID string, limit int) ([]DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return nil, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return nil, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return nil, fmt.Errorf("durable conversation %d not found", id)
	}
	if limit <= 0 {
		limit = defaultDurableEntryLimit
	}

	page, err := conv.Entries(ctx, durable.EntryQuery{}, limit, nil)
	if err != nil {
		return nil, fmt.Errorf("read durable entries for conversation %d: %w", id, err)
	}

	// Entries() returns newest-first by default; reverse to chronological order.
	items := page.Items
	views := make([]DurableEntryView, 0, len(items))
	var prevID string
	for i := len(items) - 1; i >= 0; i-- {
		rec := items[i]
		if rec.Kind == durableMetaEntryKind {
			continue
		}
		view := entryRecordToView(rec, prevID)
		prevID = view.ID
		views = append(views, view)
	}
	return views, nil
}

// AppendDurableMessage commits a user or assistant message entry into a Durable conversation.
func (r *Runtime) AppendDurableMessage(ctx context.Context, convID, role, text string) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}

	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" {
		role = "user"
	}
	nowMs := time.Now().UnixMilli()

	var msg ai.Message
	switch role {
	case "user":
		msg = ai.UserMessage{
			Content:   ai.UserText(text),
			Timestamp: nowMs,
		}
	case "assistant":
		msg = ai.AssistantMessage{
			Content:    []ai.AssistantContentBlock{ai.TextContent{Text: text}},
			StopReason: ai.StopReasonStop,
			Timestamp:  nowMs,
		}
	case "system":
		msg = ai.SystemMessage{
			Content:   ai.SystemText(text),
			Timestamp: nowMs,
		}
	default:
		return DurableEntryView{}, fmt.Errorf("unsupported durable message role %q", role)
	}

	rec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind:  durableMessageEntryKind,
			Model: []ai.Message{msg},
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("append durable message to conversation %d: %w", id, err)
	}
	return entryRecordToView(rec, ""), nil
}

// AppendDurableShellEntry records a local shell command and its capped output as a dedicated
// non-user `pig-roam.shell` entry (no ai.UserMessage, so shell output is never given user-message authority).
func (r *Runtime) AppendDurableShellEntry(ctx context.Context, convID, command, output string, exitCode int) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	data := map[string]any{
		"command":   command,
		"output":    output,
		"exitCode":  exitCode,
		"timestamp": time.Now().UnixMilli(),
	}
	rec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: "pig-roam.shell",
			Data: data,
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("append durable shell entry to conversation %d: %w", id, err)
	}
	return entryRecordToView(rec, ""), nil
}

// AppendDurableAssistantTurn commits an assistant turn with optional thinking, tool calls, and error into a Durable conversation.
func (r *Runtime) AppendDurableAssistantTurn(ctx context.Context, convID string, turn DurableAssistantTurn) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	nowMs := time.Now().UnixMilli()
	blocks := []ai.AssistantContentBlock{}
	if turn.Thinking != "" {
		blocks = append(blocks, ai.ThinkingContent{Thinking: turn.Thinking})
	}
	if turn.Text != "" {
		blocks = append(blocks, ai.TextContent{Text: turn.Text})
	}
	stopReason := ai.StopReasonStop
	if turn.Stopped {
		stopReason = ai.StopReasonAborted
	} else if turn.Error != "" {
		stopReason = ai.StopReasonError
	}
	msg := ai.AssistantMessage{
		Content:      blocks,
		StopReason:   stopReason,
		ErrorMessage: turn.Error,
		Timestamp:    nowMs,
	}
	var data map[string]any
	if turn.Thinking != "" || len(turn.Tools) > 0 || turn.Error != "" || turn.Stopped || turn.Harness != "" {
		data = map[string]any{}
		if turn.Thinking != "" {
			data["thinking"] = turn.Thinking
		}
		if len(turn.Tools) > 0 {
			rawTools := make([]any, 0, len(turn.Tools))
			for _, tc := range turn.Tools {
				m := map[string]any{
					"id":     tc.ID,
					"name":   tc.Name,
					"args":   tc.Args,
					"result": tc.Result,
					"status": tc.Status,
				}
				if tc.DurationMs != nil {
					m["durationMs"] = *tc.DurationMs
				}
				if tc.StartedAt != "" {
					m["startedAt"] = tc.StartedAt
				}
				if tc.EndedAt != "" {
					m["endedAt"] = tc.EndedAt
				}
				rawTools = append(rawTools, m)
			}
			data["tools"] = rawTools
		}
		if turn.Error != "" {
			data["error"] = turn.Error
		}
		if turn.Stopped {
			data["stopped"] = true
		}
		if turn.Harness != "" {
			data["harness"] = turn.Harness
		}
	}
	rec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind:  durableMessageEntryKind,
			Model: []ai.Message{msg},
			Data:  data,
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("append durable assistant turn to conversation %d: %w", id, err)
	}
	return entryRecordToView(rec, ""), nil
}

// ForkDurableConversation forks an existing Durable conversation at entryID,
// returning the newly created branched conversation summary.
func (r *Runtime) ForkDurableConversation(ctx context.Context, convID, entryID string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, _, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	at, err := parseDurableEntryID(entryID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	branch, err := conv.Fork(ctx, at, durableharness.ConversationCreateOptions{
		Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("fork durable conversation %d at entry %d: %w", id, at, err)
	}

	rec := durable.ConversationRecord{
		Id: branch.Id(),
		Parent: &durable.ConversationParent{
			ConversationId: id,
			At:             at,
		},
	}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	return summary, err
}

// RewindDurableConversation rewinds a Durable conversation to just before entryID (forking from its
// parent entry, or starting a clean conversation with the same title/cwd when entryID is the first entry)
// and optionally appends the replacement user prompt text.
func (r *Runtime) RewindDurableConversation(ctx context.Context, convID, entryID, newText string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	if _, err := parseDurableEntryID(entryID); err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	origSummary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	if deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	entries, err := r.DurableConversationEntries(ctx, convID, defaultDurableEntryLimit)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	var target *DurableEntryView
	for i := range entries {
		if entries[i].ID == strings.TrimSpace(entryID) {
			target = &entries[i]
			break
		}
	}
	if target == nil {
		return DurableConversationSummary{}, fmt.Errorf("entry %s not found in durable conversation %d", entryID, id)
	}

	var rewound DurableConversationSummary
	if target.ParentID != "" {
		rewound, err = r.ForkDurableConversation(ctx, convID, target.ParentID)
		if err != nil {
			return DurableConversationSummary{}, err
		}
	} else {
		rewound, err = r.CreateDurableConversation(ctx, origSummary.Title, origSummary.CWD)
		if err != nil {
			return DurableConversationSummary{}, err
		}
	}
	if strings.TrimSpace(newText) != "" {
		if _, err := r.AppendDurableMessage(ctx, rewound.ID, "user", newText); err != nil {
			return DurableConversationSummary{}, err
		}
		newID, _ := parseDurableConversationID(rewound.ID)
		newRec := r.findDurableConversationRecord(ctx, storage, newID)
		if updated, _, err := r.buildDurableConversationSummary(ctx, h, newRec); err == nil {
			rewound = updated
		}
	}
	return rewound, nil
}

// RenameDurableConversation updates the title of an existing Durable conversation
// by appending a durable metadata entry, and returns the updated summary.
func (r *Runtime) RenameDurableConversation(ctx context.Context, convID, title string) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return DurableConversationSummary{}, errors.New("title is required")
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}

	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"title":     title,
				"updatedAt": nowMs,
			},
		})
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("rename durable conversation %d: %w", id, err)
	}

	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	return summary, nil
}

// ArchiveDurableConversation sets or clears the archived flag on an existing Durable conversation.
func (r *Runtime) ArchiveDurableConversation(ctx context.Context, convID string, archived bool) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"archived":  archived,
				"updatedAt": nowMs,
			},
		})
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("archive durable conversation %d: %w", id, err)
	}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	return summary, nil
}

// PinDurableConversation sets or clears the pinned flag on an existing Durable conversation.
func (r *Runtime) PinDurableConversation(ctx context.Context, convID string, pinned bool) (DurableConversationSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableConversationSummary{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return DurableConversationSummary{}, fmt.Errorf("durable conversation %d not found", id)
	}
	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"pinned":    pinned,
				"updatedAt": nowMs,
			},
		})
	})
	if err != nil {
		return DurableConversationSummary{}, fmt.Errorf("pin durable conversation %d: %w", id, err)
	}
	summary, _, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return DurableConversationSummary{}, err
	}
	return summary, nil
}

// CompactDurableConversation appends a compaction summary entry to a Durable conversation.
func (r *Runtime) CompactDurableConversation(ctx context.Context, convID, summaryText string) (DurableEntryView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return DurableEntryView{}, err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return DurableEntryView{}, err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return DurableEntryView{}, fmt.Errorf("durable conversation %d not found", id)
	}
	text := strings.TrimSpace(summaryText)
	if text == "" {
		entries, _ := r.DurableConversationEntries(ctx, convID, defaultDurableEntryLimit)
		text = fmt.Sprintf("Compacted %d conversation entries.", len(entries))
	}
	nowMs := time.Now().UnixMilli()
	entryRec, err := durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: "compaction",
			Model: []ai.Message{ai.SystemMessage{
				Content:   ai.SystemText(text),
				Timestamp: nowMs,
			}},
			Data: map[string]any{
				"summary":   text,
				"timestamp": nowMs,
			},
		})
	})
	if err != nil {
		return DurableEntryView{}, fmt.Errorf("compact durable conversation %d: %w", id, err)
	}
	return entryRecordToView(entryRec, ""), nil
}

// DeleteDurableConversation marks a Durable conversation as deleted so it is excluded from active listings.
func (r *Runtime) DeleteDurableConversation(ctx context.Context, convID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return fmt.Errorf("durable conversation %d not found", id)
	}

	rec := r.findDurableConversationRecord(ctx, storage, id)
	if _, deleted, err := r.buildDurableConversationSummary(ctx, h, rec); err == nil && deleted {
		return fmt.Errorf("durable conversation %d not found", id)
	}

	nowMs := time.Now().UnixMilli()
	_, err = durable.Commit(ctx, conv, func(tx durable.Tx) (durable.EntryRecord, error) {
		return tx.AppendEntry(conv.Id(), durable.EntryDraft{
			Kind: durableMetaEntryKind,
			Data: map[string]any{
				"deleted":   true,
				"deletedAt": nowMs,
			},
		})
	})
	if err != nil {
		return fmt.Errorf("delete durable conversation %d: %w", id, err)
	}
	return nil
}

// ExportDurableConversation exports a Durable conversation transcript as Markdown ("md") or JSON ("json").
// It returns the formatted payload bytes and the corresponding HTTP Content-Type.
func (r *Runtime) ExportDurableConversation(ctx context.Context, convID, format string) ([]byte, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	h, storage, err := r.durableHandles()
	if err != nil {
		return nil, "", err
	}
	id, err := parseDurableConversationID(convID)
	if err != nil {
		return nil, "", err
	}
	conv, err := h.Conversation(ctx, id)
	if err != nil {
		return nil, "", fmt.Errorf("lookup durable conversation %d: %w", id, err)
	}
	if conv == nil {
		return nil, "", fmt.Errorf("durable conversation %d not found", id)
	}

	rec := r.findDurableConversationRecord(ctx, storage, id)
	summary, deleted, err := r.buildDurableConversationSummary(ctx, h, rec)
	if err != nil {
		return nil, "", err
	}
	if deleted {
		return nil, "", fmt.Errorf("durable conversation %d not found", id)
	}

	entries, err := r.DurableConversationEntries(ctx, convID, defaultDurableEntryLimit)
	if err != nil {
		return nil, "", err
	}

	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm == "" {
		fmtNorm = "md"
	}
	switch fmtNorm {
	case "json":
		payload := struct {
			Conversation DurableConversationSummary `json:"conversation"`
			Entries      []DurableEntryView         `json:"entries"`
			ExportedAt   int64                      `json:"exportedAt"`
		}{
			Conversation: summary,
			Entries:      entries,
			ExportedAt:   time.Now().UnixMilli(),
		}
		raw, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return nil, "", fmt.Errorf("encode durable export json: %w", err)
		}
		return append(raw, '\n'), "application/json; charset=utf-8", nil
	case "md", "markdown":
		var b strings.Builder
		fmt.Fprintf(&b, "# %s\n\n", summary.Title)
		fmt.Fprintf(&b, "- Conversation ID: `%s`\n", summary.ID)
		if summary.ParentID != "" {
			fmt.Fprintf(&b, "- Forked from: `%s` (entry `%s`)\n", summary.ParentID, summary.ForkEntryID)
		}
		fmt.Fprintf(&b, "- Entries: %d\n\n", len(entries))
		for _, e := range entries {
			role := strings.TrimSpace(e.Role)
			if role == "" {
				role = e.Kind
			}
			if role == "" {
				role = "entry"
			}
			header := strings.ToUpper(role[:1]) + role[1:]
			if e.Timestamp > 0 {
				ts := time.UnixMilli(e.Timestamp).UTC().Format(time.RFC3339)
				fmt.Fprintf(&b, "## %s (%s)\n\n%s\n\n", header, ts, e.Text)
			} else {
				fmt.Fprintf(&b, "## %s\n\n%s\n\n", header, e.Text)
			}
		}
		return []byte(b.String()), "text/markdown; charset=utf-8", nil
	default:
		return nil, "", fmt.Errorf("invalid export format %q: must be md or json", format)
	}
}

func (r *Runtime) findDurableConversationRecord(ctx context.Context, storage *durablesqlite.SqliteStorage, id durable.ConversationId) durable.ConversationRecord {
	var cursor durable.Cursor
	for {
		page, err := storage.ScanConversations(ctx, durable.ConversationQuery{}, 200, cursor)
		if err != nil {
			break
		}
		for _, rec := range page.Items {
			if rec.Id == id {
				return rec
			}
		}
		if page.Next == nil || len(page.Items) == 0 {
			break
		}
		cursor = *page.Next
	}
	return durable.ConversationRecord{Id: id}
}

func (r *Runtime) buildDurableConversationSummary(ctx context.Context, h durableharness.Harness, rec durable.ConversationRecord) (DurableConversationSummary, bool, error) {
	summary := DurableConversationSummary{
		ID:     strconv.FormatInt(int64(rec.Id), 10),
		Title:  defaultDurableTitle,
		Active: true,
	}
	if rec.Parent != nil {
		summary.ParentID = strconv.FormatInt(int64(rec.Parent.ConversationId), 10)
		summary.ForkEntryID = strconv.FormatInt(int64(rec.Parent.At), 10)
	}

	conv, err := h.Conversation(ctx, rec.Id)
	if err != nil || conv == nil {
		return summary, false, nil
	}

	page, err := conv.Entries(ctx, durable.EntryQuery{}, defaultDurableEntryLimit, nil)
	if err != nil {
		return summary, false, nil
	}

	// Walk chronologically (oldest -> newest) so the latest explicit title or deletion wins.
	var metaTitle string
	var metaCWD string
	var firstUserText string
	var createdAt int64
	var updatedAt int64
	var deleted bool
	var archived bool
	var pinned bool
	count := 0

	for i := len(page.Items) - 1; i >= 0; i-- {
		entry := page.Items[i]
		if entry.Kind == durableMetaEntryKind {
			meta := extractDurableMeta(entry.Data)
			if meta.Title != "" {
				metaTitle = meta.Title
			}
			if meta.CWD != "" {
				metaCWD = meta.CWD
			}
			if meta.Deleted != nil {
				deleted = *meta.Deleted
			}
			if meta.Archived != nil {
				archived = *meta.Archived
			}
			if meta.Pinned != nil {
				pinned = *meta.Pinned
			}
			if meta.CreatedAt > 0 {
				if createdAt == 0 || meta.CreatedAt < createdAt {
					createdAt = meta.CreatedAt
				}
				if meta.CreatedAt > updatedAt {
					updatedAt = meta.CreatedAt
				}
			}
			if meta.UpdatedAt > 0 && meta.UpdatedAt > updatedAt {
				updatedAt = meta.UpdatedAt
			}
			continue
		}
		count++
		role, text, ts := extractEntryContent(entry)
		if ts > 0 {
			if createdAt == 0 || ts < createdAt {
				createdAt = ts
			}
			if ts > updatedAt {
				updatedAt = ts
			}
		}
		if firstUserText == "" && role == "user" && strings.TrimSpace(text) != "" {
			firstUserText = strings.TrimSpace(text)
		}
	}

	summary.EntryCount = count
	summary.CreatedAt = createdAt
	summary.UpdatedAt = updatedAt
	summary.Archived = archived
	summary.Pinned = pinned
	summary.CWD = metaCWD
	switch {
	case metaTitle != "":
		summary.Title = truncateDurableTitle(metaTitle)
	case firstUserText != "":
		summary.Title = truncateDurableTitle(firstUserText)
	case rec.Parent != nil:
		summary.Title = fmt.Sprintf("Fork of #%d", rec.Parent.ConversationId)
	}
	return summary, deleted, nil
}

func entryRecordToView(rec durable.EntryRecord, parentID string) DurableEntryView {
	role, text, ts := extractEntryContent(rec)
	view := DurableEntryView{
		ID:        strconv.FormatInt(int64(rec.Id), 10),
		Kind:      rec.Kind,
		Role:      role,
		Text:      text,
		Timestamp: ts,
		ParentID:  parentID,
	}
	if len(rec.Model) > 0 {
		for _, m := range rec.Model {
			if am, ok := m.(ai.AssistantMessage); ok {
				var thoughtParts []string
				for _, blk := range am.Content {
					if tc, ok := blk.(ai.ThinkingContent); ok && tc.Thinking != "" {
						thoughtParts = append(thoughtParts, tc.Thinking)
					}
				}
				if len(thoughtParts) > 0 {
					view.Thinking = strings.Join(thoughtParts, "\n")
				}
				if am.ErrorMessage != "" {
					view.Error = am.ErrorMessage
				}
				if am.StopReason == ai.StopReasonAborted {
					view.Stopped = true
				}
			}
		}
	}
	if rec.Data != nil {
		if raw, err := json.Marshal(rec.Data); err == nil {
			var extra DurableAssistantTurn
			if err := json.Unmarshal(raw, &extra); err == nil {
				if view.Thinking == "" && extra.Thinking != "" {
					view.Thinking = extra.Thinking
				}
				if len(extra.Tools) > 0 {
					view.Tools = extra.Tools
				}
				if view.Error == "" && extra.Error != "" {
					view.Error = extra.Error
				}
				if extra.Stopped {
					view.Stopped = true
				}
				if extra.Harness != "" {
					view.Harness = extra.Harness
				}
			}
		}
	}
	return view
}

func extractEntryContent(rec durable.EntryRecord) (role, text string, ts int64) {
	if len(rec.Model) > 0 {
		var parts []string
		for _, m := range rec.Model {
			switch typed := m.(type) {
			case ai.UserMessage:
				if role == "" {
					role = "user"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				if s := extractUserContentText(typed.Content); s != "" {
					parts = append(parts, s)
				}
			case ai.AssistantMessage:
				if role == "" {
					role = "assistant"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				if s := extractAssistantContentText(typed.Content); s != "" {
					parts = append(parts, s)
				}
			case ai.SystemMessage:
				if role == "" {
					role = "system"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				if s := extractSystemContentText(typed.Content); s != "" {
					parts = append(parts, s)
				}
			case ai.ToolResultMessage:
				if role == "" {
					role = "tool"
				}
				if typed.Timestamp > ts {
					ts = typed.Timestamp
				}
				for _, block := range typed.Content {
					if tc, ok := block.(ai.TextContent); ok && tc.Text != "" {
						parts = append(parts, tc.Text)
					}
				}
			default:
				if role == "" && m != nil {
					role = m.MessageRole()
				}
			}
		}
		text = strings.Join(parts, "\n")
	}
	if text == "" && rec.Data != nil {
		if raw, err := json.Marshal(rec.Data); err == nil {
			text = string(raw)
		}
	}
	return role, text, ts
}

func extractUserContentText(content ai.UserContent) string {
	switch c := content.(type) {
	case ai.UserText:
		return string(c)
	case ai.UserContentBlocks:
		parts := make([]string, 0, len(c))
		for _, block := range c {
			if tc, ok := block.(ai.TextContent); ok && tc.Text != "" {
				parts = append(parts, tc.Text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func extractAssistantContentText(blocks []ai.AssistantContentBlock) string {
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if tc, ok := block.(ai.TextContent); ok && tc.Text != "" {
			parts = append(parts, tc.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func extractSystemContentText(content ai.SystemContent) string {
	switch c := content.(type) {
	case ai.SystemText:
		return string(c)
	case ai.SystemTextBlocks:
		parts := make([]string, 0, len(c))
		for _, tc := range c {
			if tc.Text != "" {
				parts = append(parts, tc.Text)
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

type durableMetaPayload struct {
	Title     string `json:"title"`
	CWD       string `json:"cwd"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	Deleted   *bool  `json:"deleted"`
	Archived  *bool  `json:"archived"`
	Pinned    *bool  `json:"pinned"`
}

func extractDurableMeta(data durable.JsonValue) durableMetaPayload {
	if data == nil {
		return durableMetaPayload{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return durableMetaPayload{}
	}
	var m durableMetaPayload
	if err := json.Unmarshal(raw, &m); err != nil {
		return durableMetaPayload{}
	}
	m.Title = strings.TrimSpace(m.Title)
	m.CWD = strings.TrimSpace(m.CWD)
	return m
}

func parseDurableConversationID(raw string) (durable.ConversationId, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("conversation id is required")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid conversation id %q", raw)
	}
	return durable.ConversationId(n), nil
}

func parseDurableEntryID(raw string) (durable.EntryId, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("entryId is required")
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid entryId %q", raw)
	}
	return durable.EntryId(n), nil
}

func truncateDurableTitle(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	runes := []rune(s)
	if len(runes) <= maxDurableTitleRunes {
		return s
	}
	return strings.TrimSpace(string(runes[:maxDurableTitleRunes])) + "…"
}
