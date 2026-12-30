package roamharness

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/host"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
)

type stubRolePlaces struct {
	rows []RolePlaceRow
}

func (r *stubRolePlaces) ReadRows(_ context.Context) ([]RolePlaceRow, error) { return r.rows, nil }

type agentToolExecAPI struct {
	fakeToolExecAPI
	agent durable.Agent
}

func (a *agentToolExecAPI) Agent(_ context.Context) (durable.Agent, error) { return a.agent, nil }

// Ports apps/p4/plugins/harness/test/agent-tools.test.ts.
func TestAgentToolsHelpersAndSchemas(t *testing.T) {
	wsPtr := func(s string) *base.WorkspaceId {
		id := base.WorkspaceId(s)
		return &id
	}
	row := func(name, kind string, from *base.WorkspaceId, hidden bool) ThingListRow {
		return ThingListRow{
			Thing:  base.ThingId(name),
			Kind:   base.KindName(kind),
			Name:   name,
			From:   from,
			Hidden: hidden,
			LetIn:  true,
			Ticks:  []string{"read"},
		}
	}

	const defKind = "acme.sessions.defaults"
	facts := RowFacts{
		Overrides: func(r ThingListRow) bool { return r.Kind == defKind },
		Home:      func(ws base.WorkspaceId) Place { return Place{Workspace: ws, Name: string(ws)} },
		ToolsIn:   func(ThingListRow) string { return "" },
	}
	marks := func(rows []ThingListRow) []string {
		m := Marked(rows, "s1", facts)
		out := make([]string, len(m))
		for i, r := range m {
			eff := "-"
			if r.InEffect != nil {
				if *r.InEffect {
					eff = "true"
				} else {
					eff = "false"
				}
			}
			hid := ""
			if r.Hidden {
				hid = " hidden"
			}
			out[i] = string(r.Thing) + ":" + eff + ">" + string(r.Overrides) + hid
		}
		return out
	}

	gotMarks := marks([]ThingListRow{
		row("pi", defKind, wsPtr("pi"), false),
		row("note", "acme.notes.notes", wsPtr("w1"), false),
		row("ws", defKind, wsPtr("w1"), false),
		row("s1", defKind, nil, false),
	})
	wantMarks := []string{"pi:false>", "note:->", "ws:false>", "s1:true>ws"}
	if !slices.Equal(gotMarks, wantMarks) {
		t.Fatalf("Marked = %v, want %v", gotMarks, wantMarks)
	}

	// Quiet place with Pi's shown again and ws hidden.
	gotQuiet := marks([]ThingListRow{
		row("pi", defKind, wsPtr("pi"), false),
		row("ws", defKind, wsPtr("w1"), true),
	})
	if !slices.Equal(gotQuiet, []string{"pi:true>", "ws:false> hidden"}) {
		t.Fatalf("Marked(quiet) = %v", gotQuiet)
	}
	// None shown -> none in effect.
	if got := marks([]ThingListRow{row("ws", defKind, wsPtr("w1"), true)}); !slices.Equal(got, []string{"ws:false> hidden"}) {
		t.Fatalf("Marked(all hidden) = %v", got)
	}

	// toolsIn precedence: thing's own -> kind's -> interface's -> absent (omitted in JSON).
	ns := ToolNamespaces{
		Names:  map[string]bool{"acme__notes__notes": true, "acme__providers__model_provider": true, "mcp__github": true},
		Things: map[base.ThingId]string{"github": "mcp__github"},
	}
	markedRows := Marked([]ThingListRow{
		row("notebook", "acme.notes.notes", nil, false),
		{Thing: "anthropic", Kind: "acme.providers.anthropic", Implements: "acme.providers.model-provider", Name: "anthropic", From: wsPtr("pi"), Ticks: []string{"read"}},
		{Thing: "device", Kind: "acme.environments.this-device", Implements: "acme.environments.machine", Name: "device", From: wsPtr("pi"), Ticks: []string{"read"}},
		row("agent", "acme.sessions.agent", nil, false),
		row("github", "acme.mcp.server", nil, false),
	}, "s1", RowFacts{
		Overrides: func(ThingListRow) bool { return false },
		Home:      facts.Home,
		ToolsIn:   func(r ThingListRow) string { return ToolsIn(r, ns) },
	})
	wantToolsIn := []string{"acme__notes__notes", "acme__providers__model_provider", "", "", "mcp__github"}
	for i, w := range wantToolsIn {
		if markedRows[i].ToolsIn != w {
			t.Fatalf("ToolsIn[%d] = %q, want %q", i, markedRows[i].ToolsIn, w)
		}
	}
	rawAgent, err := json.Marshal(markedRows[3])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawAgent), "toolsIn") {
		t.Fatalf("absent toolsIn should be omitted from JSON: %s", rawAgent)
	}

	// ToolNamespacesOf ignores namespaces with no callable tools and records thing-owned namespaces.
	agent := durable.Agent{
		Extensions: []*durable.Extension{
			{
				Name:      "notes",
				Namespace: &durable.ToolNamespace{Name: "acme__notes__notes"},
				Tools:     []*durable.ToolRegistration{{ToolSchema: ai.ToolSchema{Name: "acme__notes__notes__add"}}},
			},
			{
				Name:      "machines",
				Namespace: &durable.ToolNamespace{Name: "acme__environments__machine"},
				Tools:     []*durable.ToolRegistration{{ToolSchema: ai.ToolSchema{Name: "hidden"}}},
			},
			{
				Name:      "mcp",
				Namespace: &durable.ToolNamespace{Name: "mcp__github"},
				Tools:     []*durable.ToolRegistration{{ToolSchema: ai.ToolSchema{Name: "mcp__github__list"}}},
			},
		},
		Callable: []*durable.ToolRegistration{
			{ToolSchema: ai.ToolSchema{Name: "acme__notes__notes__add"}},
			{ToolSchema: ai.ToolSchema{Name: "bash"}},
			{ToolSchema: ai.ToolSchema{Name: "mcp__github__list"}},
		},
	}
	tns := ToolNamespacesOf(agent, map[string]base.ThingId{"mcp__github__list": "t-github"})
	if !tns.Names["acme__notes__notes"] || !tns.Names["mcp__github"] || tns.Names["acme__environments__machine"] {
		t.Fatalf("ToolNamespacesOf.Names = %+v", tns.Names)
	}
	if tns.Things["t-github"] != "mcp__github" {
		t.Fatalf("ToolNamespacesOf.Things = %+v", tns.Things)
	}

	// MakeableHere: offered directly or script-callable with codemode, sorted, none until live.
	hereLive := &stubWorkspaceRef{
		state:    newFakeWatchable(&host.RefState{Kind: host.RefStateLive}),
		hasMakes: true,
		makes:    []base.KindName{"acme.tools.coding", "acme.notes.notes", "acme.prompt.agents-files"},
	}
	hereLoading := &stubWorkspaceRef{
		state:    newFakeWatchable(&host.RefState{Kind: host.RefStateLoading}),
		hasMakes: true,
		makes:    hereLive.makes,
	}
	agentWithCM := durable.Agent{
		Tools: []*durable.ToolRegistration{{ToolSchema: ai.ToolSchema{Name: durablecodemode.ToolName}}},
		Callable: []*durable.ToolRegistration{
			{ToolSchema: ai.ToolSchema{Name: "acme__notes__notes__make"}},
			{ToolSchema: ai.ToolSchema{Name: "acme__tools__coding__make"}},
			{ToolSchema: ai.ToolSchema{Name: "acme__notes__notes__add"}},
		},
	}
	if got := MakeableHere(hereLive, agentWithCM); !slices.Equal(got, []string{"acme__notes__notes__make", "acme__tools__coding__make"}) {
		t.Fatalf("MakeableHere(codemode) = %v", got)
	}
	agentDirect := durable.Agent{
		Tools:    []*durable.ToolRegistration{{ToolSchema: ai.ToolSchema{Name: "acme__tools__coding__make"}}},
		Callable: agentWithCM.Callable,
	}
	if got := MakeableHere(hereLive, agentDirect); !slices.Equal(got, []string{"acme__tools__coding__make"}) {
		t.Fatalf("MakeableHere(direct) = %v", got)
	}
	if got := MakeableHere(hereLoading, agentWithCM); len(got) != 0 {
		t.Fatalf("MakeableHere(loading) = %v, want empty", got)
	}
	if got := MakeableHere(nil, agentWithCM); len(got) != 0 {
		t.Fatalf("MakeableHere(nil) = %v, want empty", got)
	}

	// WithInert and ByPath.
	makePlace := func(role string, ids ...string) RolePlaceRow {
		path := make([]Place, len(ids))
		for i, id := range ids {
			path[i] = Place{Workspace: base.WorkspaceId(id), Name: id}
		}
		return RolePlaceRow{
			Workspace: base.WorkspaceId(ids[len(ids)-1]),
			Kind:      "acme.team.team",
			Name:      ids[len(ids)-1],
			Role:      role,
			Path:      path,
		}
	}
	withInertRows := ByPath(WithInert([]RolePlaceRow{
		makePlace("editor", "pi", "s1"),
		makePlace("admin", "pi", "team", "w2"),
	}, "pi"))
	if len(withInertRows) != 4 ||
		withInertRows[0].Workspace != "pi" || !withInertRows[0].Inert ||
		withInertRows[1].Workspace != "s1" || withInertRows[1].Inert ||
		withInertRows[2].Workspace != "team" || !withInertRows[2].Inert ||
		withInertRows[3].Workspace != "w2" || withInertRows[3].Inert {
		t.Fatalf("WithInert+ByPath = %+v", withInertRows)
	}

	// ByPath sorts parent before children even when child id < parent id.
	zBeforeA := ByPath(WithInert([]RolePlaceRow{
		makePlace("editor", "pi", "z", "a"),
		makePlace("editor", "pi", "z"),
		makePlace("editor", "pi", "y"),
	}, "pi"))
	var order []string
	for _, r := range zBeforeA {
		if !r.Inert {
			order = append(order, string(r.Workspace))
		}
	}
	if !slices.Equal(order, []string{"y", "z", "a"}) {
		t.Fatalf("ByPath order = %v, want [y z a]", order)
	}

	// WhereText and ShownText.
	piStep := LocatePathRow{Workspace: "pi", Kind: "acme.things.pi", Name: "Pi"}
	sessStep := LocatePathRow{Workspace: "s1", Kind: "acme.sessions.session", Name: "Fix deploy"}
	projStep := LocatePathRow{Workspace: "w1", Kind: "acme.coding.project", Name: "webshop"}

	if txt, ok := WhereText(LocateAnswer{Kind: "ready", Path: []LocatePathRow{piStep, projStep, sessStep}}, nil); !ok ||
		txt != `You are in session "Fix deploy" (s1), in project "webshop" (w1).` {
		t.Fatalf("WhereText(in project) = (%q, %v)", txt, ok)
	}
	if txt, ok := WhereText(LocateAnswer{Kind: "ready", Path: []LocatePathRow{piStep, sessStep}}, []string{"acme__notes__notes__make", "acme__tools__coding__make"}); !ok ||
		txt != `You are in session "Fix deploy" (s1), in no workspace: right below the root, which people see as Global. You may make things here with acme__notes__notes__make, acme__tools__coding__make.` {
		t.Fatalf("WhereText(below root) = (%q, %v)", txt, ok)
	}
	if _, ok := WhereText(LocateAnswer{Kind: "denied"}, []string{"x"}); ok {
		t.Fatal("WhereText(denied) should return false")
	}

	// Cold worker `where` section keeps ShownText until Locate is live.
	ext := BuildAgentToolsExtension(AgentToolsOptions{Session: "s1"})
	whereSec := ext.Sections[0]
	line := `You are in session "Fix deploy" (s1), in no workspace: right below the root, which people see as Global.`
	rendered, err := whereSec.Render(context.Background(), durable.PromptInput{
		Shown: map[string]string{"where": "<where>\n" + line + "\n</where>"},
	})
	if err != nil || rendered == nil || *rendered != line {
		t.Fatalf("cold where render = (%v, %v)", rendered, err)
	}
	renderedEmpty, err := whereSec.Render(context.Background(), durable.PromptInput{Shown: map[string]string{}})
	if err != nil || renderedEmpty != nil {
		t.Fatalf("cold where render empty = (%v, %v)", renderedEmpty, err)
	}

	// Every parameter and output field in ThingRowSchema, PlaceRowSchema, ThingsTool, WorkspacesTool has a description,
	// and descriptions contain no plugin-specific agent names.
	var undescribed func(schema map[string]any, at string) []string
	undescribed = func(schema map[string]any, at string) []string {
		if schema == nil {
			return nil
		}
		var out []string
		if anyOf, ok := schema["anyOf"].([]any); ok {
			for _, m := range anyOf {
				if ms, ok := m.(map[string]any); ok {
					out = append(out, undescribed(ms, at)...)
				}
			}
			return out
		}
		if items, ok := schema["items"].(map[string]any); ok {
			return undescribed(items, at)
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			for name, rawField := range props {
				field, ok := rawField.(map[string]any)
				if !ok {
					continue
				}
				if desc, _ := field["description"].(string); desc == "" {
					out = append(out, at+name)
				}
				out = append(out, undescribed(field, at+name+".")...)
			}
		}
		return out
	}
	for _, ht := range []HarnessTool{ThingsTool("s1", nil), WorkspacesTool(nil)} {
		if missing := undescribed(ht.Parameters, ""); len(missing) != 0 {
			t.Fatalf("%s missing param descriptions: %v", ht.ToolSchema.Name, missing)
		}
		if missing := undescribed(ht.StructuredOutputSchema, ""); len(missing) != 0 {
			t.Fatalf("%s missing output descriptions: %v", ht.ToolSchema.Name, missing)
		}
	}
	rawSchemas, _ := json.Marshal([]any{PlaceRowSchema, ThingRowSchema})
	pluginFormRe := regexp.MustCompile(`(pi|p4)__[a-z_]+`)
	if matches := pluginFormRe.FindAllString(string(rawSchemas), -1); len(matches) != 0 {
		t.Fatalf("row schema descriptions must not name plugin kinds/tools: %v", matches)
	}
}

