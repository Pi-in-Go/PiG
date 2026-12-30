package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func newAgentToAgentTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	srv, _, _ := newSSHAndPortsTestServer(t)
	dataDir, err := srv.skinDataDir()
	if err != nil {
		t.Fatalf("skinDataDir: %v", err)
	}
	return srv, dataDir
}

func newSameOriginJSONRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	req.RemoteAddr = "127.0.0.1:4567"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:8080")
	return req
}

func TestAgentToAgentAuthAndCSRFGuards(t *testing.T) {
	srv, _ := newAgentToAgentTestServer(t)

	// Unauthenticated remote caller must be refused (401) on every endpoint.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/agent-to-agent/list", ""},
		{http.MethodPost, "/api/agent-to-agent/send", `{"to":"sess-b","body":"hi"}`},
		{http.MethodPost, "/api/agent-to-agent/answer", `{"exchangeId":"ex1","body":"ok"}`},
		{http.MethodPost, "/api/agent-to-agent/stop", `{"exchangeId":"ex1"}`},
		{http.MethodGet, "/api/agent-to-agent/inbox?session=sess-b", ""},
		{http.MethodPut, "/api/agent-to-agent/inbox", `{"session":"sess-b","inbox":"replies"}`},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Host = "pig-roam.example.com"
		req.RemoteAddr = "203.0.113.10:12345"
		if tc.body != "" {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", "https://pig-roam.example.com")
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s unauthenticated = %d, want 401 (body=%s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}

	// Cross-origin mutation must be refused (403).
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/agent-to-agent/send", `{"to":"sess-b","body":"hi"}`},
		{http.MethodPost, "/api/agent-to-agent/answer", `{"exchangeId":"ex1","body":"ok"}`},
		{http.MethodPost, "/api/agent-to-agent/stop", `{"exchangeId":"ex1"}`},
		{http.MethodPut, "/api/agent-to-agent/inbox", `{"session":"sess-b","inbox":"replies"}`},
	} {
		badOrigin := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		badOrigin.Host = "127.0.0.1:8080"
		badOrigin.RemoteAddr = "127.0.0.1:4567"
		badOrigin.Header.Set("Content-Type", "application/json")
		badOrigin.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, badOrigin)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s cross-origin = %d, want 403", tc.method, tc.path, rec.Code)
		}

		// Missing Origin and Sec-Fetch-Site must also be refused (403).
		noOrigin := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		noOrigin.Host = "127.0.0.1:8080"
		noOrigin.RemoteAddr = "127.0.0.1:4567"
		noOrigin.Header.Set("Content-Type", "application/json")
		recNo := httptest.NewRecorder()
		srv.Handler().ServeHTTP(recNo, noOrigin)
		if recNo.Code != http.StatusForbidden {
			t.Errorf("%s %s missing Origin = %d, want 403", tc.method, tc.path, recNo.Code)
		}
	}

	// Wrong Content-Type refused (415).
	badCT := httptest.NewRequest(http.MethodPost, "/api/agent-to-agent/send", strings.NewReader(`{"to":"sess-b","body":"hi"}`))
	badCT.Host = "127.0.0.1:8080"
	badCT.RemoteAddr = "127.0.0.1:4567"
	badCT.Header.Set("Content-Type", "text/plain")
	badCT.Header.Set("Origin", "http://127.0.0.1:8080")
	recCT := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recCT, badCT)
	if recCT.Code != http.StatusUnsupportedMediaType {
		t.Errorf("POST send text/plain = %d, want 415", recCT.Code)
	}
}

