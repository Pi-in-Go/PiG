package prompt

import (
	"context"
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
)

// Ported from apps/p4/plugins/prompt/skill-expansion.ts.

const (
	// NoMachineReason explains why a skill mention is unavailable with no tools machine (skill-expansion.ts:31).
	NoMachineReason = "this conversation has no machine to read skills on"
	// NotFoundReason explains why a skill mention is unavailable when not offered (skill-expansion.ts:34).
	NotFoundReason = "no skill of this name is found where this conversation works"
	// UnreadableReason is the fixed failure reason when SKILL.md cannot be read (skill-expansion.ts:37).
	UnreadableReason = "its SKILL.md could not be read"
)

// SkillMentionWorker implements mentions.MentionTypeWorker for pi.prompt.skill (skill-expansion.ts:43-56).
type SkillMentionWorker struct {
	Held    *SkillsHeld
	Holding harness.NativeWatchable[*harness.Holding]
}

// NewSkillMentionWorker constructs a SkillMentionWorker over held skills lists and live Holding.
func NewSkillMentionWorker(held *SkillsHeld, holding harness.NativeWatchable[*harness.Holding]) *SkillMentionWorker {
	return &SkillMentionWorker{Held: held, Holding: holding}
}

// RegisterSkillMentionWorker registers SkillMention with registry (skill-expansion.ts:43-56).
func RegisterSkillMentionWorker(
	registry *mentions.MentionExpanderRegistry,
	held *SkillsHeld,
	holding harness.NativeWatchable[*harness.Holding],
) {
	if registry == nil {
		return
	}
	registry.Register(PluginName, SkillMention, NewSkillMentionWorker(held, holding))
}

// Available reports whether the mentioned skill is currently offered where the conversation works.
func (w *SkillMentionWorker) Available(ctx context.Context, raw delta.JsonValue, at mentions.ExpandAt) (mentions.Availability, error) {
	subject, err := DecodeSkillSubject(raw)
	if err != nil {
		return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, nil
	}
	found, _, _, err := w.skillAt(ctx, subject, at)
	if err != nil {
		return mentions.Availability{}, err
	}
	if found != nil {
		return mentions.Availability{Kind: mentions.AvailabilityReadable}, nil
	}
	return mentions.Availability{Kind: mentions.AvailabilityUnavailable}, nil
}

// Expand reads the skill's SKILL.md through the conversation's tools environment and returns
// pi's `<skill name="..." location="...">` block (skill-expansion.ts:51-97).
func (w *SkillMentionWorker) Expand(
	ctx context.Context,
	raw delta.JsonValue,
	at mentions.ExpandAt,
	_ mentions.Budget,
) (mentions.Expanded, error) {
	subject, err := DecodeSkillSubject(raw)
	if err != nil {
		return mentions.Expanded{Kind: mentions.ExpandedUnavailable, Reason: NotFoundReason}, nil
	}
	skill, tools, reason, err := w.skillAt(ctx, subject, at)
	if err != nil {
		return mentions.Expanded{}, err
	}
	if skill == nil {
		return mentions.Expanded{Kind: mentions.ExpandedUnavailable, Reason: reason}, nil
	}
	return expandSkillBlock(ctx, *skill, tools)
}

func (w *SkillMentionWorker) skillAt(
	ctx context.Context,
	subject SkillSubject,
	at mentions.ExpandAt,
) (*Skill, *mentions.ToolsAt, string, error) {
	if at.Tools == nil {
		return nil, nil, NoMachineReason, nil
	}
	tools, err := at.Tools(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	if tools == nil {
		return nil, nil, NoMachineReason, nil
	}
	switches := HeldSwitchesFromWatchable(w.Holding, SkillsKindName)
	if switches == nil || w.Held == nil {
		return nil, nil, NotFoundReason, nil
	}
	found, err := w.Held.At(ctx, tools.Location)
	if err != nil {
		return nil, nil, "", err
	}
	if found == nil {
		return nil, nil, NotFoundReason, nil
	}
	for _, sk := range Offered(found.Skills, *switches).Offered {
		if sk.Name == subject.Name {
			copySk := sk
			return &copySk, tools, "", nil
		}
	}
	return nil, nil, NotFoundReason, nil
}

func expandSkillBlock(ctx context.Context, skill Skill, tools *mentions.ToolsAt) (mentions.Expanded, error) {
	text, err := tools.Env.ReadTextFile(ctx, skill.Path)
	if err != nil {
		return mentions.Expanded{Kind: mentions.ExpandedFailed, Reason: UnreadableReason}, nil
	}
	folder, err := tools.Env.JoinPath(ctx, []string{skill.Path, ".."})
	if err != nil {
		return mentions.Expanded{Kind: mentions.ExpandedFailed, Reason: UnreadableReason}, nil
	}
	body := ParseSkillFile(text).Body
	block := fmt.Sprintf("<skill name=\"%s\" location=\"%s\">\nReferences are relative to %s.\n\n%s\n</skill>",
		skill.Name, skill.Path, folder, body)
	return mentions.Expanded{
		Kind: mentions.ExpandedOK,
		Attributes: []mentions.Attribute{
			{Name: "name", Value: skill.Name},
			{Name: "path", Value: skill.Path},
		},
		Content: []mentions.ContentBlock{
			{Type: "text", Text: block},
		},
	}, nil
}