func TestThingsAndWorkspacesToolsExecution(t *testing.T) {
	ctx := context.Background()
	const session = base.WorkspaceId("s1")
	const pi = base.WorkspaceId("pi")

	kindsView := &stubKindsView{
		kinds: map[base.KindName]KindViewInfo{
			"acme.notes.notes":      {Name: "acme.notes.notes"},
			"acme.sessions.default": {Name: "acme.sessions.default", Override: true},
		},
		wsKinds: map[base.KindName]WorkspaceKindViewInfo{
			"acme.sessions.session": {Name: "acme.sessions.session"},
		},
		interfaces: map[base.KindName]bool{
			"acme.environments.machine": true,
		},
	}

	wsPtr := func(s string) *base.WorkspaceId {
		id := base.WorkspaceId(s)
		return &id
	}

	locateDenied := false
	locateMissingHome := false

	call := &stubCallCtx{
		principal: base.P4Principal{Kind: "worker", Session: base.SessionId(session)},
		get: func(_ context.Context, contract string, params map[string]any) (any, error) {
			switch contract {
			case ContractKinds:
				return kindsView, nil
			case ContractThingsList:
				ws := base.WorkspaceId(params["workspace"].(string))
				if ws != session {
					return nil, notGivenError()
				}
				return &stubThingsList{rows: []ThingListRow{
					{Thing: "n1", Kind: "acme.notes.notes", Name: "Plan", From: nil, Ticks: []string{"read", "write"}},
					{Thing: "d1", Kind: "acme.sessions.default", Name: "Default", From: wsPtr("above"), Ticks: []string{"read"}},
				}}, nil
			case ContractLocate:
				if locateDenied {
					return &stubLocateRef{ans: LocateAnswer{Kind: "denied"}}, nil
				}
				path := []LocatePathRow{
					{Workspace: pi, Name: "Root"},
					{Workspace: "above", Name: "Above"},
					{Workspace: session, Name: "Agent"},
				}
				if locateMissingHome {
					path = []LocatePathRow{{Workspace: session, Name: "Agent"}}
				}
				return &stubLocateRef{ans: LocateAnswer{Kind: "ready", Path: path}}, nil
			case ContractRolePlaces:
				return &stubRolePlaces{rows: []RolePlaceRow{
					{
						Workspace: session,
						Kind:      "acme.sessions.session",
						Name:      "Agent",
						Role:      "editor",
						Path:      []Place{{Workspace: pi, Name: "Root"}, {Workspace: session, Name: "Agent"}},
					},
				}}, nil
			default:
				return nil, notGivenError()
			}
		},
	}

	api := &agentToolExecAPI{
		fakeToolExecAPI: fakeToolExecAPI{convID: 1, conv: &durable.ConversationRecord{Id: 1}},
		agent: durable.Agent{
			Extensions: []*durable.Extension{
				{
					Name:      "notes",
					Namespace: &durable.ToolNamespace{Name: "acme__notes__notes"},
					Tools:     []*durable.ToolRegistration{{ToolSchema: ai.ToolSchema{Name: "acme__notes__notes__make"}}},
				},
			},
			Callable: []*durable.ToolRegistration{
				{ToolSchema: ai.ToolSchema{Name: "acme__notes__notes__make"}},
			},
		},
	}

	thTool := ThingsTool(session, fnChordScope{call: call})
	res, err := thTool.Execute(ctx, map[string]any{"kind": "acme__notes__notes"}, api)
	if err != nil {
		t.Fatal(err)
	}
	rows := res.StructuredOutput.([]ThingRow)
	if len(rows) != 2 || rows[0].ToolsIn != "acme__notes__notes" || rows[1].Home.Name != "Above" {
		t.Fatalf("ThingsTool rows = %+v", rows)
	}

	// Invalid kind filter refuses with its fix.
	if _, err := thTool.Execute(ctx, map[string]any{"kind": "acme__nothing__here"}, api); err == nil ||
		!strings.Contains(err.Error(), "acme__nothing__here is no kind here: use a row's `kind`, or leave `kind` out") {
		t.Fatalf("ThingsTool invalid kind = %v", err)
	}

	// Denied locate after ThingsList refuses as NoPlace.
	locateDenied = true
	if _, err := thTool.Execute(ctx, map[string]any{}, api); err == nil ||
		!strings.Contains(err.Error(), "s1 is no place you have a role in") {
		t.Fatalf("ThingsTool denied locate = %v", err)
	}
	locateDenied = false

	// Missing home on path fails with "try again".
	locateMissingHome = true
	if _, err := thTool.Execute(ctx, map[string]any{}, api); err == nil ||
		!strings.Contains(err.Error(), "try again") {
		t.Fatalf("ThingsTool moved meanwhile = %v", err)
	}
	locateMissingHome = false

	// WorkspacesTool with and without kind filter.
	wsTool := WorkspacesTool(fnChordScope{call: call})
	wsRes, err := wsTool.Execute(ctx, map[string]any{}, api)
	if err != nil {
		t.Fatal(err)
	}
	wsRows := wsRes.StructuredOutput.([]PlaceRow)
	if len(wsRows) != 2 || !wsRows[0].Inert || wsRows[1].Workspace != session {
		t.Fatalf("WorkspacesTool rows = %+v", wsRows)
	}

	wsFilteredRes, err := wsTool.Execute(ctx, map[string]any{"kind": "acme__sessions__session"}, api)
	if err != nil {
		t.Fatal(err)
	}
	if len(wsFilteredRes.StructuredOutput.([]PlaceRow)) != 1 {
		t.Fatalf("WorkspacesTool(kind) = %+v", wsFilteredRes.StructuredOutput)
	}
	if _, err := wsTool.Execute(ctx, map[string]any{"kind": "acme__notes__notes"}, api); err == nil ||
		!strings.Contains(err.Error(), "acme__notes__notes is no workspace kind here") {
		t.Fatalf("WorkspacesTool(non-ws kind) = %v", err)
	}

	// Scope="main" via InstalledTool refuses subagent conversation calls.
	mainTool := InstalledTool(DefineTool(HarnessTool{
		Scope: "main",
		ToolRegistration: &durable.ToolRegistration{
			ToolSchema: ai.ToolSchema{Name: "top_only"},
			Execute: func(context.Context, any, durable.ToolExecutionApi) (durable.ToolExecutionResult, error) {
				return Answered("ok"), nil
			},
		},
	}))
	subAPI := &agentToolExecAPI{
		fakeToolExecAPI: fakeToolExecAPI{
			convID: 2,
			conv:   &durable.ConversationRecord{Id: 2, Owner: &durable.ConversationOwner{ConversationId: 1, TaskId: 9}},
		},
	}
	if _, err := mainTool.Execute(ctx, map[string]any{}, subAPI); err == nil ||
		!strings.Contains(err.Error(), "top-level conversations, not a subagent's") {
		t.Fatalf("main-scope subagent err = %v", err)
	}
}

