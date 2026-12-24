package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/signin"
)

func TestPromptSourcesAndPreferencesEndpoints(t *testing.T) {
	isolatedRoot := t.TempDir()
	workDir := t.TempDir()
	outsideDir := t.TempDir()

	// Seed valid prompt sources in workDir and a symlink escape to outsideDir.
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# Workspace Rules\nFollow conventions.\n"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	skillDir := filepath.Join(workDir, ".pi", "skills", "lint-check")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("mkdir skill: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: lint-check\ndescription: Run workspace lint checks\n---\nSteps\n"), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	promptsDir := filepath.Join(workDir, ".pi", "prompts")
	if err := os.MkdirAll(promptsDir, 0o755); err != nil {
		t.Fatalf("mkdir prompts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(promptsDir, "review.md"), []byte("---\ndescription: Review recent changes\nargument-hint: <file>\n---\nReview $1\n"), 0o644); err != nil {
		t.Fatalf("write review.md: %v", err)
	}
	outsideSecret := filepath.Join(outsideDir, "secret.md")
	if err := os.WriteFile(outsideSecret, []byte("---\ndescription: Leaked\n---\nSecret\n"), 0o644); err != nil {
		t.Fatalf("write outside secret: %v", err)
	}
	if goruntime.GOOS != "windows" {
		_ = os.Symlink(outsideSecret, filepath.Join(promptsDir, "escape.md"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "p2-ps-pref",
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		URL:          "http://127.0.0.1:18831",
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	}()

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		AllowRemote:  true,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	handler := srv.Handler()
	baseURL := "http://127.0.0.1:18831"

	doReq := func(method, path, remoteAddr string, body []byte, headers map[string]string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, baseURL+path, bytes.NewReader(body))
		if remoteAddr != "" {
			req.RemoteAddr = remoteAddr
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	// Create a non-owner signed-in person ("Alice") via invite redemption to test AudienceSignedIn vs AudienceOwner.
	world := rt.ThingsWorld()
	invBody, _ := json.Marshal(map[string]any{"workspace": world.Pi(), "role": "member", "uses": "one"})
	invCode, invRes := doReq(http.MethodPost, "/api/things/invites", "127.0.0.1:50000", invBody, map[string]string{
		"Content-Type": "application/json",
		"Origin":       baseURL,
	})
	if invCode != http.StatusCreated {
		t.Fatalf("POST /api/things/invites = %d %v", invCode, invRes)
	}
	invURL, _ := invRes["url"].(string)
	rawLink := strings.TrimPrefix(invURL, signin.InvitePath+"#")
	redeemBody, _ := json.Marshal(map[string]any{"token": rawLink, "name": "Alice"})
	rCode, redeemAns := doReq(http.MethodPost, signin.InvitePath, "198.51.100.10:50000", redeemBody, map[string]string{
		"Content-Type": "application/json",
		"Origin":       baseURL,
	})
	aliceTok, _ := redeemAns["token"].(string)
	if rCode != http.StatusOK || aliceTok == "" {
		t.Fatalf("invite redeem status=%d resp=%+v", rCode, redeemAns)
	}

	// 0. Not trusted: AGENTS.md is read, skills and templates are not.
	_, held := doReq(http.MethodGet, "/api/workspace/prompt-sources", "127.0.0.1:50000", nil, nil)
	if counts, _ := held["counts"].(map[string]any); counts["agentsFiles"] != 1.0 || counts["skills"] != 0.0 || counts["templates"] != 0.0 {
		t.Fatalf("a folder that is not trusted offers %v", held)
	}
	trustFolder(t, srv, workDir)

	// 1. Prompt sources discovery & path jail.
	code, ps := doReq(http.MethodGet, "/api/workspace/prompt-sources", "127.0.0.1:50000", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("GET prompt-sources = %d, want 200: %+v", code, ps)
	}
	agents, _ := ps["agentsFiles"].([]any)
	skills, _ := ps["skills"].([]any)
	templates, _ := ps["templates"].([]any)
	if len(agents) != 1 {
		t.Fatalf("expected 1 agentsFile, got %+v", ps["agentsFiles"])
	}
	if len(skills) != 1 {
		t.Fatalf("expected 1 skill, got %+v", ps["skills"])
	}
	if len(templates) != 1 {
		t.Fatalf("expected 1 template (symlink escape excluded), got %+v", ps["templates"])
	}

	// Outside cwd rejected with 403.
	code, _ = doReq(http.MethodGet, "/api/workspace/prompt-sources?cwd="+outsideDir, "127.0.0.1:50000", nil, nil)
	if code != http.StatusForbidden {
		t.Fatalf("outside cwd prompt-sources = %d, want 403", code)
	}
	// Remote unauthenticated -> 401; remote non-owner -> 403 (AudienceOwner).
	code, _ = doReq(http.MethodGet, "/api/workspace/prompt-sources", "198.51.100.10:50000", nil, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("remote unauth prompt-sources = %d, want 401", code)
	}
	code, _ = doReq(http.MethodGet, "/api/workspace/prompt-sources", "198.51.100.10:50000", nil, map[string]string{
		"Authorization": "Bearer " + aliceTok,
	})
	if code != http.StatusForbidden {
		t.Fatalf("remote non-owner prompt-sources = %d, want 403", code)
	}

	// 2. Preferences: AudienceSignedIn, bounded JSON, atomic write, per-person isolation, CSRF guards.
	code, _ = doReq(http.MethodGet, "/api/preferences", "198.51.100.10:50000", nil, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("remote unauth GET /api/preferences = %d, want 401", code)
	}
	code, ownerPrefs := doReq(http.MethodGet, "/api/preferences", "127.0.0.1:50000", nil, nil)
	if code != http.StatusOK || ownerPrefs["version"] != float64(1) || ownerPrefs["theme"] != "system" {
		t.Fatalf("loopback GET /api/preferences = %d %+v", code, ownerPrefs)
	}

	// Foreign Origin refused with 403.
	code, _ = doReq(http.MethodPut, "/api/preferences", "127.0.0.1:50000", []byte(`{"theme":"dark"}`), map[string]string{
		"Content-Type": "application/json",
		"Origin":       "https://evil.example",
	})
	if code != http.StatusForbidden {
		t.Fatalf("foreign Origin PUT /api/preferences = %d, want 403", code)
	}
	// Oversized JSON body refused with 413.
	bigBody := []byte(`{"theme":"dark","pad":"` + strings.Repeat("a", maxPreferencesBodyBytes+64) + `"}`)
	code, _ = doReq(http.MethodPut, "/api/preferences", "127.0.0.1:50000", bigBody, map[string]string{
		"Content-Type": "application/json",
		"Origin":       baseURL,
	})
	if code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized PUT /api/preferences = %d, want 413", code)
	}
	// Invalid theme enum refused with 400.
	code, _ = doReq(http.MethodPut, "/api/preferences", "127.0.0.1:50000", []byte(`{"theme":"neon"}`), map[string]string{
		"Content-Type": "application/json",
		"Origin":       baseURL,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid theme PUT /api/preferences = %d, want 400", code)
	}

	// Owner updates theme, density & locale.
	code, updatedOwner := doReq(http.MethodPut, "/api/preferences", "127.0.0.1:50000", []byte(`{"theme":"dark","density":"compact","locale":"de","notifications":{"sound":true}}`), map[string]string{
		"Content-Type": "application/json",
		"Origin":       baseURL,
	})
	if code != http.StatusOK || updatedOwner["theme"] != "dark" || updatedOwner["density"] != "compact" || updatedOwner["locale"] != "de" {
		t.Fatalf("PUT owner preferences = %d %+v", code, updatedOwner)
	}
	// The transcript's detail level is a choice of 1 to 4, kept with the others; one out of it is refused.
	if updatedOwner["detail"] != float64(2) {
		t.Fatalf("detail nobody chose = %v, want 2", updatedOwner["detail"])
	}
	for _, c := range []struct {
		body       string
		code, want int
	}{{`{"detail":4}`, http.StatusOK, 4}, {`{"detail":5}`, http.StatusBadRequest, 4}, {`{"detail":0}`, http.StatusBadRequest, 4}, {`{"theme":"dark"}`, http.StatusOK, 4}} {
		if code, _ := doReq(http.MethodPut, "/api/preferences", "127.0.0.1:50000", []byte(c.body), map[string]string{
			"Content-Type":   "application/json",
			"Sec-Fetch-Site": "same-origin",
		}); code != c.code {
			t.Fatalf("PUT %s = %d, want %d", c.body, code, c.code)
		}
		if _, got := doReq(http.MethodGet, "/api/preferences", "127.0.0.1:50000", nil, nil); got["detail"] != float64(c.want) {
			t.Fatalf("detail after %s = %v, want %d", c.body, got["detail"], c.want)
		}
	}
	// Invalid locale enum refused with 400.
	code, _ = doReq(http.MethodPut, "/api/preferences", "127.0.0.1:50000", []byte(`{"locale":"xx"}`), map[string]string{
		"Content-Type": "application/json",
		"Origin":       baseURL,
	})
	if code != http.StatusBadRequest {
		t.Fatalf("invalid locale PUT /api/preferences = %d, want 400", code)
	}

	// Alice (AudienceSignedIn non-owner) has her own isolated preferences.
	code, aliceDefault := doReq(http.MethodGet, "/api/preferences", "198.51.100.10:50000", nil, map[string]string{
		"Authorization": "Bearer " + aliceTok,
	})
	if code != http.StatusOK || aliceDefault["theme"] != "system" || aliceDefault["locale"] != "en" {
		t.Fatalf("GET alice default preferences = %d %+v", code, aliceDefault)
	}
	code, aliceUpdated := doReq(http.MethodPut, "/api/preferences", "198.51.100.10:50000", []byte(`{"theme":"light"}`), map[string]string{
		"Authorization": "Bearer " + aliceTok,
		"Content-Type":  "application/json",
		"Origin":        baseURL,
	})
	if code != http.StatusOK || aliceUpdated["theme"] != "light" {
		t.Fatalf("PUT alice preferences = %d %+v", code, aliceUpdated)
	}
	// Confirm owner stayed dark and locale remained de.
	code, ownerAgain := doReq(http.MethodGet, "/api/preferences", "127.0.0.1:50000", nil, nil)
	if code != http.StatusOK || ownerAgain["theme"] != "dark" || ownerAgain["density"] != "compact" || ownerAgain["locale"] != "de" {
		t.Fatalf("owner preferences polluted: %d %+v", code, ownerAgain)
	}

	// 3. Session permissions & send-permission-gate backend enforcement.
	code, _ = doReq(http.MethodGet, "/api/session/permissions", "198.51.100.10:50000", nil, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("remote unauth GET /api/session/permissions = %d, want 401", code)
	}
	code, ownerPerms := doReq(http.MethodGet, "/api/session/permissions", "127.0.0.1:50000", nil, nil)
	if code != http.StatusOK || ownerPerms["canSend"] != true || ownerPerms["readOnly"] != false {
		t.Fatalf("loopback GET /api/session/permissions = %d %+v", code, ownerPerms)
	}
	code, alicePerms := doReq(http.MethodGet, "/api/session/permissions", "198.51.100.10:50000", nil, map[string]string{
		"Authorization": "Bearer " + aliceTok,
	})
	if code != http.StatusOK || alicePerms["canSend"] != false || alicePerms["readOnly"] != true {
		t.Fatalf("alice GET /api/session/permissions = %d %+v", code, alicePerms)
	}
	// Remote non-owner cannot send prompts or steer runs (403); unauth remote gets 401.
	code, _ = doReq(http.MethodPost, "/api/chat/stream", "198.51.100.10:50000", []byte(`{"prompt":"hi"}`), map[string]string{
		"Authorization": "Bearer " + aliceTok,
		"Content-Type":  "application/json",
		"Origin":        baseURL,
	})
	if code != http.StatusForbidden {
		t.Fatalf("alice POST /api/chat/stream = %d, want 403", code)
	}
	code, _ = doReq(http.MethodPost, "/api/chat/steer", "198.51.100.10:50000", []byte(`{"runId":"r1","text":"hi"}`), map[string]string{
		"Authorization": "Bearer " + aliceTok,
		"Content-Type":  "application/json",
		"Origin":        baseURL,
	})
	if code != http.StatusForbidden {
		t.Fatalf("alice POST /api/chat/steer = %d, want 403", code)
	}
	code, _ = doReq(http.MethodPost, "/api/chat/stream", "198.51.100.10:50000", []byte(`{"prompt":"hi"}`), map[string]string{
		"Content-Type": "application/json",
		"Origin":       baseURL,
	})
	if code != http.StatusUnauthorized {
		t.Fatalf("unauth remote POST /api/chat/stream = %d, want 401", code)
	}
}
