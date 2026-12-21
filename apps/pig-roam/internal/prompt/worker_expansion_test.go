package prompt

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
)

type stubInstructionsRef struct {
	mu      sync.Mutex
	name    string
	text    string
	granted map[string]bool
}

func (r *stubInstructionsRef) State() harness.NativeWatchable[harness.RefState] {
	return NewSimpleWatchable(harness.RefState{Kind: harness.RefStateLive})
}
func (r *stubInstructionsRef) Granted() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.granted
}
func (r *stubInstructionsRef) Name() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.name
}
func (r *stubInstructionsRef) Text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text
}
func (r *stubInstructionsRef) Release() {}

type stubSwitchesRef struct {
	mu      sync.Mutex
	name    string
	sw      Switches
	granted map[string]bool
}

func (r *stubSwitchesRef) State() harness.NativeWatchable[harness.RefState] {
	return NewSimpleWatchable(harness.RefState{Kind: harness.RefStateLive})
}
func (r *stubSwitchesRef) Granted() map[string]bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.granted
}
func (r *stubSwitchesRef) Name() string { return r.name }
func (r *stubSwitchesRef) Switches() Switches {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sw
}
func (r *stubSwitchesRef) Release() {}

type stubAgentsFilesRef struct {
	sw      AgentsFilesSwitches
	granted map[string]bool
}

func (r *stubAgentsFilesRef) State() harness.NativeWatchable[harness.RefState] {
	return NewSimpleWatchable(harness.RefState{Kind: harness.RefStateLive})
}
func (r *stubAgentsFilesRef) Granted() map[string]bool      { return r.granted }
func (r *stubAgentsFilesRef) Name() string                  { return "AGENTS.md files" }
func (r *stubAgentsFilesRef) Switches() AgentsFilesSwitches { return r.sw }
func (r *stubAgentsFilesRef) Release()                      {}

type staticSkillsHandle struct {
	res  Looked[FoundSkillsResult]
	live bool
}

func (h staticSkillsHandle) WaitFirstLook(_ context.Context) (Looked[FoundSkillsResult], bool, error) {
	return h.res, h.live, nil
}
func (h staticSkillsHandle) Release() {}

type stubSessionObjects struct {
	ws base.WorkspaceId
}

func (s stubSessionObjects) SessionWorkspace() base.WorkspaceId { return s.ws }

// Mirrors apps/p4/plugins/prompt/test/worker.test.ts.
func TestInstructionsSection(t *testing.T) {
	ctx := context.Background()

	t.Run("omits section when none held or all empty", func(t *testing.T) {
		sec := InstructionsSection(nil)
		if sec.Key != InstructionsSectionKey {
			t.Fatalf("key = %q", sec.Key)
		}
		got, err := sec.Render(ctx, durable.PromptInput{})
		if err != nil || got != nil {
			t.Fatalf("got=%v err=%v", got, err)
		}

		emptyRef := &stubInstructionsRef{name: "Empty", text: "", granted: map[string]bool{TickRead: true}}
		sec2 := InstructionsSection([]harness.HeldThing{{Thing: "i-1", Ref: emptyRef}})
		if got, err := sec2.Render(ctx, durable.PromptInput{}); err != nil || got != nil {
			t.Fatalf("expected nil for empty text, got %v err=%v", got, err)
		}
	})

	t.Run("renders nearest last, escapes attribute XML, updates live on edit/rename/revoke", func(t *testing.T) {
		ref1 := &stubInstructionsRef{name: `Pi & "Team" <1>`, text: "Global rule.", granted: map[string]bool{TickRead: true}}
		ref2 := &stubInstructionsRef{name: "Project", text: "Local rule.", granted: map[string]bool{TickRead: true}}
		sec := InstructionsSection([]harness.HeldThing{
			{Thing: "i-1", Ref: ref1},
			{Thing: "i-2", Ref: ref2},
		})

		out, err := sec.Render(ctx, durable.PromptInput{})
		if err != nil || out == nil {
			t.Fatalf("out=%v err=%v", out, err)
		}
		want := "Project specific instructions:\n\n" +
			"<instructions id=\"i-1\" name=\"Pi &amp; &quot;Team&quot; &lt;1&gt;\">\nGlobal rule.\n</instructions>\n\n" +
			"<instructions id=\"i-2\" name=\"Project\">\nLocal rule.\n</instructions>"
		if *out != want {
			t.Fatalf("got:\n%s\nwant:\n%s", *out, want)
		}

		// Live edit and rename show up on next render.
		ref2.mu.Lock()
		ref2.text = "Updated rule."
		ref2.name = "Renamed"
		ref2.mu.Unlock()
		out2, err := sec.Render(ctx, durable.PromptInput{})
		if err != nil || out2 == nil || !strings.Contains(*out2, `name="Renamed"`) || !strings.Contains(*out2, "Updated rule.") {
			t.Fatalf("after edit/rename got: %v err=%v", out2, err)
		}

		// Revoking read tick omits the thing.
		ref1.mu.Lock()
		ref1.granted = map[string]bool{}
		ref1.mu.Unlock()
		out3, err := sec.Render(ctx, durable.PromptInput{})
		if err != nil || out3 == nil || strings.Contains(*out3, "i-1") || !strings.Contains(*out3, "i-2") {
			t.Fatalf("after revoke got: %v err=%v", out3, err)
		}
	})
}