func TestAgentToAgentMethodChecksAndValidation(t *testing.T) {
	srv, _ := newAgentToAgentTestServer(t)

	// Method checks (405).
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/agent-to-agent/list"},
		{http.MethodGet, "/api/agent-to-agent/send"},
		{http.MethodGet, "/api/agent-to-agent/answer"},
		{http.MethodGet, "/api/agent-to-agent/stop"},
		{http.MethodDelete, "/api/agent-to-agent/inbox"},
	} {
		var req *http.Request
		if tc.method == http.MethodPost || tc.method == http.MethodDelete {
			req = newSameOriginJSONRequest(tc.method, tc.path, `{}`)
		} else {
			req = newLoopbackRequest(tc.method, tc.path, nil)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d, want 405", tc.method, tc.path, rec.Code)
		}
	}

	// Reject unknown fields and invalid send payloads with 400.
	for _, payload := range []string{
		`{}`,
		`{"to":"","body":"hello"}`,
		`{"to":"sess-b","body":"   "}`,
		`{"to":"sess-b","body":"hi","mode":"interrupt"}`,
		`{"to":"sess-b","body":"hi","unknownField":true}`,
		`{"from":"sess-a","to":"sess-a","body":"self"}`,
		`{"to":"sess-b","body":"hi"}{"extra":1}`,
		`{"to":"bad\nid","body":"hi"}`,
	} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newSameOriginJSONRequest(http.MethodPost, "/api/agent-to-agent/send", payload))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST /api/agent-to-agent/send %s = %d, want 400 (body=%s)", payload, rec.Code, rec.Body.String())
		}
	}

	// Reject unknown fields and invalid inbox payloads with 400.
	for _, payload := range []string{
		`{}`,
		`{"session":"","inbox":"open"}`,
		`{"session":"s1","inbox":"everyone"}`,
		`{"session":"s1","inbox":"open","mode":"replies"}`,
		`{"session":"s1","inbox":"open","bogus":1}`,
	} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newSameOriginJSONRequest(http.MethodPut, "/api/agent-to-agent/inbox", payload))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("PUT /api/agent-to-agent/inbox %s = %d, want 400 (body=%s)", payload, rec.Code, rec.Body.String())
		}
	}
}

