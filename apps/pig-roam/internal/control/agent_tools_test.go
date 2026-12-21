package control

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/durable"
)

// Ports apps/p4/plugins/control/test/agent-tools.test.ts,
// agent-apply-replaced.test.ts, server.ts commands, and the pure restart/memo
// rules of agent-e2e.test.ts.

type fakeTx struct {
	durable.Tx
	conv *durable.ConversationRecord
}

func (f fakeTx) Conversation(_ durable.ConversationId) (*durable.ConversationRecord, error) {
	return f.conv, nil
}

type fakeToolAPI struct {
	durable.ToolExecutionApi
	convID durable.ConversationId
	conv   *durable.ConversationRecord

	mu    sync.Mutex
	memos map[string]any
}

func newFakeToolAPI(owner *durable.ConversationOwner) *fakeToolAPI {
	return &fakeToolAPI{
		convID: 1,
		conv:   &durable.ConversationRecord{Id: 1, Owner: owner},
		memos:  make(map[string]any),
	}
}

func (f *fakeToolAPI) ConversationId() durable.ConversationId { return f.convID }

func (f *fakeToolAPI) Commit(_ context.Context, change func(tx durable.Tx) (any, error), _ ...durable.CommitOptions) (any, error) {
	return change(fakeTx{conv: f.conv})
}

func (f *fakeToolAPI) MemoCandidate(_ context.Context, name string, candidate durable.JsonValue) (durable.JsonValue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cur, ok := f.memos[name]; ok {
		return cur, nil
	}
	f.memos[name] = candidate
	return candidate, nil
}

type fakeAgentServerControl struct {
	supervised bool
	stopped    atomic.Bool
	restarts   atomic.Int64
	applyFn    func(ctx context.Context) (ApplyOutcome, error)
	plugins    base.PluginsView
	onRestart  func()
}

func (f *fakeAgentServerControl) IsSupervised() bool { return f.supervised }
func (f *fakeAgentServerControl) Restart() {
	f.restarts.Add(1)
	if f.onRestart != nil {
		f.onRestart()
	}
}
func (f *fakeAgentServerControl) Stop() { f.stopped.Store(true) }
func (f *fakeAgentServerControl) Apply(ctx context.Context) (ApplyOutcome, error) {
	if f.applyFn != nil {
		return f.applyFn(ctx)
	}
	return ApplyOutcome{}, nil
}
func (f *fakeAgentServerControl) Plugins() base.PluginsView { return f.plugins }

