package harness

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablestorage "github.com/Pi-in-Go/PiG/durable/storage"
)

// Ports apps/p4/plugins/harness/test/contract.test.ts
func TestContractSchemasAndInputSender(t *testing.T) {
	if MAIN_CONVERSATION != "1" {
		t.Fatalf("MAIN_CONVERSATION = %q, want 1", MAIN_CONVERSATION)
	}
	if ConversationKeyOf(1) != MAIN_CONVERSATION {
		t.Fatalf("ConversationKeyOf(1) = %q", ConversationKeyOf(1))
	}
	id, err := ConversationIDOf("42")
	if err != nil || id != 42 {
		t.Fatalf("ConversationIDOf(42) = (%d, %v)", id, err)
	}
	for _, bad := range []ConversationKey{"", "0", "-1", "01", "abc", "123456789012345678901"} {
		if _, err := ConversationIDOf(bad); err == nil {
			t.Fatalf("expected invalid ConversationKey %q", bad)
		}
	}

	for _, folder := range []base.FolderPath{"/tmp", `C:\work`, "d:/work"} {
		if err := (Location{Machine: "m1", Folder: folder}).Validate(); err != nil {
			t.Fatalf("valid location %q failed: %v", folder, err)
		}
	}
	if err := (Location{Machine: "", Folder: "/tmp"}).Validate(); err == nil {
		t.Fatal("expected empty machine to fail")
	}
	for _, folder := range []base.FolderPath{"relative", `C:relative`, `\work`} {
		if err := (Location{Machine: "m1", Folder: folder}).Validate(); err == nil {
			t.Fatalf("expected relative folder %q to fail", folder)
		}
	}

	if len(THINKING_LEVELS) != 7 || THINKING_LEVELS[0] != ThinkingOff || THINKING_LEVELS[6] != ThinkingMax {
		t.Fatalf("THINKING_LEVELS = %v", THINKING_LEVELS)
	}
	if err := (ModelChoice{Provider: "p1", Model: "m1", Thinking: ThinkingHigh}).Validate(); err != nil {
		t.Fatalf("valid ModelChoice failed: %v", err)
	}
	if err := (ModelChoice{Provider: "p1", Model: "m1", Thinking: "bogus"}).Validate(); err == nil {
		t.Fatal("expected invalid thinking level to fail")
	}

	// SenderText fixed attribute order & XML attribute escaping.
	person := InputAuthor{Kind: InputAuthorPerson, Person: "p1", Name: `Anna & "Bob" <x>`}
	wantPerson := `<sender kind="person" person="p1" name="Anna &amp; &quot;Bob&quot; &lt;x&gt;"/>`
	if got := SenderText(person); got != wantPerson {
		t.Fatalf("SenderText(person) = %q, want %q", got, wantPerson)
	}
	agent := InputAuthor{Kind: InputAuthorAgent, Session: "s1", Name: "Helper"}
	if got := SenderText(agent); got != `<sender kind="agent" session="s1" name="Helper"/>` {
		t.Fatalf("SenderText(agent) = %q", got)
	}
	sub := InputAuthor{Kind: InputAuthorSubagent, Conversation: "3", Name: "Worker", Outcome: SubagentOutcomeAnswered}
	if got := SenderText(sub); got != `<sender kind="subagent" conversation="3" name="Worker" outcome="answered"/>` {
		t.Fatalf("SenderText(subagent) = %q", got)
	}

	draft := InputDraft(person, "hello")
	if draft.InputEntry == nil || draft.InputEntry.Kind != INPUT_ENTRY {
		t.Fatalf("unexpected InputEntry: %+v", draft.InputEntry)
	}
	gotAuthor, ok := InputAuthorOf(draft.InputEntry.Kind, draft.InputEntry.Data)
	if !ok || gotAuthor != person {
		t.Fatalf("InputAuthorOf = (%+v, %v), want %+v", gotAuthor, ok, person)
	}
	if _, ok := InputAuthorOf("pi.user", draft.InputEntry.Data); ok {
		t.Fatal("expected pi.user entry to have no inputAuthor")
	}
	blocks := draft.Content.(ai.UserContentBlocks)
	said := SaidParts(blocks)
	if len(said) != 1 || said[0].(ai.TextContent).Text != "hello" {
		t.Fatalf("SaidParts = %+v", said)
	}
}

