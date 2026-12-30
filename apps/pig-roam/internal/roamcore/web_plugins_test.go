package roamcore

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/chord/next/surfaces"
)

func TestWebComposedComponents(t *testing.T) {
	token := ComponentToken{Name: "p4-test-owner.token"}
	owned := "owned-component"
	swapped := "swapped-component"
	other := "other-component"

	compose := func(rows registries.RegistryTable[[]ComponentEntry]) (registries.TableItem[ComponentEntry], bool, []registries.RegistryConflict) {
		var reports []registries.RegistryConflict
		composed := ComposedComponents(rows, func(c registries.RegistryConflict) { reports = append(reports, c) })
		item, ok := composed[token.Name]
		return item, ok, reports
	}

	t.Run("override_after_owner_wins_with_no_report", func(t *testing.T) {
		item, ok, reports := compose(registries.RegistryTable[[]ComponentEntry]{
			{Plugin: "owner", Version: 1, Value: []ComponentEntry{ComponentOf(token, owned)}},
			{Plugin: "zz-terse", Version: 1, Value: []ComponentEntry{ComponentOf(token, swapped, true)}},
		})
		if !ok || item.Value.Component != swapped || item.Plugin != "zz-terse" || len(reports) != 0 {
			t.Fatalf("got (%+v, %v, %+v)", item, ok, reports)
		}
	})

	t.Run("second_override_reported_first_kept", func(t *testing.T) {
		item, ok, reports := compose(registries.RegistryTable[[]ComponentEntry]{
			{Plugin: "a-terse", Version: 1, Value: []ComponentEntry{ComponentOf(token, swapped, true)}},
			{Plugin: "owner", Version: 1, Value: []ComponentEntry{ComponentOf(token, owned)}},
			{Plugin: "b-terse", Version: 1, Value: []ComponentEntry{ComponentOf(token, other, true)}},
		})
		if !ok || item.Value.Component != swapped || len(reports) != 1 ||
			reports[0].Message != `"p4-test-owner.token" is contributed twice` ||
			!slices.Equal(reports[0].Plugins, []string{"a-terse", "b-terse"}) {
			t.Fatalf("got (%+v, %v, %+v)", item, ok, reports)
		}
	})

	t.Run("second_plain_entry_reported_first_kept", func(t *testing.T) {
		item, ok, reports := compose(registries.RegistryTable[[]ComponentEntry]{
			{Plugin: "a-plain", Version: 1, Value: []ComponentEntry{ComponentOf(token, owned)}},
			{Plugin: "b-plain", Version: 1, Value: []ComponentEntry{ComponentOf(token, other)}},
		})
		if !ok || item.Value.Component != owned || len(reports) != 1 ||
			!slices.Equal(reports[0].Plugins, []string{"a-plain", "b-plain"}) {
			t.Fatalf("got (%+v, %v, %+v)", item, ok, reports)
		}
	})

	t.Run("falls_back_to_plain_when_override_gone", func(t *testing.T) {
		rows := registries.RegistryTable[[]ComponentEntry]{
			{Plugin: "owner", Version: 1, Value: []ComponentEntry{ComponentOf(token, owned)}},
			{Plugin: "zz-terse", Version: 1, Value: []ComponentEntry{ComponentOf(token, swapped, true)}},
		}
		item, _, _ := compose(rows)
		if item.Value.Component != swapped {
			t.Fatalf("expected override active")
		}
		item, _, reports := compose(rows[:1])
		if item.Value.Component != owned || len(reports) != 0 {
			t.Fatalf("expected fallback to owned without reports, got (%+v, %+v)", item, reports)
		}
	})
}

