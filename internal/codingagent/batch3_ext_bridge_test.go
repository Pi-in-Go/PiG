package codingagent

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/MichaelKinsy/PiG/agent"
	"github.com/MichaelKinsy/PiG/ai"
	"github.com/MichaelKinsy/PiG/coding/extension"
	"github.com/MichaelKinsy/PiG/coding/extension/host/inproc"
	"github.com/MichaelKinsy/PiG/coding/extension/host/subprocess"
	"github.com/MichaelKinsy/PiG/tui"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Item 1: SetTheme with NoPersist applies the theme for this process only
// without modifying settings.json, while default persists as before.
func TestExtUIContextSetThemePersistAndNoPersist(t *testing.T) {
	m, _ := newThemeDispatchMode(t)
	dir := t.TempDir()
	sm := NewSettingsManager(t.TempDir(), dir)
	if err := sm.SetTheme("dark"); err != nil {
		t.Fatal(err)
	}
	m.opts.SettingsManager = sm
	m.opts.Settings.Theme = "dark"
	var out bytes.Buffer
	m.tuiInst = tui.NewWithOutput(&out, 100, 30)
	m.installRenderDispatcher()
	m.initTheme()

	ui := &ExtUIContext{m: m}
	bridge := subprocess.NewUIBridge(func() {})
	bridge.SetUIContext(ui)

	// Non-persisting switch via UIBridge: active theme changes to "light", settings stay "dark".
	res, err := bridge.HandleCall("ext", &subprocess.CallPayload{
		Method: "ui.setTheme",
		Args:   json.RawMessage(`{"theme":"light","persist":false}`),
	})
	if err != nil {
		t.Fatalf("ui.setTheme(persist=false): %v", err)
	}
	var payload struct {
		Success bool   `json:"success"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(res.Result, &payload); err != nil || !payload.Success {
		t.Fatalf("ui.setTheme(persist=false) result = %s, err = %v", res.Result, err)
	}
	if got := tui.ActiveTheme().Name; got != "light" {
		t.Fatalf("active theme = %q, want light", got)
	}
	if got := sm.GetTheme(); got != "dark" {
		t.Fatalf("settings theme after no-persist = %q, want dark", got)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || !strings.Contains(string(saved), `"theme": "dark"`) {
		t.Fatalf("settings.json overwritten on persist=false: %s (%v)", saved, err)
	}

	// Default switch (no persist field): persists "light" to settings.
	res, err = bridge.HandleCall("ext", &subprocess.CallPayload{
		Method: "ui.setTheme",
		Args:   json.RawMessage(`{"theme":"light"}`),
	})
	if err != nil {
		t.Fatalf("ui.setTheme(default): %v", err)
	}
	if err := json.Unmarshal(res.Result, &payload); err != nil || !payload.Success {
		t.Fatalf("ui.setTheme(default) result = %s, err = %v", res.Result, err)
	}
	if got := sm.GetTheme(); got != "light" {
		t.Fatalf("settings theme after default SetTheme = %q, want light", got)
	}
	saved, err = os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || !strings.Contains(string(saved), `"theme": "light"`) {
		t.Fatalf("settings.json did not persist default SetTheme: %s (%v)", saved, err)
	}
}

// Items 2, 3, 4, 6 through InteractiveMode + UIBridge.
func TestInteractiveUIBridge_QueueServiceTierMaxTurnsClipboard(t *testing.T) {
	m, _, _ := newSendMessageHarness(t, true)
	bridge := subprocess.NewUIBridge(func() {})
	m.opts.SubprocessUIBridge = bridge
	stop := m.wireSubprocessHostCallbacks()
	defer stop()

	// Item 3: ServiceTier getter/setter wired to m.agent.
	res, err := bridge.HandleCall("ext", &subprocess.CallPayload{
		Method: "setServiceTier",
		Args:   json.RawMessage(`{"serviceTier":"priority"}`),
	})
	if err != nil || res.Error != nil {
		t.Fatalf("setServiceTier: %v / %+v", err, res)
	}
	if got := m.agent.ServiceTier(); got != "priority" {
		t.Fatalf("agent.ServiceTier = %q, want priority", got)
	}
	res, err = bridge.HandleCall("ext", &subprocess.CallPayload{Method: "getServiceTier"})
	if err != nil || res.Error != nil {
		t.Fatalf("getServiceTier: %v / %+v", err, res)
	}
	var tierOut struct {
		ServiceTier string `json:"serviceTier"`
	}
	if err := json.Unmarshal(res.Result, &tierOut); err != nil || tierOut.ServiceTier != "priority" {
		t.Fatalf("getServiceTier result = %s (%v)", res.Result, err)
	}

	// Item 2: SetRunMaxTurns / GetRunMaxTurns wired to m.agent.
	res, err = bridge.HandleCall("ext", &subprocess.CallPayload{
		Method: "setRunMaxTurns",
		Args:   json.RawMessage(`{"maxTurns":3}`),
	})
	if err != nil || res.Error != nil {
		t.Fatalf("setRunMaxTurns: %v / %+v", err, res)
	}
	if got := m.agent.RunMaxTurns(); got != 3 {
		t.Fatalf("agent.RunMaxTurns = %d, want 3", got)
	}
	res, err = bridge.HandleCall("ext", &subprocess.CallPayload{Method: "getRunMaxTurns"})
	if err != nil || res.Error != nil {
		t.Fatalf("getRunMaxTurns: %v / %+v", err, res)
	}
	var capOut struct {
		MaxTurns int `json:"maxTurns"`
	}
	if err := json.Unmarshal(res.Result, &capOut); err != nil || capOut.MaxTurns != 3 {
		t.Fatalf("getRunMaxTurns result = %s (%v)", res.Result, err)
	}

	// Item 4: Main-session queue reads, remove-by-index, and clear per queue.
	m.agent.Steer(agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText("s0")}})
	m.agent.Steer(agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText("s1")}})
	m.agent.FollowUp(agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText("f0")}})
	m.agent.FollowUp(agent.AgentMessage{User: &agent.UserMessage{Role: agent.RoleUser, Content: ai.UserText("f1")}})

	getList := func(method string) []string {
		r, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: method})
		if err != nil || r.Error != nil {
			t.Fatalf("%s: %v / %+v", method, err, r)
		}
		var out struct {
			Messages []string `json:"messages"`
		}
		if err := json.Unmarshal(r.Result, &out); err != nil {
			t.Fatalf("%s unmarshal: %v", method, err)
		}
		return out.Messages
	}
	if got := getList("getSteeringMessages"); !slices.Equal(got, []string{"s0", "s1"}) {
		t.Fatalf("getSteeringMessages = %v, want [s0 s1]", got)
	}
	if got := getList("getFollowUpMessages"); !slices.Equal(got, []string{"f0", "f1"}) {
		t.Fatalf("getFollowUpMessages = %v, want [f0 f1]", got)
	}

	removeAt := func(method string, idx int) bool {
		args, _ := json.Marshal(map[string]int{"index": idx})
		r, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: method, Args: args})
		if err != nil || r.Error != nil {
			t.Fatalf("%s(%d): %v / %+v", method, idx, err, r)
		}
		var out struct {
			Removed bool `json:"removed"`
		}
		if err := json.Unmarshal(r.Result, &out); err != nil {
			t.Fatalf("%s unmarshal: %v", method, err)
		}
		return out.Removed
	}
	if !removeAt("removeSteeringMessage", 0) {
		t.Fatal("removeSteeringMessage(0) = false, want true")
	}
	if removeAt("removeSteeringMessage", 5) {
		t.Fatal("removeSteeringMessage(5) = true, want false")
	}
	if got := getList("getSteeringMessages"); !slices.Equal(got, []string{"s1"}) {
		t.Fatalf("steering after remove(0) = %v, want [s1]", got)
	}
	if !removeAt("removeFollowUpMessage", 1) {
		t.Fatal("removeFollowUpMessage(1) = false, want true")
	}
	if got := getList("getFollowUpMessages"); !slices.Equal(got, []string{"f0"}) {
		t.Fatalf("followUp after remove(1) = %v, want [f0]", got)
	}

	if _, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "clearSteeringQueue"}); err != nil {
		t.Fatalf("clearSteeringQueue: %v", err)
	}
	if got := getList("getSteeringMessages"); len(got) != 0 {
		t.Fatalf("steering after clear = %v, want empty", got)
	}
	if got := getList("getFollowUpMessages"); !slices.Equal(got, []string{"f0"}) {
		t.Fatalf("followUp should be untouched by clearSteeringQueue: %v", got)
	}
	if _, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "clearFollowUpQueue"}); err != nil {
		t.Fatalf("clearFollowUpQueue: %v", err)
	}
	if got := getList("getFollowUpMessages"); len(got) != 0 {
		t.Fatalf("followUp after clear = %v, want empty", got)
	}

	// Item 6: ReadClipboardImage via UIBridge (image present and empty clipboard).
	oldPlatform, oldNative := clipboardGOOS, getNativeClipboard
	t.Cleanup(func() { clipboardGOOS, getNativeClipboard = oldPlatform, oldNative })
	clipboardGOOS = "darwin"
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52}
	getNativeClipboard = func() *tui.NativeClipboard {
		return &tui.NativeClipboard{
			GetImage: func(context.Context) ([]byte, bool, error) {
				return pngBytes, true, nil
			},
		}
	}
	res, err = bridge.HandleCall("ext", &subprocess.CallPayload{Method: "readClipboardImage"})
	if err != nil || res.Error != nil {
		t.Fatalf("readClipboardImage: %v / %+v", err, res)
	}
	var imgOut struct {
		Data     []byte `json:"data"`
		MimeType string `json:"mimeType"`
	}
	if err := json.Unmarshal(res.Result, &imgOut); err != nil {
		t.Fatalf("unmarshal clipboard image: %v", err)
	}
	if !bytes.Equal(imgOut.Data, pngBytes) || imgOut.MimeType != "image/png" {
		t.Fatalf("clipboard image = (%x, %q), want (%x, image/png)", imgOut.Data, imgOut.MimeType, pngBytes)
	}

	// Empty clipboard returns no data and no error.
	getNativeClipboard = func() *tui.NativeClipboard {
		return &tui.NativeClipboard{
			GetImage: func(context.Context) ([]byte, bool, error) {
				return nil, false, nil
			},
		}
	}
	res, err = bridge.HandleCall("ext", &subprocess.CallPayload{Method: "readClipboardImage"})
	if err != nil || res.Error != nil {
		t.Fatalf("readClipboardImage(empty): %v / %+v", err, res)
	}
	imgOut = struct {
		Data     []byte `json:"data"`
		MimeType string `json:"mimeType"`
	}{}
	if err := json.Unmarshal(res.Result, &imgOut); err != nil {
		t.Fatalf("unmarshal empty clipboard: %v", err)
	}
	if len(imgOut.Data) != 0 || imgOut.MimeType != "" {
		t.Fatalf("empty clipboard = (%x, %q), want empty", imgOut.Data, imgOut.MimeType)
	}
}

// Item 2: Event bridge forwards AgentEndEvent.EndReason to extension.AgentEndEvent.
func TestDispatchAgentLoopEventForwardsEndReason(t *testing.T) {
	var got extension.AgentEndEvent
	ext := extension.Extension{
		Path:         "/fixture/agentend-reason",
		ResolvedPath: "/fixture/agentend-reason",
		Handlers: map[string][]extension.HandlerFn{
			EventAgentEnd: {
				func(args ...any) (any, error) {
					if len(args) >= 1 {
						got = args[0].(extension.AgentEndEvent)
					}
					return nil, nil
				},
			},
		},
	}
	runner := inproc.NewRunner([]extension.Extension{ext}, ".")
	DispatchAgentLoopEvent(runner, agent.AgentEndEvent{EndReason: "max_turns"}, nil, nil)
	if got.EndReason != "max_turns" {
		t.Fatalf("extension.AgentEndEvent.EndReason = %q, want max_turns", got.EndReason)
	}
}

// TestApplySettingAndMaskSecretInputLive verifies that writing settings through
// the session-graph SettingsManager (including MaskSecretInput) and calling
// applySetting through UIBridge reloads the host's SettingsManager and applies
// live TUI/agent effects (ShowHardwareCursor, EditorPaddingX, SteeringMode,
// MaskSecretInput) without restarting.
func TestApplySettingAndMaskSecretInputLive(t *testing.T) {
	agentDir := t.TempDir()
	cwd := t.TempDir()
	sm := NewSettingsManager(cwd, agentDir)
	m, _, _ := newSendMessageHarness(t, true)
	m.opts.SettingsManager = sm
	m.opts.Settings = sm.Get()
	m.uiTaskCh = nil // no owner loop running in this unit test; apply synchronously
	m.editor = tui.NewEditor()
	var out bytes.Buffer
	m.tuiInst = tui.NewWithOutput(&out, 100, 30)
	bridge := subprocess.NewUIBridge(func() {})
	m.opts.SubprocessUIBridge = bridge
	stop := m.wireSubprocessHostCallbacks()
	defer stop()

	// Construct a separate session-graph SettingsManager (as sdk.SettingsManagerCreate does).
	rawArgs, _ := json.Marshal([]any{cwd, agentDir})
	graphSM, err := NewGraphSettingsManager(nil, "create", rawArgs)
	if err != nil {
		t.Fatalf("NewGraphSettingsManager: %v", err)
	}

	// Set MaskSecretInput=false, ShowHardwareCursor=true, EditorPaddingX=2, SteeringMode="all"
	// through the graph SettingsManager (the exact path sdk.SettingsManager uses).
	for _, call := range []struct {
		method string
		args   string
	}{
		{"setMaskSecretInput", `[false]`},
		{"setShowHardwareCursor", `[true]`},
		{"setEditorPaddingX", `[2]`},
		{"setSteeringMode", `["all"]`},
	} {
		if _, err := graphSM.Call(context.Background(), call.method, json.RawMessage(call.args)); err != nil {
			t.Fatalf("graphSM.Call(%s): %v", call.method, err)
		}
	}
	gotMask, err := graphSM.Call(context.Background(), "getMaskSecretInput", nil)
	if err != nil || gotMask != false {
		t.Fatalf("getMaskSecretInput = %v (%v), want false", gotMask, err)
	}

	// Without applySetting, the running InteractiveMode has not observed the live TUI/agent changes.
	if m.tuiInst.GetShowHardwareCursor() {
		t.Fatal("expected ShowHardwareCursor to remain false before applySetting")
	}

	// Now call applySetting through UIBridge (the path Context.ApplySetting uses).
	for _, s := range []struct{ id, val string }{
		{"mask-secret-input", "false"},
		{"show-hardware-cursor", "true"},
		{"editor-padding", "2"},
		{"steering-mode", "all"},
	} {
		payload, _ := json.Marshal(map[string]string{"id": s.id, "value": s.val})
		res, err := bridge.HandleCall("ext", &subprocess.CallPayload{Method: "applySetting", Args: payload})
		if err != nil || (res != nil && res.Error != nil) {
			t.Fatalf("applySetting(%s=%s): err=%v res=%+v", s.id, s.val, err, res)
		}
	}

	if !m.tuiInst.GetShowHardwareCursor() {
		t.Fatal("ShowHardwareCursor = false after applySetting, want true")
	}
	if got := m.editor.PaddingX(); got != 2 {
		t.Fatalf("editor.PaddingX = %d after applySetting, want 2", got)
	}
	if got := m.agent.SteeringMode(); got != agent.QueueModeAll {
		t.Fatalf("agent.SteeringMode = %q after applySetting, want all", got)
	}
	if got := m.opts.SettingsManager.GetMaskSecretInput(); got {
		t.Fatal("host SettingsManager.GetMaskSecretInput = true after applySetting, want false")
	}
	if got := m.opts.Settings.GetMaskSecretInput(); got {
		t.Fatal("m.opts.Settings.GetMaskSecretInput = true after applySetting, want false")
	}
}
