package prompt

import (
	"context"
	"strings"

	"github.com/Pi-in-Go/PiG/durable/env"
)

// Ported from apps/p4/plugins/prompt/templates-found.ts.

const templateExt = ".md"

type templateFolder struct {
	path   string
	source TemplateSource
}

// FoundTemplates discovers all prompt templates at `at`, project ones first then user ones,
// counting only direct `.md` files (following symlinks to files) (templates-found.ts:17-38).
func FoundTemplates(ctx context.Context, at Where) (FoundTemplatesResult, error) {
	fs := effectiveEnv(at.Env, at.Home, at.AllowedRoots)
	folders, err := templateFoldersOf(ctx, fs, at.Home, at.Folder)
	if err != nil {
		return FoundTemplatesResult{}, err
	}
	type candidateFile struct {
		name   string
		path   string
		source TemplateSource
	}
	var files []candidateFile
	for _, folder := range folders {
		entries, ok, err := EntriesOf(ctx, fs, folder.path)
		if err != nil {
			return FoundTemplatesResult{}, err
		}
		if !ok {
			continue
		}
		for _, entry := range entries {
			if entry.Kind == env.FileKindFile && strings.HasSuffix(entry.Name, templateExt) {
				files = append(files, candidateFile{
					name:   entry.Name[:len(entry.Name)-len(templateExt)],
					path:   entry.Path,
					source: folder.source,
				})
			}
		}
	}

	templates := make([]Template, 0, len(files))
	for _, f := range files {
		text, ok, err := Present(fs.ReadTextFile(ctx, f.path))
		if err != nil {
			return FoundTemplatesResult{}, err
		}
		if !ok {
			// Gone since the folder was listed: the next look sees it gone.
			continue
		}
		parsed := ParseTemplateFile(text)
		templates = append(templates, Template{
			Name:         f.name,
			Description:  parsed.Description,
			ArgumentHint: parsed.ArgumentHint,
			Path:         f.path,
			Source:       f.source,
		})
	}
	return FoundTemplatesResult{
		Kind:      LookedFound,
		Templates: templates,
	}, nil
}

// TemplatesWatchTargets returns the non-recursive watch targets for each templates folder at `at`
// (templates-found.ts:41-43).
func TemplatesWatchTargets(ctx context.Context, at Where) ([]env.WatchTarget, error) {
	fs := effectiveEnv(at.Env, at.Home, at.AllowedRoots)
	folders, err := templateFoldersOf(ctx, fs, at.Home, at.Folder)
	if err != nil {
		return nil, err
	}
	targets := make([]env.WatchTarget, len(folders))
	for i, folder := range folders {
		targets[i] = env.WatchTarget{Path: folder.path}
	}
	return targets, nil
}

func templateFoldersOf(ctx context.Context, fs env.ExecutionEnv, home, folder string) ([]templateFolder, error) {
	// The folder PiG reads itself comes first: its template wins a name both have.
	pigDir, err := fs.JoinPath(ctx, []string{folder, ".pig", "prompts"})
	if err != nil {
		return nil, err
	}
	projectDir, err := fs.JoinPath(ctx, []string{folder, ".pi", "prompts"})
	if err != nil {
		return nil, err
	}
	userDir, err := fs.JoinPath(ctx, []string{home, ".pig-roam", "prompts"})
	if err != nil {
		return nil, err
	}
	return []templateFolder{
		{path: pigDir, source: SourceProject},
		{path: projectDir, source: SourceProject},
		{path: userDir, source: SourceUser},
	}, nil
}
