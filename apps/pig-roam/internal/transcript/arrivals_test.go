package transcript

import (
	"reflect"
	"testing"
)

const (
	arrivalsTestSession = "s1"
	arrivalsTestOpen    = "pi__things__workspace__open"
)

var (
	arrivalsTestAnna = &InputAuthor{
		Kind:   AuthorPerson,
		Person: "p1",
		Name:   "Anna",
	}
	arrivalsTestDetails = JSONObject{
		"thing":     "t1",
		"workspace": "w1",
		"to":        JSONObject{"person": "p1", "name": "Anna"},
	}
)

type arrivalsTestHarness struct {
	a       *Arrivals
	told    []ArrivedCall
	entryID int64
}

func newArrivalsTestHarness() *arrivalsTestHarness {
	h := &arrivalsTestHarness{}
	h.a = NewArrivals(
		arrivalsTestSession,
		func(tool string) bool { return tool == arrivalsTestOpen },
		func(call ArrivedCall) { h.told = append(h.told, call) },
	)
	h.a.Refs(map[string]*CallRef{
		"s1": {
			Turn: arrivalsTestAnna,
			Args: JSONObject{"code": "x"},
		},
	})
	return h
}

func (h *arrivalsTestHarness) resultItem(toolCallID, toolName string, details any, isError bool) TranscriptItem {
	h.entryID++
	msg := JSONObject{
		"role":       "toolResult",
		"toolCallId": toolCallID,
		"toolName":   toolName,
		"content":    []JSONObject{},
		"isError":    isError,
	}
	if details != nil {
		msg["details"] = details
	}
	return TranscriptItem{
		Kind: ItemEntry,
		Entry: &EntryRecord{
			ID:    h.entryID,
			Kind:  KindToolResult,
			Model: []JSONObject{msg},
		},
	}
}

func arrivalsTestScript(status string) map[string]*LiveSlot {
	if status == "" {
		status = "running"
	}
	return map[string]*LiveSlot{
		"s1": {CallID: "s1", Name: CodemodeTool, Status: status},
	}
}

func arrivalsTestNested(override func(s *LiveNestedSlot)) map[string][]*LiveNestedSlot {
	slot := &LiveNestedSlot{
		CallID:       "s1/c1",
		ParentCallID: "s1",
		Name:         arrivalsTestOpen,
		Status:       "running",
		Arguments:    JSONObject{"thing": "t1"},
	}
	if override != nil {
		override(slot)
	}
	return map[string][]*LiveNestedSlot{
		"s1": {slot},
	}
}

func TestArrivalsScriptCallSeenRunningToldOnce(t *testing.T) {
	h := newArrivalsTestHarness()
	h.a.Items(nil)
	h.a.Live(arrivalsTestScript("running"), arrivalsTestNested(nil))
	if len(h.told) != 0 {
		t.Fatalf("expected nothing told while running, got %#v", h.told)
	}
	done := arrivalsTestNested(func(s *LiveNestedSlot) {
		s.Status = "done"
		s.Details = arrivalsTestDetails
		s.Summary = &NestedToolSummary{IsError: false}
	})
	h.a.Live(arrivalsTestScript("running"), done)
	h.a.Live(arrivalsTestScript("running"), done)

	want := []ArrivedCall{
		{
			Name:    arrivalsTestOpen,
			Session: arrivalsTestSession,
			Args:    JSONObject{"thing": "t1"},
			Details: arrivalsTestDetails,
			Turn:    arrivalsTestAnna,
		},
	}
	if !reflect.DeepEqual(h.told, want) {
		t.Fatalf("told = %#v, want %#v", h.told, want)
	}
}

func TestArrivalsScriptCallEndedWithScriptFromResult(t *testing.T) {
	h := newArrivalsTestHarness()
	h.a.Items(nil)
	h.a.Live(arrivalsTestScript("running"), arrivalsTestNested(func(s *LiveNestedSlot) {
		s.Details = arrivalsTestDetails
	}))
	h.a.Items([]TranscriptItem{
		h.resultItem("s1", CodemodeTool, JSONObject{
			"calls": []JSONObject{{"id": 1, "name": arrivalsTestOpen, "args": "{}", "status": "ok"}},
		}, false),
	})
	h.a.Live(map[string]*LiveSlot{}, map[string][]*LiveNestedSlot{})
	if len(h.told) != 1 || !reflect.DeepEqual(h.told[0].Details, arrivalsTestDetails) {
		t.Fatalf("told = %#v, want details %#v", h.told, arrivalsTestDetails)
	}
}

