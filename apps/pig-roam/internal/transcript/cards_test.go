package transcript

import (
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
	"weak"
)

func cardsTestStrPtr(s string) *string { return &s }
func cardsTestFloatPtr(f float64) *float64 {
	return &f
}
func cardsTestIntPtr(n int) *int { return &n }

func cardsTestResult(content []JSONObject, isError bool, diagnostics []JSONObject, details any) *EntryRecord {
	msg := JSONObject{
		"role":       "toolResult",
		"toolCallId": "c1",
		"content":    content,
		"isError":    isError,
	}
	if details != nil {
		msg["details"] = details
	}
	return &EntryRecord{
		ID:    9,
		Kind:  KindToolResult,
		Model: []JSONObject{msg},
		Data:  JSONObject{"diagnostics": diagnostics},
	}
}

func cardsTestCall(settled *EntryRecord, name string) *CallRef {
	if name == "" {
		name = "bash"
	}
	return &CallRef{
		Kind:     "call",
		ToolCall: "c1",
		Name:     name,
		Args:     JSONObject{"command": "ls"},
		Entry:    &EntryRecord{},
		Result:   settled,
		Turn:     nil,
	}
}

func cardsTestChild(n int, status string) *LiveNestedSlot {
	return &LiveNestedSlot{
		CallID:       fmt.Sprintf("c1/c%d", n),
		ParentCallID: "c1",
		Name:         "bash",
		Arguments:    JSONObject{"command": "test"},
		Status:       status,
	}
}

func TestCardsCallStatus(t *testing.T) {
	if got := CallStatusOf(cardsTestCall(cardsTestResult(nil, false, nil, nil), ""), nil, false); got != CallStatusDone {
		t.Fatalf("done result: got %q, want done", got)
	}
	if got := CallStatusOf(cardsTestCall(cardsTestResult(nil, true, nil, nil), ""), nil, false); got != CallStatusError {
		t.Fatalf("error result: got %q, want error", got)
	}
	if got := CallStatusOf(
		cardsTestCall(cardsTestResult(nil, true, []JSONObject{{"severity": "error", "code": "interrupted", "message": ""}}, nil), ""),
		nil,
		false,
	); got != CallStatusInterrupted {
		t.Fatalf("interrupted result: got %q, want interrupted", got)
	}
	if got := CallStatusOf(
		cardsTestCall(cardsTestResult(nil, true, []JSONObject{{"severity": "error", "code": "aborted", "message": ""}}, nil), ""),
		nil,
		false,
	); got != CallStatusCancelled {
		t.Fatalf("aborted result: got %q, want cancelled", got)
	}
	if got := CallStatusOf(
		cardsTestCall(cardsTestResult(nil, true, []JSONObject{{"severity": "error", "code": "abandoned", "message": ""}}, nil), ""),
		nil,
		false,
	); got != CallStatusCancelled {
		t.Fatalf("abandoned result: got %q, want cancelled", got)
	}
	slot := func(status string) *LiveSlot {
		return &LiveSlot{CallID: "c1", Name: "bash", Status: status}
	}
	if got := CallStatusOf(cardsTestCall(nil, ""), slot("running"), true); got != CallStatusRunning {
		t.Fatalf("running slot: got %q, want running", got)
	}
	if got := CallStatusOf(cardsTestCall(nil, ""), slot("waiting"), true); got != CallStatusParked {
		t.Fatalf("waiting slot: got %q, want parked", got)
	}
	if got := CallStatusOf(cardsTestCall(nil, ""), slot("sleeping"), true); got != CallStatusParked {
		t.Fatalf("sleeping slot: got %q, want parked", got)
	}
	if got := CallStatusOf(cardsTestCall(nil, ""), nil, true); got != CallStatusPending {
		t.Fatalf("no slot busy: got %q, want pending", got)
	}
	if got := CallStatusOf(cardsTestCall(nil, ""), nil, false); got != CallStatusInterrupted {
		t.Fatalf("no slot idle: got %q, want interrupted", got)
	}
}

