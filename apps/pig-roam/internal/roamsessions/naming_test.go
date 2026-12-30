package roamsessions

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablesqlitenode "github.com/Pi-in-Go/PiG/durable/storage/sqlite/node"
)

// Ports apps/p4/plugins/sessions/test/naming.test.ts and tests first-message-name.ts.
func TestNameFrom(t *testing.T) {
	t.Run("each run of whitespace or control characters one space, trimmed; nothing said, no name", func(t *testing.T) {
		if got := NameFrom("\tFix  the\nbug \r\n"); got != "Fix the bug" {
			t.Fatalf("got %q, want %q", got, "Fix the bug")
		}
		if got := NameFrom(" \n "); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
		if got := NameFrom("a\x00b\x07\x1bc\x7f"); got != "a b c" {
			t.Fatalf("got %q, want %q", got, "a b c")
		}
		if got := NameFrom("@Plan audit \x00 terminators\x07 ok"); got != "@Plan audit terminators ok" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("keeps its first 100 UTF-16 code units, never half a surrogate pair", func(t *testing.T) {
		if got := NameFrom(strings.Repeat("x", 150)); got != strings.Repeat("x", FirstMessageNameMax) {
			t.Fatalf("len = %d, want %d", len(got), FirstMessageNameMax)
		}
		// A surrogate pair (😀 = 2 UTF-16 code units) across the cut at 99..100: the whole pair goes.
		cut := NameFrom(strings.Repeat("x", FirstMessageNameMax-1) + "😀 more")
		if cut != strings.Repeat("x", FirstMessageNameMax-1) {
			t.Fatalf("cut at 99+emoji = %q, want %d x's", cut, FirstMessageNameMax-1)
		}
		// At 98 + emoji (2 units) = 100 UTF-16 code units: the emoji fits.
		fit := NameFrom(strings.Repeat("x", FirstMessageNameMax-2) + "😀 more")
		wantFit := strings.Repeat("x", FirstMessageNameMax-2) + "😀"
		if fit != wantFit {
			t.Fatalf("fit at 98+emoji = %q, want %q", fit, wantFit)
		}
		// Trailing space before the cut is trimmed.
		trim := NameFrom(strings.Repeat("x", FirstMessageNameMax-1) + " more")
		if trim != strings.Repeat("x", FirstMessageNameMax-1) {
			t.Fatalf("trailing space before cut = %q", trim)
		}
	})
}

func TestSaidOfAndFirstInput(t *testing.T) {
	ctx := context.Background()

	t.Run("SaidOf extracts said text after sender block and ignores non-block content", func(t *testing.T) {
		entry := durable.EntryRecord{
			Id:   1,
			Kind: InputEntryKind,
			Model: []ai.Message{
				ai.UserMessage{
					Content: ai.UserContentBlocks{
						ai.TextContent{Text: `<sender kind="person" person="p1" name="Ann"/>`},
						ai.TextContent{Text: "@Plan audit \x00 terminators\x07 ok"},
						ai.TextContent{Text: "the expansion"},
					},
				},
			},
		}
		if got := SaidOf(entry); got != "@Plan audit \x00 terminators\x07 ok" {
			t.Fatalf("SaidOf = %q", got)
		}
		strEntry := durable.EntryRecord{
			Id:   2,
			Kind: InputEntryKind,
			Model: []ai.Message{
				ai.UserMessage{Content: ai.UserText("raw")},
			},
		}
		if got := SaidOf(strEntry); got != "" {
			t.Fatalf("SaidOf(string) = %q, want empty", got)
		}
	})

	t.Run("FirstInput finds the oldest input past >45 non-input entries across pages", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "naming.sqlite")
		storage, err := durablesqlitenode.OpenNodeSqliteStorage(dbPath, durablesqlitenode.NodeSqliteStorageOptions{})
		if err != nil {
			t.Fatalf("OpenNodeSqliteStorage: %v", err)
		}
		defer func() { _ = storage.Close(ctx) }()

		h, err := durableharness.OpenHarness(ctx, storage, durableharness.HarnessOptions{
			Models:   ai.CreateModels(),
			Registry: durableharness.CreateRegistry(),
		})
		if err != nil {
			t.Fatalf("OpenHarness: %v", err)
		}
		defer func() { _ = h.Close(ctx) }()

		root, err := h.Root(ctx, nil)
		if err != nil {
			t.Fatalf("Root: %v", err)
		}

		// Write 45 non-input entries (more than 2 pages of NamingPageSize=20), then 2 inputs.
		if _, err := h.Commit(ctx, func(tx durable.Tx) (any, error) {
			for i := range 45 {
				if _, err := tx.AppendEntry(root.Id(), durable.EntryDraft{
					Kind: "test.note",
					Data: map[string]any{"i": i},
				}); err != nil {
					return nil, err
				}
			}
			for _, msg := range []string{"the first", "the second"} {
				if _, err := tx.AppendEntry(root.Id(), durable.EntryDraft{
					Kind: harness.INPUT_ENTRY,
					Model: []ai.Message{
						ai.UserMessage{
							Content: ai.UserContentBlocks{
								ai.TextContent{Text: `<sender kind="person" person="ann" name="Ann"/>`},
								ai.TextContent{Text: msg},
							},
						},
					},
				}); err != nil {
					return nil, err
				}
			}
			return nil, nil
		}); err != nil {
			t.Fatalf("Commit: %v", err)
		}

		res, err := FirstInput(ctx, root, nil)
		if err != nil {
			t.Fatalf("FirstInput: %v", err)
		}
		if !res.Found || res.Said != "the first" {
			t.Fatalf("FirstInput = %+v, want Found=true Said=%q", res, "the first")
		}
	})
}

