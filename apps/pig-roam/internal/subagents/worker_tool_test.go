package subagents

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/sessions"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablestorage "github.com/Pi-in-Go/PiG/durable/storage"
)

// stubWatchable is a thread-safe in-memory NativeWatchable[T] for tests.
type stubWatchable[T any] struct {
	mu       sync.RWMutex
	val      T
	nextID   uint64
	watchers map[uint64]func(T)
}

func newStubWatchable[T any](initial T) *stubWatchable[T] {
	return &stubWatchable[T]{
		val:      initial,
		watchers: make(map[uint64]func(T)),
	}
}

func (w *stubWatchable[T]) Value() T {
	w.mu.RLock()
	v := w.val
	w.mu.RUnlock()
	return v
}

func (w *stubWatchable[T]) Set(v T) {
	w.mu.Lock()
	w.val = v
	fns := make([]func(T), 0, len(w.watchers))
	for _, fn := range w.watchers {
		fns = append(fns, fn)
	}
	w.mu.Unlock()
	for _, fn := range fns {
		fn(v)
	}
}

type stubWatchHandle[T any] struct {
	w    *stubWatchable[T]
	id   uint64
	once sync.Once
}

func (h *stubWatchHandle[T]) Stop() {
	h.once.Do(func() {
		h.w.mu.Lock()
		delete(h.w.watchers, h.id)
		h.w.mu.Unlock()
	})
}

func (w *stubWatchable[T]) Watch(ctx context.Context, onChange func(T)) (harness.WatchHandle, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	w.mu.Lock()
	w.nextID++
	id := w.nextID
	w.watchers[id] = onChange
	w.mu.Unlock()
	return &stubWatchHandle[T]{w: w, id: id}, nil
}

func TestEndedSessionReleasesCarrierAndSpawn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	sources := SubagentSources{Settings: newStubWatchable(&SettingsState{Ended: true})}
	if _, err := KnownSettings(ctx, sources); err == nil || ctx.Err() != nil {
		t.Fatalf("carrier did not detect session end: %v", err)
	}
	if _, err := awaitRegistration(ctx, sources, "2", "reviewer"); err == nil || ctx.Err() != nil {
		t.Fatalf("spawn did not detect session end: %v", err)
	}
}

// mockAgentThing implements AgentThing in memory and syncs choices to Durable + SettingsState.
type mockAgentThing struct {
	mu          sync.Mutex
	world       *subagentTestWorld
	ticks       map[string]bool
	offered     map[string]bool
	defaultLoc  *harness.Location
	locations   map[harness.ConversationKey]*harness.Location
	rows        map[harness.ConversationKey]ConversationSetting
	convsByName map[string]harness.ConversationKey
}

func (a *mockAgentThing) HasTick(tick string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ticks[tick]
}

func (a *mockAgentThing) AddAgent(ctx context.Context, req AddAgentRequest) error {
	a.mu.Lock()
	if req.HasModel && req.Model != nil {
		key := string(req.Model.Provider) + "/" + string(req.Model.Model)
		if !a.offered[key] {
			a.mu.Unlock()
			return fmt.Errorf("model %s of %s is not offered to session", req.Model.Model, req.Model.Provider)
		}
	}
	if existing, ok := a.convsByName[req.Name]; ok && !a.rows[existing].Archived {
		a.mu.Unlock()
		return fmt.Errorf("a subagent named %s exists already", req.Name)
	}
	row := ConversationSetting{
		Name:        req.Name,
		HasModel:    req.HasModel,
		Model:       req.Model,
		HasLocation: req.HasLocation,
		Location:    req.Location,
		HasTools:    req.HasTools,
		Tools:       req.Tools,
		Reply:       req.Reply,
	}
	a.rows[req.Conversation] = row
	a.convsByName[req.Name] = req.Conversation
	if req.Location != nil {
		a.locations[req.Conversation] = req.Location
	}
	a.mu.Unlock()

	if err := a.applyToDurable(ctx, req.Conversation, row); err != nil {
		return err
	}
	a.publishSettings()
	return nil
}

func (a *mockAgentThing) SetModel(ctx context.Context, conversation harness.ConversationKey, model *harness.ModelChoice) error {
	a.mu.Lock()
	row := a.rows[conversation]
	row.HasModel = true
	row.Model = model
	a.rows[conversation] = row
	a.mu.Unlock()

	if err := a.applyToDurable(ctx, conversation, row); err != nil {
		return err
	}
	a.publishSettings()
	return nil
}

func (a *mockAgentThing) MoveLocation(_ context.Context, conversation harness.ConversationKey, location *harness.Location) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	row := a.rows[conversation]
	if location == nil {
		row.HasLocation = false
		row.Location = nil
		delete(a.locations, conversation)
	} else {
		row.HasLocation = true
		row.Location = location
		a.locations[conversation] = location
	}
	a.rows[conversation] = row
	a.publishSettingsLocked()
	return nil
}

func (a *mockAgentThing) SetTools(ctx context.Context, conversation harness.ConversationKey, tools []string, hasTools bool) error {
	a.mu.Lock()
	row := a.rows[conversation]
	row.HasTools = hasTools
	row.Tools = tools
	a.rows[conversation] = row
	a.mu.Unlock()

	if err := a.applyToDurable(ctx, conversation, row); err != nil {
		return err
	}
	a.publishSettings()
	return nil
}

func (a *mockAgentThing) ArchiveAgent(_ context.Context, conversation harness.ConversationKey, archived bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	row := a.rows[conversation]
	if !archived && row.Name != "" {
		for otherKey, otherRow := range a.rows {
			if otherKey != conversation && otherRow.Name == row.Name && !otherRow.Archived {
				return fmt.Errorf("a subagent named %s exists already", row.Name)
			}
		}
	}
	row.Archived = archived
	a.rows[conversation] = row
	if !archived && row.Name != "" {
		a.convsByName[row.Name] = conversation
	}
	a.publishSettingsLocked()
	return nil
}

func (a *mockAgentThing) Conversations(ctx context.Context) ([]ConversationRow, error) {
	return a.listRows(ctx, false)
}

func (a *mockAgentThing) ArchivedConversations(ctx context.Context) ([]ConversationRow, error) {
	return a.listRows(ctx, true)
}