func TestCardsToolCallFields(t *testing.T) {
	t.Run("live from slot then settled from result", func(t *testing.T) {
		slot := &LiveSlot{
			CallID:  "c1",
			Name:    "bash",
			Status:  "sleeping",
			Output:  "so far",
			Details: JSONObject{"n": 1},
		}
		nested := []*LiveNestedSlot{
			{
				CallID:       "c1/c1",
				ParentCallID: "c1",
				Name:         "read",
				Status:       "done",
				Arguments:    JSONObject{"path": "a"},
				Summary:      &NestedToolSummary{IsError: false, DurationMs: cardsTestFloatPtr(5)},
			},
		}
		live := ToolCallOf(cardsTestCall(nil, ""), slot, nested, CallStatusParked, "s1")
		if !live.Parked {
			t.Fatalf("expected live.Parked = true")
		}
		if live.Output != "so far" {
			t.Fatalf("live.Output = %q, want %q", live.Output, "so far")
		}
		if !reflect.DeepEqual(live.Details, JSONObject{"n": 1}) {
			t.Fatalf("live.Details = %#v, want {n: 1}", live.Details)
		}
		if len(live.Calls) != 1 || live.Calls[0].Name != "read" || live.Calls[0].Status != CallStatusDone || live.Calls[0].Depth != 1 {
			t.Fatalf("unexpected live.Calls: %#v", live.Calls)
		}

		image := JSONObject{
			"type":     "image",
			"mimeType": "image/png",
			"ref":      JSONObject{"kind": "entry", "entry": 9, "message": 0, "part": 1},
			"width":    2,
			"height":   3,
		}
		listed := JSONObject{
			"calls": []JSONObject{
				{"id": 1, "name": "read", "args": `{"path":"a"}`, "status": "error", "error": "no"},
				{"id": 2, "name": "write", "args": `{"path":"a","text":"a long te…`, "status": "ok"},
			},
		}
		settled := ToolCallOf(
			cardsTestCall(cardsTestResult([]JSONObject{{"type": "text", "text": "out"}, image}, false, nil, listed), CodemodeTool),
			nil,
			nil,
			CallStatusDone,
			"s1",
		)
		if settled.Output != "out" {
			t.Fatalf("settled.Output = %q, want %q", settled.Output, "out")
		}
		wantImages := []ShownImage{
			{
				Type:     "image",
				MimeType: "image/png",
				Ref:      CardImageRef{Kind: "entry", Entry: 9, Message: 0, Part: 1},
				Width:    cardsTestIntPtr(2),
				Height:   cardsTestIntPtr(3),
			},
		}
		if !reflect.DeepEqual(settled.Images, wantImages) {
			t.Fatalf("settled.Images = %#v, want %#v", settled.Images, wantImages)
		}
		if len(settled.Calls) != 2 {
			t.Fatalf("len(settled.Calls) = %d, want 2", len(settled.Calls))
		}
		if settled.Calls[0].ToolCall != "c1/c1" ||
			settled.Calls[0].Args.Kind != CardArgsObject ||
			!reflect.DeepEqual(settled.Calls[0].Args.Value, JSONObject{"path": "a"}) ||
			settled.Calls[0].Status != CallStatusError {
			t.Fatalf("settled.Calls[0] = %#v", settled.Calls[0])
		}
		if settled.Calls[1].ToolCall != "c1/c2" ||
			settled.Calls[1].Args.Kind != CardArgsCut ||
			settled.Calls[1].Args.Text != `{"path":"a","text":"a long te…` ||
			settled.Calls[1].Status != CallStatusDone {
			t.Fatalf("settled.Calls[1] = %#v", settled.Calls[1])
		}
		wantArgs := CardArgs{Kind: CardArgsObject, Value: JSONObject{"command": "ls"}}
		if !reflect.DeepEqual(settled.Args, wantArgs) {
			t.Fatalf("settled.Args = %#v, want %#v", settled.Args, wantArgs)
		}
	})

	t.Run("another tool's details are its own, also with a field named calls", func(t *testing.T) {
		ordinary := ToolCallOf(
			cardsTestCall(cardsTestResult(nil, false, nil, JSONObject{"calls": 3}), "bash"),
			nil,
			nil,
			CallStatusDone,
			"s1",
		)
		if !reflect.DeepEqual(ordinary.Details, JSONObject{"calls": 3}) {
			t.Fatalf("ordinary.Details = %#v, want {calls: 3}", ordinary.Details)
		}
		if ordinary.Calls != nil {
			t.Fatalf("ordinary.Calls = %#v, want nil", ordinary.Calls)
		}
	})

	t.Run("output strips appended diagnostics text when diagnostics present", func(t *testing.T) {
		image := JSONObject{
			"type":     "image",
			"mimeType": "image/png",
			"ref":      JSONObject{"kind": "entry", "entry": 9, "message": 0, "part": 0},
		}
		note := JSONObject{"severity": "info", "code": "image", "message": "Read image file [image/png]."}
		read := ToolCallOf(
			cardsTestCall(
				cardsTestResult(
					[]JSONObject{image, {"type": "text", "text": "<harness>\n[info] Read image file [image/png].\n</harness>"}},
					false,
					[]JSONObject{note},
					nil,
				),
				"bash",
			),
			nil,
			nil,
			CallStatusDone,
			"s1",
		)
		if read.Output != "" {
			t.Fatalf("read.Output = %q, want empty", read.Output)
		}
		wantImg := []ShownImage{{Type: "image", MimeType: "image/png", Ref: CardImageRef{Kind: "entry", Entry: 9, Message: 0, Part: 0}}}
		if !reflect.DeepEqual(read.Images, wantImg) {
			t.Fatalf("read.Images = %#v, want %#v", read.Images, wantImg)
		}
		wantDiag := []ToolDiagnostic{{Severity: "info", Code: "image", Message: "Read image file [image/png]."}}
		if !reflect.DeepEqual(read.Diagnostics, wantDiag) {
			t.Fatalf("read.Diagnostics = %#v, want %#v", read.Diagnostics, wantDiag)
		}

		exit := JSONObject{"severity": "error", "code": "exit_code", "message": "Command exited with code 2"}
		failed := ToolCallOf(
			cardsTestCall(
				cardsTestResult(
					[]JSONObject{
						{"type": "text", "text": "ls: no such dir\n"},
						{"type": "text", "text": "<harness>\n[error] Command exited with code 2\n</harness>"},
					},
					true,
					[]JSONObject{exit},
					nil,
				),
				"bash",
			),
			nil,
			nil,
			CallStatusError,
			"s1",
		)
		if failed.Output != "ls: no such dir\n" {
			t.Fatalf("failed.Output = %q, want %q", failed.Output, "ls: no such dir\n")
		}

		plain := ToolCallOf(
			cardsTestCall(
				cardsTestResult([]JSONObject{{"type": "text", "text": "a"}, {"type": "text", "text": "b"}}, false, nil, nil),
				"bash",
			),
			nil,
			nil,
			CallStatusDone,
			"s1",
		)
		if plain.Output != "a\nb" {
			t.Fatalf("plain.Output = %q, want %q", plain.Output, "a\nb")
		}
	})
}

