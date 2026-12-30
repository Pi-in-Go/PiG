package roamharness

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/ai"
	"github.com/Pi-in-Go/PiG/chord/next/registries"
	"github.com/Pi-in-Go/PiG/durable"
	durablecodemode "github.com/Pi-in-Go/PiG/durable/codemode"
	durableharness "github.com/Pi-in-Go/PiG/durable/harness"
	durablestorage "github.com/Pi-in-Go/PiG/durable/storage"
)

// Ports apps/p4/plugins/harness/test/compose.test.ts
func TestCompose(t *testing.T) {
	var reports []registries.RegistryConflict
	ctx := registries.ComposeContext{
		Report: func(c registries.RegistryConflict) { reports = append(reports, c) },
	}

	extA := &durable.Extension{Name: "a"}
	extB := &durable.Extension{Name: "b"}
	extA2 := &durable.Extension{Name: "a"}
	extC := &durable.Extension{Name: "c"}

	byName, err := PluginsByName(registries.RegistryTable[[]*durable.Extension]{
		{Plugin: "p1", Value: []*durable.Extension{extA, extB}},
		{Plugin: "p2", Value: []*durable.Extension{extA2, extC}},
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(byName) != 3 || byName["a"].Value != extA || byName["c"].Plugin != "p2" {
		t.Fatalf("PluginsByName = %+v", byName)
	}
	if len(reports) != 1 || !slices.Equal(reports[0].Plugins, []string{"p1", "p2"}) {
		t.Fatalf("PluginsByName conflicts = %+v", reports)
	}

	// ComposeRunSettings
	reports = nil
	limit := 3.0
	c1 := &durableharness.CompactionPolicyPatch{}
	c2 := &durableharness.CompactionPolicyPatch{}
	r1 := &durableharness.RetryPolicyPatch{}
	rs, err := ComposeRunSettings(registries.RegistryTable[RunSettings]{
		{Plugin: "compaction", Value: RunSettings{Compaction: c1, RestartLimit: &limit}},
		{Plugin: "policies", Value: RunSettings{Compaction: c2, Retry: r1}},
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rs.Compaction != c1 || rs.Retry != r1 || rs.RestartLimit != &limit {
		t.Fatalf("ComposeRunSettings = %+v", rs)
	}
	if len(reports) != 1 || reports[0].Message != `the run setting "compaction" is set twice` {
		t.Fatalf("ComposeRunSettings reports = %+v", reports)
	}

	// OnlyContribution
	reports = nil
	if v, ok, _ := OnlyContribution[int](nil, ctx); ok || v != 0 {
		t.Fatalf("empty OnlyContribution = (%v, %v)", v, ok)
	}
	if v, ok, _ := OnlyContribution([]registries.RegistryEntry[int]{{Plugin: "sessions", Value: 1}}, ctx); !ok || v != 1 || len(reports) != 0 {
		t.Fatalf("single OnlyContribution = (%v, %v, %+v)", v, ok, reports)
	}
	if v, ok, _ := OnlyContribution([]registries.RegistryEntry[int]{{Plugin: "a", Value: 1}, {Plugin: "b", Value: 2}}, ctx); !ok || v != 1 || len(reports) != 1 {
		t.Fatalf("multi OnlyContribution = (%v, %v, %+v)", v, ok, reports)
	}
}

// Ports apps/p4/plugins/harness/test/tool-names.test.ts
func TestToolNames(t *testing.T) {
	under := ToolNaming{Kind: ToolNamingUnder, Name: "acme.tally.tally"}
	github := &NamedNamespace{Name: "mcp__github"}

	if got := ToolNameRefusal(NamedTool{Name: "acme__tally__tally__add"}, under); got != "" {
		t.Fatalf("valid under tool refused: %q", got)
	}
	if got := ToolNameRefusal(NamedTool{Name: "mcp__github__list"}, under); !strings.Contains(got, "agent form") {
		t.Fatalf("expected agent form refusal, got %q", got)
	}
	if got := ToolNameRefusal(NamedTool{Name: "mcp__github__list", Namespace: github}, under); got != "" {
		t.Fatalf("valid mcp tool refused: %q", got)
	}
	if got := ToolNameRefusal(NamedTool{Name: "mcp__slack__list", Namespace: github}, under); !strings.Contains(got, "own namespace") {
		t.Fatalf("expected own namespace refusal, got %q", got)
	}
	if got := ToolNameRefusal(NamedTool{Name: "acme__tally__tally__add", Namespace: &NamedNamespace{Name: "acme__tally__tally"}}, under); !strings.Contains(got, "no MCP server's") {
		t.Fatalf("expected non-MCP namespace refusal, got %q", got)
	}
	if got := ToolNameRefusal(NamedTool{Name: "bash"}, ToolNaming{Kind: ToolNamingFree}); got != "" {
		t.Fatalf("free bash refused: %q", got)
	}
	if got := ToolNameRefusal(NamedTool{Name: "pi__x__y__a-b"}, ToolNaming{Kind: ToolNamingFree}); !strings.Contains(got, "identifier") {
		t.Fatalf("expected identifier refusal, got %q", got)
	}
	if got := VerbRefusal("p4.notes.notes", "add-note"); got != "" {
		t.Fatalf("valid verb refused: %q", got)
	}
	if got := VerbRefusal("p4.notes.notes", "BadVerb"); !strings.Contains(got, "kebab-case") {
		t.Fatalf("expected kebab-case refusal, got %q", got)
	}
}

func TestToolAllowlistAndReply(t *testing.T) {
	reg := durableharness.CreateRegistry()
	cmExt := durablecodemode.CreateExtension(durablecodemode.ToolOptions{})
	subExt := &durable.Extension{
		Name: "p4.subagents",
		Tools: []*durable.ToolRegistration{
			{ToolSchema: ai.ToolSchema{Name: SubagentTool}},
		},
	}
	notesExt := &durable.Extension{
		Name:      "p4.notes",
		Namespace: &durable.ToolNamespace{Name: "p4__notes__notes", Description: "Notes."},
		Tools: []*durable.ToolRegistration{
			{
				ToolSchema: ai.ToolSchema{Name: "p4__notes__notes__add"},
				Deferred:   true,
				Callers:    []durable.ToolCaller{durable.CallerTools},
			},
		},
	}
	codingExt := &durable.Extension{
		Name: "p4.tools",
		Tools: []*durable.ToolRegistration{
			{ToolSchema: ai.ToolSchema{Name: "read"}},
			{ToolSchema: ai.ToolSchema{Name: "bash"}},
		},
	}
	replyExt := ReplyExtension("3", map[string]any{
		"type":       "object",
		"properties": map[string]any{"summary": map[string]any{"type": "string"}},
		"required":   []string{"summary"},
	})
	if !IsReplyExtension(replyExt.Name) || IsReplyExtension("p4.harness.other") {
		t.Fatalf("IsReplyExtension(%q) mismatch", replyExt.Name)
	}

	_ = reg.Install(cmExt)
	_ = reg.Install(subExt)
	_ = reg.Install(notesExt)
	_ = reg.Install(codingExt)
	_ = reg.Install(RepliesExtension())
	_ = reg.Install(replyExt)
	snap := reg.Snapshot()

	// nil allowlist clears filter and selects codemode.
	cleared := AllowedTools(nil, snap, cmExt)
	if !cleared.Cleared || !cleared.Codemode || cleared.Tools != nil {
		t.Fatalf("AllowedTools(nil) = %+v", cleared)
	}

	// Empty allowlist keeps only subagent and reply, disables codemode.
	empty := AllowedTools([]string{}, snap, cmExt)
	if empty.Cleared || empty.Codemode {
		t.Fatalf("AllowedTools([]) = %+v", empty)
	}
	var emptyNames []string
	for _, tr := range empty.Tools {
		emptyNames = append(emptyNames, tr.ToolSchema.Name)
	}
	if !slices.Equal(emptyNames, []string{SubagentTool, ReplyTool}) {
		t.Fatalf("AllowedTools([]) names = %v", emptyNames)
	}

	// Exact namespace name grants its tools AND enables codemode; exact member name does not grant non-model tool.
	memberOnly := AllowedTools([]string{"p4__notes__notes__add"}, snap, cmExt)
	if memberOnly.Codemode {
		t.Fatal("member-only name must not enable codemode")
	}
	for _, tr := range memberOnly.Tools {
		if tr.ToolSchema.Name == "p4__notes__notes__add" {
			t.Fatal("namespace member must not be granted by member name alone")
		}
	}

	withNS := AllowedTools([]string{"read", "p4__notes__notes"}, snap, cmExt)
	if !withNS.Codemode {
		t.Fatal("namespace in allowlist should enable codemode")
	}
	gotNames := make(map[string]bool)
	for _, tr := range withNS.Tools {
		gotNames[tr.ToolSchema.Name] = true
	}
	for _, want := range []string{durablecodemode.ToolName, SubagentTool, ReplyTool, "read", "p4__notes__notes__add"} {
		if !gotNames[want] {
			t.Fatalf("missing %q in AllowedTools result: %v", want, gotNames)
		}
	}
	if gotNames["bash"] {
		t.Fatal("bash must not be in allowlist result")
	}

	// Verify reply tool execution + ReplyGiven task in a real Durable harness.
	res, err := replyExt.Tools[0].Execute(context.Background(), map[string]any{"summary": "all good"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	det, _ := res.Details.(map[string]any)
	replyPayload, _ := det["reply"].(map[string]any)
	if replyPayload["summary"] != "all good" {
		t.Fatalf("reply details = %#v", res.Details)
	}

	ctx := context.Background()
	models := ai.CreateModels()
	dh, err := durableharness.OpenHarness(ctx, durablestorage.NewMemoryStorage(), durableharness.HarnessOptions{
		Models:   models,
		Registry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dh.Close(ctx) }()

	conv, err := dh.CreateConversation(ctx, durableharness.ConversationCreateOptions{
		Ownership: durable.ConversationOwnership{Kind: durable.ConversationOwnerless},
	})
	if err != nil {
		t.Fatal(err)
	}
	convID := conv.Id()
	taskIDVal, err := dh.Commit(ctx, func(tx durable.Tx) (any, error) {
		return tx.CreateTaskErased(ReplyGiven.Erased(), nil, durable.TaskOptions{
			Ownership:      durable.TaskOwnership{Kind: durable.TaskOwnedByConversation},
			ConversationId: &convID,
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	dh.Resume()
	settled, err := dh.WaitForTask(ctx, taskIDVal.(durable.TaskId))
	if err != nil {
		t.Fatal(err)
	}
	if settled.State.Outcome == nil || settled.State.Outcome.Status != durable.OutcomeCompleted {
		t.Fatalf("ReplyGiven outcome = %+v", settled.State.Outcome)
	}
}
