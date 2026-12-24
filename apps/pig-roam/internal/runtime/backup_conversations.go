// SPDX-License-Identifier: MIT

package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// BackupConversation is one saved conversation in a backup, whole: a fork holds the entries it shares with its parent.
type BackupConversation struct {
	// Origin tells the conversation apart in every backup that holds it, so restoring twice does not double it.
	Origin  string        `json:"origin"`
	Title   string        `json:"title"`
	Entries []BackupEntry `json:"entries"`
}

// BackupEntry is one stored entry as it is.
type BackupEntry struct {
	Kind  string          `json:"kind"`
	Model json.RawMessage `json:"model,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

const backupEntryPage = 500

// conversationRecords reads every entry of a conversation, oldest first.
func conversationRecords(ctx context.Context, conv durableharness.Conversation) ([]durable.EntryRecord, error) {
	var all []durable.EntryRecord
	var cursor durable.Cursor
	for {
		page, err := conv.Entries(ctx, durable.EntryQuery{}, backupEntryPage, cursor)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Items...)
		if page.Next == nil || len(page.Items) == 0 {
			slices.Reverse(all)
			return all, nil
		}
		cursor = *page.Next
	}
}

// conversationOrigin is where a restored conversation came from, or its own identity. A fork of a restored conversation
// shares its parent's mark, which is not the fork's. A restored fork holds its parent's mark too, restored as an entry of
// its own; the last mark is the one of its own restore.
func conversationOrigin(id durable.ConversationId, records []durable.EntryRecord) string {
	var first int64
	restored := ""
	for _, rec := range records {
		if rec.Kind == durableMetaEntryKind {
			meta := extractDurableMeta(rec.Data)
			if meta.RestoredFrom != "" && rec.ConversationId == id {
				restored = meta.RestoredFrom
			}
			if first == 0 {
				first = meta.CreatedAt
			}
		} else if first == 0 {
			_, _, first = extractEntryContent(rec)
		}
	}
	if restored != "" {
		return restored
	}
	return strconv.FormatInt(int64(id), 10) + "@" + strconv.FormatInt(first, 10)
}

// eachConversation gives every conversation that is not deleted, oldest first.
func (r *Runtime) eachConversation(ctx context.Context, visit func(DurableConversationSummary, durable.ConversationId, []durable.EntryRecord) error) error {
	h, _, err := r.durableHandles()
	if err != nil {
		return err
	}
	list, err := r.ListDurableConversations(ctx)
	if err != nil {
		return err
	}
	slices.SortFunc(list, func(a, b DurableConversationSummary) int {
		x, _ := strconv.ParseInt(a.ID, 10, 64)
		y, _ := strconv.ParseInt(b.ID, 10, 64)
		return int(x - y)
	})
	for _, summary := range list {
		id, err := parseDurableConversationID(summary.ID)
		if err != nil {
			return err
		}
		conv, err := h.Conversation(ctx, id)
		if err != nil {
			return fmt.Errorf("read conversation %d: %w", id, err)
		}
		if conv == nil {
			continue
		}
		records, err := conversationRecords(ctx, conv)
		if err != nil {
			return fmt.Errorf("read conversation %d: %w", id, err)
		}
		if err := visit(summary, id, records); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) exportConversations(ctx context.Context) ([]BackupConversation, error) {
	out := []BackupConversation{}
	err := r.eachConversation(ctx, func(summary DurableConversationSummary, id durable.ConversationId, records []durable.EntryRecord) error {
		conv := BackupConversation{Origin: conversationOrigin(id, records), Title: summary.Title}
		for _, rec := range records {
			entry := BackupEntry{Kind: rec.Kind}
			var err error
			if len(rec.Model) > 0 {
				if entry.Model, err = json.Marshal(rec.Model); err != nil {
					return fmt.Errorf("export conversation %d: %w", id, err)
				}
			}
			if rec.Data != nil {
				if entry.Data, err = json.Marshal(rec.Data); err != nil {
					return fmt.Errorf("export conversation %d: %w", id, err)
				}
			}
			conv.Entries = append(conv.Entries, entry)
		}
		out = append(out, conv)
		return nil
	})
	return out, err
}

// decodeConversations reads the whole backup before anything is restored, so a damaged one changes nothing.
func decodeConversations(list []BackupConversation) ([][]durable.EntryDraft, error) {
	out := make([][]durable.EntryDraft, len(list))
	for i, conv := range list {
		if conv.Origin == "" {
			return nil, fmt.Errorf("invalid backup: conversation %d has no origin", i+1)
		}
		for _, entry := range conv.Entries {
			draft := durable.EntryDraft{Kind: entry.Kind}
			if entry.Kind == "" {
				return nil, fmt.Errorf("invalid backup: conversation %q has an entry of no kind", conv.Title)
			}
			if len(entry.Model) > 0 {
				var err error
				if draft.Model, err = durable.DecodeMessages(entry.Model); err != nil {
					return nil, fmt.Errorf("invalid backup: conversation %q: %w", conv.Title, err)
				}
			}
			if len(entry.Data) > 0 {
				var data any
				if err := json.Unmarshal(entry.Data, &data); err != nil {
					return nil, fmt.Errorf("invalid backup: conversation %q: %w", conv.Title, err)
				}
				draft.Data = data
			}
			out[i] = append(out[i], draft)
		}
	}
	return out, nil
}

// importConversations adds the conversations this instance does not have. Each is restored whole or not at all.
func (r *Runtime) importConversations(ctx context.Context, list []BackupConversation, drafts [][]durable.EntryDraft) (ids []string, kept int, err error) {
	h, _, err := r.durableHandles()
	if err != nil {
		return nil, 0, err
	}
	have := map[string]bool{}
	if err := r.eachConversation(ctx, func(_ DurableConversationSummary, id durable.ConversationId, records []durable.EntryRecord) error {
		have[conversationOrigin(id, records)] = true
		return nil
	}); err != nil {
		return nil, 0, err
	}
	for i, conv := range list {
		if have[conv.Origin] {
			kept++
			continue
		}
		entries := append(drafts[i], durable.EntryDraft{Kind: durableMetaEntryKind, Data: map[string]any{
			"restoredFrom": conv.Origin, "restoredAt": time.Now().UnixMilli(),
		}})
		made, err := h.CreateConversation(ctx, durableharness.ConversationCreateOptions{
			Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
			Init: func(tx durable.Tx, id durable.ConversationId) error {
				for _, entry := range entries {
					if _, err := tx.AppendEntry(id, entry); err != nil {
						return err
					}
				}
				return nil
			},
		})
		if err != nil {
			return ids, kept, fmt.Errorf("restore conversation %q: %w", conv.Title, err)
		}
		have[conv.Origin] = true
		ids = append(ids, strconv.FormatInt(int64(made.Id()), 10))
	}
	return ids, kept, nil
}
