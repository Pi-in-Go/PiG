package transcript

import (
	"reflect"
	"testing"
)

type rowsFixture struct {
	id int64
}

func (f *rowsFixture) entry(kind string, model JSONObject, data any) TranscriptItem {
	f.id++
	var ms []JSONObject
	if model != nil {
		ms = []JSONObject{model}
	}
	return TranscriptItem{
		Kind: ItemEntry,
		Entry: &EntryRecord{
			ID:    f.id,
			Kind:  kind,
			Data:  data,
			Model: ms,
		},
	}
}

func (f *rowsFixture) user(text string) TranscriptItem {
	return f.entry(KindUser, JSONObject{"role": "user", "content": text, "timestamp": float64(f.id + 1)}, nil)
}

func (f *rowsFixture) assistant(content []any, stopReason ...string) TranscriptItem {
	sr := "stop"
	if len(stopReason) > 0 {
		sr = stopReason[0]
	}
	return f.entry(KindAssistant, JSONObject{
		"role":       "assistant",
		"content":    content,
		"stopReason": sr,
		"timestamp":  float64(1000 + f.id + 1),
	}, nil)
}

func rowCall(callID string, name ...string) JSONObject {
	n := "bash"
	if len(name) > 0 {
		n = name[0]
	}
	return JSONObject{"type": "toolCall", "id": callID, "name": n, "arguments": JSONObject{"command": "ls"}}
}

func (f *rowsFixture) result(callID string) TranscriptItem {
	return f.entry(KindToolResult, JSONObject{
		"role":       "toolResult",
		"toolCallId": callID,
		"toolName":   "bash",
		"content":    []any{JSONObject{"type": "text", "text": "ok"}},
		"isError":    false,
	}, nil)
}

func (f *rowsFixture) items() []TranscriptItem {
	f.id = 0
	return []TranscriptItem{
		{Kind: ItemEarlier},
		f.user("fix the build"),
		f.assistant([]any{JSONObject{"type": "text", "text": "Looking."}, rowCall("c1"), rowCall("c2", "read")}, "toolUse"),
		f.result("c1"),
		f.result("c2"),
		f.assistant([]any{JSONObject{"type": "thinking", "thinking": "hmm"}, rowCall("c3")}, "toolUse"),
		f.result("c3"),
		f.assistant([]any{JSONObject{"type": "text", "text": "Fixed."}}),
		f.entry(KindSystem, JSONObject{"role": "system", "content": ""}, nil),
		f.entry(KindCompaction, nil, JSONObject{"reason": "threshold"}),
		f.entry(KindReset, nil, nil),
		f.entry("chat.peer-message", nil, JSONObject{"from": "Leo"}),
		f.assistant([]any{JSONObject{"type": "text", "text": "partial"}}, "aborted"),
	}
}

func rowKinds(rows []*Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Kind
	}
	return out
}

func rowKeys(rows []*Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Key
	}
	return out
}

func tailKeys(rows []TailRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Key
	}
	return out
}

var noResults ResultPlacement = func(*CallRef) string { return "" }