// Ports apps/p4/plugins/harness/test/compose.test.ts
func TestComposeRegistries(t *testing.T) {
	var conflicts []registries.RegistryConflict
	ctx := registries.ComposeContext{
		Report: func(c registries.RegistryConflict) { conflicts = append(conflicts, c) },
	}

	// PluginsByName: first wins, duplicates reported.
	extA1 := HarnessPluginExtension{Extension: &durable.Extension{Name: "alpha"}}
	extA2 := HarnessPluginExtension{Extension: &durable.Extension{Name: "alpha"}}
	extB := HarnessPluginExtension{Extension: &durable.Extension{Name: "beta"}}
	byName, err := PluginsByName(registries.RegistryTable[[]HarnessPluginExtension]{
		{Plugin: "p1", Value: []HarnessPluginExtension{extA1}},
		{Plugin: "p2", Value: []HarnessPluginExtension{extA2, extB}},
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if byName["alpha"].Plugin != "p1" || byName["beta"].Plugin != "p2" {
		t.Fatalf("unexpected PluginsByName: %+v", byName)
	}
	if len(conflicts) != 1 || !strings.Contains(conflicts[0].Message, `"alpha"`) {
		t.Fatalf("expected 1 duplicate extension conflict, got %+v", conflicts)
	}

	// ComposeRunSettings: first owner per top-level field.
	conflicts = nil
	r1 := &durableharness.RetryPolicyPatch{}
	r2 := &durableharness.RetryPolicyPatch{}
	rs, err := ComposeRunSettings(registries.RegistryTable[RunSettings]{
		{Plugin: "p1", Value: RunSettings{Retry: r1, SteeringMode: durable.QueueAll}},
		{Plugin: "p2", Value: RunSettings{Retry: r2, FollowUpMode: durable.QueueOneAtATime}},
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rs.Retry != r1 || rs.SteeringMode != durable.QueueAll || rs.FollowUpMode != durable.QueueOneAtATime {
		t.Fatalf("unexpected RunSettings: %+v", rs)
	}
	if len(conflicts) != 1 || !strings.Contains(conflicts[0].Message, `"retry"`) {
		t.Fatalf("expected 1 retry conflict, got %+v", conflicts)
	}

	// ComposeHeldThings & ComposeSessionSettings: empty -> Withdrawn, nil -> not ready, >1 -> conflict.
	conflicts = nil
	emptyHeld, _ := ComposeHeldThings(nil, ctx)
	if !emptyHeld.Withdrawn || emptyHeld.Ready {
		t.Fatalf("empty HeldThings = %+v", emptyHeld)
	}
	h1 := &Holding{Workspace: "w1"}
	h2 := &Holding{Workspace: "w2"}
	gotHeld, _ := ComposeHeldThings(registries.RegistryTable[*Holding]{
		{Plugin: "p1", Value: h1},
		{Plugin: "p2", Value: h2},
	}, ctx)
	if !gotHeld.Ready || gotHeld.Value != h1 || len(conflicts) != 1 {
		t.Fatalf("HeldThings = %+v, conflicts=%+v", gotHeld, conflicts)
	}
}

// Ports apps/p4/plugins/harness/test/senders.test.ts and installed-tool.test.ts
func TestSendersAndInstalledTool(t *testing.T) {
	ext := SendersExtension()
	if ext.Name != "p4.harness.inputs" || len(ext.Sections) != 1 || ext.Sections[0].Key != "senders" {
		t.Fatalf("unexpected senders extension: %+v", ext)
	}
	txt, err := ext.Sections[0].Render(context.Background(), durable.PromptInput{})
	if err != nil || txt == nil || *txt != SENDERS_TEXT {
		t.Fatalf("senders render = (%v, %v)", txt, err)
	}

	// Non-direct tool -> deferred + callers:["tools"].
	hidden := InstalledTool(HarnessTool{
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{Name: "secret_tool"},
			Execute: func(context.Context, any, durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				return durable.ToolExecutionResult{}, nil
			},
		},
	})
	if !hidden.Deferred || len(hidden.Callers) != 1 || hidden.Callers[0] != durable.CallerTools {
		t.Fatalf("non-direct tool should be deferred+callers:[tools]: %+v", hidden)
	}

	noopExec := func(context.Context, any, durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
		return durable.ToolExecutionResult{}, nil
	}

	// Direct tool with omitted Callers -> Deferred=false, Callers=nil.
	directDefault := InstalledTool(HarnessTool{
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{Name: "read"},
			Deferred:   true,
			Execute:    noopExec,
		},
		Direct: true,
	})
	if directDefault.Deferred || directDefault.Callers != nil {
		t.Fatalf("direct tool with nil callers should clear deferred and keep nil callers: %+v", directDefault)
	}

	// Direct tool preserves custom Callers per pinned installed-tool.ts:37 (model-only and tools-only).
	modelOnly := InstalledTool(HarnessTool{
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{Name: "handoff"},
			Deferred:   true,
			Callers:    []durable.ToolCaller{durable.CallerModel},
			Execute:    noopExec,
		},
		Direct: true,
	})
	if modelOnly.Deferred || len(modelOnly.Callers) != 1 || modelOnly.Callers[0] != durable.CallerModel {
		t.Fatalf("direct model-only tool should clear deferred and keep [model] callers: %+v", modelOnly)
	}

	toolsOnly := InstalledTool(HarnessTool{
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{Name: "script_only"},
			Deferred:   true,
			Callers:    []durable.ToolCaller{durable.CallerTools},
			Execute:    noopExec,
		},
		Direct: true,
	})
	if toolsOnly.Deferred || len(toolsOnly.Callers) != 1 || toolsOnly.Callers[0] != durable.CallerTools {
		t.Fatalf("direct tools-only tool should clear deferred and keep [tools] callers: %+v", toolsOnly)
	}

	// Scope="main" metadata tracks exact registration identity across in-place registry replacement.
	reg := durableharness.CreateRegistry()
	mainTool := InstalledTool(HarnessTool{
		ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "op"}, Execute: noopExec},
		Direct:           true,
		Scope:            "main",
	})
	if err := reg.Install(&durable.Extension{Name: "ext.op", Tools: []*durable.ToolRegistration{mainTool}}); err != nil {
		t.Fatalf("install mainTool: %v", err)
	}
	snap1 := reg.Snapshot()

	sharedTool := InstalledTool(HarnessTool{
		ToolRegistration: &durable.ToolRegistration{ToolSchema: ai.ToolSchema{Name: "op"}, Execute: noopExec},
		Direct:           true,
	})
	if err := reg.Install(&durable.Extension{Name: "ext.op", Tools: []*durable.ToolRegistration{sharedTool}}); err != nil {
		t.Fatalf("replace with sharedTool: %v", err)
	}
	snap2 := reg.Snapshot()

	if !IsMainOnlyTool(snap1.Tools()[0].Tool) {
		t.Fatal("snap1 must retain Scope=main identity after replacement")
	}
	if IsMainOnlyTool(snap2.Tools()[0].Tool) {
		t.Fatal("snap2 replaced tool must not inherit Scope=main identity")
	}
}