func (a *mockAgentThing) listRows(ctx context.Context, archived bool) ([]ConversationRow, error) {
	a.mu.Lock()
	keys := make([]harness.ConversationKey, 0, len(a.rows))
	for k, r := range a.rows {
		if r.Name != "" && r.Archived == archived {
			keys = append(keys, k)
		}
	}
	a.mu.Unlock()

	out := make([]ConversationRow, 0, len(keys))
	for _, k := range keys {
		id, err := harness.ConversationIDOf(k)
		if err != nil {
			continue
		}
		live, _ := durable.Snapshot(ctx, a.world.durable, durableharness.LiveDoc, id)
		run := sessions.RunState{Kind: "idle"}
		if live != nil {
			if live.Run != nil {
				run = sessions.RunState{Kind: "busy"}
			} else if live.RunFailure != nil {
				if live.RunFailure.Reason == "aborted" {
					run = sessions.RunState{Kind: "stopped"}
				} else {
					detail := ""
					if live.RunFailure.Detail != nil {
						detail = *live.RunFailure.Detail
					}
					run = sessions.RunState{Kind: "failed", Reason: string(live.RunFailure.Reason), Detail: detail}
				}
			}
		}
		a.mu.Lock()
		row := a.rows[k]
		loc := a.locations[k]
		a.mu.Unlock()
		var sessModel *sessions.ModelChoice
		if row.Model != nil {
			sessModel = &sessions.ModelChoice{
				Provider: sessions.ProviderID(row.Model.Provider),
				Model:    sessions.ModelID(row.Model.Model),
				Thinking: sessions.ThinkingLevel(row.Model.Thinking),
			}
		}
		var sessLoc *sessions.Location
		if loc != nil {
			sessLoc = &sessions.Location{
				Machine: sessions.MachineID(loc.Machine),
				Folder:  sessions.FolderPath(loc.Folder),
			}
		}
		out = append(out, ConversationRow{
			Conversation: sessions.ConversationKey(k),
			Name:         row.Name,
			Model:        sessModel,
			Location:     sessLoc,
			Run:          run,
		})
	}
	return out, nil
}

func (a *mockAgentThing) applyToDurable(ctx context.Context, key harness.ConversationKey, row ConversationSetting) error {
	id, err := harness.ConversationIDOf(key)
	if err != nil {
		return err
	}
	conv, err := a.world.durable.Conversation(ctx, id)
	if err != nil || conv == nil {
		return err
	}
	var change durableharness.AgentChange
	if row.Model != nil {
		if a.world.models.GetModel(string(row.Model.Provider), string(row.Model.Model)) != nil {
			change.Model = durableharness.SetTo(durable.ModelRef{
				Provider: string(row.Model.Provider),
				ModelId:  string(row.Model.Model),
			})
		}
	} else {
		change.Model = durableharness.SetTo(a.world.defaultModel)
	}
	if row.HasTools && row.Tools != nil {
		allowed := make(map[string]bool)
		for _, sel := range row.Tools {
			allowed[sel] = true
			if sel == "testns" {
				allowed[durablecodemode.ToolName] = true
				allowed["ns_helper"] = true
			}
		}
		allowed[SubagentTool] = true
		var tools []*durable.ToolRegistration
		for _, reg := range a.world.allTools {
			if allowed[reg.Name] {
				tools = append(tools, reg)
			}
		}
		if row.Reply != nil {
			tools = append(tools, a.world.replyTool)
		}
		change.ModelTools = durableharness.SetTo(durableharness.ToolChange{List: tools})
	} else if row.Reply != nil {
		tools := append([]*durable.ToolRegistration{}, a.world.allTools...)
		tools = append(tools, a.world.replyTool)
		change.ModelTools = durableharness.SetTo(durableharness.ToolChange{List: tools})
	} else {
		change.ModelTools = durableharness.Cleared[durableharness.ToolChange]()
	}
	if row.Reply != nil {
		change.Extensions = durableharness.SetTo(durableharness.ExtensionChange{
			List: []*durable.Extension{a.world.baseExt, a.world.replyExt},
		})
	}
	return conv.Configure(ctx, change)
}

func (a *mockAgentThing) publishSettings() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.publishSettingsLocked()
}

func (a *mockAgentThing) publishSettingsLocked() {
	copied := make(ConversationMap, len(a.rows))
	for k, v := range a.rows {
		copied[k] = v
	}
	a.world.settings.Set(&SettingsState{
		Known:         true,
		Main:          a.world.mainKey,
		Conversations: copied,
	})
}

type routedRule struct {
	pattern *regexp.Regexp
	handler func(req ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error)
}

type subagentTestWorld struct {
	t            *testing.T
	durable      durableharness.Harness
	models       *ai.Models
	faux         *ai.FauxProviderHandle
	defaultModel durable.ModelRef
	mainKey      harness.ConversationKey
	settings     *stubWatchable[*SettingsState]
	harnessW     *stubWatchable[OpenHarness]
	givenW       *stubWatchable[SessionObjects]
	agent        *mockAgentThing
	worker       *SubagentWorker
	baseExt      *durable.Extension
	replyExt     *durable.Extension
	replyTool    *durable.ToolRegistration
	allTools     []*durable.ToolRegistration

	mu     sync.Mutex
	rules  []routedRule
	events []SubagentStreamEvent
}

func (w *subagentTestWorld) Durable() durableharness.Harness { return w.durable }
func (w *subagentTestWorld) Closing() bool                   { return false }
func (w *subagentTestWorld) Ready(context.Context) error     { return nil }
func (w *subagentTestWorld) Location(_ context.Context, conv harness.ConversationKey) (*harness.Location, error) {
	w.agent.mu.Lock()
	defer w.agent.mu.Unlock()
	if loc, ok := w.agent.locations[conv]; ok {
		return loc, nil
	}
	return w.agent.defaultLoc, nil
}
func (w *subagentTestWorld) Objects() SessionObjects { return w }
func (w *subagentTestWorld) Agent() AgentThing       { return w.agent }
func (w *subagentTestWorld) Here() any               { return nil }

func (w *subagentTestWorld) TopLevel(ctx context.Context, api durable.ToolExecutionApi) (bool, error) {
	return DefaultTopLevel(ctx, api)
}

