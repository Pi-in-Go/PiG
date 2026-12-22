package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
)

type fakeMcpThingView struct {
	stateW  *harness.Writable[harness.RefState]
	granted map[string]bool
	nameW   *harness.Writable[string]
	statusW *harness.Writable[McpStatus]
	toolsW  *harness.Writable[[]McpTool]
	inW     *harness.Writable[map[string]json.RawMessage]
	outW    *harness.Writable[map[string]json.RawMessage]
	instrW  *harness.Writable[string]
	callFn  func(ctx context.Context, tool string, args map[string]any) (any, error)
}

func newFakeMcpThingView(name string, st McpStatus, tools []McpTool, instr string, granted map[string]bool) *fakeMcpThingView {
	inMap := make(map[string]json.RawMessage, len(tools))
	for _, tool := range tools {
		inMap[tool.Name] = json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`)
	}
	return &fakeMcpThingView{
		stateW:  harness.NewWritable(harness.RefState{Kind: harness.RefStateLive}),
		granted: granted,
		nameW:   harness.NewWritable(name),
		statusW: harness.NewWritable(st),
		toolsW:  harness.NewWritable(tools),
		inW:     harness.NewWritable(inMap),
		outW:    harness.NewWritable(map[string]json.RawMessage{}),
		instrW:  harness.NewWritable(instr),
	}
}

func (v *fakeMcpThingView) State() harness.NativeWatchable[harness.RefState] { return v.stateW }
func (v *fakeMcpThingView) Granted() map[string]bool                         { return v.granted }
func (v *fakeMcpThingView) Name() string                                     { return v.nameW.Value() }
func (v *fakeMcpThingView) Release()                                         {}
func (v *fakeMcpThingView) Status() harness.NativeWatchable[McpStatus]       { return v.statusW }
func (v *fakeMcpThingView) Tools() harness.NativeWatchable[[]McpTool]        { return v.toolsW }
func (v *fakeMcpThingView) InputSchemas() harness.NativeWatchable[map[string]json.RawMessage] {
	return v.inW
}
func (v *fakeMcpThingView) OutputSchemas() harness.NativeWatchable[map[string]json.RawMessage] {
	return v.outW
}
func (v *fakeMcpThingView) Instructions() harness.NativeWatchable[string] { return v.instrW }
func (v *fakeMcpThingView) NameWatch() harness.NativeWatchable[string]    { return v.nameW }
func (v *fakeMcpThingView) Call(ctx context.Context, tool string, args map[string]any) (any, error) {
	if v.callFn == nil {
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": tool + "-ok"}}}, nil
	}
	return v.callFn(ctx, tool, args)
}

type fakeMcpFilesView struct {
	stateW  *harness.Writable[harness.RefState]
	granted map[string]bool
	swW     *harness.Writable[McpFilesSwitches]
}

func (f *fakeMcpFilesView) State() harness.NativeWatchable[harness.RefState]    { return f.stateW }
func (f *fakeMcpFilesView) Granted() map[string]bool                            { return f.granted }
func (f *fakeMcpFilesView) Name() string                                        { return "mcp.json" }
func (f *fakeMcpFilesView) Release()                                            {}
func (f *fakeMcpFilesView) Switches() harness.NativeWatchable[McpFilesSwitches] { return f.swW }

// Covers code_mode_tools.go (`NamePart`, `HashedPart`, `NamespaceOf`, `IsJSONObject`, `ToolShape`, `AnswerOf`).
func TestCodeModeToolsHelpers(t *testing.T) {
	if got := NamePart("GitHub (Main)"); got != "GitHub_Main" {
		t.Fatalf("NamePart = %q, want GitHub_Main", got)
	}
	if got := NamePart("!!!"); got != "server" {
		t.Fatalf("NamePart empty = %q, want server", got)
	}
	longName := strings.Repeat("a", 29) + "-rest"
	if got := NamePart(longName); len(got) > 30 || strings.HasSuffix(got, "_") {
		t.Fatalf("NamePart long = %q (len=%d)", got, len(got))
	}

	taken := map[string]bool{}
	h1 := HashedPart("srv", "seed-1", taken)
	if !strings.HasPrefix(h1, "srv_") || len(h1) != len("srv_")+6 || !taken[h1] {
		t.Fatalf("HashedPart h1 = %q, taken=%v", h1, taken)
	}
	// Pre-populate taken with same 6-hex prefix -> lengthens to 8 hex.
	h2 := HashedPart("srv", "seed-1", taken)
	if !strings.HasPrefix(h2, h1) || len(h2) != len("srv_")+8 {
		t.Fatalf("expected colliding HashedPart to extend to 8 hex, got %q vs %q", h2, h1)
	}

	longInstr := strings.Repeat("x", 260)
	ns := NamespaceOf("srv", "Server Name", "", longInstr)
	if ns.Name != "mcp__srv" || !strings.HasPrefix(ns.Description, `The MCP server "Server Name": `) || !strings.HasSuffix(ns.Description, "…") {
		t.Fatalf("unexpected NamespaceOf: %+v", ns)
	}

	if !IsJSONObject(json.RawMessage(`{"a":1}`)) || IsJSONObject(json.RawMessage(`[]`)) || IsJSONObject(json.RawMessage(`null`)) {
		t.Fatalf("unexpected IsJSONObject checks")
	}

	desc, paramsSchema, outSchema := ToolShape("srv", McpTool{Name: "t", Description: "d"}, json.RawMessage(`{"type":"object","properties":{"x":{"type":"number"}}}`), json.RawMessage(`{"type":"string"}`))
	if desc != "d" || paramsSchema == nil || outSchema == nil {
		t.Fatalf("expected description, parameters, and wrapped output schema, got desc=%q params=%+v out=%+v", desc, paramsSchema, outSchema)
	}

	// AnswerOf strips _meta, preserves structuredContent, and surfaces isError.
	okRes, err := AnswerOf("srv", "t", map[string]any{
		"_meta":             map[string]any{"secret": "drop"},
		"content":           []any{map[string]any{"type": "text", "text": "hello"}},
		"structuredContent": map[string]any{"k": "v"},
	})
	if err != nil {
		t.Fatalf("AnswerOf success err = %v", err)
	}
	if !strings.Contains(mustMarshalJSON(okRes.StructuredOutput), `"k":"v"`) || strings.Contains(mustMarshalJSON(okRes.StructuredOutput), "_meta") {
		t.Fatalf("unexpected AnswerOf result: %+v", okRes)
	}

	errRes, err := AnswerOf("srv", "t", map[string]any{"isError": true})
	if err != nil || errRes.IsError == nil || !*errRes.IsError || !strings.Contains(mustMarshalJSON(errRes.Output), "srv/t") {
		t.Fatalf("expected AnswerOf isError:true result with fallback text, got (%+v, %v)", errRes, err)
	}
}

// Ports apps/p4/plugins/mcp/test/worker.test.ts:
// collisions, tool name disambiguation, Use gate, Pending namespaces, Again triggers,
// McpFilesPart switch propagation, and Tool Execution.
func TestWorkerPartCollisionsRenamePendingAndPermissions(t *testing.T) {
	ctx := context.Background()

	v1 := newFakeMcpThingView("Acme Tools", McpStatus{Kind: "connected"}, []McpTool{
		{Name: "a-b", Description: "dash"},
		{Name: "a_b", Description: "underscore"},
	}, "Instr 1", map[string]bool{"read": true, "use": true})
	v1.callFn = func(_ context.Context, tool string, args map[string]any) (any, error) {
		return map[string]any{
			"content":           []any{map[string]any{"type": "text", "text": tool + ":" + mustMarshalJSON(args)}},
			"structuredContent": map[string]any{"tool": tool},
		}, nil
	}
	v2 := newFakeMcpThingView("Acme-Tools", McpStatus{Kind: "connected"}, []McpTool{
		{Name: "ping"},
	}, "", map[string]bool{"read": true, "use": true})
	vPending := newFakeMcpThingView("Slow Server", McpStatus{Kind: "connecting"}, nil, "", map[string]bool{"use": true})
	vReadOnly := newFakeMcpThingView("Read Only", McpStatus{Kind: "connected"}, []McpTool{{Name: "hidden"}}, "", map[string]bool{"read": true})

	held := []harness.HeldThing{
		{Thing: "thing-1", Kind: base.KindName(McpServerKind.Name), Ref: v1, Granted: map[string]bool{"read": true, "use": true}},
		{Thing: "thing-2", Kind: base.KindName(McpServerKind.Name), Ref: v2, Granted: map[string]bool{"read": true, "use": true}},
		{Thing: "thing-pending", Kind: base.KindName(McpServerKind.Name), Ref: vPending, Granted: map[string]bool{"use": true}},
		{Thing: "thing-ro", Kind: base.KindName(McpServerKind.Name), Ref: vReadOnly, Granted: map[string]bool{"read": true}},
	}

	res := BuildMcpPart(held, nil)

	// Read-only thing must be excluded; pending must appear as Pending namespace; thing-1 & thing-2 must not collide!
	nsNames := make(map[string]PendingToolNamespace)
	for _, ns := range res.Namespaces {
		nsNames[ns.Name] = ns
	}
	if _, hasRO := nsNames["mcp__Read_Only"]; hasRO {
		t.Fatalf("read-only thing without Use tick must not expose namespace")
	}
	if pns, ok := nsNames["mcp__Slow_Server"]; !ok || !pns.Pending {
		t.Fatalf("expected pending Slow_Server namespace, got %+v", res.Namespaces)
	}

	var toolNames []string
	var acmeTool CodeModeTool
	for _, ct := range res.Tools {
		toolNames = append(toolNames, ct.Name)
		if ct.Thing == "thing-1" && acmeTool.ToolRegistration == nil {
			acmeTool = ct
		}
		if ct.Thing == "thing-ro" {
			t.Fatalf("read-only thing must not expose tool %q", ct.Name)
		}
	}
	if acmeTool.ToolRegistration == nil {
		t.Fatalf("expected at least one tool from thing-1, got %v", toolNames)
	}
	if len(res.Tools) != 3 {
		t.Fatalf("expected 3 tools (2 on thing-1 + 1 on thing-2), got %d (%v)", len(res.Tools), toolNames)
	}
	// All exposed tool names must be unique.
	seenToolNames := map[string]bool{}
	for _, tn := range toolNames {
		if seenToolNames[tn] {
			t.Fatalf("duplicate disambiguated tool name %q in %v", tn, toolNames)
		}
		seenToolNames[tn] = true
	}

	// Execute a tool on thing-1 and verify AnswerOf output.
	execRes, err := acmeTool.Execute(ctx, map[string]any{"text": "hi"}, nil)
	if err != nil {
		t.Fatalf("Execute acme tool: %v", err)
	}
	if execRes.StructuredOutput == nil {
		t.Fatalf("expected StructuredOutput from Execute, got %+v", execRes)
	}

	// Again triggers on rename / schema change / pending -> connected transition, at most once.
	var fired atomic.Int32
	stop := res.Again(func() { fired.Add(1) })
	v1.nameW.Set("Acme Renamed")
	waitUntil(t, time.Second, func() bool { return fired.Load() == 1 }, "expected Again to fire on rename")
	vPending.statusW.Set(McpStatus{Kind: "connected"})
	time.Sleep(30 * time.Millisecond)
	if fired.Load() != 1 {
		t.Fatalf("Again fired %d times, want once per BuildMcpPart", fired.Load())
	}
	stop()

	// ToHarnessPart carries Tools, Again, Ready cleanly.
	hp := McpServerPart(nil).Part(held[:1], nil)
	if len(hp.Tools) != 2 || hp.Namespace == nil || hp.Again == nil || hp.Ready == nil {
		t.Fatalf("unexpected McpServerPart HarnessPart: %+v", hp)
	}

	// McpFilesPart updates FileServers.Want from nearest held McpFilesView and nil when unheld.
	fs := NewFileServers()
	defer fs.Close()
	filesPart := McpFilesPart(fs)

	fv1 := &fakeMcpFilesView{
		stateW:  harness.NewWritable(harness.RefState{Kind: harness.RefStateLive}),
		granted: map[string]bool{"read": true},
		swW:     harness.NewWritable(McpFilesSwitches{MachineFile: false, ProjectFile: true}),
	}
	fv2 := &fakeMcpFilesView{
		stateW:  harness.NewWritable(harness.RefState{Kind: harness.RefStateLive}),
		granted: map[string]bool{"read": true},
		swW:     harness.NewWritable(McpFilesSwitches{MachineFile: true, ProjectFile: true}),
	}
	fHeld := []harness.HeldThing{
		{Thing: "f1", Kind: base.KindName(McpFilesKind.Name), Ref: fv1, Granted: map[string]bool{"read": true}},
		{Thing: "f2", Kind: base.KindName(McpFilesKind.Name), Ref: fv2, Granted: map[string]bool{"read": true}},
	}
	fp := filesPart.Part(fHeld, nil)
	if sw := fs.Switches(); sw == nil || !sw.MachineFile || !sw.ProjectFile {
		t.Fatalf("expected nearest f2 switches applied to FileServers, got %+v", sw)
	}
	var filesAgain atomic.Int32
	stopFiles := fp.Again(func() { filesAgain.Add(1) })
	fv2.swW.Set(McpFilesSwitches{MachineFile: true, ProjectFile: false})
	waitUntil(t, time.Second, func() bool { return filesAgain.Load() == 1 }, "expected McpFilesPart Again on switch change")
	stopFiles()

	filesPart.Part(nil, nil)
	if sw := fs.Switches(); sw != nil {
		t.Fatalf("expected FileServers.Want(nil) when no McpFilesKind held, got %+v", sw)
	}
}

// Ports apps/p4/plugins/mcp/test/file-session.test.ts:
// real FileServers + BuildMcpPart Thing-over-File precedence + location-scoped tool execution +
// pending slow server + failed first attempt error.
func TestFileSessionWorkerIntegration(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	projA := filepath.Join(tmp, "projA")
	projB := filepath.Join(tmp, "projB")

	envA := newSandboxedHomeEnv(t, homeDir, projA, "env-A")
	fh := newFakeFileHarness()
	fh.envs["m1"] = envA

	exe, baseArgs := fakeStdioCommand(t)
	if resolved, err := filepath.EvalSymlinks(projA); err == nil {
		projA = resolved
	}
	if resolved, err := filepath.EvalSymlinks(projB); err == nil {
		projB = resolved
	}

	writeJSONFile(t, filepath.Join(projA, ".pi", "mcp.json"), map[string]any{
		"mcpServers": map[string]any{
			"SharedName": map[string]any{
				"command":     exe,
				"args":        baseArgs,
				"description": "Project A stdio server",
			},
			"OnlyA": map[string]any{
				"command":     exe,
				"args":        baseArgs,
				"description": "Only in A",
			},
			"SlowStart": map[string]any{
				"command": exe,
				"args":    append(append([]string(nil), baseArgs...), "--hold", "4000"),
			},
		},
	})
	writeJSONFile(t, filepath.Join(projB, ".pi", "mcp.json"), map[string]any{
		"mcpServers": map[string]any{
			"OnlyB": map[string]any{
				"command": exe,
				"args":    baseArgs,
			},
		},
	})

	fs := NewFileServers()
	defer fs.Close()
	fs.Attach(fh)
	fs.AttachStarter(func() MachineProcessStarter {
		return MachineProcessStarterFunc(startExecPipe)
	})
	fs.Want(&McpFilesSwitches{MachineFile: false, ProjectFile: true})

	locA := harness.Location{Machine: "m1", Folder: base.FolderPath(projA)}
	locB := harness.Location{Machine: "m1", Folder: base.FolderPath(projB)}
	convKey := harness.ConversationKeyOf(durable.ConversationId(1))
	fh.mu.Lock()
	fh.locs[convKey] = &locA
	fh.mu.Unlock()
	fs.Sync(map[harness.ConversationKey]harness.Location{convKey: locA})

	// Ready returns in ~1s even though SlowStart is holding for 4s.
	_ = fs.Ready(ctx)

	waitUntil(t, 5*time.Second, func() bool {
		runs := fs.RunsAt(locA)
		var connected int
		for _, r := range runs {
			if r.Status().Kind == "connected" {
				connected++
			}
		}
		return connected >= 2
	}, "expected SharedName and OnlyA at locA to connect")

	// Add a Thing with same plain NamePart ("SharedName") -> Thing owns plain `mcp__SharedName`,
	// while file server `SharedName` hashes (`mcp__SharedName_<hash>`).
	thingShared := newFakeMcpThingView("SharedName", McpStatus{Kind: "connected"}, []McpTool{{Name: "echo"}}, "", map[string]bool{"use": true})
	res := BuildMcpPart([]harness.HeldThing{
		{Thing: "thing-shared", Kind: base.KindName(McpServerKind.Name), Ref: thingShared, Granted: map[string]bool{"use": true}},
	}, fs)

	var fileWhereTool, fileOnlyATool CodeModeTool
	var thingEchoNS, fileSharedNS string
	var hasSlowPending bool
	for _, ct := range res.Tools {
		if ct.Thing == "thing-shared" {
			thingEchoNS = ct.Namespace.Name
		} else if strings.HasPrefix(ct.Namespace.Name, "mcp__SharedName_") && strings.HasSuffix(ct.Name, "_where") {
			fileSharedNS = ct.Namespace.Name
			fileWhereTool = ct
		} else if strings.HasPrefix(ct.Namespace.Name, "mcp__OnlyA") && strings.HasSuffix(ct.Name, "_echo") {
			fileOnlyATool = ct
		}
	}
	for _, ns := range res.Namespaces {
		if ns.Name == "mcp__SlowStart" && ns.Pending {
			hasSlowPending = true
		}
	}
	if thingEchoNS != "mcp__SharedName" {
		t.Fatalf("expected Thing to take plain mcp__SharedName namespace, got %q", thingEchoNS)
	}
	if fileSharedNS == "" || fileWhereTool.ToolRegistration == nil || fileOnlyATool.ToolRegistration == nil {
		t.Fatalf("expected hashed SharedName file tools and OnlyA tool; got fileSharedNS=%q", fileSharedNS)
	}
	if !hasSlowPending {
		t.Fatalf("expected SlowStart in pending namespaces: %+v", res.Namespaces)
	}

	// Execute OnlyA tool in locA -> succeeds.
	toolAPI := fakeToolAPI{convID: durable.ConversationId(1)}
	ansA, err := fileOnlyATool.Execute(ctx, map[string]any{"text": "in-A"}, toolAPI)
	if err != nil || !strings.Contains(mustMarshalJSON(ansA), "in-A") {
		t.Fatalf("OnlyA execute = (%+v, %v)", ansA, err)
	}

	// Where at locA reports projA.
	whereRes, err := fileWhereTool.Execute(ctx, map[string]any{}, toolAPI)
	if err != nil || !whereRes.HasStructuredOutput || whereCWD(whereRes.StructuredOutput) != projA {
		t.Fatalf("SharedName where = (%+v, %v), want %q", whereRes, err, projA)
	}

	// Switch conversations away from locA to locB -> OnlyA run stops -> calling old OnlyA tool fails cleanly.
	envB := newSandboxedHomeEnv(t, homeDir, projB, "env-B")
	fh.mu.Lock()
	fh.envs["m1"] = envB
	fh.locs[convKey] = &locB
	fh.mu.Unlock()
	fs.Sync(map[harness.ConversationKey]harness.Location{convKey: locB})

	waitUntil(t, 5*time.Second, func() bool {
		return len(fs.RunsAt(locA)) == 0 && slices.ContainsFunc(fs.RunsAt(locB), func(r *FileServerRun) bool {
			return r.Server.Name == "OnlyB" && r.Status().Kind == "connected"
		})
	}, "expected locA runs removed and OnlyB connected after switching to locB")

	if _, err := fileOnlyATool.Execute(ctx, map[string]any{"text": "stale"}, toolAPI); err == nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected calling removed locA tool to fail")
	}
}

type fakeToolAPI struct {
	durable.ToolExecutionApi
	convID durable.ConversationId
}

func (f fakeToolAPI) ConversationId() durable.ConversationId {
	return f.convID
}
