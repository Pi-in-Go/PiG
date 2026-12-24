package prompt

import (
	"context"
	"slices"
	"strings"

	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/skills-found.ts.

const skillFileName = "SKILL.md"

type looseMode string

const (
	looseTop   looseMode = "top"
	looseBelow looseMode = "below"
)

type skillRoot struct {
	path   string
	source SkillSource
	loose  looseMode
}

// skillsWatchExclude is what a skills look skips, so watchers leave it out too (skills-found.ts:54).
var skillsWatchExclude = &env.WatchExclude{
	Hidden: true,
	Names:  []string{"node_modules"},
}

// FoundSkills discovers all skills at `at` in pi's order (project first, then user), plus
// SKILL.md files skipped for missing descriptions (skills-found.ts:26-46).
func FoundSkills(ctx context.Context, at Where) (FoundSkillsResult, error) {
	fs := effectiveEnv(at.Env, at.Home, at.AllowedRoots)
	roots, err := skillRootsOf(ctx, fs, at.Home, at.Folder)
	if err != nil {
		return FoundSkillsResult{}, err
	}
	type candidateFile struct {
		path   string
		source SkillSource
	}
	var files []candidateFile
	for _, root := range roots {
		paths, err := skillFilesIn(ctx, fs, root.path, root, true)
		if err != nil {
			return FoundSkillsResult{}, err
		}
		for _, p := range paths {
			files = append(files, candidateFile{path: p, source: root.source})
		}
	}

	skills := make([]Skill, 0, len(files))
	skipped := make([]SkippedSkill, 0)
	for _, f := range files {
		text, ok, err := Present(fs.ReadTextFile(ctx, f.path))
		if err != nil {
			return FoundSkillsResult{}, err
		}
		if !ok {
			// Gone since the folder was listed: the next look sees it gone.
			continue
		}
		parsed := ParseSkillFile(text)
		if !parsed.HasDescription {
			if isSkillFilePath(f.path) {
				skipped = append(skipped, SkippedSkill{Path: f.path, Source: f.source})
			}
			continue
		}
		name := parsed.Name
		if !parsed.HasName {
			name = skillFolderName(f.path)
		}
		skills = append(skills, Skill{
			Name:                   name,
			Description:            parsed.Description,
			Path:                   f.path,
			Source:                 f.source,
			DisableModelInvocation: parsed.DisableModelInvocation,
		})
	}
	return FoundSkillsResult{
		Kind:    LookedFound,
		Skills:  skills,
		Skipped: skipped,
	}, nil
}

// SkillsWatchTargets returns the recursive watch targets for every skills root at `at`
// (skills-found.ts:49-51).
func SkillsWatchTargets(ctx context.Context, at Where) ([]env.WatchTarget, error) {
	fs := effectiveEnv(at.Env, at.Home, at.AllowedRoots)
	roots, err := skillRootsOf(ctx, fs, at.Home, at.Folder)
	if err != nil {
		return nil, err
	}
	targets := make([]env.WatchTarget, len(roots))
	for i, root := range roots {
		targets[i] = env.WatchTarget{
			Path:      root.path,
			Recursive: true,
			Exclude: &env.WatchExclude{
				Hidden: skillsWatchExclude.Hidden,
				Names:  slices.Clone(skillsWatchExclude.Names),
			},
		}
	}
	return targets, nil
}

func skillRootsOf(ctx context.Context, fs env.ExecutionEnv, home, folder string) ([]skillRoot, error) {
	userAgents, err := fs.JoinPath(ctx, []string{home, ".agents", "skills"})
	if err != nil {
		return nil, err
	}
	ancestors, err := upToGitRoot(ctx, fs, folder)
	if err != nil {
		return nil, err
	}
	walked := make([]string, len(ancestors))
	for i, above := range ancestors {
		p, err := fs.JoinPath(ctx, []string{above, ".agents", "skills"})
		if err != nil {
			return nil, err
		}
		walked[i] = p
	}
	// The folder PiG reads itself comes first: its skill wins a name both have.
	projectPig, err := fs.JoinPath(ctx, []string{folder, ".pig", "skills"})
	if err != nil {
		return nil, err
	}
	projectPi, err := fs.JoinPath(ctx, []string{folder, ".pi", "skills"})
	if err != nil {
		return nil, err
	}
	userPi, err := fs.JoinPath(ctx, []string{home, ".pig-roam", "skills"})
	if err != nil {
		return nil, err
	}
	roots := make([]skillRoot, 0, 4+len(walked))
	roots = append(roots,
		skillRoot{path: projectPig, source: SourceProject, loose: looseTop},
		skillRoot{path: projectPi, source: SourceProject, loose: looseTop},
	)
	for _, p := range walked {
		if p == userAgents {
			continue
		}
		roots = append(roots, skillRoot{path: p, source: SourceProject, loose: looseBelow})
	}
	roots = append(roots,
		skillRoot{path: userPi, source: SourceUser, loose: looseTop},
		skillRoot{path: userAgents, source: SourceUser, loose: looseBelow},
	)
	return roots, nil
}

// upToGitRoot returns folder and its ancestors nearest-first, stopping at the first folder containing `.git`
// (or continuing to the root if none holds `.git`) (skills-found.ts:80-90).
func upToGitRoot(ctx context.Context, fs env.ExecutionEnv, folder string) ([]string, error) {
	folders, err := FromRoot(ctx, fs, folder)
	if err != nil {
		return nil, err
	}
	slices.Reverse(folders)
	for i, above := range folders {
		gitPath, err := fs.JoinPath(ctx, []string{above, ".git"})
		if err != nil {
			return nil, err
		}
		_, exists, err := Present(fs.FileInfo(ctx, gitPath))
		if err != nil {
			return nil, err
		}
		if exists {
			return folders[:i+1], nil
		}
	}
	return folders, nil
}

func skillFilesIn(ctx context.Context, fs env.ExecutionEnv, dir string, root skillRoot, top bool) ([]string, error) {
	entries, ok, err := EntriesOf(ctx, fs, dir)
	if err != nil || !ok {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Name == skillFileName && entry.Kind == env.FileKindFile {
			return []string{entry.Path}, nil
		}
	}
	allowLoose := (top && root.loose == looseTop) || (!top && root.loose == looseBelow)
	var found []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name, ".") || entry.Name == "node_modules" {
			continue
		}
		if entry.Kind == env.FileKindDirectory {
			sub, err := skillFilesIn(ctx, fs, entry.Path, root, false)
			if err != nil {
				return nil, err
			}
			found = append(found, sub...)
			continue
		}
		if allowLoose && entry.Kind == env.FileKindFile && strings.HasSuffix(entry.Name, ".md") {
			found = append(found, entry.Path)
		}
	}
	return found, nil
}

func isSkillFilePath(p string) bool {
	parts := splitPathParts(p)
	return len(parts) > 0 && parts[len(parts)-1] == skillFileName
}

func skillFolderName(p string) string {
	parts := splitPathParts(p)
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2]
}
