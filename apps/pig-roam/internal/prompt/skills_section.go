package prompt

import (
	"context"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
)

// Ported from apps/p4/plugins/prompt/skills-section.ts.

// SkillsSectionKey is the prompt section key for available skills (skills-section.ts:22).
const SkillsSectionKey = "skills"

// SkillsSection builds the untagged `skills` PromptSection for the nearest held SkillsKind thing
// over the lists kept by held (skills-section.ts:20-34).
func SkillsSection(nearest *harness.HeldThing, held *SkillsHeld) *durable.PromptSection {
	tagFalse := false
	return &durable.PromptSection{
		Key: SkillsSectionKey,
		Tag: &tagFalse,
		Render: func(ctx context.Context, input durable.PromptInput) (*string, error) {
			if nearest == nil || !hasGrantedTick(*nearest, TickRead) || input.ConversationId == 0 {
				return nil, nil
			}
			ref, ok := nearest.Ref.(SwitchesRef)
			if !ok || ref == nil {
				return nil, nil
			}
			loc, err := held.Location(ctx, harness.ConversationKeyOf(input.ConversationId))
			if err != nil || loc == nil {
				return nil, err
			}
			found, err := held.At(ctx, *loc)
			if err != nil || found == nil {
				return nil, err
			}
			offeredSkills := Offered(found.Skills, ref.Switches()).Offered
			listed := make([]Skill, 0, len(offeredSkills))
			for _, sk := range offeredSkills {
				if !sk.DisableModelInvocation {
					listed = append(listed, sk)
				}
			}
			if len(listed) == 0 {
				return nil, nil
			}
			text := SkillsText(listed)
			return &text, nil
		},
	}
}

// SkillsText formats skills for the agent's system prompt matching pi's formatSkillsForPrompt
// (skills-section.ts:37-53).
func SkillsText(skills []Skill) string {
	lines := make([]string, 0, 6+len(skills)*5)
	lines = append(lines,
		"The following skills provide specialized instructions for specific tasks.",
		"Use the read tool to load a skill's file when the task matches its description.",
		"Resolve relative paths against the skill's directory (parent of SKILL.md). Use absolute paths in tool calls.",
		"",
		"<available_skills>",
	)
	for _, skill := range skills {
		lines = append(lines,
			"  <skill>",
			"    <name>"+escapeXML(skill.Name)+"</name>",
			"    <description>"+escapeXML(skill.Description)+"</description>",
			"    <location>"+escapeXML(skill.Path)+"</location>",
			"  </skill>",
		)
	}
	lines = append(lines, "</available_skills>")
	return strings.Join(lines, "\n")
}

func escapeXML(text string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(text)
}
