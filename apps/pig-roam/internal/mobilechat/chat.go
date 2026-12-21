// Package mobilechat runs a single on-device conversation without a CLI or agent tools.
package mobilechat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/storage/sqlite"
	"github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"
)

type Message struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// Chat serializes turns but allows reading committed history during generation.
type Chat struct {
	turn     chan struct{}
	mu       sync.Mutex
	store    *sqlite.SqliteStorage
	cancel   context.CancelFunc
	complete func(context.Context, *ai.Model, ai.Context, ...ai.StreamOptions) (*ai.AssistantMessage, error)
}

const root = durable.ROOT_CONVERSATION_ID

// Open owns the conversation database in the app's private directory until Close.
func Open(dir string) (*Chat, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	// PiG's node adapter is the native pure-Go SQLite driver, not a Node runtime.
	store, err := node.OpenNodeSqliteStorage(filepath.Join(dir, "chat.sqlite"), node.NodeSqliteStorageOptions{})
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	conversation, err := store.Conversation(ctx, root)
	if err == nil && conversation == nil {
		err = commit(ctx, store, durable.ConversationWrite{Value: durable.ConversationRecord{Id: root}})
	}
	if err != nil {
		_ = store.Close(ctx)
		return nil, err
	}
	return &Chat{store: store, turn: make(chan struct{}, 1), complete: complete}, nil
}

func complete(ctx context.Context, model *ai.Model, request ai.Context, options ...ai.StreamOptions) (*ai.AssistantMessage, error) {
	stream, err := ai.StreamSimpleContext(ctx, model, request, options...)
	if err != nil {
		return nil, err
	}
	return stream.ResultContext(ctx)
}

func commit(ctx context.Context, store *sqlite.SqliteStorage, write durable.StorageWrite) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	result, err := store.Commit(ctx, [][]durable.StorageWrite{{write}}, func(int, durable.Seq) {})
	if err != nil {
		return err
	}
	return result.Refused
}

func (c *Chat) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.store == nil {
		return nil
	}
	if c.cancel != nil {
		c.cancel()
	}
	err := c.store.Close(context.Background())
	c.store = nil
	return err
}

// entries returns immutable turns in chronological order. The caller holds mu.
func (c *Chat) entries(ctx context.Context) ([]durable.EntryRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.store == nil {
		return nil, os.ErrClosed
	}
	return c.store.VisibleEntryRange(ctx, durable.EntryQuery{ConversationId: root})
}

func (c *Chat) History(ctx context.Context) ([]Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := c.entries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, 2*len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, msg := range entry.Model {
			var text string
			var content ai.UserContent
			switch m := msg.(type) {
			case ai.UserMessage:
				content = m.Content
			case *ai.UserMessage:
				content = m.Content
			case ai.AssistantMessage:
				text = ai.ContentText(m.Content)
			case *ai.AssistantMessage:
				text = ai.ContentText(m.Content)
			default:
				return nil, errors.New("unexpected message in mobile conversation")
			}
			if content != nil {
				user, ok := content.(ai.UserText)
				if !ok {
					return nil, errors.New("unexpected user content in mobile conversation")
				}
				text = string(user)
			}
			out = append(out, Message{Role: msg.MessageRole(), Text: text})
		}
	}
	return out, nil
}

// Send commits a complete user/assistant pair only after successful generation.
// Credentials belong to this request, never to the durable transcript.
func (c *Chat) Send(ctx context.Context, provider, model, key, text string) (Message, error) {
	provider, model, key = strings.TrimSpace(provider), strings.TrimSpace(model), strings.TrimSpace(key)
	if provider != "openai" && provider != "anthropic" {
		return Message{}, errors.New("choose OpenAI or Anthropic")
	}
	if key == "" || strings.TrimSpace(text) == "" {
		return Message{}, errors.New("API key and message are required")
	}
	catalog, ok := ai.LookupModelExact(provider + "/" + model)
	if !ok {
		return Message{}, errors.New("unknown model for this provider")
	}
	select {
	case c.turn <- struct{}{}:
		defer func() { <-c.turn }()
	case <-ctx.Done():
		return Message{}, ctx.Err()
	}

	c.mu.Lock()
	entries, err := c.entries(ctx)
	if err != nil {
		c.mu.Unlock()
		return Message{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	c.mu.Unlock()
	defer cancel()

	messages := make([]ai.Message, 0, 2*len(entries)+1)
	for _, entry := range entries {
		messages = append(messages, entry.Model...)
	}
	user := ai.UserMessage{Content: ai.UserText(text), Timestamp: time.Now().UnixMilli()}
	messages = append(messages, user)
	answer, err := c.complete(ctx, catalog.ToModel(), ai.Context{Messages: messages, Frozen: true}, ai.StreamOptions{APIKey: key, DisableContinuation: true})
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancel = nil
	if ctx.Err() != nil {
		return Message{}, ctx.Err()
	}
	// Provider diagnostics can contain credentials or request bodies.
	if err != nil || answer == nil || (answer.StopReason != ai.StopReasonStop && answer.StopReason != ai.StopReasonLength) {
		return Message{}, errors.New("provider request failed; check the API key, model and connection")
	}
	reply := Message{Role: "assistant", Text: ai.ContentText(answer.Content)}
	if strings.TrimSpace(reply.Text) == "" {
		return Message{}, errors.New("provider returned no text")
	}
	id, err := c.store.MintId()
	if err != nil {
		return Message{}, err
	}
	entry := durable.EntryRecord{Id: durable.EntryId(id), ConversationId: root, Kind: "turn", Model: []ai.Message{user, *answer}}
	if err := commit(ctx, c.store, durable.EntryWrite{Value: entry}); err != nil {
		return Message{}, err
	}
	return reply, nil
}
