package prompt

import (
	"context"

	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/agents-files-found.ts.

// AgentsWhere describes where to look for AGENTS.md files (agents-files-found.ts:17-24).
// When AllowedRoots is non-empty, both server and machine reads are strictly confined to AllowedRoots.
type AgentsWhere struct {
	Server       env.ExecutionEnv
	Machine      env.ExecutionEnv
	OwnMachine   bool
	Folder       string
	ServerHome   string   // Optional synthetic home for Server "~" resolution
	MachineHome  string   // Optional synthetic home for Machine "~" resolution
	AllowedRoots []string // Optional strict containment roots
}

// AgentsWatchTargets holds the watch targets split by server and location machine (agents-files-found.ts:39-55).
type AgentsWatchTargets struct {
	Server  []env.WatchTarget
	Machine []env.WatchTarget
}

type candidateFolder struct {
	fs     env.ExecutionEnv
	path   string
	source AgentsFileSource
}

// FoundAgentsFiles returns the AGENTS.md files found at `at` in prompt order without reading their
// contents (checks existence + non-zero size, following symlinks; deduplicates canonical folders
// per machine). Returns an error when a machine fails to answer (agents-files-found.ts:30-34).
func FoundAgentsFiles(ctx context.Context, at AgentsWhere) ([]FoundFile, error) {
	resolvedAt := confineAgentsWhere(at)
	candidates, err := candidateFolders(ctx, resolvedAt)
	if err != nil {
		return nil, err
	}
	folders, err := existingFolders(ctx, candidates)
	if err != nil {
		return nil, err
	}
	out := make([]FoundFile, 0, len(folders))
	for _, folder := range folders {
		foundPath, ok, err := fileInFolderStat(ctx, folder)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, FoundFile{Path: foundPath, Source: folder.source})
		}
	}
	return out, nil
}

// AgentsFilesWatchTargets returns every candidate AGENTS.md path to watch on server and machine
// (including missing ones, since creating one is a change) (agents-files-found.ts:39-55).
func AgentsFilesWatchTargets(ctx context.Context, at AgentsWhere) (AgentsWatchTargets, error) {
	resolvedAt := confineAgentsWhere(at)
	folders, err := candidateFolders(ctx, resolvedAt)
	if err != nil {
		return AgentsWatchTargets{}, err
	}
	targetsOn := func(fs env.ExecutionEnv) ([]env.WatchTarget, error) {
		var targets []env.WatchTarget
		for _, folder := range folders {
			if folder.fs != fs {
				continue
			}
			for _, name := range AgentsFileNames {
				joined, err := fs.JoinPath(ctx, []string{folder.path, name})
				if err != nil {
					return nil, err
				}
				targets = append(targets, env.WatchTarget{Path: joined})
			}
		}
		return targets, nil
	}
	serverTargets, err := targetsOn(resolvedAt.Server)
	if err != nil {
		return AgentsWatchTargets{}, err
	}
	machineTargets, err := targetsOn(resolvedAt.Machine)
	if err != nil {
		return AgentsWatchTargets{}, err
	}
	return AgentsWatchTargets{
		Server:  serverTargets,
		Machine: machineTargets,
	}, nil
}

func confineAgentsWhere(at AgentsWhere) AgentsWhere {
	if len(at.AllowedRoots) == 0 && at.ServerHome == "" && at.MachineHome == "" {
		return at
	}
	out := at
	if len(at.AllowedRoots) > 0 {
		out.Server = effectiveEnv(at.Server, at.ServerHome, at.AllowedRoots)
		if at.OwnMachine && at.Machine == at.Server {
			out.Machine = out.Server
		} else {
			out.Machine = effectiveEnv(at.Machine, at.MachineHome, at.AllowedRoots)
		}
	}
	return out
}

func candidateFolders(ctx context.Context, at AgentsWhere) ([]candidateFolder, error) {
	serverGlobal, err := at.Server.AbsolutePath(ctx, GlobalFolder)
	if err != nil {
		return nil, err
	}
	var machineGlobal string
	hasMachineGlobal := false
	if !at.OwnMachine {
		mg, err := at.Machine.AbsolutePath(ctx, GlobalFolder)
		if err != nil {
			return nil, err
		}
		machineGlobal = mg
		hasMachineGlobal = true
	}
	working, err := FromRoot(ctx, at.Machine, at.Folder)
	if err != nil {
		return nil, err
	}
	folders := make([]candidateFolder, 0, 2+len(working))
	folders = append(folders, candidateFolder{fs: at.Server, path: serverGlobal, source: AgentsSourceServerGlobal})
	if hasMachineGlobal {
		folders = append(folders, candidateFolder{fs: at.Machine, path: machineGlobal, source: AgentsSourceMachineGlobal})
	}
	for _, p := range working {
		folders = append(folders, candidateFolder{fs: at.Machine, path: p, source: AgentsSourceWorkingFolder})
	}
	return folders, nil
}

func existingFolders(ctx context.Context, folders []candidateFolder) ([]candidateFolder, error) {
	seen := make(map[string]map[string]struct{})
	out := make([]candidateFolder, 0, len(folders))
	for _, folder := range folders {
		realPath, ok, err := Present(folder.fs.CanonicalPath(ctx, folder.path))
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		id := folder.fs.Id()
		paths := seen[id]
		if paths == nil {
			paths = make(map[string]struct{})
			seen[id] = paths
		}
		if _, dup := paths[realPath]; dup {
			continue
		}
		paths[realPath] = struct{}{}
		out = append(out, folder)
	}
	return out, nil
}

func fileInFolderStat(ctx context.Context, folder candidateFolder) (string, bool, error) {
	type askedFile struct {
		path string
		size int64
		ok   bool
	}
	asked := make([]askedFile, len(AgentsFileNames))
	for i, name := range AgentsFileNames {
		p, err := folder.fs.JoinPath(ctx, []string{folder.path, name})
		if err != nil {
			return "", false, err
		}
		size, ok, err := fileSizeThroughLink(ctx, folder.fs, p)
		if err != nil {
			return "", false, err
		}
		asked[i] = askedFile{path: p, size: size, ok: ok}
	}
	for _, f := range asked {
		if f.ok {
			if f.size == 0 {
				return "", false, nil
			}
			return f.path, true, nil
		}
	}
	return "", false, nil
}

func fileSizeThroughLink(ctx context.Context, fs env.ExecutionEnv, p string) (int64, bool, error) {
	realPath, ok, err := Present(fs.CanonicalPath(ctx, p))
	if err != nil || !ok {
		return 0, false, err
	}
	info, ok, err := Present(fs.FileInfo(ctx, realPath))
	if err != nil || !ok || info.Kind != env.FileKindFile {
		return 0, false, err
	}
	return info.Size, true, nil
}