func TestArrivalsNeverTellsAlreadyOverOrFailed(t *testing.T) {
	h := newArrivalsTestHarness()
	h.a.Items([]TranscriptItem{
		h.resultItem("s1", CodemodeTool, JSONObject{
			"calls": []JSONObject{{"id": 1, "name": arrivalsTestOpen, "args": "{}", "status": "ok"}},
		}, false),
	})
	// Over when the transcript came, seen twice: never told.
	done := arrivalsTestNested(func(s *LiveNestedSlot) {
		s.Status = "done"
		s.Details = arrivalsTestDetails
		s.Summary = &NestedToolSummary{IsError: false}
	})
	h.a.Live(arrivalsTestScript("running"), done)
	h.a.Live(arrivalsTestScript("running"), done)

	// Script call that ends with error: never told.
	h.a.Live(
		map[string]*LiveSlot{"s2": {CallID: "s2", Name: CodemodeTool, Status: "running"}},
		map[string][]*LiveNestedSlot{
			"s2": {{CallID: "s2/c1", ParentCallID: "s2", Name: arrivalsTestOpen, Status: "running", Arguments: JSONObject{}}},
		},
	)
	h.a.Live(
		map[string]*LiveSlot{"s2": {CallID: "s2", Name: CodemodeTool, Status: "running"}},
		map[string][]*LiveNestedSlot{
			"s2": {{
				CallID:       "s2/c1",
				ParentCallID: "s2",
				Name:         arrivalsTestOpen,
				Status:       "done",
				Arguments:    JSONObject{},
				Summary:      &NestedToolSummary{IsError: true},
			}},
		},
	)
	if len(h.told) != 0 {
		t.Fatalf("expected nothing told, got %#v", h.told)
	}

	// Top-level call already done when first seen, then its result: never told.
	late := newArrivalsTestHarness()
	late.a.Items(nil)
	late.a.Live(map[string]*LiveSlot{"s9": {CallID: "s9", Name: arrivalsTestOpen, Status: "done"}}, map[string][]*LiveNestedSlot{})
	late.a.Items([]TranscriptItem{late.resultItem("s9", arrivalsTestOpen, arrivalsTestDetails, false)})
	if len(late.told) != 0 {
		t.Fatalf("expected nothing told for late top-level call, got %#v", late.told)
	}
}

func TestArrivalsTopLevelCallWhenResultComes(t *testing.T) {
	h := newArrivalsTestHarness()
	h.a.Items(nil)
	h.a.Live(map[string]*LiveSlot{"s1": {CallID: "s1", Name: arrivalsTestOpen, Status: "running"}}, map[string][]*LiveNestedSlot{})
	h.a.Live(map[string]*LiveSlot{"s1": {CallID: "s1", Name: arrivalsTestOpen, Status: "done"}}, map[string][]*LiveNestedSlot{})
	if len(h.told) != 0 {
		t.Fatalf("expected nothing told before result entry, got %#v", h.told)
	}
	h.a.Items([]TranscriptItem{h.resultItem("s1", arrivalsTestOpen, arrivalsTestDetails, false)})
	want := []ArrivedCall{
		{
			Name:    arrivalsTestOpen,
			Session: arrivalsTestSession,
			Args:    JSONObject{"code": "x"},
			Details: arrivalsTestDetails,
			Turn:    arrivalsTestAnna,
		},
	}
	if !reflect.DeepEqual(h.told, want) {
		t.Fatalf("told = %#v, want %#v", h.told, want)
	}
}

func TestArrivalsRunningScriptFirstSeenEndedOrOnlyInResultNeverReload(t *testing.T) {
	h := newArrivalsTestHarness()
	h.a.Items(nil)
	// Transcript shown first, then script with its call already ended.
	h.a.Live(map[string]*LiveSlot{}, map[string][]*LiveNestedSlot{})
	h.a.Live(arrivalsTestScript("running"), arrivalsTestNested(func(s *LiveNestedSlot) {
		s.Status = "done"
		s.Details = arrivalsTestDetails
		s.Summary = &NestedToolSummary{IsError: false}
	}))
	if len(h.told) != 1 || !reflect.DeepEqual(h.told[0].Details, arrivalsTestDetails) {
		t.Fatalf("first seen ended: got %#v", h.told)
	}
	// A second call that never showed: told by the script's result, its argument from the cut text.
	h.a.Items([]TranscriptItem{
		h.resultItem("s1", CodemodeTool, JSONObject{
			"calls": []JSONObject{
				{"id": 1, "name": arrivalsTestOpen, "args": `{"thing":"t1"}`, "status": "ok"},
				{"id": 2, "name": arrivalsTestOpen, "args": `{"thing":"t2"}`, "status": "ok"},
			},
		}, false),
	})
	wantArgs := []JSONObject{{"thing": "t1"}, {"thing": "t2"}}
	gotArgs := []JSONObject{h.told[0].Args, h.told[1].Args}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("args = %#v, want %#v", gotArgs, wantArgs)
	}

	// Reload while a script runs: calls already ended when first seen are never told.
	reload := newArrivalsTestHarness()
	reload.a.Items(nil)
	reload.a.Live(arrivalsTestScript("running"), arrivalsTestNested(func(s *LiveNestedSlot) {
		s.Status = "done"
		s.Details = arrivalsTestDetails
		s.Summary = &NestedToolSummary{IsError: false}
	}))
	reload.a.Items([]TranscriptItem{
		reload.resultItem("s1", CodemodeTool, JSONObject{
			"calls": []JSONObject{{"id": 1, "name": arrivalsTestOpen, "args": "{}", "status": "ok"}},
		}, false),
	})
	if len(reload.told) != 0 {
		t.Fatalf("reload should tell nothing, got %#v", reload.told)
	}
}

func TestArrivalsFollowsOnlyWantedTools(t *testing.T) {
	h := newArrivalsTestHarness()
	h.a.Items(nil)
	h.a.Live(map[string]*LiveSlot{"s1": {CallID: "s1", Name: "bash", Status: "running"}}, map[string][]*LiveNestedSlot{})
	h.a.Items([]TranscriptItem{h.resultItem("s1", "bash", arrivalsTestDetails, false)})
	if len(h.told) != 0 {
		t.Fatalf("expected nothing told for unwanted tool, got %#v", h.told)
	}
}