// Mirrors apps/p4/plugins/prompt/test/skills-section.test.ts and worker prompt ordering.
func TestSkillsSectionAndPromptOrder(t *testing.T) {
	ctx := context.Background()
	root := realTempDir(t)
	home := filepath.Join(root, "home")
	work := filepath.Join(root, "work")

	reviewPath := writeFixtureFile(t, root, "work/.pi/skills/review/SKILL.md", "---\ndescription: Reviews code & <bugs>.\n---\nReview body.\n")
	writeFixtureFile(t, root, "home/.pig-roam/skills/review/SKILL.md", "---\ndescription: User review.\n---\nUser body.\n")
	commitPath := writeFixtureFile(t, root, "home/.pig-roam/skills/commit/SKILL.md", "---\ndescription: Writes commits.\n---\nCommit body.\n")
	writeFixtureFile(t, root, "work/.pi/skills/deploy/SKILL.md", "---\ndescription: Deploys.\ndisable-model-invocation: true\n---\nDeploy body.\n")

	fs := newSyntheticEnv(t, root, home, work)
	found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: work, AllowedRoots: []string{root}})
	if err != nil {
		t.Fatal(err)
	}

	loc := harness.Location{Machine: "this-device", Folder: base.FolderPath(work)}
	h := &stubLoadsHarness{
		locs: map[harness.ConversationKey]harness.Location{"1": loc},
		envs: map[string]env.ExecutionEnv{LocationKey(loc): fs},
	}

	swRef := &stubSwitchesRef{name: "Skills", sw: Switches{User: true, Project: true}, granted: map[string]bool{TickRead: true}}
	holding := NewSimpleWatchable(&harness.Holding{
		Workspace: "pi",
		Things: map[string][]harness.HeldThing{
			SkillsKindName: {{Thing: "sk-1", Ref: swRef, Granted: map[string]bool{TickRead: true}}},
		},
	})

	rt := NewWorkerRuntime(WorkerOptions{
		ServerEnv: fs,
		Holding:   holding,
		SkillsHoldFn: func(_ context.Context, _ base.WorkspaceId, _ harness.Location) HeldSkillsList {
			return staticSkillsHandle{res: FoundLooked(found), live: true}
		},
	})
	defer rt.Close()
	rt.AttachHarness(h)
	rt.SyncLocations(map[harness.ConversationKey]harness.Location{"1": loc})
	rt.Skills.Hold(ctx, "pi", rt.SkillsHoldFn)
	if err := rt.Skills.Ready(ctx); err != nil {
		t.Fatal(err)
	}

	sec := SkillsSection(&harness.HeldThing{Thing: "sk-1", Ref: swRef}, rt.Skills)
	out, err := sec.Render(ctx, durable.PromptInput{ConversationId: durable.ConversationId(1)})
	if err != nil || out == nil {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if !strings.Contains(*out, "<name>review</name>") || !strings.Contains(*out, "Reviews code &amp; &lt;bugs&gt;.") || !strings.Contains(*out, "<location>"+reviewPath+"</location>") {
		t.Fatalf("unexpected project review in:\n%s", *out)
	}
	if !strings.Contains(*out, "<location>"+commitPath+"</location>") {
		t.Fatalf("missing commit skill in:\n%s", *out)
	}
	if strings.Contains(*out, "deploy") || strings.Contains(*out, "User review.") {
		t.Fatalf("deploy or shadowed user review should be omitted:\n%s", *out)
	}

	// Turning project switch off exposes user's review skill.
	swRef.mu.Lock()
	swRef.sw = Switches{User: true, Project: false}
	swRef.mu.Unlock()
	out2, err := sec.Render(ctx, durable.PromptInput{ConversationId: durable.ConversationId(1)})
	if err != nil || out2 == nil || !strings.Contains(*out2, "User review.") || strings.Contains(*out2, "Reviews code") {
		t.Fatalf("expected user review when project off:\n%v", out2)
	}

	// Verify ThingHarnessParts ordering: agents-files -> instructions -> skills -> templates.
	parts := rt.ThingHarnessParts()
	if len(parts) != 4 ||
		string(parts[0].Kind) != AgentsFilesKindName ||
		string(parts[1].Kind) != InstructionsKindName ||
		string(parts[2].Kind) != SkillsKindName ||
		string(parts[3].Kind) != TemplatesKindName {
		t.Fatalf("unexpected part order: %+v", parts)
	}
}

