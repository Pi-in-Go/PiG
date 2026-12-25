package prompt

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/project-context.ts.

const (
	// GlobalFolder is the global AGENTS.md folder before "~" expansion (project-context.ts:146; isolated in ~/.pig-roam).
	GlobalFolder = "~/.pig-roam"
	// ProjectContextHeadingKey is pi's section key for the AGENTS.md heading (project-context.ts:96).
	ProjectContextHeadingKey = "project_context"
	// ProjectContextHeading is the heading shown before AGENTS.md files (project-context.ts:102).
	ProjectContextHeading = "Project-specific instructions and guidelines:"
	utf8BOM               = "\uFEFF"
)

// AgentsFileNames are the candidate filenames per folder in pi's priority order (project-context.ts:211).
var AgentsFileNames = []string{
	"AGENTS.override.md",
	"AGENTS.md",
	"AGENTS.MD",
	"CLAUDE.md",
	"CLAUDE.MD",
}

// AgentsFilesRef is a live held reference to an AgentsFilesKind thing.
type AgentsFilesRef interface {
	harness.ThingRef
	Switches() AgentsFilesSwitches
}

// ContextFile is one AGENTS.md file as the prompt gets it: its section key and its tagged body
// (project-context.ts:51-54).
type ContextFile struct {
	Key    string
	Tagged string
}

type agentsFile struct {
	path string
	text string
	fs   env.ExecutionEnv
}

type contextFolder struct {
	fs       env.ExecutionEnv
	path     string
	workRoot string
}

// ProjectContextSections builds the durable PromptSections for the nearest held AgentsFilesKind thing:
// the `project_context` heading followed by one untagged section per key in keys (project-context.ts:64-93).
func ProjectContextSections(
	nearest *harness.HeldThing,
	loads *AgentsLoads,
	keys []string,
) []*durable.PromptSection {
	filesOf := func(ctx context.Context, input durable.PromptInput) ([]ContextFile, error) {
		if nearest == nil || !hasGrantedTick(*nearest, TickRead) {
			return nil, nil
		}
		ref, ok := nearest.Ref.(AgentsFilesRef)
		if !ok || ref == nil {
			return nil, nil
		}
		switches := ref.Switches()
		return loads.Files(ctx, input.ConversationId, input.Env, switches)
	}

	tagFalse := false
	sections := make([]*durable.PromptSection, 0, 1+len(keys))
	sections = append(sections, &durable.PromptSection{
		Key: ProjectContextHeadingKey,
		Tag: &tagFalse,
		Render: func(ctx context.Context, input durable.PromptInput) (*string, error) {
			files, err := filesOf(ctx, input)
			if err != nil {
				return nil, err
			}
			if len(files) == 0 {
				return nil, nil
			}
			h := ProjectContextHeading
			return &h, nil
		},
	})
	for _, k := range keys {
		key := k
		sections = append(sections, &durable.PromptSection{
			Key: key,
			Tag: &tagFalse,
			Render: func(ctx context.Context, input durable.PromptInput) (*string, error) {
				files, err := filesOf(ctx, input)
				if err != nil {
					return nil, err
				}
				for _, f := range files {
					if f.Key == key {
						tagged := f.Tagged
						return &tagged, nil
					}
				}
				return nil, nil
			},
		})
	}
	return sections
}

// ProjectContextFiles reads the AGENTS.md files selected by switches on server and env (named machine)
// in prompt order: serverGlobal -> machineGlobal -> root-to-cwd workingFolder (project-context.ts:111-122).
func ProjectContextFiles(
	ctx context.Context,
	switches AgentsFilesSwitches,
	server env.ExecutionEnv,
	workEnv env.ExecutionEnv,
	machine string,
) ([]ContextFile, error) {
	files, err := readAgentsFiles(ctx, switches, server, workEnv)
	if err != nil {
		return nil, err
	}
	out := make([]ContextFile, len(files))
	for i, file := range files {
		key := file.path
		if server == nil || file.fs.Id() != server.Id() {
			prefix := machine
			if prefix == "" {
				prefix = file.fs.Id()
			}
			key = prefix + ":" + file.path
		}
		out[i] = ContextFile{
			Key:    key,
			Tagged: tagAgentsFile(file.path, file.text),
		}
	}
	return out, nil
}

// ProjectContextWatchTargets returns the candidate AGENTS.md watch targets on fs
// (global folder always, plus every folder from root down to cwd when working is true)
// (project-context.ts:129-143).
func ProjectContextWatchTargets(ctx context.Context, fs env.ExecutionEnv, working bool) ([]env.WatchTarget, error) {
	if fs == nil {
		return nil, nil
	}
	folders := resolveContextFolder(ctx, fs, GlobalFolder)
	if working {
		folders = append(folders, walkContextFolders(ctx, fs)...)
	}
	targets := make([]env.WatchTarget, 0, len(folders)*len(AgentsFileNames))
	for _, folder := range folders {
		for _, name := range AgentsFileNames {
			p, err := fs.JoinPath(ctx, []string{folder.path, name})
			if err == nil {
				targets = append(targets, env.WatchTarget{Path: p})
			}
		}
	}
	return targets, nil
}