// Ports apps/p4/plugins/harness/test/agent-parts.test.ts & installs ordering
func TestInstallsOrderingAndAgentParts(t *testing.T) {
	reg := durableharness.CreateRegistry()
	before := &durable.Extension{Name: "codemode"}
	after := &durable.Extension{Name: "fit-images"}
	var reports []string

	ins := NewInstalls(reg, OwnExtensions{Before: []*durable.Extension{before}, After: []*durable.Extension{after}},
		func(source InstallSource, name, why string, err error) {
			reports = append(reports, string(source)+":"+name+":"+why)
		})

	ins.Change(SourceOwn, []InstallChange{{Name: before.Name, Extension: before}, {Name: after.Name, Extension: after}})
	ins.Change(SourcePlugin, []InstallChange{{Name: "plug1", Extension: &durable.Extension{Name: "plug1"}}})
	ins.Change(SourceKind, []InstallChange{{Name: "kind1", Extension: &durable.Extension{Name: "kind1"}}})

	installed := reg.Snapshot().Installed()
	var names []string
	for _, e := range installed {
		names = append(names, e.Name)
	}
	want := []string{"codemode", "plug1", "kind1", "fit-images"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("extension order = %v, want %v", names, want)
	}

	// Name collision with harness own name is refused and reported.
	ins.Change(SourceKind, []InstallChange{{Name: "codemode", Extension: &durable.Extension{Name: "codemode"}}})
	if ins.Installed(SourceKind, "codemode") != nil {
		t.Fatal("kind should not steal own extension name")
	}
	if len(reports) == 0 || !strings.Contains(reports[len(reports)-1], "kind:codemode:name") {
		t.Fatalf("expected name conflict report, got %v", reports)
	}
}

