package transcript

import (
	"reflect"
	"testing"
)

func TestReveals(t *testing.T) {
	entry := func(ts float64) *EntryRecord {
		return &EntryRecord{Model: []JSONObject{{"role": "assistant", "content": []any{}, "timestamp": ts}}}
	}
	user := func(key string) *Row { return &Row{Kind: RowUser, Key: key, Entry: entry(0)} }
	answer := func(at float64) *Row {
		return &Row{Kind: RowAnswer, Key: AnswerKey(at), Entry: entry(at), Final: true}
	}
	edge := &Row{Kind: RowEdge, Key: "edge", More: false}

	t.Run("starts from now for opened keys else start; one handle per text", func(t *testing.T) {
		reveals := NewReveals(map[string]bool{"a:1": true})
		if reveals.Of("a:1").From != RevealFromNow {
			t.Fatalf("a:1 from = %q", reveals.Of("a:1").From)
		}
		if reveals.Of("a:2").From != RevealFromStart {
			t.Fatalf("a:2 from = %q", reveals.Of("a:2").From)
		}
		if reveals.Of("a:2") != reveals.Of("a:2") {
			t.Fatalf("expected same reveal pointer")
		}
		if reveals.Kept("a:3") != nil {
			t.Fatalf("expected nil for unasked key")
		}
		if reveals.Whole.Revealing {
			t.Fatalf("expected Whole.Revealing == false")
		}
	})

	t.Run("openedTexts captures streaming answer and last run thoughts", func(t *testing.T) {
		thought := Step{Kind: StepThought, Entry: entry(7)}
		run := &Row{Kind: RowActivity, Key: "act:e:1", Steps: []Step{thought}, State: RunSettled}
		there := OpenedTexts([]*Row{edge, user("e:1"), run}, &AssistantMessage{Timestamp: 9})
		want := map[string]bool{AnswerKey(9): true, ThoughtID(7): true, ThoughtID(9): true}
		if !reflect.DeepEqual(there, want) {
			t.Fatalf("got %v, want %v", there, want)
		}
		if got := OpenedTexts([]*Row{edge, answer(3)}, nil); len(got) != 0 {
			t.Fatalf("expected empty history openedTexts, got %v", got)
		}
	})

	t.Run("arrived writes in answers added at end", func(t *testing.T) {
		reveals := NewReveals(nil)
		reveals.Arrived([]*Row{edge, user("e:1"), answer(2)})
		if reveals.Kept(AnswerKey(2)) != nil {
			t.Fatalf("opening rows should show as they are")
		}
		reveals.Arrived([]*Row{edge, user("e:1"), answer(2), user("e:3"), answer(4)})
		if rev := reveals.Kept(AnswerKey(4)); rev == nil || rev.From != RevealFromStart {
			t.Fatalf("expected AnswerKey(4) reveal from start, got %+v", rev)
		}
		if reveals.Kept(AnswerKey(2)) != nil {
			t.Fatalf("expected AnswerKey(2) nil")
		}
	})

	t.Run("arrived takes nothing new from rows loaded above or when last row gone", func(t *testing.T) {
		reveals := NewReveals(nil)
		reveals.Arrived([]*Row{edge, answer(5)})
		reveals.Arrived([]*Row{edge, user("e:1"), answer(2), answer(5)})
		if reveals.Kept(AnswerKey(2)) != nil {
			t.Fatalf("loaded above should add no reveal")
		}
		reveals.Arrived([]*Row{edge, answer(6), answer(7)})
		if reveals.Kept(AnswerKey(7)) != nil {
			t.Fatalf("last row gone should add no reveal")
		}
	})

	t.Run("keeps reveal of answer streamed before committed", func(t *testing.T) {
		reveals := NewReveals(map[string]bool{AnswerKey(3): true})
		reveals.Arrived([]*Row{edge, user("e:1")})
		streamed := reveals.Of(AnswerKey(3))
		reveals.Arrived([]*Row{edge, user("e:1"), answer(3)})
		if reveals.Kept(AnswerKey(3)) != streamed || streamed.From != RevealFromNow {
			t.Fatalf("expected preserved streamed reveal")
		}
	})

	t.Run("writing notifies followers on changes", func(t *testing.T) {
		reveals := NewReveals(nil)
		told := 0
		stop := reveals.Subscribe(func() { told++ })
		reveals.Writing("a:1", true)
		reveals.Writing("a:1", true)
		reveals.Writing("t:2", true)
		if !reveals.AnyWriting() {
			t.Fatalf("expected AnyWriting true")
		}
		reveals.Writing("a:1", false)
		if !reveals.AnyWriting() {
			t.Fatalf("expected AnyWriting true while t:2 writing")
		}
		reveals.Writing("t:2", false)
		if reveals.AnyWriting() {
			t.Fatalf("expected AnyWriting false")
		}
		if told != 4 {
			t.Fatalf("told = %d, want 4", told)
		}
		stop()
		reveals.Writing("a:1", true)
		if told != 4 {
			t.Fatalf("told = %d after unsubscribe, want 4", told)
		}
	})
}
