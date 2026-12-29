package roamsessions

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

// A session named from its first message, on its worker: while the server says
// the session keeps a stand-in name (`OwnAgent.naming`), the worker finds its
// main conversation's first input (restarting from the start if settings move
// `main`), oldest first, each entry read once, and sends `NameFrom(said)` to
// `OwnAgent.name`.
// Upstream: apps/p4/plugins/sessions/naming.ts.

// FirstMessageNameMax is the maximum length (in UTF-16 code units) of a name
// derived from a session's first message (upstream FIRST_MESSAGE_NAME_MAX = 100).
const FirstMessageNameMax = 100

// NamingPageSize is how many entries FirstInput scans per page (upstream PAGE = 20).
const NamingPageSize = 20

// InputEntryKind is upstream's harness input entry kind (`pi.harness.input`).
// FirstInput recognizes both InputEntryKind and harness.INPUT_ENTRY (`p4.harness.input`).
const InputEntryKind = "pi.harness.input"

var (
	errMainMoved = errors.New("sessions: the main conversation moved")
)

// NameFrom turns an input entry's said text into a session name: every run of
// Unicode whitespace and control characters becomes one ASCII space, trimmed,
// truncated to at most FirstMessageNameMax UTF-16 code units without splitting
// a surrogate pair, and trailing whitespace trimmed after the cut. Returns ""
// when nothing printable was said.
// Upstream: apps/p4/plugins/sessions/naming.ts (`nameFrom`).
func NameFrom(said string) string {
	var collapsed strings.Builder
	collapsed.Grow(len(said))
	inSpace := true // skips leading whitespace/control
	for _, r := range said {
		if isNamingSpaceOrControl(r) {
			if !inSpace {
				collapsed.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		collapsed.WriteRune(r)
		inSpace = false
	}
	words := strings.TrimRight(collapsed.String(), " ")
	if words == "" {
		return ""
	}
	// Count UTF-16 code units to match JS string.length and surrogate-pair cut rules.
	units := 0
	cutByte := len(words)
	exceeded := false
	for i, r := range words {
		runeUnits := 1
		if r > 0xFFFF {
			runeUnits = 2
		}
		if units+runeUnits > FirstMessageNameMax {
			cutByte = i
			exceeded = true
			break
		}
		units += runeUnits
	}
	if !exceeded {
		return words
	}
	return strings.TrimRightFunc(words[:cutByte], unicode.IsSpace)
}

func isNamingSpaceOrControl(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF'
}

// IsInputEntryKind reports whether kind is a harness input entry kind.
func IsInputEntryKind(kind string) bool {
	return kind == InputEntryKind || kind == harness.INPUT_ENTRY
}

// SaidOf extracts the said text from an input entry's first model message:
// its user message's first part after the leading sender block (`saidParts`).
// Upstream: apps/p4/plugins/sessions/naming.ts (`saidOf`).
func SaidOf(entry durable.EntryRecord) string {
	if len(entry.Model) == 0 {
		return ""
	}
	var content ai.UserContent
	switch m := entry.Model[0].(type) {
	case ai.UserMessage:
		content = m.Content
	case *ai.UserMessage:
		if m != nil {
			content = m.Content
		}
	default:
		return ""
	}
	blocks, ok := content.(ai.UserContentBlocks)
	if !ok {
		// String content (or nil) yields "" just like upstream `typeof content === "string"`.
		return ""
	}
	said := harness.SaidParts(blocks)
	if len(said) == 0 {
		return ""
	}
	switch first := said[0].(type) {
	case ai.TextContent:
		return first.Text
	case *ai.TextContent:
		if first != nil {
			return first.Text
		}
	}
	return ""
}

// FirstInputResult is the result of scanning a conversation for its first input.
type FirstInputResult struct {
	Found bool
	Said  string
	Read  *durable.EntryId
}

// EntryReader reads pages of Durable entries for a conversation.
type EntryReader interface {
	Entries(ctx context.Context, query durable.EntryQuery, limit int, cursor durable.Cursor) (durable.Page[durable.EntryRecord, durable.Cursor], error)
}

// FirstInput scans conv ascending (oldest first) starting after `read` (or
// from the beginning when `read == nil`) in pages of NamingPageSize until it
// finds the first input entry or reaches the end.
// Upstream: apps/p4/plugins/sessions/naming.ts (`firstInput`).
func FirstInput(ctx context.Context, conv EntryReader, read *durable.EntryId) (FirstInputResult, error) {
	if conv == nil {
		return FirstInputResult{}, invalidArgs("sessions: nil conversation reader")
	}
	last := read
	order := durable.ScanAscending
	query := durable.EntryQuery{Order: &order}
	if read != nil {
		nextID := *read + 1
		query.MinEntryId = &nextID
	}
	var cursor durable.Cursor
	for {
		page, err := conv.Entries(ctx, query, NamingPageSize, cursor)
		if err != nil {
			return FirstInputResult{}, err
		}
		for _, entry := range page.Items {
			if IsInputEntryKind(entry.Kind) {
				return FirstInputResult{Found: true, Said: SaidOf(entry)}, nil
			}
			id := entry.Id
			last = &id
		}
		if page.Next == nil {
			return FirstInputResult{Found: false, Read: last}, nil
		}
		cursor = *page.Next
	}
}

// NamingSettings is the subset of worker SessionSettings needed by NamingRunner.
type NamingSettings struct {
	Known bool
	Main  ConversationKey
}

// NamingHarnessSource provides the active open Durable harness when available
// and not closing.
type NamingHarnessSource interface {
	WaitOpen(ctx context.Context) (durableharness.Harness, error)
}

// NamingSettingsSource provides live updates of the worker's NamingSettings.
type NamingSettingsSource interface {
	WaitKnown(ctx context.Context) (NamingSettings, error)
	WaitChanged(ctx context.Context, main ConversationKey) error
}

// NamingViewFollower waits until conversation's view has an entry with id > after.
type NamingViewFollower interface {
	WaitEntryAfter(ctx context.Context, conversation ConversationKey, after durable.EntryId) error
}

// NamingSink delivers the derived name to the server (`OwnAgent.name`).
type NamingSink interface {
	Name(ctx context.Context, name string) error
}

// NamingRunner coordinates first-message session naming on the worker.
// Upstream: apps/p4/plugins/sessions/naming.ts (`serveNaming`, `firstSaid`).
type NamingRunner struct {
	Settings NamingSettingsSource
	Harness  NamingHarnessSource
	Views    NamingViewFollower
	Own      NamingSink
}

// Run executes the naming flow when naming is true: follows the current main
// conversation (restarting from entry 0 whenever settings move `main`), finds
// its first input oldest-first, sends `NameFrom(said)` to Own.Name, and returns.
// When naming is false, Run returns nil immediately without doing work.
func (r *NamingRunner) Run(ctx context.Context, naming bool) error {
	if !naming {
		return nil
	}
	if r.Settings == nil || r.Harness == nil || r.Views == nil || r.Own == nil {
		return invalidArgs("sessions: incomplete naming runner dependencies")
	}
	for {
		known, err := r.Settings.WaitKnown(ctx)
		if err != nil {
			return err
		}
		main := known.Main

		turnCtx, cancelTurn := context.WithCancelCause(ctx)
		watchDone := make(chan struct{})
		go func() {
			defer close(watchDone)
			if err := r.Settings.WaitChanged(turnCtx, main); err == nil {
				cancelTurn(errMainMoved)
			}
		}()

		said, err := r.firstSaid(turnCtx, main)
		cancelTurn(nil)
		<-watchDone

		if err != nil {
			if errors.Is(context.Cause(turnCtx), errMainMoved) && ctx.Err() == nil {
				continue
			}
			return err
		}
		return r.Own.Name(ctx, NameFrom(said))
	}
}

func (r *NamingRunner) firstSaid(ctx context.Context, main ConversationKey) (string, error) {
	id, err := ConversationIDOf(main)
	if err != nil {
		return "", err
	}
	var read *durable.EntryId
	for {
		var after durable.EntryId
		if read != nil {
			after = *read
		}
		if err := r.Views.WaitEntryAfter(ctx, main, after); err != nil {
			return "", err
		}
		d, err := r.Harness.WaitOpen(ctx)
		if err != nil {
			return "", err
		}
		conv, err := d.Conversation(ctx, id)
		if err != nil {
			return "", err
		}
		if conv == nil {
			return "", invalidArgs("sessions: main conversation absent", Message("noConversation"))
		}
		first, err := FirstInput(ctx, conv, read)
		if err != nil {
			return "", err
		}
		if first.Found {
			return first.Said, nil
		}
		read = first.Read
	}
}