func TestWebMarkdownEngines(t *testing.T) {
	ctx := context.Background()
	var mathLoads, diagLoads, hlLoads atomic.Int32
	var failMath, failDiag, failHL atomic.Bool
	var seenLang string

	engines := NewMarkdownEngines(MarkdownEngineLoaders{
		LoadMath: func(context.Context) (MathRenderer, error) {
			mathLoads.Add(1)
			if failMath.Load() {
				return nil, errors.New("katex chunk blocked")
			}
			return func(_ context.Context, tex string, _ bool) (string, error) { return "katex:" + tex, nil }, nil
		},
		LoadDiagram: func(context.Context) (DiagramRenderer, error) {
			diagLoads.Add(1)
			if failDiag.Load() {
				return nil, errors.New("pele chunk blocked")
			}
			return func(_ context.Context, src string) (string, error) { return "<svg>" + src + "</svg>", nil }, nil
		},
		LoadHighlighter: func(context.Context) (CodeHighlighter, error) {
			hlLoads.Add(1)
			if failHL.Load() {
				return nil, errors.New("shiki chunk blocked")
			}
			return func(_ context.Context, code, lang string) (*HighlightResult, error) {
				seenLang = lang
				return &HighlightResult{Language: lang, Lines: [][]HighlightToken{{{Content: code}}}}, nil
			}, nil
		},
	})

	// Diagram sources bypass highlighter without loading Shiki.
	for _, fence := range []string{"mermaid", "mmd", "MERMAID"} {
		res, err := engines.Highlight(ctx, "graph LR", fence)
		if err != nil || res != nil {
			t.Fatalf("diagram fence %s must return (nil, nil), got (%+v, %v)", fence, res, err)
		}
	}
	if hlLoads.Load() != 0 || mathLoads.Load() != 0 || diagLoads.Load() != 0 {
		t.Fatalf("no lazy engine should load before use")
	}

	// Failed loads retry on next call once network recovers.
	failMath.Store(true)
	failDiag.Store(true)
	failHL.Store(true)
	if _, err := engines.RenderMath(ctx, "x", true); err == nil {
		t.Fatalf("expected math error")
	}
	if _, err := engines.RenderDiagram(ctx, "A-->B"); err == nil {
		t.Fatalf("expected diagram error")
	}
	if _, err := engines.Highlight(ctx, "const a = 1", "TypeScript"); err == nil {
		t.Fatalf("expected highlighter error")
	}

	failMath.Store(false)
	failDiag.Store(false)
	failHL.Store(false)
	if got, err := engines.RenderMath(ctx, "x", true); err != nil || got != "katex:x" {
		t.Fatalf("math retry failed: (%q, %v)", got, err)
	}
	if got, err := engines.RenderDiagram(ctx, "A-->B"); err != nil || got != "<svg>A-->B</svg>" {
		t.Fatalf("diagram retry failed: (%q, %v)", got, err)
	}
	if got, err := engines.Highlight(ctx, "const a = 1", "TypeScript"); err != nil || got == nil || seenLang != "typescript" {
		t.Fatalf("highlighter retry failed: (%+v, %v, lang=%q)", got, err, seenLang)
	}
	// Cached on subsequent calls (load count stays 2: 1 failed + 1 succeeded).
	_, _ = engines.RenderMath(ctx, "y", false)
	_, _ = engines.RenderDiagram(ctx, "B-->C")
	_, _ = engines.Highlight(ctx, "def a(): pass", "Python")
	if mathLoads.Load() != 2 || diagLoads.Load() != 2 || hlLoads.Load() != 2 {
		t.Fatalf("expected 2 loads each, got math=%d diag=%d hl=%d", mathLoads.Load(), diagLoads.Load(), hlLoads.Load())
	}
}

func TestWebPageMessagesAndPluginNamespaces(t *testing.T) {
	// Web page messages (pi.page).
	pm := PageMessages()
	if pm.Namespace != PagePluginName {
		t.Fatalf("namespace = %q", pm.Namespace)
	}
	for _, k := range PageMessageKeys {
		txt, err := pm.T(k)
		if err != nil || txt == "" {
			t.Fatalf("page message %q = (%q, %v)", k, txt, err)
		}
	}
	if got, _ := pm.T("signedOut"); got != "Signed out" {
		t.Fatalf("signedOut = %q", got)
	}
	if got, _ := pm.T("tooOld"); got != "This browser is too old for PiG Roam" {
		t.Fatalf("tooOld = %q", got)
	}

	// Runner, notes, tools plugin namespaces.
	if id, err := RunnerPluginID("local"); err != nil || id != "pi.runner.local" {
		t.Fatalf("RunnerPluginID = (%q, %v)", id, err)
	}
	if id, err := NotesPluginID("notebook"); err != nil || id != "pi.notes.notebook" {
		t.Fatalf("NotesPluginID = (%q, %v)", id, err)
	}
	if id, err := ToolsPluginID("coding"); err != nil || id != CodingToolsKindName {
		t.Fatalf("ToolsPluginID = (%q, %v)", id, err)
	}
	if _, err := RunnerPluginID("bad.dot"); err == nil {
		t.Fatalf("expected invalid short name rejected")
	}
}

