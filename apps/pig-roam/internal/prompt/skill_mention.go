package prompt

import (
	"fmt"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/mentions"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Ported from apps/p4/plugins/prompt/skill-mention.ts.

const (
	// SkillMentionNameMin and SkillMentionNameMax bound SkillSubject.Name (skill-mention.ts:11).
	SkillMentionNameMin = 1
	SkillMentionNameMax = 200
)

// SkillSubject names a skill in a pi.prompt.skill mention (skill-mention.ts:11-14).
type SkillSubject struct {
	Name string `json:"name"`
}

// SkillSubjectSchema is the Chord schema for SkillSubject (skill-mention.ts:11).
var SkillSubjectSchema = contracts.Obj(
	contracts.Prop("name", contracts.Str(contracts.Min(SkillMentionNameMin), contracts.Max(SkillMentionNameMax))),
)

// SkillMention is the pi.prompt.skill mention type (skill-mention.ts:17).
var SkillMention = mentions.DefineMentionType(
	PluginID("skill"),
	SkillSubjectSchema,
	validateSkillSubject,
)

func validateSkillSubject(raw delta.JsonValue) error {
	_, err := DecodeSkillSubject(raw)
	return err
}

// DecodeSkillSubject validates and decodes a mention subject into a SkillSubject.
func DecodeSkillSubject(raw delta.JsonValue) (SkillSubject, error) {
	var name string
	var found bool
	switch v := raw.(type) {
	case *delta.JsonObject:
		if v != nil {
			if s, ok := v.Value("name").(string); ok {
				name = s
				found = true
			}
		}
	case map[string]any:
		if s, ok := v["name"].(string); ok {
			name = s
			found = true
		}
	case SkillSubject:
		name = v.Name
		found = true
	case *SkillSubject:
		if v != nil {
			name = v.Name
			found = true
		}
	}
	if !found || len(name) < SkillMentionNameMin || len(name) > SkillMentionNameMax {
		return SkillSubject{}, fmt.Errorf("prompt: invalid skill mention subject name")
	}
	return SkillSubject{Name: name}, nil
}

// EncodeSkillSubject encodes a SkillSubject as a *delta.JsonObject.
func EncodeSkillSubject(s SkillSubject) *delta.JsonObject {
	return delta.JsonObjectOf("name", s.Name)
}
