package runtime

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestRequestStoreWave19C(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, RequestsStateFileName)
	st, err := OpenRequestStore(path)
	if err != nil {
		t.Fatalf("OpenRequestStore: %v", err)
	}

	// Out-of-range taskId rejected (never rounded to another task).
	tooBig := MaxSafeTaskID + 1
	if _, err := st.Raise(RaiseRequestInput{Type: "approval", TaskID: &tooBig}); err == nil {
		t.Fatalf("expected out-of-range taskId error")
	}

	// Missing request reads "gone".
	if got, _ := st.OutcomeOf("req-missing"); got.Kind != "gone" {
		t.Fatalf("OutcomeOf(missing) = %q, want gone", got.Kind)
	}

	// Granted role settles with Label "Approved".
	roleReq, err := st.Raise(RaiseRequestInput{
		Key:     "role-1",
		Type:    "grant_role",
		PlaceID: "ws-1",
	})
	if err != nil {
		t.Fatalf("Raise roleReq: %v", err)
	}
	if got, _ := st.OutcomeOf(roleReq.ID); got.Kind != "open" {
		t.Fatalf("OutcomeOf(open) = %q, want open", got.Kind)
	}
	if _, wake, err := st.Settle(roleReq.ID, RequestOutcome{
		Kind:   OutcomeResolved,
		Result: json.RawMessage(`{"granted":true}`),
		Answers: []RequestAnswer{
			{Person: "p1", Name: "Ann", Answer: json.RawMessage(`{"choice":"yes"}`)},
		},
	}); err != nil {
		t.Fatalf("Settle roleReq: %v", err)
	} else if wake != nil {
		t.Fatalf("expected no wake for notice:true request")
	}

	// Elevation request with notice:false queues a wake and settles as "Approved".
	noticeFalse := false
	taskID := int64(42)
	elevReq, err := st.Raise(RaiseRequestInput{
		Type:      "elevation",
		PlaceID:   "ws-1",
		SessionID: "sess-1",
		TaskID:    &taskID,
		Notice:    &noticeFalse,
	})
	if err != nil {
		t.Fatalf("Raise elevReq: %v", err)
	}
	_, wake, err := st.Settle(elevReq.ID, RequestOutcome{
		Kind:   OutcomeResolved,
		Result: json.RawMessage(`{"secret":"do-not-leak"}`),
		Answers: []RequestAnswer{
			{Person: "p1", Name: "Ann", Answer: json.RawMessage(`{"approved":true}`)},
			{Person: "p2", Name: "Kim", Answer: json.RawMessage(`{"approved":true}`)},
		},
	})
	if err != nil || wake == nil {
		t.Fatalf("Settle elevReq: wake=%v err=%v", wake, err)
	}
	if wake.TaskID != 42 || wake.OutcomeKind != OutcomeResolved {
		t.Fatalf("unexpected wake: %+v", wake)
	}

	// Failed wake acknowledgement stores only generic error without leaking result.
	failedWake, err := st.AcknowledgeWake(wake.ID, true)
	if err != nil {
		t.Fatalf("AcknowledgeWake(fail): %v", err)
	}
	if failedWake.LastError != GenericWakePlacementError {
		t.Fatalf("LastError = %q, want %q", failedWake.LastError, GenericWakePlacementError)
	}
	if failedWake.Acknowledged {
		t.Fatalf("failed wake must not be acknowledged")
	}

	// Re-open store from disk (simulate restart): RequestOutcomeOf still reads settled outcome.
	reloaded, err := OpenRequestStore(path)
	if err != nil {
		t.Fatalf("reopen RequestStore: %v", err)
	}
	oc, sett := reloaded.OutcomeOf(roleReq.ID)
	if oc.Kind != "resolved" || sett == nil || sett.Label != "Approved" {
		t.Fatalf("reloaded roleReq = (%+v, %+v), want resolved Approved", oc, sett)
	}
	var gotAnswer map[string]any
	if err := json.Unmarshal(sett.Answer, &gotAnswer); err != nil {
		t.Fatalf("unmarshal sett.Answer: %v", err)
	}
	if sett.By == nil || sett.By.Name != "Ann" || gotAnswer["choice"] != "yes" {
		t.Fatalf("expected own-answer attribution for single responder, got %+v", sett)
	}
	_, elevSett := reloaded.OutcomeOf(elevReq.ID)
	if elevSett == nil || elevSett.Label != "Approved" || elevSett.By != nil {
		t.Fatalf("expected multi-answer elevation to read Approved without single By, got %+v", elevSett)
	}

	// Inbox revision separates newest from access revision.
	rev1 := reloaded.InboxRevision()
	if rev1.Revision == "" || InboxRevisionAccess(rev1.Revision) != rev1.Access {
		t.Fatalf("unexpected inbox revision: %+v", rev1)
	}
	rev2, err := reloaded.BumpAccessRevision()
	if err != nil {
		t.Fatalf("BumpAccessRevision: %v", err)
	}
	if rev2.Newest != rev1.Newest || rev2.Access == rev1.Access {
		t.Fatalf("expected only access revision to change: before=%+v after=%+v", rev1, rev2)
	}

	// Removing a place removes its requests and wakes.
	removed, err := reloaded.RemovePlace("ws-1")
	if err != nil || removed != 2 {
		t.Fatalf("RemovePlace = (%d, %v), want (2, nil)", removed, err)
	}
	if got, _ := reloaded.OutcomeOf(roleReq.ID); got.Kind != "gone" {
		t.Fatalf("OutcomeOf after RemovePlace = %q, want gone", got.Kind)
	}
	if len(reloaded.PendingWakes()) != 0 {
		t.Fatalf("expected wakes removed with place")
	}

	// Ask-role resolves with "Approved", single-responder decline preserves By, and closed kind is accepted.
	askRole, err := reloaded.Raise(RaiseRequestInput{Type: "pi.things.ask-role", PlaceID: "ws-2"})
	if err != nil {
		t.Fatalf("Raise ask-role: %v", err)
	}
	if _, _, err := reloaded.Settle(askRole.ID, RequestOutcome{
		Kind:    OutcomeResolved,
		Answers: []RequestAnswer{{Person: "p1", Name: "Ann", Answer: json.RawMessage(`{"granted":true}`)}},
	}); err != nil {
		t.Fatalf("Settle ask-role: %v", err)
	}
	if _, s := reloaded.OutcomeOf(askRole.ID); s == nil || s.Label != "Approved" {
		t.Fatalf("expected ask-role Label=Approved, got %+v", s)
	}

	decReq, err := reloaded.Raise(RaiseRequestInput{Type: "question", PlaceID: "ws-2"})
	if err != nil {
		t.Fatalf("Raise declined q: %v", err)
	}
	if _, _, err := reloaded.Settle(decReq.ID, RequestOutcome{
		Kind:    OutcomeDeclined,
		Answers: []RequestAnswer{{Person: "p3", Name: "Ada"}},
	}); err != nil {
		t.Fatalf("Settle decline: %v", err)
	}
	if _, s := reloaded.OutcomeOf(decReq.ID); s == nil || s.Kind != OutcomeDeclined || s.By == nil || s.By.Name != "Ada" {
		t.Fatalf("expected declined settlement with By.Name=Ada, got %+v", s)
	}

	closedReq, err := reloaded.Raise(RaiseRequestInput{Type: "question", PlaceID: "ws-2"})
	if err != nil {
		t.Fatalf("Raise closed q: %v", err)
	}
	if _, _, err := reloaded.Settle(closedReq.ID, RequestOutcome{Kind: OutcomeClosed}); err != nil {
		t.Fatalf("Settle closed: %v", err)
	}
	if oc, _ := reloaded.OutcomeOf(closedReq.ID); oc.Kind != string(OutcomeClosed) {
		t.Fatalf("expected OutcomeClosed, got %+v", oc)
	}
}
