package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/fleet"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
)

func startM3TestServer(t *testing.T, name string, disableChord bool) (*httptest.Server, *runtime.Runtime, string) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	workDir := resolvedFolder(t.TempDir())
	isolatedRoot := t.TempDir()
	binDir := t.TempDir()

	for _, harness := range []string{"pig-codex", "pig-dsh"} {
		fileName := harness
		if goruntime.GOOS == "windows" {
			fileName += ".exe"
		}
		if err := os.WriteFile(filepath.Join(binDir, fileName), []byte("stub\n"), 0o755); err != nil {
			t.Fatalf("write stub harness %s: %v", harness, err)
		}
	}

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         name,
		DataDir:      filepath.Join(t.TempDir(), "instance"),
		IsolatedRoot: isolatedRoot,
		CWD:          workDir,
		DisableChord: disableChord,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = rt.Close(context.Background())
	})

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		CWD:          workDir,
		IsolatedRoot: isolatedRoot,
		BinDirs:      []string{binDir},
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, rt, workDir
}

func doJSONRequest(t *testing.T, client *http.Client, method, url string, body any) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			r = strings.NewReader(v)
		case []byte:
			r = bytes.NewReader(v)
		default:
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("marshal request body: %v", err)
			}
			r = bytes.NewReader(b)
		}
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("http.NewRequest(%s %s): %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	raw, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read %s %s body: %v", method, url, err)
	}
	return resp, raw
}

func TestM3HealthAndFleetDiscovery(t *testing.T) {
	ts, _, workDir := startM3TestServer(t, "m3-health", true)
	client := ts.Client()

	resp, raw := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health = %d, body=%s", resp.StatusCode, string(raw))
	}
	var health map[string]any
	if err := json.Unmarshal(raw, &health); err != nil {
		t.Fatalf("decode /api/health: %v", err)
	}
	if health["ok"] != true || health["service"] != "pig-roam" || health["cwd"] != workDir {
		t.Fatalf("unexpected /api/health payload: %+v", health)
	}
	if health["instance"] != "m3-health" || health["durableActive"] != true {
		t.Fatalf("expected runtime fields in /api/health, got %+v", health)
	}
	if count, ok := health["harnessCount"].(float64); !ok || int(count) != 3 {
		t.Fatalf("expected harnessCount=3 (built-in pig + 2 external stubs), got %+v", health["harnessCount"])
	}

	// GET /api/fleet returns the discovered harnesses list.
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/fleet", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/fleet = %d, body=%s", resp.StatusCode, string(raw))
	}
	var fleetResp struct {
		Harnesses []struct {
			ID         string `json:"id"`
			BinaryPath string `json:"binaryPath"`
		} `json:"harnesses"`
		Count int `json:"count"`
	}
	if err := json.Unmarshal(raw, &fleetResp); err != nil {
		t.Fatalf("decode /api/fleet: %v", err)
	}
	if fleetResp.Count != 3 || len(fleetResp.Harnesses) != 3 {
		t.Fatalf("expected 3 discovered harnesses (built-in pig + 2 external stubs), got %+v", fleetResp)
	}
	seen := map[string]bool{}
	for _, h := range fleetResp.Harnesses {
		seen[h.ID] = true
		if h.ID != "pig" && h.BinaryPath == "" {
			t.Errorf("harness %q missing binaryPath", h.ID)
		}
	}
	if !seen["pig"] || !seen["pig-codex"] || !seen["pig-dsh"] {
		t.Fatalf("expected pig, pig-codex, and pig-dsh in /api/fleet, got %+v", fleetResp.Harnesses)
	}
}