func (w *subagentTestWorld) ResolvePlace(_ context.Context, _ any, input any, current *harness.Location) (*harness.Location, error) {
	b, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	var p struct {
		Folder  string  `json:"folder"`
		Machine *string `json:"machine"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	machine := harness.MachineId("m-local")
	if p.Machine != nil && *p.Machine != "" {
		machine = harness.MachineId(*p.Machine)
	} else if current != nil && current.Machine != "" {
		machine = current.Machine
	}
	return &harness.Location{Machine: machine, Folder: base.FolderPath(p.Folder)}, nil
}

func (w *subagentTestWorld) StopConversation(ctx context.Context, open OpenHarness, conv harness.ConversationKey) error {
	return DefaultStopConversation(ctx, open, conv)
}

func (w *subagentTestWorld) ReportError(_ context.Context, _ string, _ error) {}

func (w *subagentTestWorld) EmitEvent(_ context.Context, ev SubagentStreamEvent) {
	w.mu.Lock()
	w.events = append(w.events, ev)
	w.mu.Unlock()
}

func newTestWorld(t *testing.T) *subagentTestWorld {
	t.Helper()
	ctx := context.Background()
	st := durablestorage.NewMemoryStorage()
	reg := durableharness.CreateRegistry()

	models := ai.CreateModels()
	faux := ai.NewFauxProvider(ai.FauxConfig{
		ProviderID: "mainprov",
		Models: []ai.FauxModelDefinition{
			{ID: "faux-1", Name: "Faux 1"},
			{ID: "faux-thinking", Name: "Faux Thinking"},
		},
	})
	models.SetProvider(faux.Provider())

	w := &subagentTestWorld{
		t:            t,
		models:       models,
		faux:         faux,
		defaultModel: durable.ModelRef{Provider: "mainprov", ModelId: "faux-1"},
		settings:     newStubWatchable[*SettingsState](nil),
		harnessW:     newStubWatchable[OpenHarness](nil),
		givenW:       newStubWatchable[SessionObjects](nil),
	}
	w.agent = &mockAgentThing{
		world: w,
		ticks: map[string]bool{"configure": true, "archive": true, "read": true, "use": true},
		offered: map[string]bool{
			"mainprov/faux-1":        true,
			"mainprov/faux-thinking": true,
		},
		defaultLoc:  &harness.Location{Machine: "m-local", Folder: "/workspace"},
		locations:   make(map[harness.ConversationKey]*harness.Location),
		rows:        make(map[harness.ConversationKey]ConversationSetting),
		convsByName: make(map[string]harness.ConversationKey),
	}

	sources := SubagentSources{
		Settings: w.settings,
		Harness:  w.harnessW,
		Given:    w.givenW,
	}
	w.worker = NewSubagentWorker(sources, w)

	// Install codemode + subagents + reply helper extensions.
	cmExt := harness.SessionCodemode(nil)
	if err := reg.Install(cmExt); err != nil {
		t.Fatal(err)
	}

	subTool := harness.InstalledTool(NewSubagentTool(w, sources, w.worker.CarrierTask(), w))
	var cmTool *durable.ToolRegistration
	for _, tl := range cmExt.Tools {
		if tl.Name == durablecodemode.ToolName {
			cmTool = tl
		}
	}
	helperTool := &durable.ToolRegistration{
		ToolSchema: ai.ToolSchema{
			Name:        "ns_helper",
			Description: "Helper in namespace. Extra details.",
			Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
		},
		Deferred: true,
		Callers:  []durable.ToolCaller{durable.CallerTools},
		Execute: func(_ context.Context, _ any, _ durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			return durable.ToolExecutionResult{Output: []ai.ToolResultMessageContent{ai.TextContent{Text: "ok"}}}, nil
		},
	}
	nsExt := &durable.Extension{
		Name: "test-ns",
		Namespace: &durable.ToolNamespace{
			Name:        "testns",
			Description: "Test namespace tools. More words.",
		},
		Tools: []*durable.ToolRegistration{helperTool},
	}
	if err := reg.Install(nsExt); err != nil {
		t.Fatal(err)
	}

	w.replyTool = &durable.ToolRegistration{
		ToolSchema: ai.ToolSchema{
			Name:        ReplyTool,
			Description: "Gives your result to the agent that started you.",
			Parameters:  map[string]any{"type": "object", "additionalProperties": true},
		},
		Execute: func(_ context.Context, args any, _ durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
			details, _ := durable.ToJsonValue(map[string]any{"reply": args})
			return durable.ToolExecutionResult{
				Output:     []ai.ToolResultMessageContent{ai.TextContent{Text: "Replied."}},
				Details:    details,
				HasDetails: true,
			}, nil
		},
	}
	replyGivenTask := durable.DefineTask(durable.TaskDefinition[any, AnchorState, durableharness.AfterToolsDecision, struct{}]{
		Name:    "test.reply-given",
		Version: 1,
		Initial: func(_ any) AnchorState { return AnchorState{Phase: "done"} },
		Phases: map[string]durable.PhaseHandler[any, AnchorState, durableharness.AfterToolsDecision, struct{}]{
			"done": func(ctx context.Context, _ durable.RunningTask[any, AnchorState, durableharness.AfterToolsDecision], rt durable.TaskRuntime[any, AnchorState, durableharness.AfterToolsDecision, struct{}]) error {
				return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, AnchorState, durableharness.AfterToolsDecision]) (*durable.NextTaskState[AnchorState, durableharness.AfterToolsDecision], error) {
					dec := durableharness.AfterToolsDecision{Terminate: true}
					return &durable.NextTaskState[AnchorState, durableharness.AfterToolsDecision]{
						Status:  durable.TaskTerminal,
						Outcome: &durable.TaskOutcome[durableharness.AfterToolsDecision]{Status: durable.OutcomeCompleted, Result: &dec},
					}, nil
				})
			},
		},
		Abort: func(ctx context.Context, _ durable.RunningTask[any, AnchorState, durableharness.AfterToolsDecision], rt durable.TaskRuntime[any, AnchorState, durableharness.AfterToolsDecision, struct{}]) error {
			return rt.Commit(ctx, func(_ durable.Tx, _ durable.RunningTask[any, AnchorState, durableharness.AfterToolsDecision]) (*durable.NextTaskState[AnchorState, durableharness.AfterToolsDecision], error) {
				return &durable.NextTaskState[AnchorState, durableharness.AfterToolsDecision]{
					Status:  durable.TaskTerminal,
					Outcome: &durable.TaskOutcome[durableharness.AfterToolsDecision]{Status: durable.OutcomeAborted},
				}, nil
			})
		},
	})
	w.replyExt = &durable.Extension{
		Name:  "test.reply",
		Tools: []*durable.ToolRegistration{w.replyTool},
		Tasks: []durable.AnyTask{replyGivenTask.Erased()},
		Hooks: []durable.HookRegistration{
			{
				Task: durableharness.GenerationTask.Definition.Name,
				Handlers: &durableharness.GenerationHooks{
					AfterTools: func(ctx context.Context, _ durable.EntryId, results []durable.EntryId, api durableharness.HookApi) (*durableharness.HookTasks, error) {
						for _, id := range results {
							ent, err := api.Entry(ctx, id)
							if err != nil || ent == nil || len(ent.Model) == 0 {
								continue
							}
							if rm := toolResultMessageOf(ent.Model[0]); rm != nil && rm.ToolName == ReplyTool && !rm.IsError {
								return &durableharness.HookTasks{
									Tasks: []durableharness.HookTask{durableharness.HookTaskOf(replyGivenTask, nil)},
								}, nil
							}
						}
						return nil, nil
					},
				},
			},
		},
	}

	w.baseExt = &durable.Extension{
		Name:  TasksExtensionName,
		Tasks: []durable.AnyTask{Anchor.Erased(), w.worker.CarrierTask().Erased()},
		Tools: []*durable.ToolRegistration{subTool},
	}
	if err := reg.Install(w.baseExt); err != nil {
		t.Fatal(err)
	}
	if err := reg.Install(w.replyExt); err != nil {
		t.Fatal(err)
	}
	w.allTools = []*durable.ToolRegistration{subTool}
	if cmTool != nil {
		w.allTools = append([]*durable.ToolRegistration{cmTool}, w.allTools...)
	}

	d, err := durableharness.OpenHarness(ctx, st, durableharness.HarnessOptions{
		Models:   models,
		Registry: reg,
		Settings: func() *durableharness.HarnessSettings {
			return &durableharness.HarnessSettings{
				Extensions: []*durable.Extension{cmExt, nsExt, w.baseExt},
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.durable = d
	t.Cleanup(func() { _ = d.Close(context.Background()) })

	root, err := d.Root(ctx, &durableharness.RootOptions{
		Agent: &durableharness.AgentChange{
			Model: durableharness.SetTo(w.defaultModel),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.mainKey = harness.ConversationKeyOf(root.Id())
	w.harnessW.Set(w)
	w.givenW.Set(w)
	w.agent.publishSettings()
	return w
}

func (w *subagentTestWorld) setRouted(rules []routedRule) {
	w.mu.Lock()
	w.rules = rules
	w.mu.Unlock()

	steps := make([]ai.FauxResponseStep, 40)
	step := ai.FauxFactoryStep(func(req ai.TranscriptContext, opts ai.StreamOptions, _ *ai.FauxProviderState, _ *ai.Model) (ai.AssistantMessage, error) {
		lastText := ""
		msgs := req.Messages()
		for i := len(msgs) - 1; i >= 0; i-- {
			msg := msgs[i]
			if msg.MessageRole() == "system" {
				continue
			}
			lastText = extractMessageText(msg)
			break
		}
		w.mu.Lock()
		activeRules := append([]routedRule(nil), w.rules...)
		w.mu.Unlock()
		for _, r := range activeRules {
			if r.pattern.MatchString(lastText) {
				return r.handler(req, opts)
			}
		}
		return ai.FauxAssistantMessage(ai.FauxContentBlocks{ai.FauxText("ok")}, ai.FauxAssistantMessageOptions{}), nil
	})
	for i := range steps {
		steps[i] = step
	}
	w.faux.SetResponses(steps)
}

func extractMessageText(msg ai.Message) string {
	switch m := msg.(type) {
	case ai.UserMessage:
		if s, ok := m.Content.(ai.UserText); ok {
			return string(s)
		}
		if blocks, ok := m.Content.(ai.UserContentBlocks); ok {
			var b strings.Builder
			for _, blk := range blocks {
				if tc, ok := blk.(ai.TextContent); ok {
					b.WriteString(tc.Text)
				}
			}
			return b.String()
		}
	case *ai.UserMessage:
		if m != nil {
			return extractMessageText(*m)
		}
	case ai.ToolResultMessage:
		var b strings.Builder
		for _, blk := range m.Content {
			if tc, ok := blk.(ai.TextContent); ok {
				b.WriteString(tc.Text)
			}
		}
		return b.String()
	case *ai.ToolResultMessage:
		if m != nil {
			return extractMessageText(*m)
		}
	case ai.AssistantMessage:
		return textOf(m)
	case *ai.AssistantMessage:
		if m != nil {
			return textOf(*m)
		}
	}
	return ""
}

func fauxSay(text string) func(ai.TranscriptContext, ai.StreamOptions) (ai.AssistantMessage, error) {
	return func(_ ai.TranscriptContext, _ ai.StreamOptions) (ai.AssistantMessage, error) {
		return ai.FauxAssistantMessage(ai.FauxContentBlocks{ai.FauxText(text)}, ai.FauxAssistantMessageOptions{}), nil
	}
}

func fauxCall(tool string, args map[string]any) func(ai.TranscriptContext, ai.StreamOptions) (ai.AssistantMessage, error) {
	return func(_ ai.TranscriptContext, _ ai.StreamOptions) (ai.AssistantMessage, error) {
		return ai.FauxAssistantMessage(
			ai.FauxContentBlocks{ai.FauxToolCall(tool, args, nil)},
			ai.FauxAssistantMessageOptions{StopReason: "toolUse"},
		), nil
	}
}

func (w *subagentTestWorld) ask(prompt string) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	root, err := w.durable.Root(ctx, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	sub, err := root.Submit(ctx, durable.SubmissionDraft{
		Type:    durable.SubmissionTypeInput,
		Content: ai.UserText(prompt),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := sub.Wait(ctx); err != nil {
		w.t.Fatal(err)
	}
}

func (w *subagentTestWorld) waitCarriersDone() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	kind := w.worker.CarrierTask().Definition.Name
	for {
		live, err := durable.Commit(ctx, w.durable, func(tx durable.Tx) (int, error) {
			page, err := tx.ScanTasks(durable.TaskQuery{Kind: &kind}, 100, nil)
			if err != nil {
				return 0, err
			}
			count := 0
			for _, item := range page.Items {
				if item.State.Status != durable.TaskTerminal {
					count++
				}
			}
			return count, nil
		})
		if err != nil {
			w.t.Fatal(err)
		}
		if live == 0 {
			return
		}
		select {
		case <-ctx.Done():
			w.t.Fatalf("timed out waiting for carriers to finish (%d live)", live)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (w *subagentTestWorld) entriesOf(convID durable.ConversationId) []durable.EntryRecord {
	w.t.Helper()
	ctx := context.Background()
	conv, err := w.durable.Conversation(ctx, convID)
	if err != nil || conv == nil {
		w.t.Fatalf("Conversation(%d): %v", convID, err)
	}
	asc := durable.ScanAscending
	page, err := conv.Entries(ctx, durable.EntryQuery{Order: &asc}, 200, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return page.Items
}

type recordedInput struct {
	Author InputAuthor
	Said   string
}

func (w *subagentTestWorld) inputsBy(convID durable.ConversationId, kind string) []recordedInput {
	w.t.Helper()
	var out []recordedInput
	for _, ent := range w.entriesOf(convID) {
		if ent.Kind != harness.INPUT_ENTRY || ent.Data == nil {
			continue
		}
		raw, _ := json.Marshal(ent.Data)
		var d struct {
			Author InputAuthor `json:"author"`
		}
		if err := json.Unmarshal(raw, &d); err != nil || d.Author.Kind != kind {
			continue
		}
		said := ""
		if len(ent.Model) > 0 {
			if um, ok := ent.Model[0].(ai.UserMessage); ok {
				if blocks, ok := um.Content.(ai.UserContentBlocks); ok && len(blocks) > 1 {
					if tc, ok := blocks[1].(ai.TextContent); ok {
						said = tc.Text
					}
				}
			}
		}
		out = append(out, recordedInput{Author: d.Author, Said: said})
	}
	return out
}

func (w *subagentTestWorld) reportsOf(key harness.ConversationKey) []recordedInput {
	var out []recordedInput
	for _, in := range w.inputsBy(durable.ROOT_CONVERSATION_ID, "subagent") {
		if in.Author.Conversation == key {
			out = append(out, in)
		}
	}
	return out
}

func (w *subagentTestWorld) lastToolResult(convID durable.ConversationId, toolName string) ai.ToolResultMessage {
	w.t.Helper()
	entries := w.entriesOf(convID)
	for i := len(entries) - 1; i >= 0; i-- {
		if len(entries[i].Model) == 0 {
			continue
		}
		if rm := toolResultMessageOf(entries[i].Model[0]); rm != nil && rm.ToolName == toolName {
			return *rm
		}
	}
	w.t.Fatalf("no toolResult for %s in conv %d", toolName, convID)
	return ai.ToolResultMessage{}
}

func (w *subagentTestWorld) registry() map[string]harness.ConversationKey {
	return RegistryOf(w.settings.Value())
}

func TestWorkerSpawnReportAndNames(t *testing.T) {
	w := newTestWorld(t)
	verbatim := "  indented code\nnext  "
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn a reviewer`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "reviewer", "task": "Review the diff"})},
		{regexp.MustCompile(`Review the diff`), fauxSay(verbatim)},
		{regexp.MustCompile(`indented code`), fauxSay("Noted.")},
	})
	w.ask("spawn a reviewer")
	w.waitCarriersDone()

	reviewerKey, ok := w.registry()["reviewer"]
	if !ok {
		t.Fatal("reviewer not registered")
	}
	reports := w.reportsOf(reviewerKey)
	if len(reports) != 1 || reports[0].Said != verbatim || reports[0].Author.Outcome != "answered" {
		t.Fatalf("unexpected reports: %+v", reports)
	}
	reviewerID, _ := harness.ConversationIDOf(reviewerKey)
	taskInputs := w.inputsBy(reviewerID, "conversation")
	if len(taskInputs) != 1 || taskInputs[0].Said != "Review the diff" || !taskInputs[0].Author.Main {
		t.Fatalf("unexpected child inputs: %+v", taskInputs)
	}

	// Refuses name `main`.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn main`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "main", "task": "Anything"})},
	})
	w.ask("spawn main")
	res := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if !res.IsError || !strings.Contains(extractMessageText(res), "main names the main agent") {
		t.Fatalf("expected main name refusal, got %+v", res)
	}

	// Refuses subagent calling spawn.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn a helper`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "helper", "task": "Spawn a grandchild"})},
		{regexp.MustCompile(`Spawn a grandchild`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "grandchild", "task": "nothing"})},
		{regexp.MustCompile(`a subagent can't`), fauxSay("Refused.")},
	})
	w.ask("spawn a helper")
	w.waitCarriersDone()
	if _, exists := w.registry()["grandchild"]; exists {
		t.Fatal("grandchild should not be registered")
	}

	// Duplicate unarchived name refused; after archiving, name can be reused.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn dup`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "reviewer", "task": "Dup"})},
	})
	w.ask("spawn dup")
	dupRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if !dupRes.IsError || !strings.Contains(extractMessageText(dupRes), "exists already") {
		t.Fatalf("expected duplicate name refusal, got %+v", dupRes)
	}
	if err := w.agent.ArchiveAgent(context.Background(), reviewerKey, true); err != nil {
		t.Fatal(err)
	}
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn twin`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "reviewer", "task": "Second twin"})},
		{regexp.MustCompile(`Second twin`), fauxSay("Second.")},
	})
	w.ask("spawn twin")
	w.waitCarriersDone()
	if w.registry()["reviewer"] == reviewerKey {
		t.Fatal("expected new conversation key after archived reviewer")
	}
	if err := w.agent.ArchiveAgent(context.Background(), reviewerKey, false); err == nil {
		t.Fatal("expected restoring archived twin over live name to fail")
	}
}

func TestWorkerModelsAndFailureReporting(t *testing.T) {
	w := newTestWorld(t)

	// Model offered by AgentThing, missing from worker Models after Ready -> spawn registers with note & carrier reports unsent.
	w.agent.mu.Lock()
	w.agent.offered["otherprov/faux-1"] = true
	w.agent.mu.Unlock()

	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn elsewhere`), fauxCall("subagent", map[string]any{
			"action": "spawn",
			"name":   "elsewhere",
			"task":   "Run on the other provider",
			"model":  map[string]any{"provider": "otherprov", "model": "faux-1", "thinking": "off"},
		})},
	})
	w.ask("spawn elsewhere")
	w.waitCarriersDone()

	elsewhereKey := w.registry()["elsewhere"]
	elsewhereID, _ := harness.ConversationIDOf(elsewhereKey)
	if inputs := w.inputsBy(elsewhereID, "conversation"); len(inputs) != 0 {
		t.Fatalf("expected no input on missing worker model, got %+v", inputs)
	}
	res := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if res.IsError || !strings.Contains(extractMessageText(res), "isn't available here; the task was not sent") {
		t.Fatalf("unexpected tool result: %+v", res)
	}
	reports := w.reportsOf(elsewhereKey)
	if len(reports) != 1 || reports[0].Author.Outcome != "failed" || !strings.Contains(reports[0].Said, "isn't available here; the task was not sent") {
		t.Fatalf("unexpected missing-model report: %+v", reports)
	}

	// Model NOT offered by AgentThing -> AddAgent refuses and aborts anchor + carrier.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn nowhere`), fauxCall("subagent", map[string]any{
			"action": "spawn",
			"name":   "nowhere",
			"task":   "Run on no model",
			"model":  map[string]any{"provider": "mainprov", "model": "faux-none", "thinking": "off"},
		})},
	})
	w.ask("spawn nowhere")
	w.waitCarriersDone()
	refusedRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if !refusedRes.IsError || !strings.Contains(extractMessageText(refusedRes), "is not offered to session") {
		t.Fatalf("expected offered-model refusal, got %+v", refusedRes)
	}
	if _, exists := w.registry()["nowhere"]; exists {
		t.Fatal("nowhere should not be registered")
	}

	// Failed model run reports full error.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn breaker`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "breaker", "task": "Break now"})},
		{regexp.MustCompile(`Break now`), func(_ ai.TranscriptContext, _ ai.StreamOptions) (ai.AssistantMessage, error) {
			return ai.FauxAssistantMessage(nil, ai.FauxAssistantMessageOptions{
				StopReason:   "error",
				ErrorMessage: "401 authentication_error: invalid x-api-key",
			}), nil
		}},
	})
	w.ask("spawn breaker")
	w.waitCarriersDone()
	breakerKey := w.registry()["breaker"]
	breakerReports := w.reportsOf(breakerKey)
	if len(breakerReports) != 1 || breakerReports[0].Author.Outcome != "failed" ||
		breakerReports[0].Said != "Failed: model_error. 401 authentication_error: invalid x-api-key" {
		t.Fatalf("unexpected failure report: %+v", breakerReports)
	}
}