type fakeNamingSettings struct {
	mu      sync.Mutex
	current NamingSettings
	ch      chan struct{}
}

func newFakeNamingSettings(s NamingSettings) *fakeNamingSettings {
	return &fakeNamingSettings{current: s, ch: make(chan struct{})}
}

func (f *fakeNamingSettings) set(s NamingSettings) {
	f.mu.Lock()
	f.current = s
	close(f.ch)
	f.ch = make(chan struct{})
	f.mu.Unlock()
}

func (f *fakeNamingSettings) WaitKnown(ctx context.Context) (NamingSettings, error) {
	for {
		f.mu.Lock()
		cur := f.current
		ch := f.ch
		f.mu.Unlock()
		if cur.Known {
			return cur, nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return NamingSettings{}, ctx.Err()
		}
	}
}

func (f *fakeNamingSettings) WaitChanged(ctx context.Context, main ConversationKey) error {
	for {
		f.mu.Lock()
		cur := f.current
		ch := f.ch
		f.mu.Unlock()
		if !cur.Known || cur.Main != main {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

type fakeNamingViews struct {
	mu     sync.Mutex
	newest map[ConversationKey]durable.EntryId
	ch     chan struct{}
}

func newFakeNamingViews() *fakeNamingViews {
	return &fakeNamingViews{
		newest: make(map[ConversationKey]durable.EntryId),
		ch:     make(chan struct{}),
	}
}

func (v *fakeNamingViews) bump(conv ConversationKey, id durable.EntryId) {
	v.mu.Lock()
	if id > v.newest[conv] {
		v.newest[conv] = id
	}
	close(v.ch)
	v.ch = make(chan struct{})
	v.mu.Unlock()
}

func (v *fakeNamingViews) WaitEntryAfter(ctx context.Context, conv ConversationKey, after durable.EntryId) error {
	for {
		v.mu.Lock()
		n := v.newest[conv]
		ch := v.ch
		v.mu.Unlock()
		if n > after {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

type staticHarnessSource struct{ h durableharness.Harness }

func (s staticHarnessSource) WaitOpen(_ context.Context) (durableharness.Harness, error) {
	return s.h, nil
}

type recordingNamingSink struct {
	mu    sync.Mutex
	names []string
}

func (s *recordingNamingSink) Name(_ context.Context, name string) error {
	s.mu.Lock()
	s.names = append(s.names, name)
	s.mu.Unlock()
	return nil
}

func TestNamingRunner(t *testing.T) {
	ctx := context.Background()

	t.Run("does nothing when naming is false", func(t *testing.T) {
		runner := &NamingRunner{}
		if err := runner.Run(ctx, false); err != nil {
			t.Fatalf("Run(false): %v", err)
		}
	})

	t.Run("follows main conversation move: ignores root input and uses new main's first input", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "runner.sqlite")
		storage, err := durablesqlitenode.OpenNodeSqliteStorage(dbPath, durablesqlitenode.NodeSqliteStorageOptions{})
		if err != nil {
			t.Fatalf("OpenNodeSqliteStorage: %v", err)
		}
		defer func() { _ = storage.Close(ctx) }()

		h, err := durableharness.OpenHarness(ctx, storage, durableharness.HarnessOptions{
			Models:   ai.CreateModels(),
			Registry: durableharness.CreateRegistry(),
		})
		if err != nil {
			t.Fatalf("OpenHarness: %v", err)
		}
		defer func() { _ = h.Close(ctx) }()

		root, err := h.Root(ctx, nil)
		if err != nil {
			t.Fatalf("Root: %v", err)
		}
		branch, err := h.CreateConversation(ctx, durableharness.ConversationCreateOptions{})
		if err != nil {
			t.Fatalf("CreateConversation: %v", err)
		}
		movedKey := ConversationKey(harness.ConversationKeyOf(branch.Id()))

		settings := newFakeNamingSettings(NamingSettings{Known: true, Main: MainConversation})
		views := newFakeNamingViews()
		sink := &recordingNamingSink{}
		runner := &NamingRunner{
			Settings: settings,
			Harness:  staticHarnessSource{h: h},
			Views:    views,
			Own:      sink,
		}

		done := make(chan error, 1)
		runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		go func() { done <- runner.Run(runCtx, true) }()

		// Move main from root to branch before any input arrives.
		settings.set(NamingSettings{Known: true, Main: movedKey})

		// Commit an input on root (should NOT name the session) and an input on moved main.
		var rootEntryID, branchEntryID durable.EntryId
		if _, err := h.Commit(ctx, func(tx durable.Tx) (any, error) {
			rec1, err := tx.AppendEntry(root.Id(), durable.EntryDraft{
				Kind: InputEntryKind,
				Model: []ai.Message{ai.UserMessage{Content: ai.UserContentBlocks{
					ai.TextContent{Text: `<sender kind="person" person="ann" name="Ann"/>`},
					ai.TextContent{Text: "the root's"},
				}}},
			})
			if err != nil {
				return nil, err
			}
			rootEntryID = rec1.Id
			rec2, err := tx.AppendEntry(branch.Id(), durable.EntryDraft{
				Kind: InputEntryKind,
				Model: []ai.Message{ai.UserMessage{Content: ai.UserContentBlocks{
					ai.TextContent{Text: `<sender kind="person" person="ann" name="Ann"/>`},
					ai.TextContent{Text: "  the main\n\none's "},
				}}},
			})
			if err != nil {
				return nil, err
			}
			branchEntryID = rec2.Id
			return nil, nil
		}); err != nil {
			t.Fatalf("Commit: %v", err)
		}
		views.bump(MainConversation, rootEntryID)
		views.bump(movedKey, branchEntryID)

		if err := <-done; err != nil {
			t.Fatalf("Run: %v", err)
		}
		if len(sink.names) != 1 || sink.names[0] != "the main one's" {
			t.Fatalf("sink.names = %v, want [\"the main one's\"]", sink.names)
		}
	})
}

type stubStandInStore struct {
	row        *AgentStandInRow
	namedCalls []AgentThingID
}

func (s *stubStandInStore) AgentOfSession(_ context.Context, _ SessionID) (AgentStandInRow, bool, error) {
	if s.row == nil {
		return AgentStandInRow{}, false, nil
	}
	return *s.row, true, nil
}

func (s *stubStandInStore) Named(_ context.Context, agentThing AgentThingID) error {
	s.namedCalls = append(s.namedCalls, agentThing)
	if s.row != nil && s.row.AgentThing == agentThing {
		s.row.StandIn = ""
	}
	return nil
}

type stubWorkspaceRenamer struct {
	currentName string
	renames     []string
}

func (r *stubWorkspaceRenamer) RenameIfMatches(_ context.Context, _ SessionID, expectedName, newName string) error {
	if r.currentName == expectedName {
		r.currentName = newName
		r.renames = append(r.renames, newName)
	}
	return nil
}

func TestNameSession(t *testing.T) {
	ctx := context.Background()

	t.Run("renames when workspace still matches stand-in and clears stand-in", func(t *testing.T) {
		store := &stubStandInStore{row: &AgentStandInRow{AgentThing: "at-1", StandIn: "Session"}}
		renamer := &stubWorkspaceRenamer{currentName: "Session"}
		if err := NameSession(ctx, store, renamer, "s-1", "Fix login"); err != nil {
			t.Fatalf("NameSession: %v", err)
		}
		if renamer.currentName != "Fix login" || store.row.StandIn != "" || len(store.namedCalls) != 1 {
			t.Fatalf("name=%q standIn=%q namedCalls=%v", renamer.currentName, store.row.StandIn, store.namedCalls)
		}
		// Second call is a no-op once stand-in is cleared.
		if err := NameSession(ctx, store, renamer, "s-1", "Second message"); err != nil {
			t.Fatalf("second NameSession: %v", err)
		}
		if renamer.currentName != "Fix login" || len(store.namedCalls) != 1 {
			t.Fatalf("second call modified state: name=%q calls=%v", renamer.currentName, store.namedCalls)
		}
	})

	t.Run("keeps person/agent rename and still clears stand-in", func(t *testing.T) {
		store := &stubStandInStore{row: &AgentStandInRow{AgentThing: "at-1", StandIn: "Session"}}
		renamer := &stubWorkspaceRenamer{currentName: "Agent's name"}
		if err := NameSession(ctx, store, renamer, "s-1", "From first message"); err != nil {
			t.Fatalf("NameSession: %v", err)
		}
		if renamer.currentName != "Agent's name" || len(renamer.renames) != 0 || store.row.StandIn != "" {
			t.Fatalf("name=%q renames=%v standIn=%q", renamer.currentName, renamer.renames, store.row.StandIn)
		}
	})

	t.Run("empty name clears stand-in without renaming", func(t *testing.T) {
		store := &stubStandInStore{row: &AgentStandInRow{AgentThing: "at-1", StandIn: "Session"}}
		renamer := &stubWorkspaceRenamer{currentName: "Session"}
		if err := NameSession(ctx, store, renamer, "s-1", ""); err != nil {
			t.Fatalf("NameSession: %v", err)
		}
		if renamer.currentName != "Session" || len(renamer.renames) != 0 || store.row.StandIn != "" {
			t.Fatalf("name=%q renames=%v standIn=%q", renamer.currentName, renamer.renames, store.row.StandIn)
		}
	})
}