// Ports apps/p4/plugins/harness/test/worker.test.ts.
func TestWorkerFacetAndCoreIsolation(t *testing.T) {
	ctx := context.Background()
	h, err := host.CreateHost(host.HostOptions{
		Principal:    base.WorkerPrincipal("s1"),
		PrincipalKey: base.PrincipalKeyFunc,
		OnError:      func(host.HostError) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close(ctx) }()

	rep, err := h.Load([]host.HostFacet{
		{
			Name: PluginName,
			Facet: WorkerFacet(WorkerOptions{
				Session: "s1",
			}),
		},
	}, ctx)
	if err != nil || len(rep.Failed) != 0 {
		t.Fatalf("WorkerFacet load = (%+v, %v)", rep, err)
	}

	pluginsVal, err := h.Registry(ctx, base.EraseRegistry(HarnessPluginsRegistry), host.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pluginsMap := pluginsVal.Value().(map[string]registries.TableItem[*durable.Extension])
	thingsExtItem, ok := pluginsMap[PluginID("things")]
	if !ok || thingsExtItem.Value == nil || len(thingsExtItem.Value.Tools) != 5 {
		t.Fatalf("expected p4.harness.things extension with 5 tools, got %+v", pluginsMap)
	}
	if thingsExtItem.Value.Namespace == nil || thingsExtItem.Value.Namespace.Name != WorkspaceTools {
		t.Fatalf("unexpected things namespace: %+v", thingsExtItem.Value.Namespace)
	}

	for _, reg := range []registries.Registry[any, any]{
		base.EraseRegistry(HarnessSettingsRegistry),
		base.EraseRegistry(HeldThingsRegistry),
		base.EraseRegistry(SessionSettingsRegistry),
		base.EraseRegistry(SessionHarnessRegistry),
		base.EraseRegistry(ThingHarnessParts),
		base.EraseRegistry(InterfaceHarnessParts),
		base.EraseRegistry(KindTools),
	} {
		if _, err := h.Registry(ctx, reg, host.GetOptions{}); err != nil {
			t.Fatalf("registry %v missing: %v", reg, err)
		}
	}

	// Core isolation check: non-test sources must not hardcode unrelated plugin kinds,
	// and all files must have zero inline style attributes or absolute home paths.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	forbiddenKinds := []string{
		"p4.notes.notes", "pi.notes.notes",
		"p4.providers.", "pi.providers.",
		"p4.tools.", "pi.tools.",
		"p4.sessions.", "pi.sessions.",
		"p4.environments.", "pi.environments.",
	}
	forbiddenStyle := "style" + "="
	forbiddenHome := "/Users" + "/"
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".go" {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		if strings.Contains(src, forbiddenStyle) {
			t.Fatalf("%s contains forbidden inline %s", name, forbiddenStyle)
		}
		if strings.Contains(src, forbiddenHome) {
			t.Fatalf("%s contains forbidden %s path", name, forbiddenHome)
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, kind := range forbiddenKinds {
			if strings.Contains(src, kind) {
				t.Fatalf("core file %s references unrelated plugin kind %q", name, kind)
			}
		}
	}
}