func TestAgentToAgentLifecyclePersistenceAndPrivateInbox(t *testing.T) {
	srv, dataDir := newAgentToAgentTestServer(t)

	// Mark private session; attempting to set inbox=open must stay locked to replies.
	privRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(privRec, newSameOriginJSONRequest(
		http.MethodPut,
		"/api/agent-to-agent/inbox",
		`{"session":"priv-1","inbox":"open","private":true}`,
	))
	if privRec.Code != http.StatusOK {
		t.Fatalf("PUT inbox private = %d, want 200: %s", privRec.Code, privRec.Body.String())
	}
	var privView AgentToAgentInboxView
	if err := json.Unmarshal(privRec.Body.Bytes(), &privView); err != nil {
		t.Fatalf("decode priv inbox view: %v", err)
	}
	if privView.Inbox != "replies" || !privView.Private || !privView.Locked {
		t.Fatalf("expected private session locked to replies, got %+v", privView)
	}

	// A follow-up PUT trying to open priv-1 without clearing private stays locked to replies.
	reopenRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(reopenRec, newSameOriginJSONRequest(
		http.MethodPut,
		"/api/agent-to-agent/inbox",
		`{"session":"priv-1","inbox":"open"}`,
	))
	if reopenRec.Code != http.StatusOK {
		t.Fatalf("PUT reopen priv-1 = %d, want 200", reopenRec.Code)
	}
	if err := json.Unmarshal(reopenRec.Body.Bytes(), &privView); err != nil {
		t.Fatalf("decode reopen view: %v", err)
	}
	if privView.Inbox != "replies" || !privView.Locked {
		t.Fatalf("expected priv-1 to remain locked to replies, got %+v", privView)
	}

	// Unsolicited send to priv-1 must be refused (403).
	unsolicitedRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(unsolicitedRec, newSameOriginJSONRequest(
		http.MethodPost,
		"/api/agent-to-agent/send",
		`{"from":"sess-a","to":"priv-1","body":"hello?"}`,
	))
	if unsolicitedRec.Code != http.StatusForbidden {
		t.Fatalf("unsolicited send to private session = %d, want 403 (body=%s)", unsolicitedRec.Code, unsolicitedRec.Body.String())
	}

	// Send from priv-1 to sess-a (open by default) succeeds as "message" with default mode "followUp".
	sendRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sendRec, newSameOriginJSONRequest(
		http.MethodPost,
		"/api/agent-to-agent/send",
		`{"from":"priv-1","to":"sess-a","body":"Check build status"}`,
	))
	if sendRec.Code != http.StatusCreated {
		t.Fatalf("POST send = %d, want 201: %s", sendRec.Code, sendRec.Body.String())
	}
	var sendResp struct {
		Message    AgentToAgentMessage `json:"message"`
		ExchangeID string              `json:"exchangeId"`
		As         string              `json:"as"`
		Mode       string              `json:"mode"`
	}
	if err := json.Unmarshal(sendRec.Body.Bytes(), &sendResp); err != nil {
		t.Fatalf("decode send response: %v", err)
	}
	if sendResp.As != "message" || sendResp.Mode != "followUp" || sendResp.ExchangeID == "" {
		t.Fatalf("unexpected send response: %+v", sendResp)
	}

	// Because priv-1 wrote to sess-a, sess-a now holds one reply grant back to priv-1.
	replySendRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(replySendRec, newSameOriginJSONRequest(
		http.MethodPost,
		"/api/agent-to-agent/send",
		`{"from":"sess-a","to":"priv-1","body":"Build is green","mode":"steer"}`,
	))
	if replySendRec.Code != http.StatusCreated {
		t.Fatalf("reply send to priv-1 = %d, want 201: %s", replySendRec.Code, replySendRec.Body.String())
	}
	var replySendResp struct {
		As   string `json:"as"`
		Mode string `json:"mode"`
	}
	if err := json.Unmarshal(replySendRec.Body.Bytes(), &replySendResp); err != nil {
		t.Fatalf("decode reply send: %v", err)
	}
	if replySendResp.As != "reply" || replySendResp.Mode != "steer" {
		t.Fatalf("expected as=reply mode=steer, got %+v", replySendResp)
	}

	// Grant is now spent: a second send from sess-a to priv-1 must be refused (403).
	secondRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(secondRec, newSameOriginJSONRequest(
		http.MethodPost,
		"/api/agent-to-agent/send",
		`{"from":"sess-a","to":"priv-1","body":"Second ping"}`,
	))
	if secondRec.Code != http.StatusForbidden {
		t.Fatalf("second send after grant spent = %d, want 403", secondRec.Code)
	}

	// Self-answering an exchange (from == original sender) returns 400.
	selfAnsBody, _ := json.Marshal(map[string]string{
		"exchangeId": sendResp.ExchangeID,
		"from":       "priv-1",
		"body":       "Talking to myself",
	})
	selfAnsRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(selfAnsRec, newSameOriginJSONRequest(http.MethodPost, "/api/agent-to-agent/answer", string(selfAnsBody)))
	if selfAnsRec.Code != http.StatusBadRequest {
		t.Fatalf("self-answer exchange = %d, want 400: %s", selfAnsRec.Code, selfAnsRec.Body.String())
	}

	// Answer the original exchange.
	ansBody, _ := json.Marshal(map[string]string{
		"exchangeId": sendResp.ExchangeID,
		"body":       "Confirmed green.",
	})
	ansRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ansRec, newSameOriginJSONRequest(http.MethodPost, "/api/agent-to-agent/answer", string(ansBody)))
	if ansRec.Code != http.StatusCreated {
		t.Fatalf("POST answer = %d, want 201: %s", ansRec.Code, ansRec.Body.String())
	}

	// Stop the exchange.
	stopBody, _ := json.Marshal(map[string]string{"exchangeId": sendResp.ExchangeID})
	stopRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(stopRec, newSameOriginJSONRequest(http.MethodPost, "/api/agent-to-agent/stop", string(stopBody)))
	if stopRec.Code != http.StatusOK {
		t.Fatalf("POST stop = %d, want 200: %s", stopRec.Code, stopRec.Body.String())
	}

	// Answering a stopped exchange returns 409.
	ansStopped := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ansStopped, newSameOriginJSONRequest(http.MethodPost, "/api/agent-to-agent/answer", string(ansBody)))
	if ansStopped.Code != http.StatusConflict {
		t.Fatalf("answer stopped exchange = %d, want 409", ansStopped.Code)
	}

	// Sending to a stopped exchange with explicit exchangeId returns 409.
	sendStoppedBody, _ := json.Marshal(map[string]string{
		"exchangeId": sendResp.ExchangeID,
		"from":       "priv-1",
		"to":         "sess-a",
		"body":       "After stop",
	})
	sendStopped := httptest.NewRecorder()
	srv.Handler().ServeHTTP(sendStopped, newSameOriginJSONRequest(http.MethodPost, "/api/agent-to-agent/send", string(sendStoppedBody)))
	if sendStopped.Code != http.StatusConflict {
		t.Fatalf("send on stopped exchange = %d, want 409: %s", sendStopped.Code, sendStopped.Body.String())
	}

	// Verify atomic file persistence on disk.
	raw, err := os.ReadFile(filepath.Join(dataDir, a2aStoreFilename))
	if err != nil {
		t.Fatalf("read agent_to_agent.json: %v", err)
	}
	if !bytes.Contains(raw, []byte("Confirmed green.")) || !bytes.Contains(raw, []byte(`"stopped"`)) {
		t.Fatalf("persisted store missing expected content: %s", string(raw))
	}

	// Verify GET /list returns sessions, messages, exchanges, and inboxes.
	listRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listRec, newLoopbackRequest(http.MethodGet, "/api/agent-to-agent/list?session=sess-a", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET list = %d, want 200: %s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		Sessions  []AgentToAgentSession            `json:"sessions"`
		Messages  []AgentToAgentMessage            `json:"messages"`
		Exchanges []AgentToAgentExchange           `json:"exchanges"`
		Inboxes   map[string]AgentToAgentInboxView `json:"inboxes"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Messages) != 3 || len(listResp.Exchanges) == 0 {
		t.Fatalf("unexpected list counts: messages=%d exchanges=%d", len(listResp.Messages), len(listResp.Exchanges))
	}
	if iv, ok := listResp.Inboxes["priv-1"]; !ok || iv.Inbox != "replies" || !iv.Private {
		t.Fatalf("expected priv-1 inbox=replies private=true in list, got %+v", listResp.Inboxes)
	}
}

func TestAgentToAgentConcurrentWritesRaceFree(t *testing.T) {
	srv, _ := newAgentToAgentTestServer(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload, _ := json.Marshal(map[string]string{
				"from": "sender",
				"to":   "receiver",
				"body": "ping",
				"mode": "followUp",
			})
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, newSameOriginJSONRequest(http.MethodPost, "/api/agent-to-agent/send", string(payload)))
			if rec.Code != http.StatusCreated {
				t.Errorf("concurrent send %d = %d", idx, rec.Code)
			}
		}(i)
	}
	wg.Wait()

	listRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(listRec, newLoopbackRequest(http.MethodGet, "/api/agent-to-agent/list", nil))
	var listResp struct {
		Messages []AgentToAgentMessage `json:"messages"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listResp.Messages) != 8 {
		t.Fatalf("expected 8 persisted messages after concurrent sends, got %d", len(listResp.Messages))
	}
}

func TestPiRoamAuthCompatibilityRoutes(t *testing.T) {
	srv, _ := newAgentToAgentTestServer(t)

	for _, prefix := range []string{"/_pig-roam", "/_pi-roam", "/_p4"} {
		rec := httptest.NewRecorder()
		req := newLoopbackRequest(http.MethodGet, prefix+"/signed-in", nil)
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s/signed-in without runtime = %d, want 401", prefix, rec.Code)
		}

		// Remote POST sign-out/sign-in must bypass requireAudience and reach the handler directly.
		signOutRec := httptest.NewRecorder()
		signOutReq := newLoopbackRequest(http.MethodPost, prefix+"/sign-out", nil)
		signOutReq.RemoteAddr = "203.0.113.10:12345"
		srv.Handler().ServeHTTP(signOutRec, signOutReq)
		if signOutRec.Code != http.StatusServiceUnavailable {
			t.Fatalf("remote POST %s/sign-out without runtime = %d, want 503", prefix, signOutRec.Code)
		}
	}
}
