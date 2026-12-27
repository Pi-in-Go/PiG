package session_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/session"
	"github.com/Pi-in-Go/PiG/durable/storage"
)

func TestTransactionTailAndFollowNotes(t *testing.T) {
	ctx := context.Background()
	store := storage.NewMemoryStorage()
	sess := session.CreateSession(store, session.CreateSessionOptions{})
	defer func() { _ = sess.Close(ctx) }()

	var received [][]any
	unsub := sess.FollowNotes(func(_ context.Context, notes []any) {
		copied := append([]any(nil), notes...)
		received = append(received, copied)
	})
	defer unsub()

	var convId durable.ConversationId
	if _, err := sess.CommitWith(ctx, func(tx *session.Transaction) (any, error) {
		conv, err := tx.CreateConversation(durable.CreateConversationOptions{
			Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
		})
		if err != nil {
			return nil, err
		}
		convId = conv.Id
		return nil, nil
	}, session.TransactionScope{}); err != nil {
		t.Fatal(err)
	}

	// Append entries, read Tail after table writes, and stage two notes.
	var firstEntry, secondEntry durable.EntryId
	var tail0, tail1, tail2 *durable.EntryId
	_, err := sess.CommitWith(ctx, func(tx *session.Transaction) (any, error) {
		var err error
		if tail0, err = tx.Tail(convId); err != nil {
			return nil, err
		}
		e1, err := tx.AppendEntry(convId, durable.EntryDraft{Kind: "note", Data: "one"})
		if err != nil {
			return nil, err
		}
		firstEntry = e1.Id
		if tail1, err = tx.Tail(convId); err != nil {
			return nil, err
		}
		e2, err := tx.AppendEntry(convId, durable.EntryDraft{Kind: "note", Data: "two"})
		if err != nil {
			return nil, err
		}
		secondEntry = e2.Id
		if tail2, err = tx.Tail(convId); err != nil {
			return nil, err
		}
		if err := tx.Note("first"); err != nil {
			return nil, err
		}
		if err := tx.Note("second"); err != nil {
			return nil, err
		}
		return nil, nil
	}, session.TransactionScope{})
	if err != nil {
		t.Fatal(err)
	}
	if tail0 != nil {
		t.Fatalf("empty tail = %v, want nil", *tail0)
	}
	if tail1 == nil || *tail1 != firstEntry {
		t.Fatalf("tail after first append = %v, want %d", tail1, firstEntry)
	}
	if tail2 == nil || *tail2 != secondEntry {
		t.Fatalf("tail after second append = %v, want %d", tail2, secondEntry)
	}
	if err != nil {
		t.Fatal(err)
	}

	// A commit that fails must not deliver its notes.
	boom := errors.New("abort commit")
	_, err = sess.CommitWith(ctx, func(tx *session.Transaction) (any, error) {
		if err := tx.Note("never"); err != nil {
			return nil, err
		}
		return nil, boom
	}, session.TransactionScope{})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}

	// A subsequent stored commit sees the committed tail even after a table write.
	_, err = sess.CommitWith(ctx, func(tx *session.Transaction) (any, error) {
		tail, err := tx.Tail(convId)
		if err != nil || tail == nil || *tail != secondEntry {
			return nil, errors.New("unexpected committed tail")
		}
		if _, err := tx.AppendEntry(convId, durable.EntryDraft{Kind: "note", Data: "three"}); err != nil {
			return nil, err
		}
		return nil, tx.Note("third")
	}, session.TransactionScope{})
	if err != nil {
		t.Fatal(err)
	}

	want := [][]any{{"first", "second"}, {"third"}}
	if !reflect.DeepEqual(received, want) {
		t.Fatalf("notes = %#v, want %#v", received, want)
	}

	unsub()
	_, err = sess.CommitWith(ctx, func(tx *session.Transaction) (any, error) {
		return nil, tx.Note("after-unsub")
	}, session.TransactionScope{})
	if err != nil {
		t.Fatal(err)
	}
	if len(received) != 2 {
		t.Fatalf("received note after unsubscribe: %#v", received)
	}
}