func TestCardsDurationMs(t *testing.T) {
	timed := cardsTestResult([]JSONObject{{"type": "text", "text": "ok"}}, false, nil, nil)
	timed.Model[0]["durationMs"] = 2300
	got := ToolCallOf(cardsTestCall(timed, "bash"), nil, nil, CallStatusDone, "s1")
	if got.DurationMs == nil || *got.DurationMs != 2300 {
		t.Fatalf("DurationMs = %v, want 2300", got.DurationMs)
	}
	if d := ToolCallOf(cardsTestCall(cardsTestResult(nil, false, nil, nil), "bash"), nil, nil, CallStatusDone, "s1").DurationMs; d != nil {
		t.Fatalf("expected nil DurationMs, got %v", *d)
	}
	slot := &LiveSlot{CallID: "c1", Name: "bash", Status: "running"}
	if d := ToolCallOf(cardsTestCall(nil, "bash"), slot, nil, CallStatusRunning, "s1").DurationMs; d != nil {
		t.Fatalf("expected nil DurationMs while running, got %v", *d)
	}
}

func TestCardsShownOutput(t *testing.T) {
	shown := func(output string, status CallStatus, diagnostics []ToolDiagnostic) string {
		return ShownOutput(ToolCall{
			CardCall: CardCall{
				Name:    "read",
				Args:    CardArgs{Kind: CardArgsObject, Value: JSONObject{}},
				Status:  status,
				Session: "s1",
			},
			ToolCall:    "c1",
			Output:      output,
			Images:      []ShownImage{},
			Diagnostics: diagnostics,
		})
	}
	if got := shown("a\nb\n\n", CallStatusDone, nil); got != "a\nb" {
		t.Fatalf("got %q, want %q", got, "a\nb")
	}
	if got := shown("partial\n", CallStatusError, nil); got != "partial" {
		t.Fatalf("got %q, want %q", got, "partial")
	}
	notes := []ToolDiagnostic{
		{Severity: "info", Code: "image", Message: "Read image file [image/png]."},
		{Severity: "warn", Code: "truncated", Message: "Output truncated"},
		{Severity: "error", Code: "tool_error", Message: "ENOENT: no such file or directory, open '/a'"},
	}
	if got := shown("", CallStatusError, notes); got != "ENOENT: no such file or directory, open '/a'" {
		t.Fatalf("error without output: got %q", got)
	}
	if got := shown("", CallStatusInterrupted, []ToolDiagnostic{{Severity: "error", Code: "interrupted", Message: "Cut by a restart"}}); got != "Cut by a restart" {
		t.Fatalf("interrupted without output: got %q", got)
	}
	if got := shown("", CallStatusDone, notes); got != "" {
		t.Fatalf("done call should show no notes, got %q", got)
	}
}

