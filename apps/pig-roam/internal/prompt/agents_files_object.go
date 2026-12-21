package prompt

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness/environments"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/things"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/data"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/agents-files-object.ts.

// AgentsFilesAt is the server-local Chord contract `pi.prompt.agents-files-at` v1 (agents-files-object.ts:20-24).
var AgentsFilesAt = mustLocalContract(PluginID("agents-files-at"), contracts.LocalDeclaration{
	Version: 1,
	Params: contracts.Params{
		contracts.Prop("machine", ListedMachineSchema),
		contracts.Prop("kind", contracts.Str()),
		contracts.Prop("folder", ListedFolderSchema),
	},
	Members: []contracts.LocalEntry{
		contracts.Mem("files", AgentsFilesFoundSchema),
	},
})

// AgentsFilesNotAPersonError is returned when a non-person requests AgentsFilesList (agents-files-object.ts:89).
func AgentsFilesNotAPersonError() error {
	return data.Forbidden("prompt: the AGENTS.md files list is for people")
}

// AdmitAgentsFilesList admits a caller to AgentsFilesList: people with Use on machine at workspace only
// (agents-files-object.ts:47-50).
func AdmitAgentsFilesList(
	world *things.World,
	workspace base.WorkspaceId,
	machine base.ThingId,
	caller things.Caller,
) (MachineAdmission, error) {
	if caller.Kind != "person" {
		return MachineAdmission{}, AgentsFilesNotAPersonError()
	}
	return AdmitByMachineRule(world, workspace, machine, caller)
}

// AgentsFilesLookOptions configures FilesLook for testing/containment.
type AgentsFilesLookOptions struct {
	ServerHome   string
	AllowedRoots []string
}

// FilesLook constructs the Look[FoundFilesResult] used by AgentsFilesAt (agents-files-object.ts:62-86).
func FilesLook(server env.ExecutionEnv, kind base.KindName, opts ...AgentsFilesLookOptions) Look[FoundFilesResult] {
	ownMachine := string(kind) == environments.ThisDevice.Name
	var opt AgentsFilesLookOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	whereOf := func(host *MachineHost, folder string) AgentsWhere {
		roots := opt.AllowedRoots
		if len(roots) == 0 && len(host.AllowedRoots) > 0 {
			roots = host.AllowedRoots
		}
		return AgentsWhere{
			Server:       server,
			Machine:      host.Env,
			OwnMachine:   ownMachine,
			Folder:       folder,
			ServerHome:   opt.ServerHome,
			MachineHome:  host.Home,
			AllowedRoots: roots,
		}
	}
	return Look[FoundFilesResult]{
		Watch: func(ctx context.Context, host *MachineHost, folder string, poke func()) ([]WatchStop, error) {
			w := whereOf(host, folder)
			targets, err := AgentsFilesWatchTargets(ctx, w)
			if err != nil {
				return nil, err
			}
			srvEnv := effectiveEnv(server, opt.ServerHome, w.AllowedRoots)
			machEnv := effectiveEnv(host.Env, host.Home, w.AllowedRoots)
			stops := WatchOn(ctx, srvEnv, targets.Server, poke)
			stops = append(stops, WatchOn(ctx, machEnv, targets.Machine, poke)...)
			return stops, nil
		},
		Look: func(ctx context.Context, host *MachineHost, folder string) (FoundFilesResult, error) {
			files, err := FoundAgentsFiles(ctx, whereOf(host, folder))
			if err != nil {
				return FoundFilesResult{}, err
			}
			return FoundFilesResult{Kind: string(LookedFound), Files: files}, nil
		},
		Same: SameFoundFiles,
	}
}

// SameFoundFiles compares two FoundFilesResult values field by field (agents-files-object.ts:82-84).
func SameFoundFiles(a, b FoundFilesResult) bool {
	if len(a.Files) != len(b.Files) {
		return false
	}
	for i := range a.Files {
		if a.Files[i].Path != b.Files[i].Path || a.Files[i].Source != b.Files[i].Source {
			return false
		}
	}
	return true
}