func TestNotesMessagesCatalogAndWrittenLocale(t *testing.T) {
	nm := NotesMessages()
	if nm.Namespace != NotesPluginName {
		t.Fatalf("namespace = %q", nm.Namespace)
	}
	at := float64(time.Date(2026, time.November, 3, 14, 5, 0, 0, time.Local).UnixMilli())

	for _, key := range NotesMessageKeys {
		var txt string
		var err error
		if key == "written" {
			txt, err = nm.T(key, "Ada", at)
		} else {
			txt, err = nm.T(key)
		}
		if err != nil || txt == "" {
			t.Fatalf("notes key %q = (%q, %v)", key, txt, err)
		}
	}

	// Locale formatting for written(author, at) matches upstream notes/test/messages.test.ts.
	noopReport := func(surfaces.MessagesReport) {}
	deLang, err := surfaces.CreateLanguage("de", surfaces.NoTranslations, noopReport)
	if err != nil {
		t.Fatal(err)
	}
	enUSLang, err := surfaces.CreateLanguage("en-US", surfaces.NoTranslations, noopReport)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := nm.In(deLang).T("written", "Ada", at); err != nil || got != "Ada · 03.11.2026, 14:05" {
		t.Fatalf("de written = (%q, %v)", got, err)
	}
	if got, err := nm.In(enUSLang).T("written", "Ada", at); err != nil || got != "Ada · Nov 3, 2026, 2:05 PM" {
		t.Fatalf("en-US written = (%q, %v)", got, err)
	}

	// Second catalog override renders instead of English.
	overrideIdx, err := surfaces.ComposeTranslations(registries.RegistryTable[[]surfaces.Translation]{
		{
			Plugin:  "test.de",
			Version: 1,
			Value: []surfaces.Translation{{
				Namespace: NotesPluginName,
				Locale:    "de",
				Messages:  surfaces.Catalog{"plugin": "Notizen"},
			}},
		},
	}, registries.ComposeContext{})
	if err != nil {
		t.Fatal(err)
	}
	deWithCat, err := surfaces.CreateLanguage("de", overrideIdx, noopReport)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := nm.In(deWithCat).T("plugin"); err != nil || got != "Notizen" {
		t.Fatalf("override catalog = (%q, %v)", got, err)
	}
}

func TestToolsMessagesCatalog(t *testing.T) {
	tm := ToolsMessages()
	if tm.Namespace != ToolsPluginName {
		t.Fatalf("namespace = %q", tm.Namespace)
	}
	argsByKey := map[string][]any{
		"ranCommands":    {1},
		"readFiles":      {2},
		"wroteFiles":     {1},
		"editedFiles":    {3},
		"readLines":      {10, 20},
		"readFrom":       {5},
		"exitCode":       {127},
		"showAllLines":   {1},
		"showFirstLines": {15},
		"showLastLines":  {25},
		"fullOutput":     {"/tmp/out.txt"},
		"noSuchFile":     {"missing.go"},
		"noPermission":   {"secret.txt"},
		"isFolder":       {"src"},
	}
	for _, key := range ToolsMessageKeys {
		txt, err := tm.T(key, argsByKey[key]...)
		if err != nil || txt == "" {
			t.Fatalf("tools key %q = (%q, %v)", key, txt, err)
		}
	}

	checks := []struct {
		key  string
		args []any
		want string
	}{
		{"ranCommands", []any{1}, "Ran a command"},
		{"ranCommands", []any{4}, "Ran 4 commands"},
		{"readFiles", []any{1}, "Read a file"},
		{"readFiles", []any{2}, "Read 2 files"},
		{"wroteFiles", []any{1}, "Wrote a file"},
		{"wroteFiles", []any{3}, "Wrote 3 files"},
		{"editedFiles", []any{1}, "Edited a file"},
		{"editedFiles", []any{5}, "Edited 5 files"},
		{"readLines", []any{1, 10}, "Lines 1–10"},
		{"readFrom", []any{7}, "From line 7"},
		{"exitCode", []any{2}, "exit 2"},
		{"showAllLines", []any{1}, "Show all"},
		{"showAllLines", []any{9}, "Show all 9 lines"},
		{"showFirstLines", []any{10}, "Show the first 10 lines"},
		{"showLastLines", []any{20}, "Show the last 20 lines"},
		{"fullOutput", []any{"out.log"}, "The whole output is in out.log"},
		{"noSuchFile", []any{"a.ts"}, "No such file: a.ts"},
		{"noPermission", []any{"b.ts"}, "No permission: b.ts"},
		{"isFolder", []any{"dir"}, "A folder, not a file: dir"},
	}
	for _, tc := range checks {
		got, err := tm.T(tc.key, tc.args...)
		if err != nil || got != tc.want {
			t.Fatalf("tools.%s(%v) = (%q, %v), want %q", tc.key, tc.args, got, err, tc.want)
		}
	}
}