func TestCardsNestedToolCall(t *testing.T) {
	nested := &NestedCall{
		CardCall: CardCall{
			Name:    "read",
			Args:    CardArgs{Kind: CardArgsObject, Value: JSONObject{"path": "a.txt"}},
			Status:  CallStatusDone,
			Session: "s1",
		},
		ToolCall:   "c1/c1",
		Depth:      1,
		DurationMs: cardsTestFloatPtr(4),
	}

	t.Run("error as text when failed, else live output, else empty", func(t *testing.T) {
		failedIn := *nested
		failedIn.Status = CallStatusError
		failedIn.Output = cardsTestStrPtr("partial")
		failedIn.Error = cardsTestStrPtr("ENOENT")
		failed := NestedToolCall(&failedIn)
		if failed.Output != "ENOENT" || failed.Status != CallStatusError || failed.ToolCall != "c1/c1" || len(failed.Images) != 0 || len(failed.Diagnostics) != 0 {
			t.Fatalf("unexpected failed NestedToolCall: %#v", failed)
		}

		withOut := *nested
		withOut.Output = cardsTestStrPtr("lines")
		if got := NestedToolCall(&withOut).Output; got != "lines" {
			t.Fatalf("got %q, want lines", got)
		}

		settled := NestedToolCall(nested)
		if settled.Output != "" || !reflect.DeepEqual(settled.Args, nested.Args) || settled.DurationMs == nil || *settled.DurationMs != 4 {
			t.Fatalf("unexpected settled NestedToolCall: %#v", settled)
		}
	})

	t.Run("parked while its slot waits or sleeps", func(t *testing.T) {
		parkedIn := *nested
		parkedIn.Status = CallStatusParked
		if !NestedToolCall(&parkedIn).Parked {
			t.Fatalf("expected Parked = true")
		}
		if NestedToolCall(nested).Parked {
			t.Fatalf("expected Parked = false for done call")
		}
		scriptSlot := &LiveSlot{CallID: "c1", Name: CodemodeTool, Status: "running"}
		calls := ToolCallOf(cardsTestCall(nil, ""), scriptSlot, []*LiveNestedSlot{cardsTestChild(1, "waiting")}, CallStatusRunning, "s1").Calls
		if len(calls) != 1 || !NestedToolCall(calls[0]).Parked {
			t.Fatalf("expected waiting nested call to become Parked")
		}
	})
}