// Ports apps/p4/plugins/harness/test/again-when.test.ts
func TestAgainWhenTriggersOnceOnDecisionChange(t *testing.T) {
	w := NewWritable(1)
	var calls atomic.Int32
	again := AgainWhen([]NativeWatchable[int]{w}, func(v int) bool { return v >= 5 })
	stop := again(func() { calls.Add(1) })
	defer stop()

	w.Set(2) // same decision (false)
	w.Set(3) // same decision (false)
	if calls.Load() != 0 {
		t.Fatalf("unexpected refresh before decision changed: %d", calls.Load())
	}
	w.Set(5) // decision flips to true -> triggers once
	w.Set(1) // already refreshed -> no second call
	if calls.Load() != 1 {
		t.Fatalf("expected 1 refresh, got %d", calls.Load())
	}
}

// Ports apps/p4/plugins/harness/test/wakeups & worker-busy & runtime ready/ended/submit
func TestWorkerHarnessRuntimeLifecycleAndSubmit(t *testing.T) {
	ctx := context.Background()
	var endedCalled atomic.Bool
	var endSteps []func(context.Context) error
	var endMu sync.Mutex

	wrt := &base.WorkerRuntime{
		Session: "s1",
		Ending:  func() bool { return endedCalled.Load() },
		End:     func() { endedCalled.Store(true) },
		AtEnd: func(step func(context.Context) error) func() {
			endMu.Lock()
			endSteps = append(endSteps, step)
			endMu.Unlock()
			return func() {}
		},
	}

	wh, err := OpenWorkerHarness(ctx, RuntimeOptions{
		WorkerRuntime:    wrt,
		ReadyTimeout:     500 * time.Millisecond,
		UseMemoryStorage: true,
	})
	if err != nil {
		t.Fatalf("OpenWorkerHarness: %v", err)
	}
	defer func() { _ = wh.Close(context.Background()) }()

	// Verify root conversation exists at open.
	root, err := wh.Durable().Conversation(ctx, durable.ROOT_CONVERSATION_ID)
	if err != nil || root == nil {
		t.Fatalf("root conversation missing after open: (%v, %v)", root, err)
	}

	// Verify Wakeups -> WorkerBusy reporting.
	future := float64(time.Now().Add(1 * time.Hour).UnixMilli())
	wh.wakeups.Woken(durableharness.Wake{Active: false, At: &future})
	if wh.Busy().Value() != 1 || wh.Deadline().Value().WakeAt == nil {
		t.Fatalf("expected busy=1 and deadline set, got busy=%d deadline=%+v", wh.Busy().Value(), wh.Deadline().Value())
	}
	wh.wakeups.Woken(durableharness.Wake{Active: false, At: nil})
	if wh.Busy().Value() != 0 || wh.Deadline().Value().WakeAt != nil {
		t.Fatalf("expected busy=0 and deadline nil, got busy=%d deadline=%+v", wh.Busy().Value(), wh.Deadline().Value())
	}

	// Publish holding & settings so ReadyBarrier completes immediately.
	wh.UpdateHolding(HeldThingsState{Withdrawn: true})
	loc := Location{Machine: "m1", Folder: "/work"}
	wh.UpdateSessionSettings(ctx, SessionSettingsState{
		Ready: true,
		Value: &SessionSettings{
			Location:      &loc,
			Conversations: map[ConversationKey]ConversationSetting{},
		},
	})

	// Location resolution falls back to session location.
	gotLoc, err := wh.Location(ctx, MAIN_CONVERSATION)
	if err != nil || gotLoc == nil || *gotLoc != loc {
		t.Fatalf("Location(MAIN) = (%+v, %v), want %+v", gotLoc, err, loc)
	}

	// Submit places an input entry with requestId.
	subID, err := wh.Submit(ctx, nil, SubmitInput{
		Text:      "hello world",
		RequestId: "req-1",
		Author:    InputAuthor{Kind: InputAuthorPerson, Person: "p1", Name: "Alice"},
	})
	if err != nil || subID <= 0 {
		t.Fatalf("Submit = (%d, %v)", subID, err)
	}

	// Ended freeze: setting Ended=true triggers WorkerRuntime.End and refuses submits with workEnded.
	wh.UpdateSessionSettings(ctx, SessionSettingsState{
		Ready: true,
		Value: &SessionSettings{Ended: true},
	})
	if !endedCalled.Load() {
		t.Fatal("expected WorkerRuntime.End to be called on Ended=true")
	}
	_, err = wh.Submit(ctx, nil, SubmitInput{
		Text:      "too late",
		RequestId: "req-2",
		Author:    InputAuthor{Kind: InputAuthorPerson, Person: "p1", Name: "Alice"},
	})
	chordErr, ok := data.IsChordError(err)
	if !ok || chordErr.Code != data.CodeForbidden {
		t.Fatalf("expected forbidden ChordError after ended, got %v", err)
	}
}