// Mirrors apps/p4/plugins/prompt/test/skill-expansion.test.ts.
func TestSkillExpansion(t *testing.T) {
	ctx := context.Background()
	root := realTempDir(t)
	home := filepath.Join(root, "home")
	work := filepath.Join(root, "work")

	deployPath := writeFixtureFile(t, root, "work/.pi/skills/deploy/SKILL.md", "---\ndescription: Deploys.\ndisable-model-invocation: true\n---\n\nRun deploy steps.\n")
	userReviewPath := writeFixtureFile(t, root, "home/.pig-roam/skills/review/SKILL.md", "---\ndescription: User review.\n---\nCheck everything.\n")
	writeFixtureFile(t, root, "work/.pi/skills/review/SKILL.md", "---\ndescription: Project review.\n---\nCheck project.\n")

	fs := newSyntheticEnv(t, root, home, work)
	found, err := FoundSkills(ctx, Where{Env: fs, Home: home, Folder: work, AllowedRoots: []string{root}})
	if err != nil {
		t.Fatal(err)
	}

	loc := harness.Location{Machine: "this-device", Folder: base.FolderPath(work)}
	skillsHeld := NewSkillsHeld()
	skillsHeld.Sync(map[harness.ConversationKey]harness.Location{"1": loc})
	skillsHeld.Hold(ctx, "pi", func(_ context.Context, _ base.WorkspaceId, _ harness.Location) HeldSkillsList {
		return staticSkillsHandle{res: FoundLooked(found), live: true}
	})

	swRef := &stubSwitchesRef{name: "Skills", sw: Switches{User: true, Project: true}, granted: map[string]bool{TickRead: true}}
	holding := NewSimpleWatchable(&harness.Holding{
		Workspace: "pi",
		Things: map[string][]harness.HeldThing{
			SkillsKindName: {{Thing: "sk-1", Ref: swRef}},
		},
	})

	reg := mentions.NewMentionExpanderRegistry()
	RegisterSkillMentionWorker(reg, skillsHeld, holding)
	entry, ok := reg.Get(SkillMention.Name)
	if !ok {
		t.Fatal("SkillMention not registered")
	}

	at := mentions.ExpandAt{
		Objects:      stubSessionObjects{ws: "pi"},
		Conversation: "1",
		Tools: func(_ context.Context) (*mentions.ToolsAt, error) {
			return &mentions.ToolsAt{Location: loc, Env: fs}, nil
		},
	}

	// Expands disable-model-invocation skill into pi's skill block.
	avail, err := entry.Worker.Available(ctx, EncodeSkillSubject(SkillSubject{Name: "deploy"}), at)
	if err != nil || avail.Kind != mentions.AvailabilityReadable {
		t.Fatalf("deploy availability = %+v err=%v", avail, err)
	}
	exp, err := entry.Worker.Expand(ctx, EncodeSkillSubject(SkillSubject{Name: "deploy"}), at, mentions.Budget{})
	if err != nil || exp.Kind != mentions.ExpandedOK {
		t.Fatalf("deploy expand = %+v err=%v", exp, err)
	}
	wantBlock := "<skill name=\"deploy\" location=\"" + deployPath + "\">\nReferences are relative to " + filepath.Dir(deployPath) + ".\n\nRun deploy steps.\n</skill>"
	if len(exp.Content) != 1 || exp.Content[0].Text != wantBlock {
		t.Fatalf("got:\n%s\nwant:\n%s", exp.Content[0].Text, wantBlock)
	}

	// Turning project switch off expands user's review skill.
	swRef.mu.Lock()
	swRef.sw = Switches{User: true, Project: false}
	swRef.mu.Unlock()
	expReview, err := entry.Worker.Expand(ctx, EncodeSkillSubject(SkillSubject{Name: "review"}), at, mentions.Budget{})
	if err != nil || expReview.Kind != mentions.ExpandedOK || !strings.Contains(expReview.Content[0].Text, userReviewPath) {
		t.Fatalf("user review expand = %+v err=%v", expReview, err)
	}

	// Missing skill is unavailable with NotFoundReason.
	missing, err := entry.Worker.Expand(ctx, EncodeSkillSubject(SkillSubject{Name: "nope"}), at, mentions.Budget{})
	if err != nil || missing.Kind != mentions.ExpandedUnavailable || missing.Reason != NotFoundReason {
		t.Fatalf("missing = %+v err=%v", missing, err)
	}

	// No machine tools -> unavailable with NoMachineReason.
	noToolsAt := mentions.ExpandAt{
		Objects: stubSessionObjects{ws: "pi"},
		Tools:   func(_ context.Context) (*mentions.ToolsAt, error) { return nil, nil },
	}
	noMach, err := entry.Worker.Expand(ctx, EncodeSkillSubject(SkillSubject{Name: "deploy"}), noToolsAt, mentions.Budget{})
	if err != nil || noMach.Kind != mentions.ExpandedUnavailable || noMach.Reason != NoMachineReason {
		t.Fatalf("noMach = %+v err=%v", noMach, err)
	}
}