func TestM3SecretsCRUDMaskedAndNoPlaintextLeak(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "m3-secrets", true)
	client := ts.Client()

	const secretA = "sk-ant-api03-super-secret-value-9941"
	const secretB = "ghp_live_token_rotated_value_4422"

	// Create secret
	resp, raw := doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/secrets", map[string]string{
		"key":   "ANTHROPIC_API_KEY",
		"value": secretA,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/secrets = %d, body=%s", resp.StatusCode, string(raw))
	}
	if strings.Contains(string(raw), secretA) {
		t.Fatalf("POST /api/secrets leaked plaintext: %s", string(raw))
	}
	var setResp struct {
		OK          bool   `json:"ok"`
		Key         string `json:"key"`
		MaskedValue string `json:"maskedValue"`
	}
	if err := json.Unmarshal(raw, &setResp); err != nil {
		t.Fatalf("decode POST /api/secrets: %v", err)
	}
	if !setResp.OK || setResp.Key != "ANTHROPIC_API_KEY" || !strings.HasSuffix(setResp.MaskedValue, "9941") {
		t.Fatalf("unexpected POST /api/secrets response: %+v", setResp)
	}

	// Update secret with rotated value
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/secrets", map[string]string{
		"key":   "ANTHROPIC_API_KEY",
		"value": secretB,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/secrets (update) = %d, body=%s", resp.StatusCode, string(raw))
	}
	if strings.Contains(string(raw), secretA) || strings.Contains(string(raw), secretB) {
		t.Fatalf("POST /api/secrets (update) leaked plaintext: %s", string(raw))
	}

	// List secrets — masked and never leaks plaintext
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/secrets", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/secrets = %d, body=%s", resp.StatusCode, string(raw))
	}
	if strings.Contains(string(raw), secretA) || strings.Contains(string(raw), secretB) {
		t.Fatalf("GET /api/secrets leaked plaintext: %s", string(raw))
	}
	var listResp struct {
		Secrets []runtime.SecretMeta `json:"secrets"`
		Backend string               `json:"backend"`
		Count   int                  `json:"count"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil {
		t.Fatalf("decode GET /api/secrets: %v", err)
	}
	if listResp.Backend != "aes-256-gcm" {
		t.Fatalf("expected aes-256-gcm backend, got %q", listResp.Backend)
	}
	found := false
	for _, s := range listResp.Secrets {
		if s.Key == "ANTHROPIC_API_KEY" && s.Source == "vault" && strings.HasSuffix(s.MaskedValue, "4422") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected updated ANTHROPIC_API_KEY in list, got %+v", listResp.Secrets)
	}

	// Invalid key rejected
	resp, _ = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/secrets", map[string]string{
		"key":   "bad key!",
		"value": "val",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid secret key, got %d", resp.StatusCode)
	}

	// Delete secret and verify removal from vault
	resp, raw = doJSONRequest(t, client, http.MethodDelete, ts.URL+"/api/secrets?key=ANTHROPIC_API_KEY", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/secrets = %d, body=%s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/secrets", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/secrets after delete = %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, &listResp); err != nil {
		t.Fatalf("decode GET /api/secrets after delete: %v", err)
	}
	for _, s := range listResp.Secrets {
		if s.Key == "ANTHROPIC_API_KEY" && s.Source == "vault" {
			t.Fatalf("expected ANTHROPIC_API_KEY deleted from vault, still present: %+v", s)
		}
	}
}

func TestM3ProvidersPersistenceAndRoundTrip(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "m3-providers", true)
	client := ts.Client()

	// Initial GET
	resp, raw := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/providers", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/providers = %d, body=%s", resp.StatusCode, string(raw))
	}

	// PUT updated provider config
	payload := map[string]any{
		"defaultModel":    "claude-opus-4-6",
		"defaultHarness":  "pig-codex",
		"defaultThinking": "high",
		"slots": []map[string]string{
			{"role": "coding", "provider": "anthropic", "model": "claude-opus-4-6", "thinking": "high"},
			{"role": "fast", "provider": "openai", "model": "gpt-5.4-mini", "thinking": "low"},
		},
	}
	resp, raw = doJSONRequest(t, client, http.MethodPut, ts.URL+"/api/providers", payload)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/providers = %d, body=%s", resp.StatusCode, string(raw))
	}

	// GET again to confirm persistence
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/providers", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/providers after PUT = %d, body=%s", resp.StatusCode, string(raw))
	}
	var provResp struct {
		DefaultModel    string                 `json:"defaultModel"`
		DefaultHarness  string                 `json:"defaultHarness"`
		DefaultThinking string                 `json:"defaultThinking"`
		Slots           []runtime.ProviderSlot `json:"slots"`
	}
	if err := json.Unmarshal(raw, &provResp); err != nil {
		t.Fatalf("decode GET /api/providers: %v", err)
	}
	if provResp.DefaultModel != "claude-opus-4-6" || provResp.DefaultHarness != "pig-codex" || provResp.DefaultThinking != "high" {
		t.Fatalf("provider defaults did not persist: %+v", provResp)
	}
	slotByRole := map[string]runtime.ProviderSlot{}
	for _, s := range provResp.Slots {
		slotByRole[s.Role] = s
	}
	if slotByRole["coding"].Model != "claude-opus-4-6" || slotByRole["fast"].Model != "gpt-5.4-mini" {
		t.Fatalf("provider slots did not persist: %+v", provResp.Slots)
	}

	// Unsupported method returns 405
	resp, _ = doJSONRequest(t, client, http.MethodDelete, ts.URL+"/api/providers", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE /api/providers = %d, want 405", resp.StatusCode)
	}
}

func TestM3BackupExportImportRoundTripAcrossInstances(t *testing.T) {
	srcTS, _, _ := startM3TestServer(t, "m3-backup-src", true)
	dstTS, _, _ := startM3TestServer(t, "m3-backup-dst", true)

	// Seed provider config and a durable conversation in source instance
	resp, raw := doJSONRequest(t, srcTS.Client(), http.MethodPut, srcTS.URL+"/api/providers", map[string]any{
		"defaultModel":    "claude-sonnet-5.5",
		"defaultHarness":  "pig-dsh",
		"defaultThinking": "medium",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("seed source providers = %d, body=%s", resp.StatusCode, string(raw))
	}

	const secretVal = "sk-backup-must-never-leak-8812"
	resp, raw = doJSONRequest(t, srcTS.Client(), http.MethodPost, srcTS.URL+"/api/secrets", map[string]string{
		"key":   "BACKUP_TEST_SECRET",
		"value": secretVal,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("seed source secret = %d, body=%s", resp.StatusCode, string(raw))
	}

	// Export backup from source
	resp, exported := doJSONRequest(t, srcTS.Client(), http.MethodGet, srcTS.URL+"/api/backup/export", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/backup/export = %d, body=%s", resp.StatusCode, string(exported))
	}
	if strings.Contains(string(exported), secretVal) {
		t.Fatalf("backup export leaked plaintext secret")
	}
	if disp := resp.Header.Get("Content-Disposition"); !strings.Contains(disp, `filename="pig-roam-backup.json"`) {
		t.Fatalf("unexpected Content-Disposition: %q", disp)
	}

	// Import backup into fresh destination instance
	resp, raw = doJSONRequest(t, dstTS.Client(), http.MethodPost, dstTS.URL+"/api/backup/import", exported)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/backup/import = %d, body=%s", resp.StatusCode, string(raw))
	}
	var importRes runtime.BackupImportResult
	if err := json.Unmarshal(raw, &importRes); err != nil {
		t.Fatalf("decode import result: %v", err)
	}
	if !importRes.OK || len(importRes.ImportedKeys) == 0 {
		t.Fatalf("unexpected import result: %+v", importRes)
	}

	// Verify provider config restored in destination
	resp, raw = doJSONRequest(t, dstTS.Client(), http.MethodGet, dstTS.URL+"/api/providers", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET destination /api/providers = %d, body=%s", resp.StatusCode, string(raw))
	}
	var dstProv struct {
		DefaultModel    string `json:"defaultModel"`
		DefaultHarness  string `json:"defaultHarness"`
		DefaultThinking string `json:"defaultThinking"`
	}
	if err := json.Unmarshal(raw, &dstProv); err != nil {
		t.Fatalf("decode destination providers: %v", err)
	}
	if dstProv.DefaultModel != "claude-sonnet-5.5" || dstProv.DefaultHarness != "pig-dsh" || dstProv.DefaultThinking != "medium" {
		t.Fatalf("expected restored provider config in destination, got %+v", dstProv)
	}

	// Malformed backup payload returns 400
	resp, _ = doJSONRequest(t, dstTS.Client(), http.MethodPost, dstTS.URL+"/api/backup/import", "{not-json")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid backup JSON, got %d", resp.StatusCode)
	}
}

func TestM3SignInRedactedAndReveal(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "m3-signin", true)
	client := ts.Client()

	// Default (redacted)
	resp, raw := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/signin", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/signin = %d, body=%s", resp.StatusCode, string(raw))
	}
	var signIn map[string]any
	if err := json.Unmarshal(raw, &signIn); err != nil {
		t.Fatalf("decode /api/signin: %v", err)
	}
	if signIn["principal"] != "owner" || signIn["authMode"] != "local-owner" || signIn["signedIn"] != true {
		t.Fatalf("unexpected /api/signin response: %+v", signIn)
	}
	if _, hasLink := signIn["ownerLink"]; hasLink {
		t.Fatalf("expected ownerLink redacted without ?reveal=1, got %+v", signIn)
	}

	// Reveal on loopback when chord disabled (no ownerLink configured -> still omitted, 200 OK)
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/signin?reveal=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/signin?reveal=1 = %d, body=%s", resp.StatusCode, string(raw))
	}
	signIn = nil
	if err := json.Unmarshal(raw, &signIn); err != nil {
		t.Fatalf("decode /api/signin?reveal=1: %v", err)
	}
	if signIn["hasOwnerLink"] != false {
		t.Fatalf("expected hasOwnerLink=false when chord disabled, got %+v", signIn)
	}
	if _, hasLink := signIn["ownerLink"]; hasLink {
		t.Fatalf("expected empty ownerLink omitted when chord disabled, got %+v", signIn)
	}

	// Non-loopback RemoteAddr must never receive ownerLink even with ?reveal=1
	if isLoopbackRemoteAddr("203.0.113.10:54321") {
		t.Fatalf("expected public IP not treated as loopback")
	}
	if !isLoopbackRemoteAddr("127.0.0.1:54321") || !isLoopbackRemoteAddr("[::1]:54321") {
		t.Fatalf("expected loopback addresses recognized")
	}
}

func TestM3DurableConversationsCreateAppendAndFork(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "m3-durable", true)
	client := ts.Client()

	// Create conversation
	resp, raw := doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations", map[string]string{
		"title": "Cross-Platform Hardening",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/durable/conversations = %d, body=%s", resp.StatusCode, string(raw))
	}
	var createResp struct {
		Conversation runtime.DurableConversationSummary `json:"conversation"`
	}
	if err := json.Unmarshal(raw, &createResp); err != nil {
		t.Fatalf("decode create conversation: %v", err)
	}
	convID := createResp.Conversation.ID
	if convID == "" || createResp.Conversation.Title != "Cross-Platform Hardening" {
		t.Fatalf("unexpected created conversation: %+v", createResp.Conversation)
	}

	// Append user + assistant + second user entries
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/entries", map[string]string{
		"role": "user",
		"text": "First prompt",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("append entry 1 = %d, body=%s", resp.StatusCode, string(raw))
	}
	var entry1 struct {
		Entry runtime.DurableEntryView `json:"entry"`
	}
	if err := json.Unmarshal(raw, &entry1); err != nil {
		t.Fatalf("decode entry 1: %v", err)
	}

	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/entries", map[string]string{
		"role": "assistant",
		"text": "First reply",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("append entry 2 = %d, body=%s", resp.StatusCode, string(raw))
	}
	var entry2 struct {
		Entry runtime.DurableEntryView `json:"entry"`
	}
	if err := json.Unmarshal(raw, &entry2); err != nil {
		t.Fatalf("decode entry 2: %v", err)
	}

	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/entries", map[string]string{
		"role": "user",
		"text": "Follow-up prompt",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("append entry 3 = %d, body=%s", resp.StatusCode, string(raw))
	}

	// Fork at entry2
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/fork", map[string]string{
		"entryId": entry2.Entry.ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST fork = %d, body=%s", resp.StatusCode, string(raw))
	}
	var forkResp struct {
		Conversation runtime.DurableConversationSummary `json:"conversation"`
		ParentID     string                             `json:"parentId"`
		ForkEntryID  string                             `json:"forkEntryId"`
	}
	if err := json.Unmarshal(raw, &forkResp); err != nil {
		t.Fatalf("decode fork response: %v", err)
	}
	if forkResp.Conversation.ID == "" || forkResp.ParentID != convID || forkResp.ForkEntryID != entry2.Entry.ID {
		t.Fatalf("unexpected fork response: %+v", forkResp)
	}

	// Append a divergent entry on the fork and verify parent is unaffected
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+forkResp.Conversation.ID+"/entries", map[string]string{
		"role": "user",
		"text": "Alternate branch prompt",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("append fork entry = %d, body=%s", resp.StatusCode, string(raw))
	}

	// Verify fork entries: entry1, entry2, divergent entry (not entry3)
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations/"+forkResp.Conversation.ID+"/entries", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET fork entries = %d, body=%s", resp.StatusCode, string(raw))
	}
	var forkEntries struct {
		Entries []runtime.DurableEntryView `json:"entries"`
		Count   int                        `json:"count"`
	}
	if err := json.Unmarshal(raw, &forkEntries); err != nil {
		t.Fatalf("decode fork entries: %v", err)
	}
	if forkEntries.Count != 3 ||
		forkEntries.Entries[0].ID != entry1.Entry.ID ||
		forkEntries.Entries[1].ID != entry2.Entry.ID ||
		forkEntries.Entries[2].Text != "Alternate branch prompt" {
		t.Fatalf("unexpected fork entries: %+v", forkEntries)
	}

	// Verify parent still has its original 3 entries
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations/"+convID+"/entries", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET parent entries = %d, body=%s", resp.StatusCode, string(raw))
	}
	var parentEntries struct {
		Entries []runtime.DurableEntryView `json:"entries"`
		Count   int                        `json:"count"`
	}
	if err := json.Unmarshal(raw, &parentEntries); err != nil {
		t.Fatalf("decode parent entries: %v", err)
	}
	if parentEntries.Count != 3 || parentEntries.Entries[2].Text != "Follow-up prompt" {
		t.Fatalf("parent conversation entries corrupted after fork: %+v", parentEntries)
	}
}

func TestM3DurableConversationRenameExportAndDelete(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "m3-durable-lifecycle", true)
	client := ts.Client()

	resp, raw := doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations", map[string]string{
		"title": "Before Rename",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST conversation = %d, body=%s", resp.StatusCode, string(raw))
	}
	var created struct {
		Conversation runtime.DurableConversationSummary `json:"conversation"`
	}
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	convID := created.Conversation.ID

	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/durable/conversations/"+convID+"/entries", map[string]string{
		"role": "user",
		"text": "Export this message",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("append entry = %d, body=%s", resp.StatusCode, string(raw))
	}

	// PATCH rename
	resp, raw = doJSONRequest(t, client, http.MethodPatch, ts.URL+"/api/durable/conversations/"+convID, map[string]string{
		"title": "After Rename",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH conversation = %d, body=%s", resp.StatusCode, string(raw))
	}
	var renamed struct {
		Conversation runtime.DurableConversationSummary `json:"conversation"`
	}
	if err := json.Unmarshal(raw, &renamed); err != nil {
		t.Fatalf("decode rename: %v", err)
	}
	if renamed.Conversation.Title != "After Rename" {
		t.Fatalf("expected title After Rename, got %q", renamed.Conversation.Title)
	}

	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations/"+convID+"/entries?limit=1", nil)
	var latest struct {
		Entries []runtime.DurableEntryView `json:"entries"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &latest) != nil || len(latest.Entries) != 1 || latest.Entries[0].Text != "Export this message" {
		t.Fatalf("latest message after rename = %d: %s", resp.StatusCode, raw)
	}

	// GET export markdown
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations/"+convID+"/export?format=md", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET export md = %d, body=%s", resp.StatusCode, string(raw))
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/markdown") {
		t.Fatalf("expected text/markdown Content-Type, got %q", resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(string(raw), "# After Rename") || !strings.Contains(string(raw), "Export this message") {
		t.Fatalf("unexpected md export body: %s", string(raw))
	}

	// GET export json
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations/"+convID+"/export?format=json", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET export json = %d, body=%s", resp.StatusCode, string(raw))
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("expected application/json Content-Type, got %q", resp.Header.Get("Content-Type"))
	}

	// DELETE conversation
	resp, raw = doJSONRequest(t, client, http.MethodDelete, ts.URL+"/api/durable/conversations/"+convID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE conversation = %d, body=%s", resp.StatusCode, string(raw))
	}
	var delResp struct {
		OK bool   `json:"ok"`
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &delResp); err != nil {
		t.Fatalf("decode delete: %v", err)
	}
	if !delResp.OK || delResp.ID != convID {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}

	// Verify deleted conversation is omitted from GET list
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET conversations = %d, body=%s", resp.StatusCode, string(raw))
	}
	var listResp struct {
		Conversations []runtime.DurableConversationSummary `json:"conversations"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	for _, c := range listResp.Conversations {
		if c.ID == convID {
			t.Fatalf("deleted conversation %s still returned in list", convID)
		}
	}
}

func TestM3WorkspaceSearchStatusAndFileDiff(t *testing.T) {
	ts, _, workDir := startM3TestServer(t, "m3-workspace-ops", true)
	client := ts.Client()

	if err := os.WriteFile(filepath.Join(workDir, "notes.txt"), []byte("pig-roam parity search target\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Search endpoint
	searchURL := ts.URL + "/api/workspace/search?q=parity&cwd=" + url.QueryEscape(workDir)
	resp, raw := doJSONRequest(t, client, http.MethodGet, searchURL, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspace/search = %d, body=%s", resp.StatusCode, string(raw))
	}
	var searchResp struct {
		CWD     string              `json:"cwd"`
		Query   string              `json:"query"`
		Matches []fleet.SearchMatch `json:"matches"`
	}
	if err := json.Unmarshal(raw, &searchResp); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if searchResp.Query != "parity" || len(searchResp.Matches) == 0 {
		t.Fatalf("unexpected search response: %+v", searchResp)
	}

	// Status endpoint (returns valid JSON even for non-git dir)
	statusURL := ts.URL + "/api/workspace/status?cwd=" + url.QueryEscape(workDir)
	resp, raw = doJSONRequest(t, client, http.MethodGet, statusURL, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspace/status = %d, body=%s", resp.StatusCode, string(raw))
	}
	var statusResp fleet.GitStatusResult
	if err := json.Unmarshal(raw, &statusResp); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if statusResp.Files == nil {
		t.Fatalf("expected non-nil files slice in status response")
	}

	// Diff endpoint with file filter
	diffURL := ts.URL + "/api/workspace/diff?cwd=" + url.QueryEscape(workDir) + "&file=notes.txt"
	resp, raw = doJSONRequest(t, client, http.MethodGet, diffURL, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspace/diff = %d, body=%s", resp.StatusCode, string(raw))
	}
}

func TestM3ThingsAndToolsPolicyAPI(t *testing.T) {
	ts, _, _ := startM3TestServer(t, "m3-things-tools", true)
	client := ts.Client()

	// GET /api/things seeds 5 defaults
	resp, raw := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/things", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/things = %d, body=%s", resp.StatusCode, string(raw))
	}
	var listResp struct {
		Things []runtime.WorkspaceThing `json:"things"`
	}
	if err := json.Unmarshal(raw, &listResp); err != nil {
		t.Fatalf("decode things: %v", err)
	}
	// 5 default workspace surfaces + the 11 things seeded in Global.
	if len(listResp.Things) != 16 {
		t.Fatalf("expected 16 default things (5 defaults + 11 in Global), got %d", len(listResp.Things))
	}

	// POST /api/things
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/things", map[string]any{
		"name":        "Roadmap",
		"kind":        "docs.roadmap",
		"route":       "notes",
		"description": "Release milestones",
		"pinned":      true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/things = %d, body=%s", resp.StatusCode, string(raw))
	}
	var createResp struct {
		Thing  runtime.WorkspaceThing   `json:"thing"`
		Things []runtime.WorkspaceThing `json:"things"`
	}
	if err := json.Unmarshal(raw, &createResp); err != nil {
		t.Fatalf("decode create thing: %v", err)
	}
	if createResp.Thing.ID == "" || len(createResp.Things) != 17 {
		t.Fatalf("unexpected create thing response: %+v", createResp)
	}

	// PATCH /api/things/{id}
	resp, raw = doJSONRequest(t, client, http.MethodPatch, ts.URL+"/api/things/"+createResp.Thing.ID, map[string]any{
		"name":   "Q4 Roadmap",
		"pinned": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /api/things = %d, body=%s", resp.StatusCode, string(raw))
	}
	var patchResp struct {
		Thing runtime.WorkspaceThing `json:"thing"`
	}
	if err := json.Unmarshal(raw, &patchResp); err != nil {
		t.Fatalf("decode patch thing: %v", err)
	}
	if patchResp.Thing.Name != "Q4 Roadmap" || patchResp.Thing.Pinned {
		t.Fatalf("unexpected patched thing: %+v", patchResp.Thing)
	}

	// DELETE /api/things/{id}
	resp, raw = doJSONRequest(t, client, http.MethodDelete, ts.URL+"/api/things/"+createResp.Thing.ID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/things = %d, body=%s", resp.StatusCode, string(raw))
	}

	// GET /api/tools defaults to all true
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/tools", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/tools = %d, body=%s", resp.StatusCode, string(raw))
	}
	var toolsResp struct {
		Ticks runtime.ToolsPolicy `json:"ticks"`
	}
	if err := json.Unmarshal(raw, &toolsResp); err != nil {
		t.Fatalf("decode tools: %v", err)
	}
	if !toolsResp.Ticks.Read || !toolsResp.Ticks.Write || !toolsResp.Ticks.Edit || !toolsResp.Ticks.Bash || !toolsResp.Ticks.MCP {
		t.Fatalf("expected all tools enabled by default, got %+v", toolsResp.Ticks)
	}

	// PUT /api/tools
	resp, raw = doJSONRequest(t, client, http.MethodPut, ts.URL+"/api/tools", map[string]any{
		"ticks": map[string]bool{
			"bash": false,
			"mcp":  false,
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/tools = %d, body=%s", resp.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, &toolsResp); err != nil {
		t.Fatalf("decode updated tools: %v", err)
	}
	if toolsResp.Ticks.Bash || toolsResp.Ticks.MCP || !toolsResp.Ticks.Read || !toolsResp.Ticks.Write || !toolsResp.Ticks.Edit {
		t.Fatalf("unexpected updated tools policy: %+v", toolsResp.Ticks)
	}
}

func TestM5WorkspaceSwitchAndRecentPersistence(t *testing.T) {
	ts, rt, workDir := startM3TestServer(t, "m5-workspace-recent", true)
	client := ts.Client()

	type workspaceResp struct {
		CWD    string                    `json:"cwd"`
		Recent []runtime.RecentWorkspace `json:"recent"`
	}

	// 1. Initial GET /api/workspace/recent includes active CWD
	resp, raw := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/workspace/recent", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspace/recent = %d, body=%s", resp.StatusCode, string(raw))
	}
	var got workspaceResp
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode recent: %v", err)
	}
	if got.CWD != workDir {
		t.Fatalf("initial cwd = %q, want %q", got.CWD, workDir)
	}
	if len(got.Recent) == 0 || got.Recent[0].Path != workDir {
		t.Fatalf("expected initial workDir in recent list, got %+v", got.Recent)
	}

	// 2. POST /api/workspace/select with non-existent path and regular file returns 400
	missingDir := filepath.Join(resolvedFolder(t.TempDir()), "does-not-exist")
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/workspace/select", map[string]string{
		"path": missingDir,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /api/workspace/select missing dir = %d, want 400 (body=%s)", resp.StatusCode, string(raw))
	}

	regularFile := filepath.Join(workDir, "plain.txt")
	if err := os.WriteFile(regularFile, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/workspace/select", map[string]string{
		"path": regularFile,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("POST /api/workspace/select file = %d, want 400 (body=%s)", resp.StatusCode, string(raw))
	}

	// 3. POST /api/workspace/select with valid directories updates active CWD & MRU persistence
	wsA := filepath.Join(resolvedFolder(t.TempDir()), "alpha-repo")
	wsB := filepath.Join(resolvedFolder(t.TempDir()), "beta-repo")
	if err := os.MkdirAll(wsA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wsB, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsB, "beta_marker.txt"), []byte("beta\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/workspace/select", map[string]string{
		"path": wsA,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/workspace/select wsA = %d, body=%s", resp.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode select wsA: %v", err)
	}
	if got.CWD != wsA || len(got.Recent) == 0 || got.Recent[0].Path != wsA || got.Recent[0].Name != "alpha-repo" {
		t.Fatalf("unexpected select wsA response: %+v", got)
	}

	resp, raw = doJSONRequest(t, client, http.MethodPost, ts.URL+"/api/workspace/select", map[string]string{
		"path": wsB,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/workspace/select wsB = %d, body=%s", resp.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode select wsB: %v", err)
	}
	if got.CWD != wsB || len(got.Recent) < 2 || got.Recent[0].Path != wsB || got.Recent[1].Path != wsA {
		t.Fatalf("expected MRU order [wsB, wsA], got %+v", got)
	}

	// Verify /api/health, /api/runtime, /api/sessions, and /api/workspace/files reflect new active CWD
	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health = %d, body=%s", resp.StatusCode, string(raw))
	}
	var healthResp struct {
		CWD string `json:"cwd"`
	}
	if err := json.Unmarshal(raw, &healthResp); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if healthResp.CWD != wsB {
		t.Fatalf("/api/health cwd = %q, want %q", healthResp.CWD, wsB)
	}

	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/runtime", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/runtime = %d, body=%s", resp.StatusCode, string(raw))
	}
	var runtimeResp runtime.RuntimeStatus
	if err := json.Unmarshal(raw, &runtimeResp); err != nil {
		t.Fatalf("decode runtime: %v", err)
	}
	if runtimeResp.CWD != wsB {
		t.Fatalf("/api/runtime cwd = %q, want %q", runtimeResp.CWD, wsB)
	}

	resp, raw = doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/workspace/files", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/workspace/files = %d, body=%s", resp.StatusCode, string(raw))
	}
	var filesResp struct {
		CWD   string            `json:"cwd"`
		Files []fleet.FileEntry `json:"files"`
	}
	if err := json.Unmarshal(raw, &filesResp); err != nil {
		t.Fatalf("decode files: %v", err)
	}
	if filesResp.CWD != wsB || len(filesResp.Files) == 0 {
		t.Fatalf("/api/workspace/files cwd = %q, files = %+v, want cwd=%q", filesResp.CWD, filesResp.Files, wsB)
	}

	// Verify persistence file exists in dataDir
	recentFile := filepath.Join(rt.Status().DataDir, "recent_workspaces.json")
	if _, err := os.Stat(recentFile); err != nil {
		t.Fatalf("expected persisted recent_workspaces.json at %s: %v", recentFile, err)
	}

	// 4. DELETE /api/workspace/recent?path=... removes entry from MRU
	delURL := ts.URL + "/api/workspace/recent?path=" + url.QueryEscape(wsA)
	resp, raw = doJSONRequest(t, client, http.MethodDelete, delURL, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/workspace/recent = %d, body=%s", resp.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode delete recent: %v", err)
	}
	if got.CWD != wsB {
		t.Fatalf("cwd after delete = %q, want %q", got.CWD, wsB)
	}
	for _, item := range got.Recent {
		if item.Path == wsA {
			t.Fatalf("expected %q to be removed from recent list, got %+v", wsA, got.Recent)
		}
	}
}

func TestMinimalModeDisablesAdditiveServerOps(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	workDir := t.TempDir()
	homeDir := t.TempDir()

	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "minimal-server-ops",
		DataDir:      filepath.Join(t.TempDir(), "instance"),
		HomeDir:      homeDir,
		CWD:          workDir,
		DisableChord: true,
		Minimal:      true,
	})
	if err != nil {
		t.Fatalf("runtime.Start(minimal): %v", err)
	}
	defer func() { _ = rt.Close(context.Background()) }()

	srv, err := New(Config{
		Host:    "127.0.0.1",
		Port:    0,
		CWD:     workDir,
		HomeDir: homeDir,
		Runtime: rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()

	// Core health endpoint still works.
	resp, raw := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/health in minimal mode = %d, body=%s", resp.StatusCode, string(raw))
	}

	// Additive workspace switcher & git workbench routes must not be mounted in minimal mode.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/workspace/diff", nil},
		{http.MethodGet, "/api/workspace/status", nil},
		{http.MethodGet, "/api/workspace/search?q=test", nil},
		{http.MethodGet, "/api/workspace/recent", nil},
		{http.MethodPost, "/api/workspace/select", map[string]string{"path": workDir}},
		{http.MethodGet, "/api/workspace/git/log", nil},
		{http.MethodPost, "/api/workspace/git/stage", map[string]string{"path": ""}},
		{http.MethodPost, "/api/workspace/git/unstage", map[string]string{"path": ""}},
		{http.MethodPost, "/api/workspace/git/commit", map[string]string{"message": "test"}},
		{http.MethodPost, "/api/workspace/git/discard", map[string]string{"path": "a.txt"}},
	} {
		r, _ := doJSONRequest(t, client, tc.method, ts.URL+tc.path, tc.body)
		// Unregistered routes fall through to "/" (handleIndex) or 404; verify it is not serving JSON API 200.
		if ct := r.Header.Get("Content-Type"); strings.Contains(ct, "application/json") && r.StatusCode == http.StatusOK {
			t.Errorf("minimal mode unexpectedly served %s %s as JSON 200", tc.method, tc.path)
		}
	}

	// Durable export endpoint must return 404 in minimal mode.
	r, _ := doJSONRequest(t, client, http.MethodGet, ts.URL+"/api/durable/conversations/nonexistent/export?format=md", nil)
	if r.StatusCode != http.StatusNotFound {
		t.Errorf("minimal mode GET .../export = %d, want 404", r.StatusCode)
	}
}