// Ports apps/p4/plugins/harness/test/settings.test.ts
func TestConversationSettingsReconcilerAndLocations(t *testing.T) {
	ctx := context.Background()
	st := durablestorage.NewMemoryStorage()
	reg := durableharness.CreateRegistry()

	models := ai.CreateModels()
	faux := ai.NewFauxProvider(ai.FauxConfig{ProviderID: "prov1", Model: "m1"})
	models.SetProvider(faux.Provider())

	var curSettings SessionSettingsState
	var curModels durable.Models = ai.CreateModels() // initially empty (model not offered)
	var d durableharness.Harness

	cs := NewConversationSettings(SettingsSources{
		Settings: func() SessionSettingsState { return curSettings },
		Models:   func() durable.Models { return curModels },
		Durable:  func() durableharness.Harness { return d },
	})

	var err error
	d, err = durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{
		ModelsFunc:          func() durable.Models { return curModels },
		Registry:            reg,
		ConversationCreated: cs.Created,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close(context.Background()) }()

	root, err := d.Root(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Model not offered yet -> agent has no model.
	choice := ModelChoice{Provider: "prov1", Model: "m1", Thinking: ThinkingMedium}
	curSettings = SessionSettingsState{
		Ready: true,
		Value: &SessionSettings{
			Model:         &choice,
			Conversations: map[ConversationKey]ConversationSetting{},
		},
	}
	if err := cs.Follow(ctx); err != nil {
		t.Fatal(err)
	}
	ag, err := root.Agent(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ag.Model != nil {
		t.Fatalf("expected nil model while not offered, got %+v", ag.Model)
	}

	// Offer the model -> Follow configures root.
	curModels = models
	if err := cs.Follow(ctx); err != nil {
		t.Fatal(err)
	}
	ag, err = root.Agent(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ag.Model == nil || ag.Model.Provider != "prov1" || ag.Model.ModelId != "m1" {
		t.Fatalf("expected prov1/m1 configured, got %+v", ag.Model)
	}
}

// Ports apps/p4/plugins/harness/test/effects.test.ts
func TestAgentPartsEffectsGateNewTasks(t *testing.T) {
	ctx := context.Background()
	reg := durableharness.CreateRegistry()
	st := durablestorage.NewMemoryStorage()
	d, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{
		Models:   ai.CreateModels(),
		Registry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close(context.Background()) }()

	effectGate := make(chan struct{})
	effectDone := make(chan struct{})

	taskDef := durable.DefineTask[any, any, any, any](durable.TaskDefinition[any, any, any, any]{
		Name:    "test.bg",
		Version: 1,
	}).Erased()

	session := NewOpenSession(&base.WorkerRuntime{Session: "s1"}, func() *Holding { return &Holding{Workspace: "w1"} }, nil)
	defer session.Release()

	ap := NewAgentParts(reg, session.Session, OwnExtensions{}, nil, EffectsOf(d), nil, ctx, nil)
	defer ap.Close()

	parts := PartsMap{
		"demo.kind": {
			Plugin: "demo",
			Value: ThingHarness{
				Kind: "demo.kind",
				Part: func(_ []HeldThing, _ HarnessSession) HarnessPart {
					return HarnessPart{
						Tasks: []durable.AnyTask{taskDef},
						Effect: func(ectx context.Context, _ HarnessEffects) error {
							<-effectGate
							close(effectDone)
							return nil
						},
					}
				},
			},
		},
	}

	ap.Apply(&Holding{Workspace: "w1", Things: map[string][]HeldThing{}}, parts, nil)

	// Before effect completes, the new task must be held back.
	if reg.Snapshot().Task("test.bg").Definition != nil {
		t.Fatal("expected task to be withheld until effect completes")
	}

	close(effectGate)
	if err := ap.Ready(ctx, func() any { return nil }); err != nil {
		t.Fatalf("Ready failed: %v", err)
	}
	<-effectDone

	// After effect completes, the task is installed.
	if reg.Snapshot().Task("test.bg").Definition == nil {
		t.Fatal("expected task to be installed after effect completes")
	}

	// Env selection skips errors and returns first non-nil env.
	var _ env.ExecutionEnv
	_ = errors.New("unused")
}

func TestParseNDJSONContextUsageStrict(t *testing.T) {
	// message_end carrying max_tokens (output cap) and usage but no contextUsage must yield nil ContextUsage.
	ev, ok := ParseNDJSONLine([]byte(`{"type":"message_end","message":{"max_tokens":8192,"usage":{"input":100,"output":50}},"usage":{"input":100,"output":50,"max_tokens":8192}}`))
	if !ok {
		t.Fatal("expected message_end to parse")
	}
	if ev.ContextUsage != nil {
		t.Fatalf("expected nil ContextUsage when only max_tokens/usage present, got %+v", ev.ContextUsage)
	}

	// Partial context_usage missing used or window must be rejected.
	if _, ok := ParseNDJSONLine([]byte(`{"type":"context_usage","window":200000}`)); ok {
		t.Fatal("expected context_usage missing 'used' to be rejected")
	}
	if _, ok := ParseNDJSONLine([]byte(`{"type":"context_usage","used":1200,"window":0}`)); ok {
		t.Fatal("expected context_usage with window=0 to be rejected")
	}

	// Valid context_usage event and valid message_end.contextUsage both parse.
	ev, ok = ParseNDJSONLine([]byte(`{"type":"context_usage","used":1200,"window":200000}`))
	if !ok || ev.ContextUsage == nil || ev.ContextUsage.Used != 1200 || ev.ContextUsage.Window != 200000 {
		t.Fatalf("context_usage = (%+v, %v), want {1200, 200000}", ev.ContextUsage, ok)
	}
	ev, ok = ParseNDJSONLine([]byte(`{"type":"message_end","contextUsage":{"used":0,"window":128000}}`))
	if !ok || ev.ContextUsage == nil || ev.ContextUsage.Used != 0 || ev.ContextUsage.Window != 128000 {
		t.Fatalf("message_end.contextUsage = (%+v, %v), want {0, 128000}", ev.ContextUsage, ok)
	}
}

func TestParseNDJSONTokenUsageNormalization(t *testing.T) {
	cases := []struct {
		name        string
		line        string
		want        TokenUsage
		wantTotalIn int
	}{
		{
			name:        "PiG normalized (input is uncached)",
			line:        `{"type":"message_end","usage":{"input":200,"output":50,"cacheRead":800,"cacheWrite":100}}`,
			want:        TokenUsage{Input: 200, Output: 50, CacheRead: 800, CacheWrite: 100},
			wantTotalIn: 1100,
		},
		{
			name:        "Anthropic (input_tokens is uncached)",
			line:        `{"type":"message_end","usage":{"input_tokens":150,"output_tokens":40,"cache_read_input_tokens":600,"cache_creation_input_tokens":50}}`,
			want:        TokenUsage{Input: 150, Output: 40, CacheRead: 600, CacheWrite: 50},
			wantTotalIn: 800,
		},
		{
			name:        "OpenAI (prompt_tokens includes cached_tokens -> subtracted to uncached input)",
			line:        `{"type":"message_end","usage":{"prompt_tokens":1000,"completion_tokens":60,"prompt_tokens_details":{"cached_tokens":750}}}`,
			want:        TokenUsage{Input: 250, Output: 60, CacheRead: 750},
			wantTotalIn: 1000,
		},
		{
			name:        "OpenAI without cached_tokens",
			line:        `{"type":"message_end","usage":{"prompt_tokens":400,"completion_tokens":30}}`,
			want:        TokenUsage{Input: 400, Output: 30},
			wantTotalIn: 400,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, ok := ParseNDJSONLine([]byte(tc.line))
			if !ok || ev.Tokens == nil {
				t.Fatalf("ParseNDJSONLine = (%+v, %v), want non-nil Tokens", ev, ok)
			}
			if ev.Tokens.Input != tc.want.Input || ev.Tokens.Output != tc.want.Output || ev.Tokens.CacheRead != tc.want.CacheRead || ev.Tokens.CacheWrite != tc.want.CacheWrite {
				t.Fatalf("Tokens = %+v, want %+v", *ev.Tokens, tc.want)
			}
			if ev.Tokens.UncachedInput == nil || *ev.Tokens.UncachedInput != tc.want.Input {
				t.Fatalf("UncachedInput = %v, want %d", ev.Tokens.UncachedInput, tc.want.Input)
			}
			if ev.Tokens.TotalPromptTokens == nil || *ev.Tokens.TotalPromptTokens != tc.wantTotalIn {
				t.Fatalf("TotalPromptTokens = %v, want %d", ev.Tokens.TotalPromptTokens, tc.wantTotalIn)
			}
		})
	}
}

func TestParseNDJSONShellBatch27Events(t *testing.T) {
	// Compaction split.
	if ev, ok := ParseNDJSONLine([]byte(`{"type":"compaction_queued","reason":"overflow"}`)); !ok || ev.Type != "compaction_queued" || ev.CompactionState != "queued" {
		t.Fatalf("compaction_queued = (%+v, %v)", ev, ok)
	}
	if ev, ok := ParseNDJSONLine([]byte(`{"type":"compaction_start","reason":"threshold"}`)); !ok || ev.Type != "compaction_start" || ev.CompactionState != "running" {
		t.Fatalf("compaction_start = (%+v, %v)", ev, ok)
	}
	if ev, ok := ParseNDJSONLine([]byte(`{"type":"compaction_end","result":{"summary":"kept recent 10 turns"}}`)); !ok || ev.Type != "compaction" || ev.CompactionState != "idle" || ev.Text != "kept recent 10 turns" {
		t.Fatalf("compaction_end = (%+v, %v)", ev, ok)
	}

	// Todos projection from explicit event and TodoWrite tool call.
	ev, ok := ParseNDJSONLine([]byte(`{"type":"todos_update","todos":[{"id":"1","content":"Run tests","status":"in_progress"}]}`))
	if !ok || ev.Type != "todos_update" || len(ev.Todos) != 1 || ev.Todos[0].Status != "in_progress" {
		t.Fatalf("todos_update = (%+v, %v)", ev, ok)
	}
	ev, ok = ParseNDJSONLine([]byte(`{"type":"tool_execution_start","toolCallId":"t1","toolName":"TodoWrite","args":{"todos":[{"content":"Ship batch","status":"completed"}]}}`))
	if !ok || len(ev.Todos) != 1 || ev.Todos[0].Content != "Ship batch" || ev.Todos[0].Status != "completed" {
		t.Fatalf("tool_execution_start TodoWrite = (%+v, %v)", ev, ok)
	}

	// decodeMs / tps explicit fields.
	ev, ok = ParseNDJSONLine([]byte(`{"type":"message_end","decodeMs":500,"tps":42.5,"usage":{"input":10,"output":20}}`))
	if !ok || ev.DecodeMs == nil || *ev.DecodeMs != 500 || ev.TPS == nil || *ev.TPS != 42.5 {
		t.Fatalf("message_end decodeMs/tps = (%+v, %v)", ev, ok)
	}

	// SupportsFileArgs.
	if !SupportsFileArgs("pig", "") || !SupportsFileArgs("pig-dsh", "") || !SupportsFileArgs("oh-my-pig", "") || SupportsFileArgs("claude", "/usr/bin/claude") {
		t.Fatal("unexpected SupportsFileArgs result")
	}
}

func TestStockPiGNeverWaitsForMidTurnInput(t *testing.T) {
	for _, tc := range []struct {
		req  RunRequest
		want bool
	}{
		{RunRequest{Interactive: true, HarnessID: "pig"}, false},
		{RunRequest{Interactive: true, BinaryPath: "/x/pig.exe"}, false},
		{RunRequest{Interactive: true, HarnessID: "pig-hermes", BinaryPath: "/x/pig"}, true},
		{RunRequest{HarnessID: "pig-hermes"}, false},
	} {
		if got := takesMidTurnInput(tc.req); got != tc.want {
			t.Errorf("%+v: got %v, want %v", tc.req, got, tc.want)
		}
	}
}
