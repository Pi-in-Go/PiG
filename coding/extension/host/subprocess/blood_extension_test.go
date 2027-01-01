// SPDX-License-Identifier: MIT

package subprocess

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/coding/extension"
	"github.com/Pi-in-Go/PiG/coding/extension/host/inproc"
	"github.com/Pi-in-Go/PiG/extensions/sdk/json"
	"github.com/Pi-in-Go/PiG/internal/eventwire"
)

func TestBloodExtensionSubprocessRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("blood"); err != nil {
		t.Skipf("blood compiler not on PATH: %v", err)
	}

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	sdkDir := filepath.Join(repoRoot, "extensions", "sdk-blood")
	if _, err := os.Stat(filepath.Join(sdkDir, "package.blood")); err != nil {
		t.Fatalf("extensions/sdk-blood missing at %s: %v", sdkDir, err)
	}

	t.Setenv("BLOOD_DB", t.TempDir())

	wsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "workspace.blood"), []byte("Workspace { members: [\"blood-roundtrip\", \"sdk-blood\"] }\n"), 0o644); err != nil {
		t.Fatalf("write workspace.blood: %v", err)
	}
	if err := os.CopyFS(filepath.Join(wsDir, "sdk-blood"), os.DirFS(sdkDir)); err != nil {
		t.Fatalf("copy sdk-blood: %v", err)
	}
	extDir := filepath.Join(wsDir, "blood-roundtrip")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatalf("mkdir ext: %v", err)
	}
	manifest := `Package {
    name: "blood_roundtrip"
    version: "0.1.0"
    entry: "blood_roundtrip.main"
    deps: [
        Dep { name: "pig_sdk", source: .Path { path: "../sdk-blood" } }
    ]
}
`
	if err := os.WriteFile(filepath.Join(extDir, "package.blood"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("write package.blood: %v", err)
	}

	mainBlood := `namespace blood_roundtrip

fn extract_str(json_text: str, key: str) -> str fails { pig_sdk.SdkError } {
    let val = try {
        std.json.Value.parse(json_text)?
    } catch {
        e => fail .Json { message: e.format() }
    }
    match val {
        .Object { keys, values } => {
            let found = ""
            for i in 0..keys.len() {
                if keys[i] == key {
                    found = values[i].as_str() ?? ""
                }
            }
            found
        }
        _ => ""
    }
}

pub fn main() fails { pig_sdk.SdkError } {
    provide { std.sys.Host, std.tasks.PoolTasks } {
        let ext = pig_sdk.Extension.new("blood-roundtrip", "0.1.0")
        ext.tool(
            "greet",
            "Greets a caller and reports replicated state",
            "{\"type\":\"object\",\"properties\":{\"who\":{\"type\":\"string\"}},\"required\":[\"who\"]}",
        )
        let _ = ext.on("session_start")
        let _ = ext.on("session_before_compact")
        let _ = ext.on("before_agent_start")
        let _ = ext.on("tool_call")
        let _ = ext.on("turn_end")

        ext.run({ (mut ctx: pig_sdk.Context, req: pig_sdk.RequestPayload) -> std.Result<pig_sdk.ResponsePayload, pig_sdk.SdkError> =>
            try {
                if req.method == pig_sdk.METHOD_TOOL_CALL && req.tool == "greet" {
                    let who = extract_str(req.args, "who")?
                    let st = ctx.get_state()
                    ctx.ui_notify("greeted $who", "info")?
                    let has_cmds = if st.commands().is_some() { "yes" } else { "no" }
                    pig_sdk.ResponsePayload.tool_result(
                        pig_sdk.ToolResult.text("hello $who thinking=${st.thinking_level()} cmds=$has_cmds"),
                    )
                } else if req.method == pig_sdk.METHOD_EVENT && req.event == "session_start" {
                    ctx.ui_notify("blood-session-started", "info")?
                    pig_sdk.ResponsePayload.empty()
                } else if req.method == pig_sdk.METHOD_EVENT && req.event == "session_before_compact" {
                    let pager = ctx.compaction_branch_pager(req.args, 128)?
                    let entries = pager.fetch_all(mut ctx)?
                    ctx.ui_notify("paged=${entries.len()}", "info")?
                    pig_sdk.ResponsePayload.empty()
                } else if req.method == pig_sdk.METHOD_EVENT {
                    ctx.ui_notify("event=${req.event}", "info")?
                    pig_sdk.ResponsePayload.empty()
                } else {
                    pig_sdk.ResponsePayload.empty()
                }
            }
        })?
    }
}
`
	if err := os.WriteFile(filepath.Join(extDir, "main.blood"), []byte(mainBlood), 0o644); err != nil {
		t.Fatalf("write main.blood: %v", err)
	}

	// 1. Discovery via ResolveExtConfig
	cfg, def, err := ResolveExtConfig(extDir)
	if err != nil {
		t.Fatalf("ResolveExtConfig(%s): %v", extDir, err)
	}
	if def.Language != "blood" {
		t.Fatalf("def.Language = %q, want %q", def.Language, "blood")
	}
	if cfg.SDKName != "pig-sdk-blood" {
		t.Fatalf("cfg.SDKName = %q, want %q", cfg.SDKName, "pig-sdk-blood")
	}
	if cfg.Source == "" {
		t.Fatalf("cfg.Source is empty, want %s", extDir)
	}

	// 2. Host setup with UI notify capture + thinking level state
	var mu sync.Mutex
	var notifications []string
	thinking := "medium"

	host := NewHostWithConfigRoot(extDir, t.TempDir())
	bridge := NewUIBridge(func() {})
	bridge.SetUIContext(&mockUIContext{})
	bridge.SetNotifyFunc(func(message, level string) {
		mu.Lock()
		notifications = append(notifications, level+":"+message)
		mu.Unlock()
	})
	bridge.SetHostAction("getThinkingLevel", func() string {
		mu.Lock()
		defer mu.Unlock()
		return thinking
	})
	bridge.SetHostAction("getCommands", func() []CommandInfo {
		return []CommandInfo{{Name: "help", Description: "Show help"}}
	})
	host.SetUIBridge(bridge)
	t.Cleanup(func() { host.Shutdown("test") })

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// 3. Build + Launch + Register/Ready handshake
	ext, err := host.Load(ctx, cfg)
	if err != nil {
		t.Fatalf("LoadExtension(blood): %v", err)
	}
	if ext.Name != "blood-roundtrip" {
		t.Fatalf("ext.Name = %q, want %q", ext.Name, "blood-roundtrip")
	}
	greetTool, ok := ext.Tools["greet"]
	if !ok || greetTool.Definition.Name != "greet" {
		t.Fatalf("unexpected tools: %+v", ext.Tools)
	}

	// 4. Lifecycle event + host call (ui.notify)
	sessionHandlers := ext.Handlers["session_start"]
	if len(sessionHandlers) != 1 {
		t.Fatalf("expected 1 session_start handler, got %d", len(sessionHandlers))
	}
	if _, err := sessionHandlers[0](map[string]any{"type": "session_start"}, ctx); err != nil {
		t.Fatalf("session_start handler error: %v", err)
	}

	// 5. #756 state_update omit-means-retain delta (update thinkingLevel; commands omitted & retained)
	mu.Lock()
	thinking = "high"
	mu.Unlock()
	host.BroadcastStateUpdate()

	// 6. Tool call verifying updated thinkingLevel + retained commands + ui.notify
	toolResult, err := greetTool.Definition.Execute(ctx, "tc-blood-1", json.RawMessage(`{"who":"PiG"}`), nil)
	if err != nil {
		t.Fatalf("greet tool execute error: %v", err)
	}
	var gotText string
	for _, block := range toolResult.Content {
		if tc, ok := block.(ai.TextContent); ok {
			gotText += tc.Text
		}
	}
	wantText := "hello PiG thinking=high cmds=yes"
	if gotText != wantText {
		t.Fatalf("greet tool result = %q, want %q", gotText, wantText)
	}

	// 7. #726 lazy compaction.branchPage paging round-trip
	compactHandlers := ext.Handlers["session_before_compact"]
	if len(compactHandlers) != 1 {
		t.Fatalf("expected 1 session_before_compact handler, got %d", len(compactHandlers))
	}
	branch := &hugeCompactionBranch{
		entryCount: 3,
		entryRaw:   json.RawMessage(`{"type":"custom","id":"e","customType":"note","data":"` + strings.Repeat("a", 80) + `"}`),
	}
	compactCtx := eventwire.WithCompactionBranch(ctx, branch)
	compactEvent := extension.SessionBeforeCompactEvent{
		Type:   "session_before_compact",
		Reason: "auto",
	}
	if _, err := compactHandlers[0](compactEvent, compactCtx); err != nil {
		t.Fatalf("session_before_compact handler error: %v", err)
	}

	runner := inproc.NewRunner([]extension.Extension{*ext}, extDir)
	runner.AddErrorListener(func(e *extension.ExtensionError) { t.Error(e) })
	if _, err := runner.EmitBeforeAgentStart(ctx, extension.UserPromptTrigger("question", nil), extension.BuildSystemPromptOptions{Cwd: extDir}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.EmitToolCall(ctx, extension.CustomToolCallEvent{Type: "tool_call", ToolCallID: "blood", ToolName: "greet", Input: map[string]any{"who": "test"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.EmitBoundary(ctx, extension.TurnEndEvent{Type: "turn_end", Message: wireMessage(map[string]any{"role": "assistant", "content": []any{}, "stopReason": "stop"}), BoundaryState: &extension.BoundaryState{Outcome: extension.AgentActivityCompleted}}, func([]extension.SessionBoundaryDraft) (extension.BoundaryContextPreview, error) {
		return extension.BoundaryContextPreview{}, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Verify all ui.notify host calls arrived on the host.
	mu.Lock()
	gotNotifs := append([]string(nil), notifications...)
	mu.Unlock()
	joined := strings.Join(gotNotifs, ",")
	for _, want := range []string{"info:blood-session-started", "info:greeted PiG", "info:paged=3", "info:event=before_agent_start,info:event=tool_call,info:event=turn_end"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("host notifications %v missing %q", gotNotifs, want)
		}
	}

	// Verify second build hits cache.
	res, err := host.builder.BuildContext(ctx, cfg.Name, cfg.Source)
	if err != nil {
		t.Fatalf("cached BuildContext: %v", err)
	}
	if !res.Cached {
		t.Fatalf("expected second BuildContext to be a cache hit")
	}
	if branch.pageCalls.Load() < 2 {
		t.Fatalf("expected multiple compaction.branchPage calls, got %d", branch.pageCalls.Load())
	}
}