func TestCommittedRows(t *testing.T) {
	t.Run("draws an input entry as a user row, as Durable's own pi.user", func(t *testing.T) {
		f := &rowsFixture{}
		author := JSONObject{"kind": "person", "person": "p1", "name": "Ann"}
		input := f.entry(InputEntryKind, JSONObject{"role": "user", "content": []any{JSONObject{"type": "text", "text": "hi"}}, "timestamp": 1}, JSONObject{"author": author})
		rows := CommittedRows([]TranscriptItem{input, f.user("continue")}, NewRowCache[*Row](), NewCallCache(), nil, noResults, DetailDefault)
		want := []string{RowEdge, RowUser, RowUser}
		if !reflect.DeepEqual(rowKinds(rows), want) {
			t.Fatalf("got %v, want %v", rowKinds(rows), want)
		}
	})

	t.Run("draws every row kind; a turn's calls are one activity row", func(t *testing.T) {
		f := &rowsFixture{}
		items := f.items()
		rows := CommittedRows(items, NewRowCache[*Row](), NewCallCache(), nil, noResults, DetailDefault)
		want := []string{RowEdge, RowUser, RowAnswer, RowActivity, RowAnswer, RowMarker, RowMarker, RowEntry, RowAnswer, RowMarker}
		if !reflect.DeepEqual(rowKinds(rows), want) {
			t.Fatalf("got %v, want %v", rowKinds(rows), want)
		}
		act := rows[3]
		if len(act.Steps) != 4 || act.Key != "act:"+rows[2].Key {
			t.Fatalf("activity = %+v", act)
		}
		if rows[2].Final || !rows[4].Final {
			t.Fatalf("final flags wrong: %v, %v", rows[2].Final, rows[4].Final)
		}
		var marks []MarkerKind
		for _, r := range rows {
			if r.Kind == RowMarker {
				marks = append(marks, r.Marks)
			}
		}
		if !reflect.DeepEqual(marks, []MarkerKind{MarkerCompacted, MarkerReset, MarkerStopped}) {
			t.Fatalf("marks = %v", marks)
		}
		if !rows[0].More {
			t.Fatalf("expected edge.More == true")
		}
	})

	t.Run("append keeps earlier rows; paging before keeps later rows", func(t *testing.T) {
		f := &rowsFixture{}
		items := f.items()
		cache := NewRowCache[*Row]()
		calls := NewCallCache()
		before := CommittedRows(items, cache, calls, nil, noResults, DetailDefault)
		after := CommittedRows(append(append([]TranscriptItem{}, items...), f.user("thanks")), cache, calls, nil, noResults, DetailDefault)
		if len(after) != len(before)+1 {
			t.Fatalf("len = %d, want %d", len(after), len(before)+1)
		}
		for i, row := range before {
			if after[i] != row {
				t.Fatalf("row %d (%s) not preserved", i, row.Key)
			}
		}
		earlier := append([]TranscriptItem{{Kind: ItemEarlier}, f.user("an older one")}, items[1:]...)
		paged := CommittedRows(earlier, cache, calls, nil, noResults, DetailDefault)
		kept := map[*Row]bool{}
		for _, r := range paged {
			kept[r] = true
		}
		for _, r := range before[1:] {
			if !kept[r] {
				t.Fatalf("row %s not kept after page", r.Key)
			}
		}
	})

	t.Run("run row changes when a result arrives, other calls keep identity", func(t *testing.T) {
		f := &rowsFixture{}
		start := []TranscriptItem{f.user("go"), f.assistant([]any{rowCall("x1"), rowCall("x2")}, "toolUse"), f.result("x1")}
		cache := NewRowCache[*Row]()
		calls := NewCallCache()
		first := CommittedRows(start, cache, calls, nil, noResults, DetailDefault)
		next := CommittedRows(append(append([]TranscriptItem{}, start...), f.result("x2")), cache, calls, nil, noResults, DetailDefault)
		if next[1] != first[1] {
			t.Fatalf("user row changed")
		}
		if next[2] == first[2] {
			t.Fatalf("activity row should change when result arrives")
		}
		if next[2].Steps[0].Call != first[2].Steps[0].Call {
			t.Fatalf("x1 call changed")
		}
		if next[2].Steps[1].Call == first[2].Steps[1].Call {
			t.Fatalf("x2 call should change")
		}
	})
}

func TestOrphanResult(t *testing.T) {
	f := &rowsFixture{}
	earlier := f.assistant([]any{rowCall("o1")}, "toolUse")
	items := []TranscriptItem{{Kind: ItemEarlier}, f.result("o1"), f.user("thanks")}
	cache := NewRowCache[*Row]()
	calls := NewCallCache()
	rows := CommittedRows(items, cache, calls, nil, noResults, DetailDefault)
	if !reflect.DeepEqual(rowKinds(rows), []string{RowEdge, RowActivity, RowUser}) {
		t.Fatalf("kinds = %v", rowKinds(rows))
	}
	orphan := rows[1].Steps[0].Call
	if orphan.ToolCall != "o1" || orphan.Name != "bash" || orphan.Result == nil {
		t.Fatalf("orphan = %+v", orphan)
	}
	paged := CommittedRows(append([]TranscriptItem{earlier}, items[1:]...), cache, calls, nil, noResults, DetailDefault)
	if !reflect.DeepEqual(rowKinds(paged), []string{RowEdge, RowActivity, RowUser}) {
		t.Fatalf("paged kinds = %v", rowKinds(paged))
	}
	if paged[1].Steps[0].Call.Args["command"] != "ls" {
		t.Fatalf("expected args after paging: %+v", paged[1].Steps[0].Call.Args)
	}
}