func readAgentsFiles(
	ctx context.Context,
	switches AgentsFilesSwitches,
	server env.ExecutionEnv,
	workEnv env.ExecutionEnv,
) ([]agentsFile, error) {
	var allFolders []contextFolder
	if switches.ServerGlobal && server != nil {
		allFolders = append(allFolders, resolveContextFolder(ctx, server, GlobalFolder)...)
	}
	// On This device the session machine's global file is the server's: serverGlobal decides it alone.
	if switches.MachineGlobal && workEnv != nil && (server == nil || workEnv.Id() != server.Id()) {
		allFolders = append(allFolders, resolveContextFolder(ctx, workEnv, GlobalFolder)...)
	}
	if switches.WorkingFolder && workEnv != nil {
		allFolders = append(allFolders, walkContextFolders(ctx, workEnv)...)
	}

	folders := distinctContextFolders(ctx, allFolders)
	var out []agentsFile
	for _, folder := range folders {
		if file, ok := readFileInContextFolder(ctx, folder); ok && file.text != "" {
			out = append(out, file)
		}
	}
	// If ctx was aborted during reads, fail rather than rendering a partial prompt.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func resolveContextFolder(ctx context.Context, fs env.ExecutionEnv, p string) []contextFolder {
	abs, err := fs.AbsolutePath(ctx, p)
	if err != nil {
		return nil
	}
	return []contextFolder{{fs: fs, path: abs}}
}

func walkContextFolders(ctx context.Context, fs env.ExecutionEnv) []contextFolder {
	// Resolve "." rather than fs.Cwd() so a relative cwd never resolves against itself.
	cwdFolders := resolveContextFolder(ctx, fs, ".")
	if len(cwdFolders) == 0 {
		return nil
	}
	ancestors := fromRootLenient(ctx, fs, cwdFolders[0].path)
	if len(ancestors) == 0 {
		return nil
	}
	workRoot := ancestors[0]
	if realRoot, err := fs.CanonicalPath(ctx, workRoot); err == nil {
		workRoot = realRoot
	}
	out := make([]contextFolder, len(ancestors))
	for i, p := range ancestors {
		out[i] = contextFolder{fs: fs, path: p, workRoot: workRoot}
	}
	return out
}

func fromRootLenient(ctx context.Context, fs env.ExecutionEnv, folder string) []string {
	if _, err := fs.CanonicalPath(ctx, folder); err != nil {
		var fe *env.FileError
		if errors.As(err, &fe) && fe.Code == env.FileErrorPermissionDenied {
			return nil
		}
	}
	folders := []string{folder}
	for {
		if gitPath, err := fs.JoinPath(ctx, []string{folders[0], ".git"}); err == nil {
			if _, exists, err := Present(fs.FileInfo(ctx, gitPath)); err == nil && exists {
				return folders
			}
		}
		parent, err := fs.JoinPath(ctx, []string{folders[0], ".."})
		if err != nil || parent == folders[0] {
			return folders
		}
		if _, err := fs.CanonicalPath(ctx, parent); err != nil {
			return folders
		}
		folders = append([]string{parent}, folders...)
	}
}

func distinctContextFolders(ctx context.Context, folders []contextFolder) []contextFolder {
	seen := make(map[string]map[string]struct{})
	out := make([]contextFolder, 0, len(folders))
	for _, folder := range folders {
		realPath, err := folder.fs.CanonicalPath(ctx, folder.path)
		if err != nil {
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
	return out
}

func readFileInContextFolder(ctx context.Context, folder contextFolder) (agentsFile, bool) {
	for _, name := range AgentsFileNames {
		p, err := folder.fs.JoinPath(ctx, []string{folder.path, name})
		if err != nil {
			continue
		}
		if folder.workRoot != "" {
			realPath, err := folder.fs.CanonicalPath(ctx, p)
			if err != nil || !PathWithinDir(realPath, folder.workRoot) {
				continue
			}
		}
		text, err := folder.fs.ReadTextFile(ctx, p)
		if err != nil {
			continue
		}
		text = strings.TrimPrefix(text, utf8BOM)
		return agentsFile{path: p, text: text, fs: folder.fs}, true
	}
	return agentsFile{}, false
}

func tagAgentsFile(path, text string) string {
	return fmt.Sprintf("<project_instructions path=\"%s\">\n%s\n</project_instructions>", path, text)
}