type stubCodingToolsSession struct {
	mu           sync.Mutex
	session      base.WorkspaceId
	inEffect     map[base.WorkspaceId][]CodingToolName
	locateResult LocatedPathResult
	locateErr    error
	made         []base.ThingId
	madeInputs   map[base.ThingId][]CodingToolName
	givenFn      func(ctx context.Context, kind string, thing base.ThingId) GivenAnswer
	givenCalls   int
}

func (s *stubCodingToolsSession) SessionWorkspace() base.WorkspaceId { return s.session }

func (s *stubCodingToolsSession) InEffectDisabled(_ context.Context, ws base.WorkspaceId) ([]CodingToolName, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.inEffect[ws]), nil
}

func (s *stubCodingToolsSession) LocateSession(context.Context, base.WorkspaceId) (LocatedPathResult, error) {
	if s.locateErr != nil {
		return LocatedPathResult{}, s.locateErr
	}
	return s.locateResult, nil
}

func (s *stubCodingToolsSession) MakeCodingTools(_ context.Context, _ base.WorkspaceId, name string, disabled []CodingToolName) (base.ThingId, error) {
	if name != "Coding tools" {
		return "", errors.New("unexpected thing name: " + name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := base.ThingId("c1")
	s.made = append(s.made, id)
	if s.madeInputs == nil {
		s.madeInputs = make(map[base.ThingId][]CodingToolName)
	}
	s.madeInputs[id] = slices.Clone(disabled)
	return id, nil
}

func (s *stubCodingToolsSession) Given(ctx context.Context, kind string, id base.ThingId) GivenAnswer {
	s.mu.Lock()
	s.givenCalls++
	fn := s.givenFn
	s.mu.Unlock()
	if fn != nil {
		return fn(ctx, kind, id)
	}
	return GivenLast
}

func (s *stubCodingToolsSession) ReadDisabled(_ context.Context, id base.ThingId) ([]CodingToolName, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.madeInputs[id]), nil
}

func (s *stubCodingToolsSession) SwitchTool(_ context.Context, id base.ThingId, tool CodingToolName, on bool) ([]CodingToolName, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.madeInputs[id]
	has := slices.Contains(cur, tool)
	if on && has {
		next := make([]CodingToolName, 0, len(cur)-1)
		for _, t := range cur {
			if t != tool {
				next = append(next, t)
			}
		}
		cur = next
	} else if !on && !has {
		cur = append(cur, tool)
	}
	s.madeInputs[id] = cur
	return slices.Clone(cur), nil
}

func findAgentTool(t *testing.T, tools []AgentToolSpec, name string) AgentToolSpec {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %q not found", name)
	return AgentToolSpec{}
}

func TestToolsAgentTools(t *testing.T) {
	ctx := context.Background()

	t.Run("faults_mid_call_fail_before_write", func(t *testing.T) {
		failed := &stubCodingToolsSession{
			session:   "s1",
			locateErr: errors.New("the link is down"),
		}
		makeTool := findAgentTool(t, CodingToolsAgentTools(failed), "make")
		disabled := []CodingToolName{CodingToolBash}
		if _, err := makeTool.Execute(ctx, MakeCodingToolsParams{Disabled: &disabled}); err == nil || !strings.Contains(err.Error(), "the link is down") {
			t.Fatalf("expected link error, got %v", err)
		}
		if len(failed.made) != 0 {
			t.Fatalf("nothing must be written when Locate fails")
		}

		denied := &stubCodingToolsSession{
			session:      "s1",
			locateResult: LocatedPathResult{Kind: "denied"},
		}
		makeTool2 := findAgentTool(t, CodingToolsAgentTools(denied), "make")
		if _, err := makeTool2.Execute(ctx, MakeCodingToolsParams{Disabled: &disabled}); err == nil ||
			err.Error() != "s1 is no place you have a role in (pi__things__workspace__workspaces lists them)" {
			t.Fatalf("unexpected denied error: %v", err)
		}
		if len(denied.made) != 0 {
			t.Fatalf("nothing must be written when Locate denies")
		}
	})

	t.Run("maps_all_given_answers_and_elsewhere_and_inherited_defaults", func(t *testing.T) {
		cases := []struct {
			given GivenAnswer
			want  CodingToolsApplies
		}{
			{GivenLast, AppliesInEffect},
			{GivenNotLast, AppliesOverridden},
			{GivenNotGiven, AppliesNotYet},
		}
		for _, tc := range cases {
			stub := &stubCodingToolsSession{
				session:      "s1",
				locateResult: LocatedPathResult{Kind: "ready", Path: []base.WorkspaceId{"pi", "s1"}},
				inEffect:     map[base.WorkspaceId][]CodingToolName{"s1": {CodingToolEdit, CodingToolBash}},
				givenFn:      func(context.Context, string, base.ThingId) GivenAnswer { return tc.given },
			}
			tools := CodingToolsAgentTools(stub)
			makeTool := findAgentTool(t, tools, "make")
			readTool := findAgentTool(t, tools, "read")
			if readTool.Replay != "safe" {
				t.Fatalf("read tool must declare Replay=safe")
			}
			// Omitting disabled inherits in-effect disabled list.
			raw, err := makeTool.Execute(ctx, MakeCodingToolsParams{})
			if err != nil {
				t.Fatal(err)
			}
			res := raw.(MakeCodingToolsResult)
			if res.CodingTools != "c1" || res.Applies != tc.want {
				t.Fatalf("given=%s => %+v, want %s", tc.given, res, tc.want)
			}
			readRaw, err := readTool.Execute(ctx, ReadCodingToolsParams{CodingTools: res.CodingTools})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(readRaw.(CodingToolsDisabledResult).Disabled, []CodingToolName{CodingToolEdit, CodingToolBash}) {
				t.Fatalf("expected inherited disabled list, got %+v", readRaw)
			}
		}

		// Off-path make answers "elsewhere" without calling Given.
		offWS := base.WorkspaceId("off")
		stubOff := &stubCodingToolsSession{
			session:      "s1",
			locateResult: LocatedPathResult{Kind: "ready", Path: []base.WorkspaceId{"pi", "s1"}},
		}
		makeTool := findAgentTool(t, CodingToolsAgentTools(stubOff), "make")
		raw, err := makeTool.Execute(ctx, MakeCodingToolsParams{Workspace: &offWS})
		if err != nil {
			t.Fatal(err)
		}
		if raw.(MakeCodingToolsResult).Applies != AppliesElsewhere || stubOff.givenCalls != 0 {
			t.Fatalf("off-path must answer elsewhere without calling Given: %+v calls=%d", raw, stubOff.givenCalls)
		}
	})

	t.Run("waits_for_given_on_calls_signal_and_four_concurrent_switches_all_hold", func(t *testing.T) {
		stopCtx, cancelStop := context.WithCancel(ctx)
		var ended atomic.Bool
		stub := &stubCodingToolsSession{
			session:      "s1",
			locateResult: LocatedPathResult{Kind: "ready", Path: []base.WorkspaceId{"pi", "s1"}},
			givenFn: func(gCtx context.Context, kind string, thing base.ThingId) GivenAnswer {
				if kind != CodingToolsKindName || thing != "c1" {
					t.Errorf("unexpected given args: %q %q", kind, thing)
				}
				cancelStop()
				<-gCtx.Done()
				ended.Store(true)
				return GivenNotGiven
			},
		}
		tools := CodingToolsAgentTools(stub)
		makeTool := findAgentTool(t, tools, "make")
		switchTool := findAgentTool(t, tools, "switch")
		readTool := findAgentTool(t, tools, "read")

		raw, err := makeTool.Execute(stopCtx, MakeCodingToolsParams{})
		if err != nil {
			t.Fatal(err)
		}
		res := raw.(MakeCodingToolsResult)
		if !ended.Load() || res.CodingTools != "c1" || res.Applies != AppliesNotYet {
			t.Fatalf("stop signal handling mismatch: ended=%v res=%+v", ended.Load(), res)
		}

		// Four concurrent switches all hold.
		var wg sync.WaitGroup
		for _, tool := range CodingTools {
			wg.Add(1)
			go func(tn CodingToolName) {
				defer wg.Done()
				if _, err := switchTool.Execute(ctx, SwitchCodingToolParams{CodingTools: "c1", Tool: tn, On: false}); err != nil {
					t.Errorf("switch %s failed: %v", tn, err)
				}
			}(tool)
		}
		wg.Wait()
		readRaw, err := readTool.Execute(ctx, ReadCodingToolsParams{CodingTools: "c1"})
		if err != nil {
			t.Fatal(err)
		}
		got := readRaw.(CodingToolsDisabledResult).Disabled
		slices.Sort(got)
		want := slices.Clone(CodingTools)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("expected all four tools disabled, got %v", got)
		}
		// Reject invalid tool name.
		if _, err := switchTool.Execute(ctx, SwitchCodingToolParams{CodingTools: "c1", Tool: "bogus", On: false}); err == nil {
			t.Fatalf("expected unknown coding tool error")
		}
	})
}
