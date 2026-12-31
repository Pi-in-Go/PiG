package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/roamharness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/runtime"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/secrets"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
)

func TestSlice8AllWave8PackagesWiredAndHardened(t *testing.T) {
	// Plant synthetic secret canary env vars to verify zero env/secret leakage in Slice 8 routes.
	const (
		canaryOpenAI    = "sk-canary-openai-secret-99182"
		canaryAnthropic = "sk-ant-canary-secret-44109"
	)
	t.Setenv("OPENAI_API_KEY", canaryOpenAI)
	t.Setenv("ANTHROPIC_API_KEY", canaryAnthropic)

	srv, err := New(Config{
		Host:        "127.0.0.1",
		Port:        0,
		AllowRemote: true,
		CWD:         t.TempDir(),
		HomeDir:     t.TempDir(),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()
	baseURL := "http://127.0.0.1:8080"

	checkNoSecrets := func(t *testing.T, route, body string) {
		t.Helper()
		for _, secret := range []string{canaryOpenAI, canaryAnthropic, "99182", "44109"} {
			if strings.Contains(body, secret) {
				t.Fatalf("%s leaked canary secret %q: %s", route, secret, body)
			}
		}
	}

	// 1. GET /api/p4/things/summary (AudienceSignedIn)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/things/summary?label=Project&kinds=pi.things.workspace,pi.sessions.session", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/things/summary = %d body=%s", rec.Code, rec.Body.String())
	}
	var thingsResp struct {
		Plugin           string `json:"plugin"`
		ManageCount      int    `json:"manageCount"`
		PageMessageCount int    `json:"pageMessageCount"`
		Rungs            []any  `json:"rungs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &thingsResp); err != nil {
		t.Fatalf("unmarshal things summary: %v", err)
	}
	if thingsResp.Plugin != "pi.things" || thingsResp.ManageCount != 5 || len(thingsResp.Rungs) != 4 || thingsResp.PageMessageCount == 0 {
		t.Fatalf("unexpected things summary: %+v", thingsResp)
	}

	// 2. GET /api/p4/api-v1/info (AudienceSignedIn)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/api-v1/info?width=600&view=things.what&folder=/repo", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/api-v1/info = %d body=%s", rec.Code, rec.Body.String())
	}
	var apiResp struct {
		APIName              string `json:"apiName"`
		APIVersion           string `json:"apiVersion"`
		IsNarrowViewport     bool   `json:"isNarrowViewport"`
		ViewIDValid          bool   `json:"viewIDValid"`
		FolderPathValid      bool   `json:"folderPathValid"`
		BuiltInProviderCount int    `json:"builtInProviderCount"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &apiResp); err != nil {
		t.Fatalf("unmarshal api-v1 info: %v", err)
	}
	if apiResp.APIName != "@earendil-works/p4" || apiResp.APIVersion != "v1" || !apiResp.IsNarrowViewport || !apiResp.ViewIDValid || !apiResp.FolderPathValid || apiResp.BuiltInProviderCount == 0 {
		t.Fatalf("unexpected api-v1 info: %+v", apiResp)
	}
	// Invalid width rejected with 400.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/api-v1/info?width=-5", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/p4/api-v1/info invalid width = %d, want 400", rec.Code)
	}

	// 3. GET /api/p4/core/daemons (AudienceOwner)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/core/daemons", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/core/daemons = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoSecrets(t, "/api/p4/core/daemons", rec.Body.String())
	var coreResp struct {
		InstallableCount int      `json:"installableCount"`
		CodingTools      []string `json:"codingTools"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &coreResp); err != nil {
		t.Fatalf("unmarshal core daemons: %v", err)
	}
	if coreResp.InstallableCount != 8 || len(coreResp.CodingTools) != 4 {
		t.Fatalf("unexpected core daemons: %+v", coreResp)
	}

	// 4. GET /api/p4/harness/tools (AudienceOwner)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/harness/tools?allow=read,bash&checkTool=read", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/harness/tools = %d body=%s", rec.Code, rec.Body.String())
	}
	var harnessResp struct {
		Plugin               string   `json:"plugin"`
		ReplyTool            string   `json:"replyTool"`
		SubagentTool         string   `json:"subagentTool"`
		AllowedCleared       bool     `json:"allowedCleared"`
		AllowedToolNames     []string `json:"allowedToolNames"`
		CheckedToolRefusal   string   `json:"checkedToolRefusal"`
		ReplyExtensionActive bool     `json:"replyExtensionActive"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &harnessResp); err != nil {
		t.Fatalf("unmarshal harness tools: %v", err)
	}
	if harnessResp.Plugin != "p4.harness" || harnessResp.ReplyTool != "reply" || harnessResp.SubagentTool != "subagent" || harnessResp.AllowedCleared || harnessResp.ReplyExtensionActive || len(harnessResp.AllowedToolNames) != 0 || harnessResp.CheckedToolRefusal != "" {
		t.Fatalf("unexpected harness tools: %+v", harnessResp)
	}

	// 5. GET & POST /api/p4/sessions/naming (AudienceOwner, guardMutation on POST)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/sessions/naming?said=Hello%20%20world&attention=working&ageMs=120000", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/sessions/naming = %d body=%s", rec.Code, rec.Body.String())
	}
	var namingGet struct {
		Plugin     string `json:"plugin"`
		Name       string `json:"name"`
		Status     string `json:"status"`
		HasTimeAgo bool   `json:"hasTimeAgo"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &namingGet); err != nil {
		t.Fatalf("unmarshal sessions naming GET: %v", err)
	}
	if namingGet.Plugin != "pi.sessions" || namingGet.Name != "Hello world" || namingGet.Status != "working" || !namingGet.HasTimeAgo {
		t.Fatalf("unexpected sessions naming GET: %+v", namingGet)
	}

	readAt := int64(1000)
	answeredAt := int64(2000)
	ageMs := int64(60000)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/sessions/naming", map[string]any{
		"said":       "  Fix\tbuild\nnow  ",
		"readAt":     readAt,
		"answeredAt": answeredAt,
		"ageMs":      ageMs,
		"locale":     "en",
	}, baseURL))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/p4/sessions/naming = %d body=%s", rec.Code, rec.Body.String())
	}
	var namingPost struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &namingPost); err != nil {
		t.Fatalf("unmarshal sessions naming POST: %v", err)
	}
	if namingPost.Name != "Fix build now" || namingPost.Status != "unread" {
		t.Fatalf("unexpected sessions naming POST: %+v", namingPost)
	}
	// Empty said -> 400; foreign Origin -> 403.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/sessions/naming", map[string]any{"said": "   "}, baseURL))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty said POST /api/p4/sessions/naming = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, postLoopbackJSON(baseURL, "/api/p4/sessions/naming", map[string]any{"said": "hello"}, "https://evil.example"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign Origin POST /api/p4/sessions/naming = %d, want 403", rec.Code)
	}

	// 6. GET /api/p4/providers/offers (AudienceOwner)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/providers/offers?q=claude", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/providers/offers = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoSecrets(t, "/api/p4/providers/offers", rec.Body.String())
	var provRaw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &provRaw); err != nil {
		t.Fatalf("unmarshal providers offers raw: %v", err)
	}
	for _, forbiddenKey := range []string{"sampleOffersMatch", "offersMatch", "offers"} {
		if _, exists := provRaw[forbiddenKey]; exists {
			t.Fatalf("GET /api/p4/providers/offers must not emit %q: %s", forbiddenKey, rec.Body.String())
		}
	}
	var provResp struct {
		Plugin             string `json:"plugin"`
		BuiltInCount       int    `json:"builtInCount"`
		FilteredRowCount   int    `json:"filteredRowCount"`
		FilteredModelCount int    `json:"filteredModelCount"`
		SecretsIncluded    bool   `json:"secretsIncluded"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &provResp); err != nil {
		t.Fatalf("unmarshal providers offers: %v", err)
	}
	if provResp.Plugin != "pi.providers" || provResp.BuiltInCount != 43 || provResp.FilteredRowCount != 1 || provResp.FilteredModelCount == 0 || provResp.SecretsIncluded {
		t.Fatalf("unexpected providers offers: %+v", provResp)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/providers/offers?q=nonexistent-model-xyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/providers/offers (miss) = %d body=%s", rec.Code, rec.Body.String())
	}
	provResp = struct {
		Plugin             string `json:"plugin"`
		BuiltInCount       int    `json:"builtInCount"`
		FilteredRowCount   int    `json:"filteredRowCount"`
		FilteredModelCount int    `json:"filteredModelCount"`
		SecretsIncluded    bool   `json:"secretsIncluded"`
	}{}
	if err := json.Unmarshal(rec.Body.Bytes(), &provResp); err != nil {
		t.Fatalf("unmarshal providers offers miss: %v", err)
	}
	if provResp.FilteredRowCount != 0 || provResp.FilteredModelCount != 0 {
		t.Fatalf("expected zero matches for absent query, got %+v", provResp)
	}

	// 7. GET /api/p4/secrets/vault-selection (AudienceOwner) without attached runtime
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/secrets/vault-selection", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/secrets/vault-selection = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoSecrets(t, "/api/p4/secrets/vault-selection", rec.Body.String())
	if strings.Contains(rec.Body.String(), "default-file-vault") {
		t.Fatalf("GET /api/p4/secrets/vault-selection leaked fictitious vault name: %s", rec.Body.String())
	}
	var secRaw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &secRaw); err != nil {
		t.Fatalf("unmarshal secrets vault-selection raw: %v", err)
	}
	for _, forbiddenKey := range []string{"migrationActive", "selectionValid"} {
		if _, exists := secRaw[forbiddenKey]; exists {
			t.Fatalf("GET /api/p4/secrets/vault-selection must not emit %q: %s", forbiddenKey, rec.Body.String())
		}
	}
	var secResp struct {
		Plugin              string `json:"plugin"`
		SelectionAvailable  bool   `json:"selectionAvailable"`
		KeyPresent          bool   `json:"keyPresent"`
		PrimaryVaultName    string `json:"primaryVaultName"`
		SecretValuesExposed bool   `json:"secretValuesExposed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &secResp); err != nil {
		t.Fatalf("unmarshal secrets vault-selection: %v", err)
	}
	if secResp.Plugin != "pi.secrets" || secResp.SelectionAvailable || secResp.KeyPresent || secResp.PrimaryVaultName != "" || secResp.SecretValuesExposed {
		t.Fatalf("unexpected secrets vault-selection without runtime: %+v", secResp)
	}

	// 8. GET /api/p4/host-bridge/spec (AudienceSignedIn)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/host-bridge/spec?routeKey=/w/pi/view/things.what", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/host-bridge/spec = %d body=%s", rec.Code, rec.Body.String())
	}
	var hbResp struct {
		Plugin           string `json:"plugin"`
		Spec             string `json:"spec"`
		HostMessageCount int    `json:"hostMessageCount"`
		PageMessageCount int    `json:"pageMessageCount"`
		RouteKeyCount    int    `json:"routeKeyCount"`
		TraceCount       int    `json:"traceCount"`
		WindowTraceCount int    `json:"windowTraceCount"`
		RouteKeyValid    bool   `json:"routeKeyValid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &hbResp); err != nil {
		t.Fatalf("unmarshal host-bridge spec: %v", err)
	}
	if hbResp.Plugin != "pi.host-bridge" || hbResp.Spec != "ERNDL-1474" || hbResp.HostMessageCount != 38 || hbResp.PageMessageCount != 50 || hbResp.RouteKeyCount != 19 || hbResp.TraceCount != 21 || hbResp.WindowTraceCount != 47 || !hbResp.RouteKeyValid {
		t.Fatalf("unexpected host-bridge spec: %+v", hbResp)
	}

	// 9. GET /api/p4/environments/local (AudienceOwner)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/environments/local", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/environments/local = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoSecrets(t, "/api/p4/environments/local", rec.Body.String())
	var envResp struct {
		Plugin         string `json:"plugin"`
		ThisDeviceKind string `json:"thisDeviceKind"`
		LocalModeValid bool   `json:"localModeValid"`
		EnvVarsDumped  bool   `json:"envVarsDumped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envResp); err != nil {
		t.Fatalf("unmarshal environments local: %v", err)
	}
	if envResp.Plugin != "pi.environments" || envResp.ThisDeviceKind != "pi.environments.this-device" || !envResp.LocalModeValid || envResp.EnvVarsDumped {
		t.Fatalf("unexpected environments local: %+v", envResp)
	}

	// 10. GET /api/p4/backup/commands (AudienceOwner)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/backup/commands", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/backup/commands = %d body=%s", rec.Code, rec.Body.String())
	}
	var bkpResp struct {
		Plugin       string   `json:"plugin"`
		CommandCount int      `json:"commandCount"`
		Commands     []string `json:"commands"`
		ChunkBytes   int      `json:"chunkBytes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bkpResp); err != nil {
		t.Fatalf("unmarshal backup commands: %v", err)
	}
	if bkpResp.Plugin != "pi.backup" || bkpResp.CommandCount != 3 || bkpResp.ChunkBytes != 1024*1024 {
		t.Fatalf("unexpected backup commands: %+v", bkpResp)
	}

	// 11. GET /api/p4/subagents/tasks (AudienceOwner) without attached runtime
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/subagents/tasks", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/subagents/tasks = %d body=%s", rec.Code, rec.Body.String())
	}
	var subResp struct {
		Plugin            string `json:"plugin"`
		ToolName          string `json:"toolName"`
		MainSender        string `json:"mainSender"`
		ToolsKindName     string `json:"toolsKindName"`
		MessageCount      int    `json:"messageCount"`
		SessionAvailable  bool   `json:"sessionAvailable"`
		TaskCount         int    `json:"taskCount"`
		LiveTaskCount     int    `json:"liveTaskCount"`
		SubagentTaskCount int    `json:"subagentTaskCount"`
		NamedCount        int    `json:"namedCount"`
		Tasks             []any  `json:"tasks"`
		Callers           []any  `json:"callers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &subResp); err != nil {
		t.Fatalf("unmarshal subagents tasks: %v", err)
	}
	if subResp.Plugin != "pi.subagents" || subResp.ToolName != "subagent" || subResp.MainSender != "main" || subResp.ToolsKindName != "pi.subagents.tools" || subResp.MessageCount != 35 || subResp.SessionAvailable || subResp.TaskCount != 0 || subResp.LiveTaskCount != 0 || subResp.SubagentTaskCount != 0 || subResp.NamedCount != 0 || len(subResp.Tasks) != 0 || len(subResp.Callers) != 0 {
		t.Fatalf("unexpected subagents tasks: %+v", subResp)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/subagents/tasks?conversationId=invalid", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/p4/subagents/tasks invalid conversationId = %d, want 400", rec.Code)
	}

	// 12. GET /api/p4/sign-in/summary (AudienceSignedIn) without attached runtime
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/sign-in/summary", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/sign-in/summary = %d body=%s", rec.Code, rec.Body.String())
	}
	checkNoSecrets(t, "/api/p4/sign-in/summary", rec.Body.String())
	var signInResp struct {
		Plugin        string `json:"plugin"`
		Available     bool   `json:"available"`
		Scope         string `json:"scope"`
		CountedPeople int    `json:"countedPeople"`
		ActiveSignIns int    `json:"activeSignIns"`
		TokensExposed bool   `json:"tokensExposed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &signInResp); err != nil {
		t.Fatalf("unmarshal sign-in summary: %v", err)
	}
	if signInResp.Plugin != "pi.sign-in" || signInResp.Available || signInResp.Scope != "unavailable" || signInResp.CountedPeople != 0 || signInResp.ActiveSignIns != 0 || signInResp.TokensExposed {
		t.Fatalf("unexpected sign-in summary: %+v", signInResp)
	}

	// 13. Remote unauthenticated requests rejected with 401 across ALL Slice 8 routes.
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/p4/things/summary"},
		{http.MethodGet, "/api/p4/api-v1/info"},
		{http.MethodGet, "/api/p4/core/daemons"},
		{http.MethodGet, "/api/p4/harness/tools"},
		{http.MethodGet, "/api/p4/sessions/naming"},
		{http.MethodPost, "/api/p4/sessions/naming"},
		{http.MethodGet, "/api/p4/providers/offers"},
		{http.MethodGet, "/api/p4/secrets/vault-selection"},
		{http.MethodGet, "/api/p4/host-bridge/spec"},
		{http.MethodGet, "/api/p4/environments/local"},
		{http.MethodGet, "/api/p4/backup/commands"},
		{http.MethodGet, "/api/p4/subagents/tasks"},
		{http.MethodGet, "/api/p4/sign-in/summary"},
	}
	for _, rt := range routes {
		rec = httptest.NewRecorder()
		req := httptest.NewRequest(rt.method, baseURL+rt.path, nil)
		req.RemoteAddr = "198.51.100.10:50000"
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("remote unauth %s %s = %d, want 401", rt.method, rt.path, rec.Code)
		}
	}
}

