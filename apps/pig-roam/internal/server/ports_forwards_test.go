package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPortsForwardsValidationLoopbackAndCRUD(t *testing.T) {
	srv, _, _ := newSSHAndPortsTestServer(t)

	// Unauthenticated remote caller refused (401).
	remoteReq := httptest.NewRequest(http.MethodGet, "/api/ports/forwards", nil)
	remoteReq.Host = "pig-roam.example.com"
	remoteReq.RemoteAddr = "203.0.113.10:12345"
	remoteRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauthenticated GET /api/ports/forwards = %d, want 401", remoteRec.Code)
	}

	// Cross-origin POST refused (403).
	badOrigin := httptest.NewRequest(http.MethodPost, "/api/ports/forwards", strings.NewReader(`{"localPort":5173}`))
	badOrigin.Host = "127.0.0.1:8080"
	badOrigin.RemoteAddr = "127.0.0.1:4567"
	badOrigin.Header.Set("Origin", "https://evil.example")
	badOrigin.Header.Set("Content-Type", "application/json")
	badOriginRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(badOriginRec, badOrigin)
	if badOriginRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST /api/ports/forwards = %d, want 403", badOriginRec.Code)
	}

	// Refuse non-loopback localHost and invalid ports/names.
	for _, payload := range []string{
		`{"localHost":"0.0.0.0","localPort":5173}`,
		`{"localHost":"::","localPort":5173}`,
		`{"localHost":"192.168.1.50","localPort":5173}`,
		`{"localHost":"example.com","localPort":5173}`,
		`{"localHost":"127.0.0.1","localPort":0}`,
		`{"localHost":"127.0.0.1","localPort":65536}`,
		`{"localHost":"127.0.0.1","localPort":5173,"targetPort":70000}`,
		`{"localHost":"127.0.0.1","localPort":5173,"name":"` + strings.Repeat("a", 41) + `"}`,
	} {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newSameOriginLoopbackRequest(http.MethodPost, "/api/ports/forwards", strings.NewReader(payload)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("POST /api/ports/forwards %s = %d, want 400 (body=%s)", payload, rec.Code, rec.Body.String())
		}
	}

	// Start a real loopback TCP listener for live health probing.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	createPayload, _ := json.Marshal(map[string]any{
		"name":      "Dev Server",
		"localHost": "127.0.0.1",
		"localPort": port,
		"probe":     true,
	})
	createRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(createRec, newSameOriginLoopbackRequest(http.MethodPost, "/api/ports/forwards", bytes.NewReader(createPayload)))
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/ports/forwards = %d, want 201: %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Forward  PortForwardView   `json:"forward"`
		Forwards []PortForwardView `json:"forwards"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Forward.ID == "" || !created.Forward.Probed || !created.Forward.Healthy || created.Forward.LocalHost != "127.0.0.1" {
		t.Fatalf("unexpected created forward: %+v", created.Forward)
	}

	// GET with ?probe=1 reports healthy=true, then after close reports healthy=false.
	probeRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(probeRec, newLoopbackRequest(http.MethodGet, "/api/ports/forwards?probe=1", nil))
	if probeRec.Code != http.StatusOK {
		t.Fatalf("GET /api/ports/forwards?probe=1 = %d", probeRec.Code)
	}
	var listRes struct {
		Forwards []PortForwardView `json:"forwards"`
		Count    int               `json:"count"`
	}
	if err := json.Unmarshal(probeRec.Body.Bytes(), &listRes); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if listRes.Count != 1 || !listRes.Forwards[0].Healthy {
		t.Fatalf("expected healthy=true in probe GET, got %+v", listRes)
	}

	_ = ln.Close()
	probeClosedRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(probeClosedRec, newLoopbackRequest(http.MethodGet, "/api/ports/forwards?probe=1", nil))
	if err := json.Unmarshal(probeClosedRec.Body.Bytes(), &listRes); err != nil {
		t.Fatalf("decode closed probe response: %v", err)
	}
	if listRes.Count != 1 || !listRes.Forwards[0].Probed || listRes.Forwards[0].Healthy {
		t.Fatalf("expected healthy=false after listener closed, got %+v", listRes)
	}

	// Also allow ::1 loopback.
	v6Rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(v6Rec, newSameOriginLoopbackRequest(http.MethodPost, "/api/ports/forwards", strings.NewReader(`{"localHost":"::1","localPort":8081,"name":"v6"}`)))
	if v6Rec.Code != http.StatusCreated {
		t.Fatalf("POST ::1 forward = %d, want 201: %s", v6Rec.Code, v6Rec.Body.String())
	}

	// Delete first forward.
	delRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delRec, newSameOriginLoopbackRequest(http.MethodDelete, "/api/ports/forwards/"+created.Forward.ID, nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/ports/forwards/%s = %d: %s", created.Forward.ID, delRec.Code, delRec.Body.String())
	}
	delAgain := httptest.NewRecorder()
	srv.Handler().ServeHTTP(delAgain, newSameOriginLoopbackRequest(http.MethodDelete, "/api/ports/forwards/"+created.Forward.ID, nil))
	if delAgain.Code != http.StatusNotFound {
		t.Fatalf("second DELETE /api/ports/forwards = %d, want 404", delAgain.Code)
	}
}