func TestCardsRunningScriptCalls(t *testing.T) {
	scriptSlot := &LiveSlot{CallID: "c1", Name: CodemodeTool, Status: "running"}

	t.Run("keeps unchanged call pointer as another grows", func(t *testing.T) {
		a := cardsTestChild(1, "running")
		b := cardsTestChild(2, "running")
		before := ToolCallOf(cardsTestCall(nil, ""), scriptSlot, []*LiveNestedSlot{a, b}, CallStatusRunning, "s1").Calls
		bNext := *b
		bNext.Output = cardsTestStrPtr("next")
		after := ToolCallOf(cardsTestCall(nil, ""), scriptSlot, []*LiveNestedSlot{a, &bNext}, CallStatusRunning, "s1").Calls

		if after[0] != before[0] {
			t.Fatalf("expected unchanged slot to keep exact NestedCall pointer")
		}
		if after[1] == before[1] {
			t.Fatalf("expected changed slot to produce a new NestedCall pointer")
		}
		if after[1].Output == nil || *after[1].Output != "next" {
			t.Fatalf("after[1].Output = %v, want next", after[1].Output)
		}
		other := ToolCallOf(cardsTestCall(nil, ""), scriptSlot, []*LiveNestedSlot{a}, CallStatusRunning, "s2").Calls
		if other[0].Session != "s2" {
			t.Fatalf("other[0].Session = %q, want s2", other[0].Session)
		}
	})

	t.Run("collected with their slots", func(t *testing.T) {
		var slotRefs []weak.Pointer[LiveNestedSlot]
		var callRefs []weak.Pointer[NestedCall]
		func() {
			s1 := cardsTestChild(1, "running")
			s2 := cardsTestChild(2, "running")
			calls := ToolCallOf(cardsTestCall(nil, ""), scriptSlot, []*LiveNestedSlot{s1, s2}, CallStatusRunning, "s1").Calls
			slotRefs = append(slotRefs, weak.Make(s1), weak.Make(s2))
			callRefs = append(callRefs, weak.Make(calls[0]), weak.Make(calls[1]))
		}()

		collected := false
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			runtime.GC()
			runtime.Gosched()
			allGone := true
			for _, ref := range slotRefs {
				if ref.Value() != nil {
					allGone = false
					break
				}
			}
			for _, ref := range callRefs {
				if ref.Value() != nil {
					allGone = false
					break
				}
			}
			if allGone {
				collected = true
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if !collected {
			t.Fatalf("expected cached NestedCall objects to be garbage collected with their slots")
		}
	})
}

func TestCardsActivityWords(t *testing.T) {
	cards := map[string]TableItem[ToolCardEntry]{
		"bash": {
			Plugin: "p",
			Value: ToolCardEntry{
				Tool: "bash",
				Card: ToolCard{
					Summary: func(count int) ToolCardSummary {
						return ToolCardSummary{
							Message: MessageData{Namespace: "t", Key: "ran"},
							Count:   count,
						}
					},
				},
			},
		},
	}
	words := func(calls []*CallRef) string {
		return ActivityWords(
			calls,
			cards,
			func(m MessageData) string {
				parts := make([]string, len(m.Params))
				for i, p := range m.Params {
					parts[i] = fmt.Sprint(p)
				}
				return m.Key + " " + strings.Join(parts, ",")
			},
			func(tool string, count int) string {
				return fmt.Sprintf("used %s %d", tool, count)
			},
			func(parts []string) string {
				return strings.Join(parts, ", ")
			},
		)
	}

	t.Run("carded summary and generic words in order first called", func(t *testing.T) {
		c1 := cardsTestCall(nil, "read")
		c2 := cardsTestCall(nil, "bash")
		c3 := cardsTestCall(nil, "bash")
		c3.ToolCall = "c2"
		c4 := cardsTestCall(nil, "read")
		c4.ToolCall = "c3"
		c5 := cardsTestCall(nil, "web_fetch")
		c5.ToolCall = "c4"
		if got := words([]*CallRef{c1, c2, c3, c4, c5}); got != "used read 2, ran 2, used web_fetch 1" {
			t.Fatalf("got %q, want %q", got, "used read 2, ran 2, used web_fetch 1")
		}
	})

	t.Run("orphan result counts in generic words even for a carded tool", func(t *testing.T) {
		orphan := cardsTestCall(cardsTestResult(nil, false, nil, nil), "bash")
		orphan.Kind = "result"
		orphan.ToolCall = "c2"
		orphan.Args = JSONObject{}
		if got := words([]*CallRef{cardsTestCall(nil, "bash"), orphan}); got != "ran 1, used bash 1" {
			t.Fatalf("got %q, want %q", got, "ran 1, used bash 1")
		}
	})
}

func TestCardsResultPlacement(t *testing.T) {
	cardsOf := func(card ToolCard) map[string]TableItem[ToolCardEntry] {
		return map[string]TableItem[ToolCardEntry]{
			"bash": {
				Plugin: "p",
				Value:  ToolCardEntry{Tool: "bash", Card: card},
			},
		}
	}

	t.Run("empty without card or renderer, after with renderer and no hasResult", func(t *testing.T) {
		if got := ResultPlacementOf(nil, "s")(cardsTestCall(nil, "bash")); got != "" {
			t.Fatalf("nil cards: got %q, want empty", got)
		}
		if got := ResultPlacementOf(cardsOf(ToolCard{HasResult: func(ToolCall) string { return "inline" }}), "s")(cardsTestCall(nil, "bash")); got != "" {
			t.Fatalf("no renderer: got %q, want empty", got)
		}
		if got := ResultPlacementOf(cardsOf(ToolCard{HasRenderer: true}), "s")(cardsTestCall(nil, "bash")); got != "after" {
			t.Fatalf("renderer without HasResult: got %q, want after", got)
		}
	})

	t.Run("uses hasResult with call status pending while running then from result", func(t *testing.T) {
		var seen []ToolCall
		placement := ResultPlacementOf(
			cardsOf(ToolCard{
				HasRenderer: true,
				HasResult: func(each ToolCall) string {
					seen = append(seen, each)
					if each.Status == CallStatusDone {
						return "inline"
					}
					return ""
				},
			}),
			"s",
		)
		if got := placement(cardsTestCall(nil, "bash")); got != "" {
			t.Fatalf("running call: got %q, want empty", got)
		}
		if got := placement(cardsTestCall(cardsTestResult([]JSONObject{{"type": "text", "text": "ok"}}, false, nil, nil), "bash")); got != "inline" {
			t.Fatalf("done call: got %q, want inline", got)
		}
		if got := placement(cardsTestCall(cardsTestResult(nil, true, nil, nil), "bash")); got != "" {
			t.Fatalf("error call: got %q, want empty", got)
		}
		if len(seen) != 3 {
			t.Fatalf("len(seen) = %d, want 3", len(seen))
		}
		wantArgs := CardArgs{Kind: CardArgsObject, Value: JSONObject{"command": "ls"}}
		checks := []struct {
			status CallStatus
			output string
		}{
			{CallStatusPending, ""},
			{CallStatusDone, "ok"},
			{CallStatusError, ""},
		}
		for i, want := range checks {
			if seen[i].Status != want.status || seen[i].Output != want.output || seen[i].Session != "s" || !reflect.DeepEqual(seen[i].Args, wantArgs) {
				t.Fatalf("seen[%d] = (%q, %q, %q, %#v), want (%q, %q, %q, %#v)",
					i, seen[i].Status, seen[i].Output, seen[i].Session, seen[i].Args,
					want.status, want.output, "s", wantArgs)
			}
		}
	})
}

func TestCardsLabelsWordsAndStandalone(t *testing.T) {
	card := &ToolCard{
		Describe: func(c CardCall) *Label {
			return &Label{Kind: "command", Verb: MessageData{Key: "Ran"}, Object: "ls"}
		},
		Running: func(c CardCall) *Label {
			return &Label{Kind: "command", Verb: MessageData{Key: "Running"}, Object: "ls"}
		},
	}
	runningCall := CardCall{Name: "bash", Args: CardArgs{Kind: CardArgsObject, Value: JSONObject{"command": "ls"}}, Status: CallStatusRunning}
	doneCall := runningCall
	doneCall.Status = CallStatusDone

	text := func(m MessageData) string { return m.Key }
	if got := CardWords(CallLabel(card, runningCall), runningCall, text); got != "Running ls" {
		t.Fatalf("running label: got %q, want %q", got, "Running ls")
	}
	if got := CardWords(CallLabel(card, doneCall), doneCall, text); got != "Ran ls" {
		t.Fatalf("done label: got %q, want %q", got, "Ran ls")
	}
	if got := CardWords(nil, doneCall, text); got != "bash ls" {
		t.Fatalf("generic words: got %q, want %q", got, "bash ls")
	}
	cutCall := CardCall{Name: "write", Args: CardArgs{Kind: CardArgsCut, Text: `{"path":"a"`}}
	if got := GenericWords(cutCall); got != "write" {
		t.Fatalf("cut args generic words: got %q, want %q", got, "write")
	}

	standalone := StandaloneTools(map[string]TableItem[ToolCardEntry]{
		"a": {Value: ToolCardEntry{Tool: "a", Card: ToolCard{Standalone: true}}},
		"b": {Value: ToolCardEntry{Tool: "b", Card: ToolCard{Standalone: false}}},
	})
	if len(standalone) != 1 {
		t.Fatalf("len(standalone) = %d, want 1", len(standalone))
	}
	if _, ok := standalone["a"]; !ok {
		t.Fatalf("expected tool a in standalone set")
	}
}
