package prompt

import (
	"context"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/worker.ts.

const (
	// InstructionsPreface precedes workspace instructions blocks in the system prompt (worker.ts:115).
	InstructionsPreface = "Project specific instructions:"
	// InstructionsSectionKey is the prompt section key for workspace instructions (worker.ts:120).
	InstructionsSectionKey = "workspace_instructions"
)

// InstructionsRef is a live held reference to an InstructionsKind thing.
type InstructionsRef interface {
	harness.ThingRef
	Text() string
}

// InstructionsSection builds the `workspace_instructions` PromptSection for all held InstructionsKind
// things in held order (nearest last), skipping empty texts and omitting the section when none remain
// (worker.ts:118-132).
func InstructionsSection(held []harness.HeldThing) *durable.PromptSection {
	return &durable.PromptSection{
		Key: InstructionsSectionKey,
		Render: func(_ context.Context, _ durable.PromptInput) (*string, error) {
			texts := make([]string, 0, len(held))
			for _, item := range held {
				if !hasGrantedTick(item, TickRead) {
					continue
				}
				ref, ok := item.Ref.(InstructionsRef)
				if !ok || ref == nil {
					continue
				}
				text := ref.Text()
				if text == "" {
					continue
				}
				texts = append(texts, fmt.Sprintf("<instructions id=\"%s\" name=\"%s\">\n%s\n</instructions>",
					item.Thing, escapeAttribute(ref.Name()), text))
			}
			if len(texts) == 0 {
				return nil, nil
			}
			combined := InstructionsPreface + "\n\n" + strings.Join(texts, "\n\n")
			return &combined, nil
		},
	}
}

func escapeAttribute(value string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		`"`, "&quot;",
		"<", "&lt;",
		">", "&gt;",
	)
	return r.Replace(value)
}

// WorkerRuntime wires the prompt plugin's worker facet: watched AgentsLoads, held SkillsHeld,
// the four harness parts in upstream prompt order (AGENTS.md files -> instructions -> skills -> templates),
// the skill mention expander, and the template slash rewrite (worker.ts:43-112).
type WorkerRuntime struct {
	Loads          *AgentsLoads
	Skills         *SkillsHeld
	Holding        harness.NativeWatchable[*harness.Holding]
	SkillsHoldFn   SkillsListHoldFunc
	TemplateLookup TemplateListLookup
}

// WorkerOptions configures NewWorkerRuntime.
type WorkerOptions struct {
	ServerEnv      env.ExecutionEnv
	Holding        harness.NativeWatchable[*harness.Holding]
	SkillsHoldFn   SkillsListHoldFunc
	TemplateLookup TemplateListLookup
}

// NewWorkerRuntime constructs a WorkerRuntime for a session worker.
func NewWorkerRuntime(opts WorkerOptions) *WorkerRuntime {
	loads := NewAgentsLoads(opts.ServerEnv)
	if opts.Holding != nil {
		loads.AttachHolding(opts.Holding)
	}
	return &WorkerRuntime{
		Loads:          loads,
		Skills:         NewSkillsHeld(),
		Holding:        opts.Holding,
		SkillsHoldFn:   opts.SkillsHoldFn,
		TemplateLookup: opts.TemplateLookup,
	}
}

// AttachHarness connects or replaces the open harness for both Loads and Skills.
func (w *WorkerRuntime) AttachHarness(h AgentsLoadsHarness) {
	w.Loads.Attach(h)
	w.Skills.Attach(h)
}

// SyncLocations updates both Loads and Skills with the conversations' current locations (worker.ts:75-78).
func (w *WorkerRuntime) SyncLocations(locations map[harness.ConversationKey]harness.Location) {
	w.Loads.Sync(locations)
	w.Skills.Sync(locations)
}

// ThingHarnessParts returns the four harness.ThingHarness registrations in upstream prompt order:
// 1. AgentsFilesKind (project_context + per-file sections)
// 2. InstructionsKind (workspace_instructions)
// 3. SkillsKind (skills)
// 4. TemplatesKind (empty part so the agents hold template settings)
// Upstream: apps/p4/plugins/prompt/worker.ts:49-66.
func (w *WorkerRuntime) ThingHarnessParts() []harness.ThingHarness {
	return []harness.ThingHarness{
		{
			Kind: base.KindName(AgentsFilesKindName),
			Part: func(held []harness.HeldThing, _ harness.HarnessSession) harness.HarnessPart {
				var nearest *harness.HeldThing
				if len(held) > 0 {
					last := held[len(held)-1]
					nearest = &last
				}
				return harness.HarnessPart{
					Prompt: ProjectContextSections(nearest, w.Loads, w.Loads.Keys()),
					Again:  func(refresh func()) func() { return w.Loads.OnKeys(refresh) },
					Ready:  func(ctx context.Context) error { return w.Loads.Ready(ctx) },
				}
			},
		},
		{
			Kind: base.KindName(InstructionsKindName),
			Part: func(held []harness.HeldThing, _ harness.HarnessSession) harness.HarnessPart {
				return harness.HarnessPart{
					Prompt: []*durable.PromptSection{InstructionsSection(held)},
				}
			},
		},
		{
			Kind: base.KindName(SkillsKindName),
			Part: func(held []harness.HeldThing, session harness.HarnessSession) harness.HarnessPart {
				var nearest *harness.HeldThing
				if len(held) > 0 {
					last := held[len(held)-1]
					nearest = &last
				}
				return harness.HarnessPart{
					Prompt: []*durable.PromptSection{SkillsSection(nearest, w.Skills)},
					Effect: func(ctx context.Context, _ harness.HarnessEffects) error {
						if session != nil && w.SkillsHoldFn != nil {
							w.Skills.Hold(ctx, session.Workspace(), w.SkillsHoldFn)
						}
						return nil
					},
					Ready: func(ctx context.Context) error { return w.Skills.Ready(ctx) },
				}
			},
		},
		{
			Kind: base.KindName(TemplatesKindName),
			Part: func(_ []harness.HeldThing, _ harness.HarnessSession) harness.HarnessPart {
				return harness.HarnessPart{}
			},
		},
	}
}

// SkillMentionWorker returns the MentionTypeWorker for pi.prompt.skill.
func (w *WorkerRuntime) SkillMentionWorker() *SkillMentionWorker {
	return NewSkillMentionWorker(w.Skills, w.Holding)
}

// SlashRewrite returns the template SlashRewrite bound to this runtime's Holding and TemplateLookup.
func (w *WorkerRuntime) SlashRewrite() mentions.SlashRewrite {
	return TemplateRewrite(w.Holding, w.TemplateLookup)
}

// Close shuts down Loads and detaches Skills.
func (w *WorkerRuntime) Close() {
	w.Loads.Close()
	w.Skills.Attach(nil)
}
