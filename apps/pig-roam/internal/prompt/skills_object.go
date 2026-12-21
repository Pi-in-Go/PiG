package prompt

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Ported from apps/p4/plugins/prompt/skills-object.ts.

// SkillsAt is the server-local Chord contract `pi.prompt.skills-at` v1 (skills-object.ts:18-22).
var SkillsAt = mustLocalContract(PluginID("skills-at"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("machine", ListedMachineSchema),
		contracts.Prop("kind", contracts.Str()),
		contracts.Prop("folder", ListedFolderSchema),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("skills", SkillsFoundSchema),
	},
})

// SkillsNotAPartyError is returned when the server principal requests SkillsList (skills-object.ts:80).
func SkillsNotAPartyError() error {
	return data.Forbidden("prompt: the skills list is for people and agents")
}

// AdmitSkillsList admits a person (Use) or session's agents (Work) on machine at workspace
// (skills-object.ts:44).
func AdmitSkillsList(
	world *things.World,
	workspace base.WorkspaceId,
	machine base.ThingId,
	caller things.Caller,
) (MachineAdmission, error) {
	return AdmitPartiesByMachineRule(world, workspace, machine, caller, SkillsNotAPartyError())
}

// SkillsLook is the Look[FoundSkillsResult] used by SkillsAt (skills-object.ts:50-61).
var SkillsLook = Look[FoundSkillsResult]{
	Watch: func(ctx context.Context, host *MachineHost, folder string, poke func()) ([]WatchStop, error) {
		where := Where{Env: host.Env, Home: host.Home, Folder: folder, AllowedRoots: host.AllowedRoots}
		targets, err := SkillsWatchTargets(ctx, where)
		if err != nil {
			return nil, err
		}
		fs := effectiveEnv(host.Env, host.Home, host.AllowedRoots)
		return WatchOn(ctx, fs, targets, poke), nil
	},
	Look: func(ctx context.Context, host *MachineHost, folder string) (FoundSkillsResult, error) {
		return FoundSkills(ctx, Where{Env: host.Env, Home: host.Home, Folder: folder, AllowedRoots: host.AllowedRoots})
	},
	Same: SameFoundSkills,
}

// SameFoundSkills compares two FoundSkillsResult values field by field (skills-object.ts:56-77).
func SameFoundSkills(a, b FoundSkillsResult) bool {
	if len(a.Skills) != len(b.Skills) || len(a.Skipped) != len(b.Skipped) {
		return false
	}
	for i := range a.Skills {
		if a.Skills[i] != b.Skills[i] {
			return false
		}
	}
	for i := range a.Skipped {
		if a.Skipped[i] != b.Skipped[i] {
			return false
		}
	}
	return true
}
