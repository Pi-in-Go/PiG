//go:build !pig_strip_node_extensions

package coding

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
)

// TestExt10TurnIPCRoundTrips verifies that ten trivial TypeScript extensions
// packed into one Node cell dispatch before_agent_start, tool_call, turn_end,
// and the post-tool event_loop_turn as one IPC round trip per event instead of
// one per extension.
func TestExt10TurnIPCRoundTrips(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not found on PATH")
	}
	cwd := t.TempDir()
	configRoot := t.TempDir()
	t.Setenv("PIG_HOME", t.TempDir())

	const extCount = 10
	extDir := t.TempDir()
	configs := make([]subprocess.ExtConfig, extCount)
	for i := range extCount {
		idx := i + 1
		name := fmt.Sprintf("bench-ext-%02d", idx)
		path := filepath.Join(extDir, name+".ts")
		src := fmt.Sprintf(`export default function (pi: any) {
  const stats = {
    sessionStart: 0,
    beforeAgentStart: 0,
    toolCall: 0,
    turnEnd: 0,
    toolCallImmediate: 0,
    immediateMissed: 0,
  };
  pi.registerTool({
    name: "bench_tool_%02d",
    label: "Bench tool %02d",
    description: "Return observed handler counts.",
    parameters: { type: "object", properties: { value: { type: "string" } }, additionalProperties: false },
    async execute() {
      return { content: [{ type: "text", text: "bench %02d ok" }], details: stats };
    },
  });
  pi.registerCommand("bench-%02d", {
    description: "Bench command %02d",
    handler: async () => {},
  });
  pi.on("session_start", async () => {
    stats.sessionStart += 1;
  });
  pi.on("before_agent_start", async () => {
    stats.beforeAgentStart += 1;
  });
  pi.on("tool_call", async () => {
    stats.toolCall += 1;
    setImmediate(() => {
      stats.toolCallImmediate += 1;
    });
  });
  pi.on("turn_end", async () => {
    stats.turnEnd += 1;
    if (stats.toolCallImmediate < stats.toolCall) {
      stats.immediateMissed += 1;
    }
  });
}
`, idx, idx, idx, idx, idx)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		configs[i] = subprocess.ExtConfig{
			Name:             name,
			Source:           path,
			Enabled:          true,
			SupervisorConfig: subprocess.SupervisorConfig{MaxCrashes: 1},
		}
	}

	var (
		mu       sync.Mutex
		counting bool
		outCount = map[string]int{}
	)

	host := subprocess.NewHostWithConfigRoot(cwd, configRoot)
	host.SetMode("rpc")
	bridge := subprocess.NewUIBridge(nil)
	host.SetUIBridge(bridge)
	host.SetOutboundObserver(func(_ string, frame []byte) {
		mu.Lock()
		active := counting
		mu.Unlock()
		if !active {
			return
		}
		var env subprocess.Envelope
		if err := json.Unmarshal(frame, &env); err != nil {
			return
		}
		if env.Request == nil {
			return
		}
		key := env.Request.Method
		if env.Request.Event != "" {
			key += ":" + env.Request.Event
		}
		mu.Lock()
		outCount[key]++
		mu.Unlock()
	})
	t.Cleanup(func() { host.Shutdown("test done") })

	loaded, errs := host.LoadAll(t.Context(), configs)
	if len(errs) != 0 || len(loaded) != extCount {
		t.Fatalf("LoadAll loaded %d/%d, errs: %v", len(loaded), extCount, errs)
	}

	provider := ai.NewFauxProvider(ai.FauxConfig{ProviderID: "fake"})
	const warmupTurns = 1
	const measuredTurns = 3
	steps := make([]ai.FauxResponseStep, 0, (warmupTurns+measuredTurns)*2)
	for i := range warmupTurns + measuredTurns {
		steps = append(steps,
			ai.FauxStaticStep(ai.FauxResponse{
				Content:    []ai.FauxContentBlock{ai.FauxToolCall("read", map[string]any{"path": "README.md"}, nil)},
				StopReason: "toolUse",
			}),
			ai.FauxStaticStep(ai.FauxResponse{
				Content:    []ai.FauxContentBlock{ai.FauxText(fmt.Sprintf("Summary %d.", i))},
				StopReason: "stop",
			}),
		)
	}
	provider.SetResponses(steps)

	svc := newTestServices(t)
	if err := os.WriteFile(filepath.Join(svc.CWD(), "README.md"), []byte("Benchmark fixture.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	baseModel := &ai.Model{
		ID:           "faux-1",
		DisplayName:  "faux-1",
		Provider:     provider,
		Capabilities: ai.ModelCapabilities{ContextWindow: 128000, MaxOutputTokens: 4096},
		ProviderMeta: ai.ProviderMetadata{ProviderID: "fake", API: "openai-completions"},
	}
	streamFn := func(ctx context.Context, _ *ai.Model, req ai.TranscriptContext, opts ai.StreamOptions) (*ai.AssistantMessageEventStream, error) {
		return provider.Stream(ctx, req, opts)
	}
	if err := svc.ModelRuntime().RegisterNativeProvider(&ai.ModelsProvider{
		ID:           "fake",
		Name:         "fake",
		GetModels:    func() ([]*ai.Model, error) { return []*ai.Model{baseModel}, nil },
		Stream:       streamFn,
		StreamSimple: streamFn,
		Auth: ai.ProviderAuth{APIKey: &ai.APIKeyAuth{
			Name: "fake",
			Resolve: func(context.Context, ai.APIKeyAuthInput) (*ai.AuthResult, error) {
				return &ai.AuthResult{Auth: ai.ModelAuth{APIKey: "fake-key"}}, nil
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	svc.ModelRuntime().Refresh(t.Context(), ai.ModelsRefreshOptions{AllowNetwork: new(false)})
	model := svc.ModelRuntime().GetModel("fake", "faux-1")

	session, err := NewSession(svc, SessionOptions{
		NoSession:     true,
		Model:         model,
		ThinkingLevel: ai.ThinkingOff,
	})
	if err != nil {
		t.Fatal(err)
	}
	doneEvents := make(chan struct{})
	eventsCh := session.Events()
	go func() {
		defer close(doneEvents)
		for ev := range eventsCh {
			AcknowledgeEvent(ev)
		}
	}()
	t.Cleanup(func() {
		_ = session.Close()
		<-doneEvents
	})
	runner := inproc.NewRunner(loaded, cwd)
	session.ReplaceRunner(runner)
	if err := session.BindExtensions(t.Context(), ExtensionBindings{}); err != nil {
		t.Fatal(err)
	}

	for range warmupTurns {
		if err := session.Prompt(context.Background(), "Read README.md"); err != nil {
			t.Fatal(err)
		}
	}

	mu.Lock()
	counting = true
	mu.Unlock()
	for range measuredTurns {
		if err := session.Prompt(context.Background(), "Read README.md"); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	counting = false
	mu.Unlock()

	// Verify every packed extension observed every dispatched event and drained
	// its tool_call setImmediate before turn_end (distinguishing real effects
	// from IPC bookkeeping).
	const totalPrompts = warmupTurns + measuredTurns
	for i := range extCount {
		idx := i + 1
		toolName := fmt.Sprintf("bench_tool_%02d", idx)
		def, ok := runner.GetToolDefinition(toolName)
		if !ok {
			t.Fatalf("missing probe tool %s", toolName)
		}
		res, err := def.Execute(t.Context(), fmt.Sprintf("probe-%02d", idx), json.RawMessage(`{}`), nil)
		if err != nil {
			t.Fatalf("probe tool %s failed: %v", toolName, err)
		}
		raw, err := json.Marshal(res.Details)
		if err != nil {
			t.Fatalf("marshal %s details: %v", toolName, err)
		}
		var stats struct {
			SessionStart      int `json:"sessionStart"`
			BeforeAgentStart  int `json:"beforeAgentStart"`
			ToolCall          int `json:"toolCall"`
			TurnEnd           int `json:"turnEnd"`
			ToolCallImmediate int `json:"toolCallImmediate"`
			ImmediateMissed   int `json:"immediateMissed"`
		}
		if err := json.Unmarshal(raw, &stats); err != nil {
			t.Fatalf("unmarshal %s details (%s): %v", toolName, string(raw), err)
		}
		if stats.SessionStart != 1 {
			t.Errorf("%s sessionStart = %d, want 1", toolName, stats.SessionStart)
		}
		if stats.BeforeAgentStart != totalPrompts {
			t.Errorf("%s beforeAgentStart = %d, want %d", toolName, stats.BeforeAgentStart, totalPrompts)
		}
		if stats.ToolCall != totalPrompts {
			t.Errorf("%s toolCall = %d, want %d", toolName, stats.ToolCall, totalPrompts)
		}
		if stats.TurnEnd != totalPrompts*2 {
			t.Errorf("%s turnEnd = %d, want %d", toolName, stats.TurnEnd, totalPrompts*2)
		}
		if stats.ToolCallImmediate != totalPrompts {
			t.Errorf("%s toolCallImmediate = %d, want %d", toolName, stats.ToolCallImmediate, totalPrompts)
		}
		if stats.ImmediateMissed != 0 {
			t.Errorf("%s immediateMissed = %d, want 0 (event_loop_turn must drain setImmediate before turn_end)", toolName, stats.ImmediateMissed)
		}
	}

	// Supporting evidence: packed coalescing keeps outbound IPC to one round
	// trip per segmentable event and one event_loop_turn per tool call.
	wantPerTurn := map[string]int{
		"event:before_agent_start": 1,
		"event:tool_call":          1,
		"event:turn_end":           2,
		"event_loop_turn":          1,
	}
	for key, perTurn := range wantPerTurn {
		want := perTurn * measuredTurns
		if got := outCount[key]; got != want {
			t.Errorf("outbound %s = %d over %d turns, want %d (%d/turn)", key, got, measuredTurns, want, perTurn)
		}
	}
	total := 0
	for _, n := range outCount {
		total += n
	}
	if wantTotal := 5 * measuredTurns; total != wantTotal {
		t.Errorf("total outbound requests = %d over %d turns, want %d (counts: %v)", total, measuredTurns, wantTotal, outCount)
	}
}