func TestWorkerOneShotsAndCodemodeScripts(t *testing.T) {
	w := newTestWorld(t)

	// Direct calls with wait / once / schema are refused.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`direct once`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "d1", "task": "Job", "once": true})},
	})
	w.ask("direct once")
	if r := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent"); !r.IsError || !strings.Contains(extractMessageText(r), "wait, once and schema are for scripts") {
		t.Fatalf("expected script-only refusal, got %+v", r)
	}

	// Codemode plain one-shot without schema: returns {text}, archives and frees name, no report.
	codePlain := `const a = await tools.subagent({ action: 'spawn', name: 'plain', once: true, task: 'Plain job' }); ` +
		`const b = await tools.subagent({ action: 'spawn', name: 'plain', once: true, task: 'Plain job again' }); ` +
		`return [a, b];`
	w.setRouted([]routedRule{
		{regexp.MustCompile(`plain one-shot`), fauxCall("codemode", map[string]any{"code": codePlain})},
		{regexp.MustCompile(`Plain job again`), fauxSay("Second answer.")},
		{regexp.MustCompile(`Plain job`), fauxSay("Plain answer.")},
	})
	w.ask("plain one-shot")
	w.waitCarriersDone()
	cmRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "codemode")
	if cmRes.IsError || !strings.Contains(extractMessageText(cmRes), "Plain answer.") || !strings.Contains(extractMessageText(cmRes), "Second answer.") {
		t.Fatalf("unexpected codemode result: %+v", cmRes)
	}
	arch, err := w.agent.ArchivedConversations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	plainCount := 0
	for _, row := range arch {
		if row.Name == "plain" {
			plainCount++
			if len(w.reportsOf(harness.ConversationKey(row.Conversation))) != 0 {
				t.Fatalf("one-shot %s should not report to main", row.Conversation)
			}
		}
	}
	if plainCount != 2 {
		t.Fatalf("expected 2 archived plain one-shots, got %d", plainCount)
	}

	// One-shot with schema: first run ends without reply -> carrier asks AskReply -> subagent calls reply -> script gets {result}.
	schema := map[string]any{"type": "object", "properties": map[string]any{"n": map[string]any{"type": "number"}}, "required": []string{"n"}}
	schemaBytes, _ := json.Marshal(schema)
	codeSchema := fmt.Sprintf(`return await tools.subagent({ action: "spawn", name: "counter", task: "Count the files", once: true, schema: %s });`, schemaBytes)
	w.setRouted([]routedRule{
		{regexp.MustCompile(`count once`), fauxCall("codemode", map[string]any{"code": codeSchema})},
		{regexp.MustCompile(`Count the files`), fauxSay("About three.")},
		{regexp.MustCompile(`Call the reply tool`), fauxCall("reply", map[string]any{"n": 3})},
		{regexp.MustCompile(`"result"`), fauxSay("Three.")},
	})
	w.ask("count once")
	w.waitCarriersDone()
	cmSchemaRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "codemode")
	if cmSchemaRes.IsError || !strings.Contains(extractMessageText(cmSchemaRes), `"result":{"n":3}`) {
		t.Fatalf("unexpected schema codemode result: %+v", cmSchemaRes)
	}

	// Send with wait: marks DeliveredDoc so main hears nothing, kept subagent stays unarchived.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`start critic`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "critic", "task": "Wait for plans"})},
		{regexp.MustCompile(`Wait for plans`), fauxSay("Ready.")},
	})
	w.ask("start critic")
	w.waitCarriersDone()
	criticKey := w.registry()["critic"]
	beforeReports := len(w.reportsOf(criticKey))

	w.setRouted([]routedRule{
		{regexp.MustCompile(`ask critic`), fauxCall("codemode", map[string]any{
			"code": `return await tools.subagent({ action: 'send', to: 'critic', message: 'Does this plan hold?', wait: true });`,
		})},
		{regexp.MustCompile(`Does this plan hold`), fauxSay("It holds.")},
	})
	w.ask("ask critic")
	w.waitCarriersDone()
	if r := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "codemode"); r.IsError || !strings.Contains(extractMessageText(r), "It holds.") {
		t.Fatalf("unexpected waited send result: %+v", r)
	}
	if len(w.reportsOf(criticKey)) != beforeReports {
		t.Fatalf("expected no extra report to main after waited send")
	}
}