func TestStandaloneAndTurns(t *testing.T) {
	const openTool = "pi__things__workspace__open"
	shown := map[string]bool{openTool: true}
	anna := JSONObject{"kind": "person", "person": "p1", "name": "Anna"}
	bob := JSONObject{"kind": "person", "person": "p2", "name": "Bob"}
	input := func(f *rowsFixture, author JSONObject) TranscriptItem {
		return f.entry(InputEntryKind, JSONObject{"role": "user", "content": []any{JSONObject{"type": "text", "text": "go"}}, "timestamp": float64(f.id + 1)}, JSONObject{"author": author})
	}
	script := func(f *rowsFixture, callID string, calls []any) TranscriptItem {
		return f.entry(KindToolResult, JSONObject{
			"role":       "toolResult",
			"toolCallId": callID,
			"toolName":   "codemode",
			"content":    []any{JSONObject{"type": "text", "text": "ok"}},
			"details":    JSONObject{"calls": calls},
			"isError":    false,
		}, nil)
	}
	listed := func(n int, name string) JSONObject {
		return JSONObject{"id": n, "name": name, "args": "{}", "status": "ok"}
	}

	t.Run("settled script's standalone calls become nested rows with turn author", func(t *testing.T) {
		f := &rowsFixture{}
		items := []TranscriptItem{
			input(f, anna),
			f.assistant([]any{rowCall("s1", "codemode"), rowCall("c2")}, "toolUse"),
			script(f, "s1", []any{listed(1, "bash"), listed(2, openTool)}),
			f.result("c2"),
			f.assistant([]any{rowCall("c3")}, "toolUse"),
			f.result("c3"),
		}
		rows := CommittedRows(items, NewRowCache[*Row](), NewCallCache(), shown, noResults, DetailDefault)
		want := []string{"edge", "e:1", "act:e:1", "n:s1/c2", "act:n:s1/c2"}
		if !reflect.DeepEqual(rowKeys(rows), want) {
			t.Fatalf("keys = %v, want %v", rowKeys(rows), want)
		}
		nested := rows[3]
		if nested.Call.ToolCall != "s1" || nested.ToolCall != "s1/c2" || nested.Call.Turn == nil || nested.Call.Turn.Name != "Anna" {
			t.Fatalf("nested = %+v", nested)
		}
		plain := CommittedRows(items, NewRowCache[*Row](), NewCallCache(), nil, noResults, DetailDefault)
		if !reflect.DeepEqual(rowKinds(plain), []string{RowEdge, RowUser, RowActivity}) {
			t.Fatalf("plain kinds = %v", rowKinds(plain))
		}
	})

	t.Run("top-level standalone call gets its own call row", func(t *testing.T) {
		f := &rowsFixture{}
		items := []TranscriptItem{
			input(f, anna),
			f.assistant([]any{rowCall("c1"), rowCall("o1", openTool), rowCall("c2")}, "toolUse"),
			f.result("c1"),
			f.result("o1"),
			f.result("c2"),
		}
		rows := CommittedRows(items, NewRowCache[*Row](), NewCallCache(), shown, noResults, DetailDefault)
		want := []string{"edge", "e:1", "act:e:1", "c:o1", "act:c:o1"}
		if !reflect.DeepEqual(rowKeys(rows), want) {
			t.Fatalf("keys = %v, want %v", rowKeys(rows), want)
		}
	})

	t.Run("turn author only from input after turn end, never above loaded entries", func(t *testing.T) {
		turnOf := func(items []TranscriptItem) []string {
			var out []string
			for _, r := range CommittedRows(items, NewRowCache[*Row](), NewCallCache(), nil, noResults, DetailDefault) {
				if r.Kind == RowActivity {
					for _, s := range r.Steps {
						if s.Kind == StepCall {
							if s.Call.Turn == nil {
								out = append(out, "")
							} else {
								out = append(out, s.Call.Turn.Name)
							}
						}
					}
				}
			}
			return out
		}
		f := &rowsFixture{}
		got := turnOf([]TranscriptItem{
			input(f, anna),
			f.assistant([]any{rowCall("c1")}, "toolUse"),
			f.result("c1"),
			input(f, bob),
			f.assistant([]any{rowCall("c2")}, "toolUse"),
			f.result("c2"),
			f.assistant([]any{JSONObject{"type": "text", "text": "done"}}),
			input(f, bob),
			f.assistant([]any{rowCall("c3")}, "toolUse"),
			f.result("c3"),
		})
		if !reflect.DeepEqual(got, []string{"Anna", "Anna", "Bob"}) {
			t.Fatalf("turns = %v", got)
		}
		f2 := &rowsFixture{}
		got2 := turnOf([]TranscriptItem{{Kind: ItemEarlier}, input(f2, bob), f2.assistant([]any{rowCall("c4")}, "toolUse"), f2.result("c4")})
		if !reflect.DeepEqual(got2, []string{""}) {
			t.Fatalf("above edge turns = %v", got2)
		}
	})

	t.Run("running script's standalone calls show in live tail", func(t *testing.T) {
		ran := &Row{Kind: RowActivity, Key: "act:e:1", State: RunSettled}
		slices := LiveSlices{
			Busy: true,
			Nested: map[string][]LiveNestedSlot{
				"s1": {
					{CallID: "s1/c1", Name: "bash", ParentCallID: "s1"},
					{CallID: "s1/c2", Name: openTool, ParentCallID: "s1"},
				},
			},
		}
		if got := tailKeys(TailRows(slices, nil, ran, shown, DetailDefault, nil)); !reflect.DeepEqual(got, []string{"n:s1/c2"}) {
			t.Fatalf("tail keys = %v", got)
		}
		if got := TailRows(slices, map[string]bool{"n:s1/c2": true}, ran, shown, DetailDefault, nil); len(got) != 0 {
			t.Fatalf("expected empty when committed, got %+v", got)
		}
		if got := TailRows(slices, nil, ran, nil, DetailDefault, nil); len(got) != 0 {
			t.Fatalf("expected empty without standalone, got %+v", got)
		}
	})
}

