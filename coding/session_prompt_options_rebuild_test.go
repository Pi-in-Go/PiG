package coding

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Pi-in-Go/PiG/coding/extension"
)

// Pi agent-session.ts:_rebuildSystemPrompt replaces the options object when active tools change; an older borrowed object keeps its prior selection.
func TestSessionPromptOptionsFollowActiveToolRebuild(t *testing.T) {
	h := newModelExtensionHarness(t, []bool{false}, "", true, extension.Extension{}, nil)
	before := h.session.GetSystemPromptOptions()
	original := slices.Clone(before.SelectedTools)
	h.session.SetActiveToolsByName([]string{"read"})
	after := h.session.GetSystemPromptOptions()
	if after == before || !slices.Equal(after.SelectedTools, []string{"read"}) {
		t.Fatalf("options not replaced after activation: same=%t tools=%v", after == before, after.SelectedTools)
	}
	if !slices.Equal(before.SelectedTools, original) {
		t.Fatalf("borrowed prior options changed: %v, want %v", before.SelectedTools, original)
	}
}

// H1 preflight uses the same live base inputs without moving the event back under the Session run lock.
func TestPreparedPromptReadsCurrentBaseOptions(t *testing.T) {
	var seen extension.BuildSystemPromptOptions
	ext := extension.Extension{Handlers: map[string][]extension.HandlerFn{"before_agent_start": {func(args ...any) (any, error) {
		seen = args[0].(extension.BeforeAgentStartEvent).SystemPromptOptions
		return nil, nil
	}}}}
	h := newModelExtensionHarness(t, []bool{false}, "", true, ext, nil)
	h.session.SetActiveToolsByName([]string{"read"})
	if _, err := h.session.PreparePrompt(t.Context(), BuildUserContent("probe", nil)); err != nil {
		t.Fatal(err)
	}
	if seen.Cwd != h.services.CWD() || !slices.Equal(seen.SelectedTools, []string{"read"}) {
		t.Fatalf("preflight lost current base inputs: %+v", seen)
	}
}

// .upstream/main ab248388f packages/coding-agent/test/system-prompt-updates.test.ts
func TestBeforeAgentStartSeesModelOfRequestAfterModelSwitch(t *testing.T) {
	var seenPrompt, seenModelID, seenCtxPrompt string
	ext := extension.Extension{Handlers: map[string][]extension.HandlerFn{"before_agent_start": {func(args ...any) (any, error) {
		ev := args[0].(extension.BeforeAgentStartEvent)
		var err error
		seenPrompt, err = ev.SystemPrompt.Get()
		if err != nil {
			return nil, err
		}
		if ev.SystemPromptOptions.Model != nil {
			seenModelID = ev.SystemPromptOptions.Model.ID
		}
		if extCtx := extension.FromContext(args[1].(context.Context)); extCtx != nil {
			seenCtxPrompt, err = extCtx.GetSystemPrompt()
			if err != nil {
				return nil, err
			}
		}
		extended := seenPrompt + "\nextended"
		return &extension.BeforeAgentStartEventResult{SystemPrompt: &extended}, nil
	}}}}
	h := newModelExtensionHarness(t, []bool{false, false}, "", true, ext, nil)
	// Build initial default base options while model 0 ("One") is selected.
	h.session.SetSystemPromptResources(SystemPromptResources{})
	_ = h.session.GetSystemPromptOptions()
	two := h.models[1]
	if err := h.session.SetModel(two); err != nil {
		t.Fatal(err)
	}
	prepared, err := h.session.PreparePrompt(t.Context(), BuildUserContent("which model?", nil))
	if err != nil {
		t.Fatal(err)
	}
	named := "You are powered by the model Two (id: " + two.ID
	if !strings.Contains(seenPrompt, named) {
		t.Fatalf("event.SystemPrompt missing %q:\n%s", named, seenPrompt)
	}
	if seenModelID != two.ID {
		t.Fatalf("event.SystemPromptOptions.Model.ID = %q, want %q", seenModelID, two.ID)
	}
	if !strings.Contains(seenCtxPrompt, named) {
		t.Fatalf("ctx.GetSystemPrompt() missing %q:\n%s", named, seenCtxPrompt)
	}
	if prepared.systemPrompt == nil || !strings.Contains(*prepared.systemPrompt, named) || !strings.Contains(*prepared.systemPrompt, "\nextended") {
		t.Fatalf("prepared.systemPrompt = %v", prepared.systemPrompt)
	}
	if opts := h.session.GetSystemPromptOptions(); opts.Model == nil || opts.Model.ID != two.ID {
		t.Fatalf("GetSystemPromptOptions().Model = %+v, want %q", opts.Model, two.ID)
	}
}
