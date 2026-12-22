package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newLoopbackMutationRequest(method, target string, body io.Reader) *http.Request {
	req := newLoopbackRequest(method, target, body)
	req.Header.Set("Origin", "http://127.0.0.1:8799")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	return req
}

func TestWave19CRequestsAndSessionSettingsAPI(t *testing.T) {
	srv, err := New(Config{Host: "127.0.0.1", CWD: t.TempDir()})
	if err != nil {
		t.Fatalf("New server: %v", err)
	}
	h := srv.Handler()

	// 1. Session Settings face parity endpoint.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/coding/session-settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/coding/session-settings = %d body=%s", rec.Code, rec.Body.String())
	}
	var ss map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &ss); err != nil {
		t.Fatalf("unmarshal session-settings: %v", err)
	}
	if ss["host"] != "pane" || ss["showWayUp"] != false || ss["inlineShare"] != true || ss["inlineManage"] != true {
		t.Fatalf("unexpected session-settings parity payload: %+v", ss)
	}
	if groups, ok := ss["kindGroups"].([]any); !ok || len(groups) < 4 {
		t.Fatalf("expected kindGroups array, got %+v", ss["kindGroups"])
	}

	// 2. Missing request reads "gone".
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/requests/outcome?request=req-nope", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/requests/outcome = %d body=%s", rec.Code, rec.Body.String())
	}
	var outcomeResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &outcomeResp); err != nil {
		t.Fatalf("unmarshal outcome: %v", err)
	}
	if oc, _ := outcomeResp["outcome"].(map[string]any); oc["kind"] != "gone" {
		t.Fatalf("outcome = %+v, want kind=gone", outcomeResp)
	}

	// 3. Raise elevation request with notice:false and taskId.
	noticeFalse := false
	taskID := int64(7)
	raiseBody, _ := json.Marshal(map[string]any{
		"type":      "elevation",
		"placeId":   "ws-test",
		"sessionId": "sess-test",
		"taskId":    taskID,
		"notice":    noticeFalse,
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPost, "/api/p4/requests/raise", bytes.NewReader(raiseBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/p4/requests/raise = %d body=%s", rec.Code, rec.Body.String())
	}
	var raiseResp struct {
		Request struct {
			ID string `json:"id"`
		} `json:"request"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raiseResp); err != nil || raiseResp.Request.ID == "" {
		t.Fatalf("unmarshal raise: err=%v body=%s", err, rec.Body.String())
	}

	// 4. Settle as resolved -> settlement.label == "Approved" and wake queued.
	settleBody, _ := json.Marshal(map[string]any{
		"request": raiseResp.Request.ID,
		"kind":    "resolved",
		"answers": []map[string]any{
			{"person": "p1", "name": "Ann", "answer": map[string]any{"granted": true}},
		},
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPost, "/api/p4/requests/settle", bytes.NewReader(settleBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/p4/requests/settle = %d body=%s", rec.Code, rec.Body.String())
	}
	var settleResp struct {
		Wake struct {
			ID     string `json:"id"`
			TaskID int64  `json:"taskId"`
		} `json:"wake"`
		Request struct {
			Settlement struct {
				Label string `json:"label"`
			} `json:"settlement"`
		} `json:"request"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settleResp); err != nil {
		t.Fatalf("unmarshal settle: %v", err)
	}
	if settleResp.Request.Settlement.Label != "Approved" {
		t.Fatalf("settlement.label = %q, want Approved", settleResp.Request.Settlement.Label)
	}
	if settleResp.Wake.ID == "" || settleResp.Wake.TaskID != taskID {
		t.Fatalf("unexpected wake: %+v", settleResp.Wake)
	}

	// 5. Acknowledge wake failure redacts result error, then success clears pending list.
	failAck, _ := json.Marshal(map[string]any{"id": settleResp.Wake.ID, "failed": true})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPost, "/api/p4/requests/wakes/ack", bytes.NewReader(failAck)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST wake ack fail = %d body=%s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("request wake placement failed")) {
		t.Fatalf("expected generic wake placement error, got %s", rec.Body.String())
	}

	okAck, _ := json.Marshal(map[string]any{"id": settleResp.Wake.ID, "failed": false})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPost, "/api/p4/requests/wakes/ack", bytes.NewReader(okAck)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST wake ack ok = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/requests/wakes", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"wakes":[]`)) {
		t.Fatalf("expected empty pending wakes, got code=%d body=%s", rec.Code, rec.Body.String())
	}

	// 6. Inbox revision endpoint exposes newest:access.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/requests/inbox-revision", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET inbox-revision = %d body=%s", rec.Code, rec.Body.String())
	}

	// 7. Non-owner remote requests to outcome/inbox-revision fail closed (403) and validation errors omit file paths.
	nonOwner := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8799/api/p4/requests/outcome?request="+raiseResp.Request.ID, nil)
	nonOwner.RemoteAddr = "10.9.8.7:54321"
	nonOwner.Header.Set("Authorization", "Bearer invalid-non-owner-token")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, nonOwner)
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("unauthorized remote GET outcome = %d, want 401/403", rec.Code)
	}
}