func TestLiveTailAndDetailLevels(t *testing.T) {
	asked := &Row{Kind: RowUser, Key: "e:1", Entry: &EntryRecord{}}
	ran := &Row{Kind: RowActivity, Key: "act:e:1", State: RunSettled}
	final := &Row{Kind: RowAnswer, Key: "a:3", Entry: &EntryRecord{Model: []JSONObject{{"timestamp": 3}}}, Final: true}
	stopped := &Row{Kind: RowMarker, Key: "stop:4", Entry: &EntryRecord{Model: []JSONObject{{"timestamp": 4}}}, Marks: MarkerStopped}

	streaming := func(content []Part, ts ...float64) *AssistantMessage {
		t := 5.0
		if len(ts) > 0 {
			t = ts[0]
		}
		return &AssistantMessage{Timestamp: t, Content: content}
	}

	t.Run("keys streaming answer and keeps identical slice", func(t *testing.T) {
		ans := streaming([]Part{{Type: "text", Text: "Hi"}})
		slices := LiveSlices{
			Answer: ans,
			Busy:   true,
			Queued: []QueuedInput{{ID: 3, Mode: "followUp"}},
		}
		first := TailRows(slices, nil, asked, nil, DetailDefault, nil)
		if !reflect.DeepEqual(tailKeys(first), []string{"a:5", "q:3"}) {
			t.Fatalf("keys = %v", tailKeys(first))
		}
		second := TailRows(slices, nil, asked, nil, DetailDefault, first)
		if &second[0] != &first[0] {
			t.Fatalf("expected same backing slice when unchanged")
		}
		afterCommit := TailRows(slices, map[string]bool{"a:5": true}, asked, nil, DetailDefault, first)
		if !reflect.DeepEqual(tailKeys(afterCommit), []string{"q:3"}) {
			t.Fatalf("afterCommit = %v", tailKeys(afterCommit))
		}
		failed := TailRows(LiveSlices{Failure: &RunFailure{TaskID: 9, Reason: "model_error"}}, nil, asked, nil, DetailDefault, nil)
		if len(failed) != 1 || failed[0].Kind != TailRunFailed {
			t.Fatalf("failed = %+v", failed)
		}
	})

	t.Run("stands for run with working line until words show", func(t *testing.T) {
		line := AfterKey("act", asked.Key)
		if got := tailKeys(TailRows(LiveSlices{Busy: true}, nil, asked, nil, DetailDefault, nil)); !reflect.DeepEqual(got, []string{line}) {
			t.Fatalf("before first token = %v", got)
		}
		thinking := streaming([]Part{{Type: "thinking", Thinking: "hmm"}})
		if got := tailKeys(TailRows(LiveSlices{Answer: thinking, Busy: true}, nil, asked, nil, DetailDefault, nil)); !reflect.DeepEqual(got, []string{line}) {
			t.Fatalf("thinking = %v", got)
		}
		if got := TailRows(LiveSlices{Answer: thinking, Busy: true}, nil, ran, nil, DetailDefault, nil); len(got) != 0 {
			t.Fatalf("after ran = %+v", got)
		}
		for _, last := range []*Row{final, stopped} {
			if got := TailRows(LiveSlices{Busy: true}, nil, last, nil, DetailDefault, nil); len(got) != 0 {
				t.Fatalf("after %s = %+v", last.Key, got)
			}
		}
	})

	t.Run("holds back opening fence or single-line table header", func(t *testing.T) {
		line := AfterKey("act", asked.Key)
		key := AnswerKey(5)
		tail := func(text string, prev []TailRow) []TailRow {
			return TailRows(LiveSlices{Answer: streaming([]Part{{Type: "text", Text: text}}), Busy: true}, nil, asked, nil, DetailDefault, prev)
		}
		for _, held := range []string{"```", "```ty", "```typescript", "| a | b |"} {
			if got := tailKeys(tail(held, nil)); !reflect.DeepEqual(got, []string{line}) {
				t.Fatalf("held %q -> %v, want [%s]", held, got, line)
			}
		}
		if got := tailKeys(tail("```ts\nconst a = 1;", nil)); !reflect.DeepEqual(got, []string{key}) {
			t.Fatalf("code line -> %v", got)
		}
		drawn := tail("Here", nil)
		if got := tailKeys(drawn); !reflect.DeepEqual(got, []string{key}) {
			t.Fatalf("words -> %v", got)
		}
		if got := tailKeys(tail("```", drawn)); !reflect.DeepEqual(got, []string{key}) {
			t.Fatalf("visible row must stay when later text is fence: %v", got)
		}
	})

	t.Run("puts streaming answer calls after words and compaction marker key", func(t *testing.T) {
		note := streaming([]Part{{Type: "text", Text: "Looking."}, {Type: "toolCall", ID: "c9", Name: "bash"}})
		rows := TailRows(LiveSlices{Answer: note, Busy: true}, nil, asked, nil, DetailDefault, nil)
		if !reflect.DeepEqual(tailKeys(rows), []string{"a:5", "act:a:5"}) || !rows[1].After {
			t.Fatalf("rows = %+v", rows)
		}

		compRows := TailRows(LiveSlices{Compactions: []Compaction{{TaskID: 4}}}, nil, final, nil, DetailDefault, nil)
		if !reflect.DeepEqual(tailKeys(compRows), []string{"cmp:" + final.Key}) {
			t.Fatalf("compRows = %+v", compRows)
		}
		f := &rowsFixture{}
		compacted := CommittedRows([]TranscriptItem{f.assistant([]any{JSONObject{"type": "text", "text": "Done."}}), f.entry(KindCompaction, nil, JSONObject{"reason": "threshold"})}, NewRowCache[*Row](), NewCallCache(), nil, noResults, DetailDefault)
		if len(TailRows(LiveSlices{Compactions: []Compaction{{TaskID: 4}}}, nil, compacted[len(compacted)-1], nil, DetailDefault, nil)) != 0 {
			t.Fatalf("expected no compacting tail once marker committed")
		}
	})

	t.Run("detail levels and results placement", func(t *testing.T) {
		placed := func(c *CallRef) string {
			switch c.ToolCall {
			case "c1":
				return "after"
			case "c3":
				return "inline"
			default:
				return ""
			}
		}
		turn := func() []TranscriptItem {
			f := &rowsFixture{}
			return []TranscriptItem{
				f.user("go"),
				f.assistant([]any{JSONObject{"type": "text", "text": "Looking."}, rowCall("c1")}, "toolUse"),
				f.result("c1"),
				f.assistant([]any{JSONObject{"type": "thinking", "thinking": "hmm"}, rowCall("c3")}, "toolUse"),
				f.result("c3"),
				f.assistant([]any{JSONObject{"type": "text", "text": "Done."}}),
			}
		}

		r1 := CommittedRows(turn(), NewRowCache[*Row](), NewCallCache(), nil, placed, DetailSummary)
		if !reflect.DeepEqual(rowKinds(r1), []string{RowEdge, RowUser, RowActivity, RowAnswer, RowResults}) {
			t.Fatalf("d1 kinds = %v", rowKinds(r1))
		}
		if r1[4].Placed != "after" || len(r1[4].Calls) != 2 {
			t.Fatalf("d1 results = %+v", r1[4])
		}

		r2 := CommittedRows(turn(), NewRowCache[*Row](), NewCallCache(), nil, placed, DetailDefault)
		if !reflect.DeepEqual(rowKinds(r2), []string{RowEdge, RowUser, RowAnswer, RowActivity, RowResults, RowAnswer, RowResults}) {
			t.Fatalf("d2 kinds = %v", rowKinds(r2))
		}

		r3 := CommittedRows(turn(), NewRowCache[*Row](), NewCallCache(), nil, placed, DetailThought)
		if !reflect.DeepEqual(rowKinds(r3), []string{RowEdge, RowUser, RowAnswer, RowActivity, RowThought, RowActivity, RowResults, RowAnswer, RowResults}) || r3[4].Open {
			t.Fatalf("d3 kinds = %v", rowKinds(r3))
		}

		r4 := CommittedRows(turn(), NewRowCache[*Row](), NewCallCache(), nil, placed, DetailFull)
		if !reflect.DeepEqual(rowKinds(r4), []string{RowEdge, RowUser, RowAnswer, RowStep, RowThought, RowStep, RowResults, RowAnswer, RowResults}) || !r4[4].Open {
			t.Fatalf("d4 kinds = %v", rowKinds(r4))
		}

		// GoingIndex when inline call running
		f := &rowsFixture{}
		running := CommittedRows([]TranscriptItem{f.user("go"), f.assistant([]any{rowCall("c2"), rowCall("c3")}, "toolUse"), f.result("c2")}, NewRowCache[*Row](), NewCallCache(), nil, placed, DetailDefault)
		if GoingIndex(running) != 2 {
			t.Fatalf("GoingIndex = %d, want 2", GoingIndex(running))
		}
		if g := GoingRow(running[2], true, false); g.State != RunGoing {
			t.Fatalf("GoingRow state = %q", g.State)
		}
		if g := GoingRow(running[2], true, true); g.State != RunAnswered {
			t.Fatalf("GoingRow answered state = %q", g.State)
		}
	})

	t.Run("answer in place committed and streaming", func(t *testing.T) {
		line := AfterKey("act", asked.Key)
		alone := TailRows(LiveSlices{Answer: streaming([]Part{{Type: "text", Text: "Hi"}}), Busy: true}, nil, asked, nil, DetailDefault, nil)
		if len(alone) != 1 || alone[0].Kind != TailStreaming || alone[0].Alone != line {
			t.Fatalf("alone = %+v", alone)
		}
		f := &rowsFixture{}
		rows := CommittedRows([]TranscriptItem{
			f.user("plain"),
			f.assistant([]any{JSONObject{"type": "text", "text": "Just this."}}),
			f.user("think first"),
			f.assistant([]any{JSONObject{"type": "thinking", "thinking": "hmm"}, JSONObject{"type": "text", "text": "After a thought."}}),
		}, NewRowCache[*Row](), NewCallCache(), nil, noResults, DetailDefault)
		if rows[2].Alone != AfterKey("act", rows[1].Key) || rows[4].Alone != "" {
			t.Fatalf("committed alone = (%q, %q)", rows[2].Alone, rows[4].Alone)
		}
	})
}