func setupSessionWorld(t *testing.T) (*things.World, base.SessionId, base.ThingId) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "things.db")
	w, err := things.OpenWorld(dbPath, things.StoreConfig{Now: func() int64 { return 1_700_000_000_000 }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	w.RegisterInterfaceOwner(environments.MachineV1)
	w.RegisterKind(environments.ThisDevice)
	seeder := things.NewOneSeeding(w, nil)
	devID, err := seeder.Thing(environments.ThisDevice.Name)
	if err != nil {
		t.Fatal(err)
	}
	w.RegisterWorkspaceKind(&things.WorkspaceKindInfo{
		Name:   "p4.sessions.session",
		Leaf:   true,
		Agent:  true,
		Makers: things.MakersPeople,
	})
	owner := things.PersonCaller(w.MachineOwner())
	wsID, err := w.MakeWorkspace(owner, w.Pi(), "p4.sessions.session", "Session", nil, things.Without{})
	if err != nil {
		t.Fatal(err)
	}
	return w, base.SessionId(wsID), base.ThingId(devID)
}

func findTool(ext durable.Extension, name string) *durable.ToolRegistration {
	for _, tr := range ext.Tools {
		if tr.Name == name {
			return tr
		}
	}
	return nil
}

func TestAgentPluginsAdmission(t *testing.T) {
	ap := NewAgentPluginsObject(nil, nil, 1_700_000_000_000)
	if err := ap.Admit("s1", base.P4Principal{Kind: "worker", Session: "s1"}); err != nil {
		t.Fatalf("own worker should be admitted, got %v", err)
	}
	for _, denied := range []base.P4Principal{
		{Kind: "worker", Session: "s2"},
		{Kind: "person", Person: "p1"},
		{Kind: "server"},
	} {
		if err := ap.Admit("s1", denied); err == nil {
			t.Fatalf("expected principal %+v to be denied", denied)
		} else if ce, ok := data.IsChordError(err); !ok || ce.Code != data.CodeForbidden {
			t.Fatalf("expected forbidden for %+v, got %v", denied, err)
		}
	}
}

func TestAgentToolsApplyAndFailures(t *testing.T) {
	w, session, _ := setupSessionWorld(t)
	var callNum int
	ctrl := &fakeAgentServerControl{
		applyFn: func(_ context.Context) (ApplyOutcome, error) {
			callNum++
			if callNum == 1 {
				return ApplyOutcome{
					Steps: []ApplyStepOutcome{
						{
							Name: "server",
							Hosts: []ApplyHostOutcome{
								{
									Kind:    "reloaded",
									Host:    "server",
									Plugins: host.PluginChanges{Added: []string{"edited"}, Changed: []string{"alpha", "edited"}},
								},
							},
						},
					},
					RestartNeeded: []string{},
					Comparison:    base.BaseComparison{Kind: "compared"},
					Record: base.ApplyRecord{
						Seq:           1,
						AppliedAt:     100,
						Steps:         []base.ApplyStepRecord{{Name: "server", Hosts: []base.AppliedHost{{Kind: "reloaded", Host: "server", Failed: []base.FailedPlugin{}}}}},
						RestartNeeded: []string{},
						Comparison:    base.BaseComparison{Kind: "compared"},
					},
				}, nil
			}
			return ApplyOutcome{
				Steps: []ApplyStepOutcome{
					{Name: "server", Hosts: []ApplyHostOutcome{{Kind: "reloaded", Host: "server", Plugins: host.PluginChanges{}}}},
				},
				RestartNeeded: []string{},
				Comparison:    base.BaseComparison{Kind: "compared"},
				Record: base.ApplyRecord{
					Seq:       2,
					AppliedAt: 200,
					Steps: []base.ApplyStepRecord{
						{
							Name: "server",
							Hosts: []base.AppliedHost{
								{
									Kind: "reloaded",
									Host: "server",
									Failed: []base.FailedPlugin{
										{Plugin: "edited", Lines: []string{`plugin "edited": its server facet failed to build:`, `edited.server.ts:2:21: Expected ";"`}},
									},
								},
							},
						},
					},
					RestartNeeded: []string{},
					Comparison:    base.BaseComparison{Kind: "compared"},
				},
			}, nil
		},
	}

	ap := NewAgentPluginsObject(func() ServerControl { return ctrl }, NewThingsWorkGate(func() *things.World { return w }), 1_700_000_000_000)
	ext := BuildExtension(session, DirectAgentPluginsScope(ap))
	if ext.Extension.Namespace == nil || ext.Extension.Namespace.Name != ControlTools {
		t.Fatalf("unexpected namespace: %+v", ext.Extension.Namespace)
	}
	applyTool := findTool(*ext.Extension, ApplyTool)
	if applyTool == nil || !applyTool.Deferred || !slices.Equal(applyTool.Callers, []durable.ToolCaller{durable.CallerTools}) {
		t.Fatalf("apply tool should be hidden behind codemode: %+v", applyTool)
	}

	api := newFakeToolAPI(nil)
	res1, err := applyTool.Execute(context.Background(), map[string]any{}, api)
	if err != nil {
		t.Fatalf("apply 1 failed: %v", err)
	}
	if res1.IsError == nil || *res1.IsError {
		t.Fatalf("clean apply should have IsError=false, got %v", res1.IsError)
	}
	ans1, ok := res1.StructuredOutput.(ApplyToolAnswer)
	if !ok || ans1.Kind != ApplyToolKindApplied || !slices.Equal(ans1.Plugins, []string{"alpha", "edited"}) || ans1.Record == nil || ans1.Record.Seq != 1 {
		t.Fatalf("unexpected structured output 1: %+v", res1.StructuredOutput)
	}
	text1 := res1.Output[0].(ai.TextContent).Text
	if !strings.Contains(text1, "Applied: 2 plugins (alpha, edited)") {
		t.Fatalf("unexpected text 1: %q", text1)
	}

	// Broken plugin build: IsError=true, record still returned with located lines.
	res2, err := applyTool.Execute(context.Background(), map[string]any{}, api)
	if err != nil {
		t.Fatalf("apply 2 returned error instead of error tool result: %v", err)
	}
	if res2.IsError == nil || !*res2.IsError {
		t.Fatalf("failed apply must set IsError=true")
	}
	ans2 := res2.StructuredOutput.(ApplyToolAnswer)
	if ans2.Kind != ApplyToolKindApplied || ans2.Record == nil || ans2.Record.Seq != 2 {
		t.Fatalf("failed apply must still return record: %+v", ans2)
	}
	text2 := res2.Output[0].(ai.TextContent).Text
	if !strings.Contains(text2, `edited.server.ts:2:21: Expected ";"`) {
		t.Fatalf("expected located failure line in output, got %q", text2)
	}
}

func TestAgentToolsNoWorkRefused(t *testing.T) {
	w, session, devID := setupSessionWorld(t)
	owner := things.PersonCaller(w.MachineOwner())
	// Hide ThisDevice in the session: agents hold no Work on it.
	if err := w.HideThing(owner, string(session), string(devID), false); err != nil {
		t.Fatal(err)
	}

	ctrl := &fakeAgentServerControl{supervised: true}
	ap := NewAgentPluginsObject(func() ServerControl { return ctrl }, NewThingsWorkGate(func() *things.World { return w }), 1_700_000_000_000)
	ext := BuildExtension(session, DirectAgentPluginsScope(ap))
	api := newFakeToolAPI(nil)

	for _, name := range []string{ApplyTool, RestartTool} {
		tr := findTool(*ext.Extension, name)
		_, err := tr.Execute(context.Background(), map[string]any{}, api)
		ce, ok := data.IsChordErrorCode(err, data.CodeForbidden)
		if !ok {
			t.Fatalf("%s without Work: got err=%v, want forbidden", name, err)
		}
		if !strings.Contains(ce.Message, "need Work on This device") {
			t.Fatalf("%s message = %q, want mention of Work on This device", name, ce.Message)
		}
		obj, ok := ce.Details.(*delta.JsonObject)
		if !ok {
			t.Fatalf("%s expected details object, got %T", name, ce.Details)
		}
		msgVal, _ := obj.Get("message")
		if msg, ok := msgVal.(contracts.MessageData); !ok || msg.Key != MsgNoWork {
			t.Fatalf("%s details.message = %#v, want MsgNoWork", name, msgVal)
		}
	}

	// Re-show ThisDevice: agents hold Work again.
	if err := w.HideThing(owner, string(session), string(devID), true); err != nil {
		t.Fatal(err)
	}
	res, err := findTool(*ext.Extension, ApplyTool).Execute(context.Background(), map[string]any{}, api)
	if err != nil {
		t.Fatalf("apply after re-showing ThisDevice failed: %v", err)
	}
	if res.IsError != nil && *res.IsError {
		t.Fatalf("expected clean apply after re-showing ThisDevice")
	}
}

func TestAgentToolsMainScopeRefusesSubagent(t *testing.T) {
	w, session, _ := setupSessionWorld(t)
	ctrl := &fakeAgentServerControl{supervised: true}
	ap := NewAgentPluginsObject(func() ServerControl { return ctrl }, NewThingsWorkGate(func() *things.World { return w }), 1_700_000_000_000)
	ext := BuildExtension(session, DirectAgentPluginsScope(ap))
	restartTool := findTool(*ext.Extension, RestartTool)
	if restartTool.Replay != durable.ReplaySafe {
		t.Fatalf("RestartTool.Replay = %q, want safe", restartTool.Replay)
	}

	subAPI := newFakeToolAPI(&durable.ConversationOwner{ConversationId: 1, TaskId: 1})
	_, err := restartTool.Execute(context.Background(), map[string]any{}, subAPI)
	if ce, ok := data.IsChordErrorCode(err, data.CodeForbidden); !ok || !strings.Contains(ce.Message, "for the session's top-level conversations, not a subagent's") {
		t.Fatalf("subagent restart got (%v), want forbidden top-level-only error", err)
	}
	if ctrl.restarts.Load() != 0 {
		t.Fatalf("subagent call must not trigger restart")
	}
}

func TestAgentToolsUnsupervisedRestartRefused(t *testing.T) {
	w, session, _ := setupSessionWorld(t)
	ctrl := &fakeAgentServerControl{supervised: false}
	ap := NewAgentPluginsObject(func() ServerControl { return ctrl }, NewThingsWorkGate(func() *things.World { return w }), 1_700_000_000_000)
	ext := BuildExtension(session, DirectAgentPluginsScope(ap))
	api := newFakeToolAPI(nil)

	_, err := findTool(*ext.Extension, RestartTool).Execute(context.Background(), map[string]any{}, api)
	if ce, ok := data.IsChordErrorCode(err, data.CodeUnavailable); !ok || !strings.Contains(ce.Message, "without a supervisor") {
		t.Fatalf("unsupervised restart got (%v), want unavailable mentioning without a supervisor", err)
	}
	if ctrl.restarts.Load() != 0 {
		t.Fatalf("unsupervised restart must not call Restart")
	}
}

type releasedScope struct{}

func (releasedScope) WithAgentPlugins(_ context.Context, _ base.SessionId, _ func(context.Context, AgentPluginsClient) error) error {
	return data.NewChordError(data.ChordErrorInit{
		Code:    data.CodeReleased,
		Message: "object released during reload",
	}, nil)
}

func TestAgentToolsApplyReplaced(t *testing.T) {
	// Ports test/agent-apply-replaced.test.ts:
	// when the server control object is released under the call, apply answers
	// { kind: "replaced" } as a non-error result.
	ext := BuildExtension("s1", releasedScope{})
	applyTool := findTool(*ext.Extension, ApplyTool)
	res, err := applyTool.Execute(context.Background(), map[string]any{}, newFakeToolAPI(nil))
	if err != nil {
		t.Fatalf("released apply returned error instead of replaced answer: %v", err)
	}
	if res.IsError != nil && *res.IsError {
		t.Fatalf("replaced apply must not be an error result")
	}
	ans, ok := res.StructuredOutput.(ApplyToolAnswer)
	if !ok || ans.Kind != ApplyToolKindReplaced || ans.Record != nil {
		t.Fatalf("unexpected replaced structured output: %+v", res.StructuredOutput)
	}
	raw, err := json.Marshal(ans)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"kind":"replaced"`) || strings.Contains(string(raw), "record") {
		t.Fatalf("unexpected replaced JSON: %s", raw)
	}
	text := res.Output[0].(ai.TextContent).Text
	if text != ReplacedText || strings.Contains(strings.ToLower(text), "failed") {
		t.Fatalf("unexpected replaced text: %q", text)
	}
}

type swappableAgentScope struct {
	mu      sync.Mutex
	current *AgentPluginsObject
}

func (s *swappableAgentScope) WithAgentPlugins(ctx context.Context, session base.SessionId, fn func(context.Context, AgentPluginsClient) error) error {
	s.mu.Lock()
	cur := s.current
	s.mu.Unlock()
	return DirectAgentPluginsScope(cur).WithAgentPlugins(ctx, session, fn)
}

func TestAgentToolsRestartMemoAndWait(t *testing.T) {
	w, session, _ := setupSessionWorld(t)
	restartedCh := make(chan struct{})
	var once sync.Once
	ctrl := &fakeAgentServerControl{
		supervised: true,
		onRestart:  func() { once.Do(func() { close(restartedCh) }) },
	}
	gate := NewThingsWorkGate(func() *things.World { return w })
	ap1 := NewAgentPluginsObject(func() ServerControl { return ctrl }, gate, 1000)
	scope := &swappableAgentScope{current: ap1}
	ext := BuildExtension(session, scope, WorkerOptions{RestartWait: 80 * time.Millisecond})
	restartTool := findTool(*ext.Extension, RestartTool)
	api := newFakeToolAPI(nil)

	// Run 1: memoizes server start time (1000), asks restart, then waits for worker close.
	// If the server closes the worker (ctx cancels), the tool does NOT answer early.
	ctx1, cancel1 := context.WithCancel(context.Background())
	go func() {
		<-restartedCh
		cancel1()
	}()
	_, err := restartTool.Execute(ctx1, map[string]any{}, api)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("first restart run should be interrupted by close, got (%v)", err)
	}
	if ctrl.restarts.Load() != 1 {
		t.Fatalf("restarts after run 1 = %d, want 1", ctrl.restarts.Load())
	}

	// Run 2 (on the next worker, against a server started later at 2000):
	// finds Started (2000) != memoized (1000), asks NO second restart, and answers { restarted: true }.
	scope.mu.Lock()
	scope.current = NewAgentPluginsObject(func() ServerControl { return ctrl }, gate, 2000)
	scope.mu.Unlock()

	res2, err := restartTool.Execute(context.Background(), map[string]any{}, api)
	if err != nil {
		t.Fatalf("rerun after restart failed: %v", err)
	}
	if ctrl.restarts.Load() != 1 {
		t.Fatalf("rerun must not ask a second restart, got restarts=%d", ctrl.restarts.Load())
	}
	ans, ok := res2.StructuredOutput.(RestartToolAnswer)
	if !ok || !ans.Restarted {
		t.Fatalf("unexpected restart answer: %+v", res2.StructuredOutput)
	}
	if got := res2.Output[0].(ai.TextContent).Text; got != RestartedText {
		t.Fatalf("restart output = %q, want %q", got, RestartedText)
	}

	// Run where server never closes within RestartWait: returns timeout error.
	ctrlStuck := &fakeAgentServerControl{supervised: true}
	apStuck := NewAgentPluginsObject(func() ServerControl { return ctrlStuck }, gate, 3000)
	extStuck := BuildExtension(session, DirectAgentPluginsScope(apStuck), WorkerOptions{RestartWait: 20 * time.Millisecond})
	_, err = findTool(*extStuck.Extension, RestartTool).Execute(context.Background(), map[string]any{}, newFakeToolAPI(nil))
	if err == nil || !strings.Contains(err.Error(), "has not restarted within 2 minutes") {
		t.Fatalf("expected restart timeout error, got %v", err)
	}
}

type recordingPluginsHost struct {
	pluginsContract *contracts.Contract
	accepts         contracts.AcceptsTable
	pluginsObj      *PluginsObject
	agentContract   *contracts.Contract
	agentObj        *AgentPluginsObject
}

func (r *recordingPluginsHost) ServePluginsObject(contract *contracts.Contract, accepts contracts.AcceptsTable, obj *PluginsObject) error {
	r.pluginsContract = contract
	r.accepts = accepts
	r.pluginsObj = obj
	return nil
}

func (r *recordingPluginsHost) ServeAgentPlugins(contract *contracts.Contract, obj *AgentPluginsObject) error {
	r.agentContract = contract
	r.agentObj = obj
	return nil
}

func TestServerFacetAndCommands(t *testing.T) {
	rec := base.ApplyRecord{
		Seq:           7,
		AppliedAt:     1000,
		Steps:         []base.ApplyStepRecord{{Name: "server", Hosts: []base.AppliedHost{{Kind: "reloaded", Host: "server"}}}},
		RestartNeeded: []string{"server/main.go"},
		Comparison:    base.BaseComparison{Kind: "compared"},
	}
	ctrl := &fakeAgentServerControl{
		applyFn: func(_ context.Context) (ApplyOutcome, error) {
			return ApplyOutcome{Record: rec}, nil
		},
	}

	stopCmd := StopCommand(func() ServerControl { return ctrl })
	stopRes, err := stopCmd.Run(context.Background())
	if err != nil || stopRes != "stopping" || !ctrl.stopped.Load() {
		t.Fatalf("StopCommand = (%v, %v, stopped=%v)", stopRes, err, ctrl.stopped.Load())
	}

	applyCmd := ApplyCommand(func() ServerControl { return ctrl })
	applyRes, err := applyCmd.Run(context.Background())
	if err != nil || applyRes == nil {
		t.Fatalf("ApplyCommand = (%v, %v)", applyRes, err)
	}
	raw, err := json.Marshal(applyRes)
	if err != nil {
		t.Fatal(err)
	}
	var ans base.ApplyAnswer
	if err := json.Unmarshal(raw, &ans); err != nil {
		t.Fatal(err)
	}
	if ans.Seq != 7 || !slices.Equal(ans.Lines, []string{
		"server  server  reloaded",
		"restart needed: server/main.go (pig-roam restart applies it)",
	}) {
		t.Fatalf("unexpected ApplyCommand answer: %+v", ans)
	}

	// ServerFacet wires commands and PluginsHost objects on a real Chord host.
	ph := &recordingPluginsHost{}
	srvAddr := base.ServerAddress()
	h, err := host.CreateHost(host.HostOptions{
		Address:      &srvAddr,
		Principal:    base.ServerPrincipalValue,
		PrincipalKey: base.PrincipalKeyFunc,
		OnError:      func(host.HostError) {},
	})
	if err != nil {
		t.Fatalf("CreateHost: %v", err)
	}
	defer func() { _ = h.Close(context.Background()) }()

	facet := ServerFacet(ServerDeps{
		Control:     func() ServerControl { return ctrl },
		PluginsHost: ph,
		StartedAt:   12345,
	})
	rep, err := h.Load([]host.HostFacet{
		{Name: "p4.server", Facet: base.ServerCoreFacet(&base.ServerRuntime{}, nil)},
		{Name: PluginName, Facet: facet},
	}, context.Background())
	if err != nil || len(rep.Failed) != 0 {
		t.Fatalf("host.Load = (%+v, %v)", rep, err)
	}

	cmdsVal, err := h.Registry(context.Background(), base.EraseRegistry(base.ServerCommandsRegistry), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	cmds := cmdsVal.Value().(map[string]base.ServerCommand)
	if len(cmds) != 2 {
		t.Fatalf("expected 2 ServerCommands contributed, got %d", len(cmds))
	}
	if _, ok := cmds[ShortStop]; !ok {
		t.Fatalf("missing %q command in %v", ShortStop, cmds)
	}
	if _, ok := cmds[ShortApply]; !ok {
		t.Fatalf("missing %q command in %v", ShortApply, cmds)
	}
	if ph.pluginsContract != ControlPlugins || ph.agentContract != AgentPlugins || ph.pluginsObj == nil || ph.agentObj == nil || ph.agentObj.Started() != 12345 {
		t.Fatalf("PluginsHost did not receive expected objects: %+v", ph)
	}
}