func TestWorkerSiblingsArchivedSenderStopsAndFork(t *testing.T) {
	w := newTestWorld(t)

	// Sibling aa & bb: bb sends to aa -> aa's answer goes to bb, not main.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`launch A`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "aa", "task": "First job"})},
		{regexp.MustCompile(`First job`), fauxSay("ready for more")},
		{regexp.MustCompile(`launch B`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "bb", "task": "Message sibling"})},
		{regexp.MustCompile(`Message sibling`), fauxCall("subagent", map[string]any{"action": "send", "to": "aa", "message": "Second job"})},
		{regexp.MustCompile(`"sent":true`), fauxSay("Sent it.")},
		{regexp.MustCompile(`Second job`), fauxSay("second job done")},
		{regexp.MustCompile(`second job done`), fauxSay("Thanks aa.")},
	})
	w.ask("launch A")
	w.waitCarriersDone()
	w.ask("launch B")
	w.waitCarriersDone()
	aaKey := w.registry()["aa"]
	bbID, _ := harness.ConversationIDOf(w.registry()["bb"])
	bbBack := w.inputsBy(bbID, "subagent")
	if len(bbBack) != 1 || bbBack[0].Author.Name != "aa" || bbBack[0].Said != "second job done" {
		t.Fatalf("expected aa's answer on bb, got %+v", bbBack)
	}
	if reports := w.reportsOf(aaKey); len(reports) != 1 || reports[0].Said != "ready for more" {
		t.Fatalf("main should hear only its own message to aa, got %+v", reports)
	}

	// Archived sender gets report written passively into transcript without starting a run.
	release := make(chan struct{})
	w.setRouted([]routedRule{
		{regexp.MustCompile(`launch D`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "dd", "task": "Hand aa a job"})},
		{regexp.MustCompile(`Hand aa a job`), fauxCall("subagent", map[string]any{"action": "send", "to": "aa", "message": "Slow job"})},
		{regexp.MustCompile(`"sent":true`), fauxSay("Handed.")},
		{regexp.MustCompile(`Slow job`), func(_ ai.TranscriptContext, _ ai.StreamOptions) (ai.AssistantMessage, error) {
			<-release
			return ai.FauxAssistantMessage(ai.FauxContentBlocks{ai.FauxText("slow job done")}, ai.FauxAssistantMessageOptions{}), nil
		}},
	})
	w.ask("launch D")
	ddKey := w.registry()["dd"]
	ddID, _ := harness.ConversationIDOf(ddKey)
	ddConv, _ := w.durable.Conversation(context.Background(), ddID)
	_ = ddConv.WaitForIdle(context.Background())
	if err := w.agent.ArchiveAgent(context.Background(), ddKey, true); err != nil {
		t.Fatal(err)
	}
	close(release)
	w.waitCarriersDone()
	ddReports := w.inputsBy(ddID, "subagent")
	if len(ddReports) != 1 || ddReports[0].Said != "slow job done" {
		t.Fatalf("expected passive write report on archived dd, got %+v", ddReports)
	}
	liveDD, _ := durable.Snapshot(context.Background(), w.durable, durableharness.LiveDoc, ddID)
	if liveDD != nil && liveDD.Run != nil {
		t.Fatal("archived sender dd must not start a run for passive report")
	}

	// Main agent's stop reports nothing.
	asked := make(chan struct{})
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn sleeper`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "sleeper", "task": "Sleep long"})},
		{regexp.MustCompile(`Sleep long`), func(_ ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
			close(asked)
			<-opts.Signal.Done()
			return ai.FauxAssistantMessage(nil, ai.FauxAssistantMessageOptions{}), context.Cause(opts.Signal)
		}},
		{regexp.MustCompile(`stop sleeper`), fauxCall("subagent", map[string]any{"action": "stop", "name": "sleeper"})},
	})
	w.ask("spawn sleeper")
	<-asked
	sleeperKey := w.registry()["sleeper"]
	w.ask("stop sleeper")
	w.waitCarriersDone()
	if len(w.reportsOf(sleeperKey)) != 0 {
		t.Fatalf("expected no report for main agent's own stop, got %+v", w.reportsOf(sleeperKey))
	}

	// Fork starts before the spawning turn.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`remember heron`), fauxSay("Remembered.")},
		{regexp.MustCompile(`fork checker`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "checker", "task": "Check it", "context": "fork"})},
		{regexp.MustCompile(`Check it`), fauxSay("Checked.")},
	})
	w.ask("remember heron")
	w.ask("fork checker")
	w.waitCarriersDone()
	checkerID, _ := harness.ConversationIDOf(w.registry()["checker"])
	checkerConv, _ := w.durable.Conversation(context.Background(), checkerID)
	cView, err := checkerConv.Context(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctxJSON, _ := json.Marshal(cView.Messages)
	if !strings.Contains(string(ctxJSON), "heron") || strings.Contains(string(ctxJSON), "fork checker") {
		t.Fatalf("fork context mismatch: %s", ctxJSON)
	}
}

func TestWorkerConfigureListAnswerArchiveFollowerAndCache(t *testing.T) {
	w := newTestWorld(t)

	// Spawn a subagent with tools: ["testns"] -> gets codemode, testns, subagent.
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn namer`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "namer", "task": "Name", "tools": []string{"testns", "unknown-tool"}})},
		{regexp.MustCompile(`Name$`), fauxSay("Done.")},
		{regexp.MustCompile(`configure namer`), fauxCall("subagent", map[string]any{"action": "configure", "name": "namer", "tools": []string{}, "model": nil, "location": nil})},
		{regexp.MustCompile(`list them`), fauxCall("subagent", map[string]any{"action": "list"})},
		{regexp.MustCompile(`answer namer`), fauxCall("subagent", map[string]any{"action": "answer", "name": "namer"})},
	})
	w.ask("spawn namer")
	w.waitCarriersDone()
	spawnRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if !strings.Contains(extractMessageText(spawnRes), `"tools":["codemode","testns","subagent"]`) {
		t.Fatalf("unexpected spawn tools: %s", extractMessageText(spawnRes))
	}

	w.ask("configure namer")
	cfgRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if !strings.Contains(extractMessageText(cfgRes), `"tools":["subagent"]`) {
		t.Fatalf("unexpected configure tools: %s", extractMessageText(cfgRes))
	}

	w.ask("list them")
	listRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if !strings.Contains(extractMessageText(listRes), `"testns"`) || !strings.Contains(extractMessageText(listRes), `"namer"`) {
		t.Fatalf("unexpected list result: %s", extractMessageText(listRes))
	}

	w.ask("answer namer")
	ansRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	if !strings.Contains(extractMessageText(ansRes), `"state":"idle"`) || !strings.Contains(extractMessageText(ansRes), `"text":"Done."`) {
		t.Fatalf("unexpected answer result: %s", extractMessageText(ansRes))
	}

	// SubagentWorker.ToolPart respects override (nearest = last) and `use` tick.
	toolsEmpty, eff := w.worker.ToolPart(nil, w, nil)
	if len(toolsEmpty) != 0 || eff == nil {
		t.Fatal("expected no tools when nothing held")
	}
	toolsDisabled, _ := w.worker.ToolPart([]harness.HeldThing{
		{Granted: map[string]bool{TickUse: true}},
		{Granted: map[string]bool{}},
	}, w, nil)
	if len(toolsDisabled) != 0 {
		t.Fatal("expected nearest override without `use` tick to withhold tool")
	}
	toolsEnabled, _ := w.worker.ToolPart([]harness.HeldThing{
		{Granted: map[string]bool{}},
		{Granted: map[string]bool{TickUse: true}},
	}, w, nil)
	if len(toolsEnabled) != 1 || toolsEnabled[0].Name != SubagentTool {
		t.Fatalf("expected subagent tool when nearest grants use, got %+v", toolsEnabled)
	}

	// SubagentWorker.FollowSettings stops busy subagent when archived, re-arms on restore.
	hangStarted := make(chan struct{})
	w.setRouted([]routedRule{
		{regexp.MustCompile(`hang now`), func(_ ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
			close(hangStarted)
			<-opts.Signal.Done()
			return ai.FauxAssistantMessage(nil, ai.FauxAssistantMessageOptions{}), context.Cause(opts.Signal)
		}},
	})
	namerKey := w.registry()["namer"]
	namerID, _ := harness.ConversationIDOf(namerKey)
	namerConv, _ := w.durable.Conversation(context.Background(), namerID)
	_, err := namerConv.Submit(context.Background(), durable.SubmissionDraft{
		Type:    durable.SubmissionTypeInput,
		Content: ai.UserText("hang now"),
	})
	if err != nil {
		t.Fatal(err)
	}
	<-hangStarted
	stale := &SettingsState{Known: true, Conversations: ConversationMap{namerKey: {Archived: true}}}
	if err := w.worker.FollowSettings(context.Background(), w, stale); err != nil {
		t.Fatal(err)
	}
	if stops, err := durable.Snapshot(context.Background(), w.durable, StopsDoc, namerID); err != nil || (stops != nil && stops.Count != 0) {
		t.Fatalf("stale archive stopped a restored run: %+v, %v", stops, err)
	}
	if err := w.agent.ArchiveAgent(context.Background(), namerKey, true); err != nil {
		t.Fatal(err)
	}
	if err := w.worker.FollowSettings(context.Background(), w, w.settings.Value()); err != nil {
		t.Fatal(err)
	}
	if err := namerConv.WaitForIdle(context.Background()); err != nil {
		t.Fatal(err)
	}
	stopsSnap, _ := durable.Snapshot(context.Background(), w.durable, StopsDoc, namerID)
	if stopsSnap == nil || stopsSnap.Count != 1 {
		t.Fatalf("expected StopsDoc.Count == 1 after archive stop, got %+v", stopsSnap)
	}

	// RegistryOf memoizes per map pointer.
	m := ConversationMap{"2": {Name: "alpha"}, "3": {Name: "beta"}}
	st := &SettingsState{Known: true, Main: "1", Conversations: m}
	idx1 := RegistryOf(st)
	idx2 := RegistryOf(st)
	if idx1["alpha"] != "2" || idx2["beta"] != "3" {
		t.Fatalf("unexpected RegistryOf: %+v", idx1)
	}
}

