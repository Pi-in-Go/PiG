package prompt

import (
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
)

// Ported from apps/p4/plugins/prompt/skills-list.ts.

// SkillSource is the switch a skill comes by ("user" or "project") (skills-list.ts:27-30).
type SkillSource = Source

// Skill is one discovered skill entry (skills-list.ts:33-43).
type Skill struct {
	Name                   string      `json:"name"`
	Description            string      `json:"description"`
	Path                   string      `json:"path"`
	Source                 SkillSource `json:"source"`
	DisableModelInvocation bool        `json:"disableModelInvocation"`
}

func (s Skill) EntryName() string   { return s.Name }
func (s Skill) EntryPath() string   { return s.Path }
func (s Skill) EntrySource() Source { return s.Source }

// SkippedSkill is a SKILL.md file left out for having no description (skills-list.ts:46-49).
type SkippedSkill struct {
	Path   string      `json:"path"`
	Source SkillSource `json:"source"`
}

// FoundSkillsResult is the "found" outcome of a skills look (skills-list.ts:65).
type FoundSkillsResult struct {
	Kind    LookedKind     `json:"kind"` // always LookedFound
	Skills  []Skill        `json:"skills"`
	Skipped []SkippedSkill `json:"skipped"`
}

// SkillsFound is the live state of SkillsList: reading, failed, or found (skills-list.ts:55-62).
type SkillsFound struct {
	Kind    LookedKind     `json:"kind"`
	Skills  []Skill        `json:"skills,omitempty"`
	Skipped []SkippedSkill `json:"skipped,omitempty"`
}

// Chord schemas mirroring skills-list.ts.
var (
	SkillSourceSchema = contracts.OneOf(string(SourceUser), string(SourceProject))

	SkillSchema = contracts.Obj(
		contracts.Prop("name", contracts.Str()),
		contracts.Prop("description", contracts.Str()),
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("source", SkillSourceSchema),
		contracts.Prop("disableModelInvocation", contracts.Bool()),
	)

	SkippedSkillSchema = contracts.Obj(
		contracts.Prop("path", contracts.Str()),
		contracts.Prop("source", SkillSourceSchema),
	)

	SkillsFoundSchema = contracts.Union([]contracts.Schema{
		contracts.Obj(contracts.Prop("kind", contracts.Lit("reading"))),
		contracts.Obj(contracts.Prop("kind", contracts.Lit("failed"))),
		contracts.Obj(
			contracts.Prop("kind", contracts.Lit("found")),
			contracts.Prop("skills", contracts.Arr(SkillSchema)),
			contracts.Prop("skipped", contracts.Arr(SkippedSkillSchema)),
		),
	})
)

// SkillsList is the remote Chord contract `pi.prompt.skills-list` v1 (skills-list.ts:71-78).
var SkillsList = mustRemoteContract(PluginID("skills-list"), contracts.RemoteDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("workspace", contracts.Str()),
		contracts.Prop("machine", ListedMachineSchema),
		contracts.Prop("folder", ListedFolderSchema),
	},
	HostAddress: func(_ *delta.JsonObject) (contracts.Address, error) {
		return base.ServerAddress(), nil
	},
	Admission: ptrSchema(contracts.Obj(contracts.Prop("kind", contracts.Str()))),
	State: []contracts.RemoteStateEntry{
		contracts.StateEntry("skills", SkillsFoundSchema),
	},
})