func TestCLIExtensionsDiagnosticsEndpoints(t *testing.T) {
	home := t.TempDir()
	extDir := filepath.Join(home, ".pig", "agent", "extensions")
	if err := os.MkdirAll(extDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extDir, "pig-fold.ts"), []byte("// fold\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIG_CODING_AGENT_DIR", "")
	t.Setenv("PI_CODING_AGENT_DIR", "")

	check := func(t *testing.T, allow bool, wantActive []string) {
		t.Helper()
		srv, err := New(Config{
			CWD:                    t.TempDir(),
			HomeDir:                home,
			AllowUserCLIExtensions: allow,
		})
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		for _, ep := range []string{"/api/fleet", "/api/p4/harness/tools"} {
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, newLoopbackRequest(http.MethodGet, ep, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d body=%s", ep, rec.Code, rec.Body.String())
			}
			var payload struct {
				CLIExtensions struct {
					AllowUserCLIExtensions bool     `json:"allowUserCliExtensions"`
					Isolated               bool     `json:"isolated"`
					ExtensionsDir          string   `json:"extensionsDir"`
					ActiveExtensions       []string `json:"activeExtensions"`
				} `json:"cliExtensions"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("unmarshal %s: %v", ep, err)
			}
			ce := payload.CLIExtensions
			if ce.AllowUserCLIExtensions != allow || ce.Isolated != !allow {
				t.Fatalf("%s cliExtensions = %+v, want allow=%v isolated=%v", ep, ce, allow, !allow)
			}
			if len(ce.ActiveExtensions) != len(wantActive) {
				t.Fatalf("%s activeExtensions = %+v, want %+v", ep, ce.ActiveExtensions, wantActive)
			}
			for i := range wantActive {
				if ce.ActiveExtensions[i] != wantActive[i] {
					t.Fatalf("%s activeExtensions[%d] = %q, want %q", ep, i, ce.ActiveExtensions[i], wantActive[i])
				}
			}
		}
	}

	t.Run("default isolates user CLI extensions", func(t *testing.T) {
		check(t, false, nil)
	})
	t.Run("opt-in exposes active user CLI extensions", func(t *testing.T) {
		check(t, true, []string{"pig-fold.ts"})
	})
}

func TestP4HarnessToolsReflectsLiveDurableRegistry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	reg := durableharness.CreateRegistry()
	baseExt := &durable.Extension{
		Name: "custom.base",
		Tools: []*durable.ToolRegistration{
			roamharness.InstalledTool(roamharness.HarnessTool{Direct: true, ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "read"}}}),
			roamharness.InstalledTool(roamharness.HarnessTool{Direct: true, ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "write"}}}),
			roamharness.InstalledTool(roamharness.HarnessTool{Direct: true, Scope: "main", ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "admin_only"}}}),
		},
	}
	if err := reg.Install(baseExt); err != nil {
		t.Fatalf("install baseExt: %v", err)
	}

	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	rt, err := runtime.Start(ctx, runtime.Options{
		Name: "harness-tools-live", IsolatedRoot: root, CWD: work, DisableChord: true,
		Harness: durableharness.HarnessOptions{Registry: reg},
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	})

	srv, err := New(Config{Host: "127.0.0.1", Port: 0, CWD: work, IsolatedRoot: root, Runtime: rt})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	type payload struct {
		AllowedCleared       bool     `json:"allowedCleared"`
		AllowedCodemode      bool     `json:"allowedCodemode"`
		AllowedToolNames     []string `json:"allowedToolNames"`
		ReplyExtensionActive bool     `json:"replyExtensionActive"`
	}
	assertQuery := func(t *testing.T, target string, wantCleared, wantCM, wantReply bool, wantTools []string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d body=%s", target, rec.Code, rec.Body.String())
		}
		var got payload
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal %s: %v", target, err)
		}
		if got.AllowedCleared != wantCleared || got.AllowedCodemode != wantCM || got.ReplyExtensionActive != wantReply || !slices.Equal(got.AllowedToolNames, wantTools) {
			t.Fatalf("GET %s = %+v, want cleared=%v codemode=%v reply=%v tools=%v", target, got, wantCleared, wantCM, wantReply, wantTools)
		}
	}

	// 1. Initial state: read & write exposed, main-only admin_only excluded, no codemode/reply/bash.
	assertQuery(t, "/api/p4/harness/tools", true, false, false, []string{"read", "write"})
	assertQuery(t, "/api/p4/harness/tools?allow=read,bash,admin_only", false, false, false, []string{"read"})

	// 2. Live add: extra direct tool, namespaced deferred+direct tools, codemode, and reply extension.
	extraExt := &durable.Extension{
		Name:  "custom.extra",
		Tools: []*durable.ToolRegistration{roamharness.InstalledTool(roamharness.HarnessTool{Direct: true, ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "grep"}}})},
	}
	notesExt := &durable.Extension{
		Name:      "p4.notes",
		Namespace: &durable.ToolNamespace{Name: "p4__notes__notes", Description: "Notes."},
		Tools: []*durable.ToolRegistration{
			roamharness.InstalledTool(roamharness.HarnessTool{ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "p4__notes__notes__add"}}}),
			roamharness.InstalledTool(roamharness.HarnessTool{Direct: true, ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "handoff"}}}),
		},
	}
	modelsFalse := false
	cmExt := durablecodemode.CreateExtension(durablecodemode.ToolOptions{Models: &modelsFalse})
	replyExt := roamharness.ReplyExtension("conv-live", map[string]any{"type": "object"})
	for _, ext := range []*durable.Extension{extraExt, notesExt, cmExt, replyExt} {
		if err := reg.Install(ext); err != nil {
			t.Fatalf("install %s: %v", ext.Name, err)
		}
	}
	assertQuery(t, "/api/p4/harness/tools", true, true, true, []string{"read", "write", "grep", "p4__notes__notes__add", "handoff", durablecodemode.ToolName, roamharness.ReplyTool})
	assertQuery(t, "/api/p4/harness/tools?allow=", false, false, true, []string{roamharness.ReplyTool})
	assertQuery(t, "/api/p4/harness/tools?allow=grep,p4__notes__notes", false, true, true, []string{"grep", "p4__notes__notes__add", durablecodemode.ToolName, roamharness.ReplyTool})

	// 3. Live remove: uninstalled tools, codemode, and reply extension disappear immediately.
	reg.Uninstall(extraExt)
	reg.Uninstall(cmExt)
	reg.Uninstall(replyExt)
	assertQuery(t, "/api/p4/harness/tools", true, false, false, []string{"read", "write", "p4__notes__notes__add", "handoff"})
	assertQuery(t, "/api/p4/harness/tools?allow=read,grep", false, false, false, []string{"read"})
}

func TestP4SecretsVaultSelectionRealVaultStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	root := t.TempDir()
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	rt, err := runtime.Start(ctx, runtime.Options{
		Name:         "vault-selection-real-status",
		IsolatedRoot: root,
		CWD:          work,
		DisableChord: true,
	})
	if err != nil {
		t.Fatalf("runtime.Start: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer closeCancel()
		_ = rt.Close(closeCtx)
	})

	srv, err := New(Config{
		Host:         "127.0.0.1",
		Port:         0,
		AllowRemote:  true,
		CWD:          work,
		HomeDir:      t.TempDir(),
		IsolatedRoot: root,
		Runtime:      rt,
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	h := srv.Handler()

	type vaultSelectionResp struct {
		Plugin              string `json:"plugin"`
		SelectionAvailable  bool   `json:"selectionAvailable"`
		KeyPresent          bool   `json:"keyPresent"`
		PrimaryVaultName    string `json:"primaryVaultName"`
		SecretValuesExposed bool   `json:"secretValuesExposed"`
	}

	keyPath := secrets.FileVaultKeyPath(rt.DataDir(), secrets.DefaultVaultThingID)
	sqlitePath := filepath.Join(rt.DataDir(), "secrets.sqlite")

	// 1. Before the vault is opened: unavailable, read-only, zero opportunistic provisioning.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/secrets/vault-selection", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/secrets/vault-selection (unopened) = %d body=%s", rec.Code, rec.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("unmarshal raw: %v", err)
	}
	for _, forbiddenKey := range []string{"migrationActive", "selectionValid"} {
		if _, exists := raw[forbiddenKey]; exists {
			t.Fatalf("must not emit %q: %s", forbiddenKey, rec.Body.String())
		}
	}
	var got vaultSelectionResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal unopened: %v", err)
	}
	if got.Plugin != "pi.secrets" || got.SelectionAvailable || got.KeyPresent || got.PrimaryVaultName != "" || got.SecretValuesExposed {
		t.Fatalf("unexpected unopened vault-selection: %+v", got)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("vault-selection opportunistically provisioned key file %s (stat err=%v)", keyPath, err)
	}
	if _, err := os.Stat(sqlitePath); !os.IsNotExist(err) {
		t.Fatalf("vault-selection opportunistically created %s (stat err=%v)", sqlitePath, err)
	}

	// 2. Open vault with a synthetic canary secret -> open primary ID and key presence reported, no secret leaked.
	const (
		canaryKey   = "SYNTHETIC_VAULT_CANARY_KEY"
		canaryValue = "sk-synthetic-vault-canary-77231"
	)
	if _, err := rt.SetSecret(canaryKey, canaryValue); err != nil {
		t.Fatalf("SetSecret: %v", err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/secrets/vault-selection", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/secrets/vault-selection (open) = %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, forbidden := range []string{canaryKey, canaryValue, "77231", "default-file-vault", "migrationActive", "selectionValid"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("vault-selection response leaked forbidden token %q: %s", forbidden, body)
		}
	}
	got = vaultSelectionResp{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal open: %v", err)
	}
	if got.Plugin != "pi.secrets" || !got.SelectionAvailable || !got.KeyPresent || got.PrimaryVaultName != string(secrets.DefaultVaultThingID) || got.SecretValuesExposed {
		t.Fatalf("unexpected open vault-selection: %+v", got)
	}

	// 3. Missing key file while vault is open -> metadata-only keyPresent=false, no opportunistic re-provisioning.
	if err := os.Remove(keyPath); err != nil {
		t.Fatalf("remove key file: %v", err)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/secrets/vault-selection", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/secrets/vault-selection (missing key) = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), keyPath) || strings.Contains(rec.Body.String(), canaryValue) {
		t.Fatalf("response leaked path or secret: %s", rec.Body.String())
	}
	got = vaultSelectionResp{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal missing key: %v", err)
	}
	if !got.SelectionAvailable || got.KeyPresent || got.PrimaryVaultName != string(secrets.DefaultVaultThingID) || got.SecretValuesExposed {
		t.Fatalf("unexpected missing-key vault-selection: %+v", got)
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("vault-selection re-provisioned removed key file %s", keyPath)
	}

	// 4. Closing the vault returns to unavailable.
	if err := rt.CloseSecretsVault(ctx); err != nil {
		t.Fatalf("CloseSecretsVault: %v", err)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, newLoopbackRequest(http.MethodGet, "/api/p4/secrets/vault-selection", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/p4/secrets/vault-selection (closed) = %d body=%s", rec.Code, rec.Body.String())
	}
	got = vaultSelectionResp{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal closed: %v", err)
	}
	if got.SelectionAvailable || got.KeyPresent || got.PrimaryVaultName != "" {
		t.Fatalf("expected unavailable after CloseSecretsVault, got %+v", got)
	}

	// 5. Owner-only protection preserved for remote unauthenticated requests.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/api/p4/secrets/vault-selection", nil)
	req.RemoteAddr = "198.51.100.10:50000"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("remote unauth GET /api/p4/secrets/vault-selection = %d, want 401", rec.Code)
	}
}