func TestWorkerPersonStopReportedOnceAndAnswerWorking(t *testing.T) {
	w := newTestWorld(t)

	// Person's Stop on a run with two steered inputs reports "The user stopped this subagent." once.
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	bothHung := make(chan struct{})
	w.setRouted([]routedRule{
		{regexp.MustCompile(`spawn napper`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "napper", "task": "Nap long"})},
		{regexp.MustCompile(`tell napper more`), fauxCall("subagent", map[string]any{"action": "send", "to": "napper", "message": "Also nap"})},
		{regexp.MustCompile(`Nap long`), func(_ ai.TranscriptContext, _ ai.StreamOptions) (ai.AssistantMessage, error) {
			close(firstStarted)
			<-releaseFirst
			return ai.FauxAssistantMessage(
				ai.FauxContentBlocks{ai.FauxToolCall("subagent", map[string]any{"action": "list"}, nil)},
				ai.FauxAssistantMessageOptions{StopReason: "toolUse"},
			), nil
		}},
		{regexp.MustCompile(`Also nap|"agents"`), func(_ ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
			select {
			case <-bothHung:
			default:
				close(bothHung)
			}
			<-opts.Signal.Done()
			return ai.FauxAssistantMessage(nil, ai.FauxAssistantMessageOptions{}), context.Cause(opts.Signal)
		}},
		{regexp.MustCompile(`stopped this subagent`), fauxSay("Noted.")},
	})
	w.ask("spawn napper")
	<-firstStarted
	w.ask("tell napper more")
	napperKey := w.registry()["napper"]
	napperID, _ := harness.ConversationIDOf(napperKey)
	// Wait until the steer is queued in InboxDoc before releasing first tool step.
	for {
		inbox, _ := durable.Snapshot(context.Background(), w.durable, durableharness.InboxDoc, napperID)
		raw, _ := json.Marshal(inbox)
		if strings.Contains(string(raw), "Also nap") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(releaseFirst)
	<-bothHung

	if err := DefaultStopConversation(context.Background(), w, napperKey); err != nil {
		t.Fatal(err)
	}
	w.waitCarriersDone()
	reports := w.reportsOf(napperKey)
	if len(reports) != 1 || reports[0].Author.Outcome != "stopped" || reports[0].Said != StoppedText {
		t.Fatalf("expected single stopped report, got %+v", reports)
	}

	// `answer` reports working while a mid-run tool step is active without leaking intermediate text.
	stepHung := make(chan struct{})
	w.setRouted([]routedRule{
		{regexp.MustCompile(`make racer`), fauxCall("subagent", map[string]any{"action": "spawn", "name": "racer", "task": "Warm up"})},
		{regexp.MustCompile(`Warm up`), fauxSay("first final")},
		{regexp.MustCompile(`round two`), func(_ ai.TranscriptContext, _ ai.StreamOptions) (ai.AssistantMessage, error) {
			return ai.FauxAssistantMessage(
				ai.FauxContentBlocks{
					ai.FauxText("middle, not final"),
					ai.FauxToolCall("subagent", map[string]any{"action": "list"}, nil),
				},
				ai.FauxAssistantMessageOptions{StopReason: "toolUse"},
			), nil
		}},
		{regexp.MustCompile(`"agents"`), func(_ ai.TranscriptContext, opts ai.StreamOptions) (ai.AssistantMessage, error) {
			select {
			case <-stepHung:
			default:
				close(stepHung)
			}
			<-opts.Signal.Done()
			return ai.FauxAssistantMessage(nil, ai.FauxAssistantMessageOptions{}), context.Cause(opts.Signal)
		}},
		{regexp.MustCompile(`check racer`), fauxCall("subagent", map[string]any{"action": "answer", "name": "racer"})},
	})
	w.ask("make racer")
	w.waitCarriersDone()
	racerKey := w.registry()["racer"]
	racerID, _ := harness.ConversationIDOf(racerKey)
	racerConv, _ := w.durable.Conversation(context.Background(), racerID)
	_, err := racerConv.Submit(context.Background(), durable.SubmissionDraft{
		Type:    durable.SubmissionTypeInput,
		Content: ai.UserText("round two"),
	})
	if err != nil {
		t.Fatal(err)
	}
	<-stepHung
	w.ask("check racer")
	ansRes := w.lastToolResult(durable.ROOT_CONVERSATION_ID, "subagent")
	ansText := extractMessageText(ansRes)
	if !strings.Contains(ansText, `"state":"working"`) || strings.Contains(ansText, "middle, not final") {
		t.Fatalf("expected working without middle text, got %s", ansText)
	}
	_, _ = racerConv.Abort(context.Background(), nil)
	w.waitCarriersDone()
}
