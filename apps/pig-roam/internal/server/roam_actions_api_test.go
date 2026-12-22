// SPDX-License-Identifier: MIT
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func TestRoamActionsPromptSettingsRoundTripAndGuards(t *testing.T) {
	iso := t.TempDir()
	work := t.TempDir()
	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
	})
	if err != nil {
		t.Fatalf("New server: %v", err)
	}
	h := srv.Handler()

	// 1. Default GET returns defaults
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/roam/prompt/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET default = %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		OK           bool                    `json:"ok"`
		Instructions string                  `json:"instructions"`
		AgentsFiles  RoamAgentsFilesSwitches `json:"agentsFiles"`
		Skills       RoamTwoSwitches         `json:"skills"`
		Templates    RoamTwoSwitches         `json:"templates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal GET: %v", err)
	}
	if !got.OK || !got.AgentsFiles.ServerGlobal || !got.Skills.User || !got.Templates.Project {
		t.Fatalf("unexpected defaults: %+v", got)
	}

	// 2. PUT updates instructions and switches for the active CWD
	payload, _ := json.Marshal(map[string]any{
		"cwd":          work,
		"instructions": "Always explain concisely.",
		"agentsFiles": map[string]bool{
			"serverGlobal":  false,
			"machineGlobal": true,
			"workingFolder": true,
		},
		"skills": map[string]bool{
			"user":    false,
			"project": true,
		},
		"templates": map[string]bool{
			"user":    true,
			"project": false,
		},
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPut, "/api/roam/prompt/settings", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. Subsequent GET with cwd reads persisted state
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/roam/prompt/settings?cwd="+work, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET after PUT = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal GET after PUT: %v", err)
	}
	if got.Instructions != "Always explain concisely." || got.AgentsFiles.ServerGlobal || got.Skills.User || got.Templates.Project {
		t.Fatalf("persisted mismatch: %+v", got)
	}

	// 4. Rejects workspace traversal outside opened workspaces (403)
	outside := filepath.Join(t.TempDir(), "elsewhere")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/roam/prompt/settings?cwd="+outside, nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("outside cwd status = %d, want 403", rec.Code)
	}

	// 5. Rejects oversized instructions (400)
	oversize, _ := json.Marshal(map[string]any{
		"instructions": strings.Repeat("a", maxPromptInstructionsBytes+1),
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPut, "/api/roam/prompt/settings", bytes.NewReader(oversize)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized instructions status = %d, want 400", rec.Code)
	}
}

func TestRoamActionsEndPersonSignInsGuards(t *testing.T) {
	iso := t.TempDir()
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "roam-actions-test",
		IsolatedRoot: iso,
		CWD:          work,
		Minimal:      true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	}()
	srv, err := New(Config{
		Host:         "127.0.0.1",
		CWD:          work,
		IsolatedRoot: iso,
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	// Empty personId -> 400
	emptyBody, _ := json.Marshal(map[string]string{"personId": ""})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPost, "/api/roam/people/end-sign-ins", bytes.NewReader(emptyBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty personId status = %d, want 400", rec.Code)
	}

	// Unknown person -> 404/400 (non-200)
	unknownBody, _ := json.Marshal(map[string]string{"personId": "person-missing"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPost, "/api/roam/people/end-sign-ins", bytes.NewReader(unknownBody)))
	if rec.Code == http.StatusOK {
		t.Fatalf("expected non-200 for unknown person, got 200: %s", rec.Body.String())
	}

	// Machine owner cannot be signed out via this endpoint -> 403
	if world := rt.ThingsWorld(); world != nil && world.MachineOwner() != "" {
		ownerBody, _ := json.Marshal(map[string]string{"personId": world.MachineOwner()})
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPost, "/api/roam/people/end-sign-ins", bytes.NewReader(ownerBody)))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("owner sign-out status = %d, want 403 body=%s", rec.Code, rec.Body.String())
		}
	}
}