// Mirrors apps/p4/plugins/prompt/test/template-fill.test.ts.
func TestTemplateRewrite(t *testing.T) {
	ctx := context.Background()
	root := realTempDir(t)
	home := filepath.Join(root, "home")
	work := filepath.Join(root, "work")

	writeFixtureFile(t, root, "work/.pi/prompts/review.md", "---\ndescription: Project review.\n---\nReview $1 for ${2:-correctness}.\n")
	writeFixtureFile(t, root, "home/.pig-roam/prompts/review.md", "---\ndescription: User review.\n---\nUser checks $1.\n")

	fs := newSyntheticEnv(t, root, home, work)
	loc := harness.Location{Machine: "this-device", Folder: base.FolderPath(work)}

	swRef := &stubSwitchesRef{name: "Prompt templates", sw: Switches{User: true, Project: true}, granted: map[string]bool{TickRead: true}}
	holding := NewSimpleWatchable(&harness.Holding{
		Workspace: "pi",
		Things: map[string][]harness.HeldThing{
			TemplatesKindName: {{Thing: "tp-1", Ref: swRef}},
		},
	})

	lookup := func(ctx context.Context, _ base.WorkspaceId, _ harness.Location) (Looked[FoundTemplatesResult], error) {
		res, err := FoundTemplates(ctx, Where{Env: fs, Home: home, Folder: work, AllowedRoots: []string{root}})
		if err != nil {
			return FailedLooked[FoundTemplatesResult](), err
		}
		return FoundLooked(res), nil
	}

	rewrite := TemplateRewrite(holding, lookup)
	at := mentions.ExpandAt{
		Objects:      stubSessionObjects{ws: "pi"},
		Conversation: "1",
		Tools: func(_ context.Context) (*mentions.ToolsAt, error) {
			return &mentions.ToolsAt{Location: loc, Env: fs}, nil
		},
	}

	t.Run("fills template, keeps unused args, moves mention chips sorted by offset", func(t *testing.T) {
		// "/review @auth.ts security @notes.md"
		said := mentions.Said{
			Text: "/review @auth.ts security @notes.md",
			Mentions: []mentions.PlacedMention{
				{Type: "p4.files.file", Subject: delta.JsonObjectOf("path", "auth.ts"), Label: "auth.ts", At: 8, End: 16},
				{Type: "p4.files.file", Subject: delta.JsonObjectOf("path", "notes.md"), Label: "notes.md", At: 26, End: 35},
			},
		}
		got, err := rewrite(ctx, said, at)
		if err != nil || got == nil {
			t.Fatalf("got=%v err=%v", got, err)
		}
		wantText := "Review @auth.ts for security.\n@notes.md"
		if got.Text != wantText {
			t.Fatalf("text = %q, want %q", got.Text, wantText)
		}
		if len(got.Mentions) != 2 ||
			got.Text[got.Mentions[0].At:got.Mentions[0].End] != "@auth.ts" ||
			got.Text[got.Mentions[1].At:got.Mentions[1].End] != "@notes.md" {
			t.Fatalf("moved mentions = %+v", got.Mentions)
		}
	})

	t.Run("uses defaults, ignores unknown/non-leading slash/chip-in-name, reads edits live", func(t *testing.T) {
		got, err := rewrite(ctx, mentions.Said{Text: "/review parser.go"}, at)
		if err != nil || got == nil || got.Text != "Review parser.go for correctness." {
			t.Fatalf("default fill = %+v err=%v", got, err)
		}

		// Unknown template -> nil (sent as typed).
		if got, err := rewrite(ctx, mentions.Said{Text: "/missing foo"}, at); err != nil || got != nil {
			t.Fatalf("unknown template = %+v err=%v", got, err)
		}

		// Leading space before / -> nil.
		if got, err := rewrite(ctx, mentions.Said{Text: " /review foo"}, at); err != nil || got != nil {
			t.Fatalf("leading space = %+v err=%v", got, err)
		}

		// Chip inside template name -> nil.
		chipInName := mentions.Said{
			Text:     "/review foo",
			Mentions: []mentions.PlacedMention{{At: 1, End: 7}},
		}
		if got, err := rewrite(ctx, chipInName, at); err != nil || got != nil {
			t.Fatalf("chip in name = %+v err=%v", got, err)
		}

		// Edit template on disk -> next send reads updated body (without frontmatter, trailing newline is preserved).
		writeFixtureFile(t, root, "work/.pi/prompts/review.md", "Fresh check: $1!\n")
		got2, err := rewrite(ctx, mentions.Said{Text: "/review app.go"}, at)
		if err != nil || got2 == nil || got2.Text != "Fresh check: app.go!\n" {
			t.Fatalf("after edit = %+v err=%v", got2, err)
		}
	})

	t.Run("project switch off falls back to user template; forbidden lookup returns nil; no held thing returns nil", func(t *testing.T) {
		swRef.mu.Lock()
		swRef.sw = Switches{User: true, Project: false}
		swRef.mu.Unlock()
		got, err := rewrite(ctx, mentions.Said{Text: "/review app.go"}, at)
		if err != nil || got == nil || got.Text != "User checks app.go." {
			t.Fatalf("user fallback = %+v err=%v", got, err)
		}

		forbRewrite := TemplateRewrite(holding, func(_ context.Context, _ base.WorkspaceId, _ harness.Location) (Looked[FoundTemplatesResult], error) {
			return FailedLooked[FoundTemplatesResult](), data.Forbidden("no work")
		})
		if got, err := forbRewrite(ctx, mentions.Said{Text: "/review app.go"}, at); err != nil || got != nil {
			t.Fatalf("forbidden lookup = %+v err=%v", got, err)
		}

		emptyHolding := NewSimpleWatchable(&harness.Holding{Workspace: "pi", Things: map[string][]harness.HeldThing{}})
		noneRewrite := TemplateRewrite(emptyHolding, lookup)
		if got, err := noneRewrite(ctx, mentions.Said{Text: "/review app.go"}, at); err != nil || got != nil {
			t.Fatalf("no templates thing = %+v err=%v", got, err)
		}
	})

	// Ensure ProjectContextSections renders heading + keyed sections properly.
	t.Run("ProjectContextSections renders heading and keyed file sections", func(t *testing.T) {
		afFile := writeFixtureFile(t, root, "work/AGENTS.md", "Project rule.")
		afRef := &stubAgentsFilesRef{sw: DefaultAgentsFilesSwitches(), granted: map[string]bool{TickRead: true}}
		loads := NewAgentsLoads(fs)
		defer loads.Close()
		secs := ProjectContextSections(&harness.HeldThing{Thing: "af-1", Ref: afRef}, loads, []string{afFile})
		if len(secs) != 2 {
			t.Fatalf("len = %d, want 2", len(secs))
		}
		hText, err := secs[0].Render(ctx, durable.PromptInput{Env: fs})
		if err != nil || hText == nil || *hText != ProjectContextHeading {
			t.Fatalf("heading = %v err=%v", hText, err)
		}
		fText, err := secs[1].Render(ctx, durable.PromptInput{Env: fs})
		if err != nil || fText == nil || !strings.Contains(*fText, "Project rule.") {
			t.Fatalf("file section = %v err=%v", fText, err)
		}
		wantKeys := []string{afFile}
		if !reflect.DeepEqual(loads.Keys(), wantKeys) {
			t.Fatalf("loads.Keys() = %v, want %v", loads.Keys(), wantKeys)
		}
	})
}
