package roamsessions

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type recordedMove struct {
	Conversation *ConversationKey
	Location     *Location
}

type stubConfigureMover struct {
	main    *ConversationKey
	moves   []recordedMove
	failAt  int // 1-based call index to fail
	failErr error
}

func (s *stubConfigureMover) Main() (ConversationKey, bool) {
	if s.main == nil {
		return "", false
	}
	return *s.main, true
}

func (s *stubConfigureMover) MoveLocation(_ context.Context, conversation *ConversationKey, location *Location) error {
	var convCopy *ConversationKey
	if conversation != nil {
		c := *conversation
		convCopy = &c
	}
	var locCopy *Location
	if location != nil {
		l := *location
		locCopy = &l
	}
	s.moves = append(s.moves, recordedMove{Conversation: convCopy, Location: locCopy})
	if s.failAt > 0 && len(s.moves) == s.failAt {
		return s.failErr
	}
	return nil
}

// Ports apps/p4/plugins/sessions/test/move-work.test.ts.
func TestMoveWork(t *testing.T) {
	ctx := context.Background()
	at := &Location{Machine: "m1", Folder: "/w"}

	t.Run("moves the session's default with the main conversation the agent thing names, a moved one too", func(t *testing.T) {
		moved := ConversationKey("7")
		mover := &stubConfigureMover{main: &moved}
		if err := MoveWork(ctx, mover, moved, at); err != nil {
			t.Fatalf("MoveWork: %v", err)
		}
		want := []recordedMove{
			{Conversation: nil, Location: at},
			{Conversation: &moved, Location: at},
		}
		if !reflect.DeepEqual(mover.moves, want) {
			t.Fatalf("moves = %+v, want %+v", mover.moves, want)
		}
	})

	t.Run("moves any other conversation alone: the root once main moved off it", func(t *testing.T) {
		moved := ConversationKey("7")
		root := MainConversation
		mover := &stubConfigureMover{main: &moved}
		if err := MoveWork(ctx, mover, root, at); err != nil {
			t.Fatalf("MoveWork: %v", err)
		}
		want := []recordedMove{
			{Conversation: &root, Location: at},
		}
		if !reflect.DeepEqual(mover.moves, want) {
			t.Fatalf("moves = %+v, want %+v", mover.moves, want)
		}
	})

	t.Run("propagates error on session default write before writing conversation", func(t *testing.T) {
		main := MainConversation
		sentinel := errors.New("server refused")
		mover := &stubConfigureMover{main: &main, failAt: 1, failErr: sentinel}
		err := MoveWork(ctx, mover, main, nil)
		if !errors.Is(err, sentinel) {
			t.Fatalf("err = %v, want %v", err, sentinel)
		}
		if len(mover.moves) != 1 {
			t.Fatalf("expected 1 move attempt, got %d", len(mover.moves))
		}
	})
}
