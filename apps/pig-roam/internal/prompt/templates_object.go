package prompt

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
)

// Ported from apps/p4/plugins/prompt/templates-object.ts.

// TemplatesAt is the server-local Chord contract `pi.prompt.templates-at` v1 (templates-object.ts:17-21).
var TemplatesAt = mustLocalContract(PluginID("templates-at"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("machine", ListedMachineSchema),
		contracts.Prop("kind", contracts.Str()),
		contracts.Prop("folder", ListedFolderSchema),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("templates", TemplatesFoundSchema),
	},
})

// TemplatesNotAPartyError is returned when the server principal requests TemplatesList (templates-object.ts:73).
func TemplatesNotAPartyError() error {
	return data.Forbidden("prompt: the prompt templates list is for people and agents")
}

// AdmitTemplatesList admits a person (Use) or session's agents (Work) on machine at workspace
// (templates-object.ts:42).
func AdmitTemplatesList(
	world *things.World,
	workspace base.WorkspaceId,
	machine base.ThingId,
	caller things.Caller,
) (MachineAdmission, error) {
	return AdmitPartiesByMachineRule(world, workspace, machine, caller, TemplatesNotAPartyError())
}

// TemplatesLook is the Look[FoundTemplatesResult] used by TemplatesAt (templates-object.ts:47-59).
var TemplatesLook = Look[FoundTemplatesResult]{
	Watch: func(ctx context.Context, host *MachineHost, folder string, poke func()) ([]WatchStop, error) {
		where := Where{Env: host.Env, Home: host.Home, Folder: folder, AllowedRoots: host.AllowedRoots}
		targets, err := TemplatesWatchTargets(ctx, where)
		if err != nil {
			return nil, err
		}
		fs := effectiveEnv(host.Env, host.Home, host.AllowedRoots)
		return WatchOn(ctx, fs, targets, poke), nil
	},
	Look: func(ctx context.Context, host *MachineHost, folder string) (FoundTemplatesResult, error) {
		return FoundTemplates(ctx, Where{Env: host.Env, Home: host.Home, Folder: folder, AllowedRoots: host.AllowedRoots})
	},
	Same: SameFoundTemplates,
}

// SameFoundTemplates compares two FoundTemplatesResult values field by field (templates-object.ts:56-70).
func SameFoundTemplates(a, b FoundTemplatesResult) bool {
	if len(a.Templates) != len(b.Templates) {
		return false
	}
	for i := range a.Templates {
		if a.Templates[i] != b.Templates[i] {
			return false
		}
	}
	return true
}
