package cli

// Ports packages/coding-agent/src/core/resource-loader.ts (mapSkillPath and resource source metadata).
// Ports packages/coding-agent/src/core/source-info.ts (createSourceInfo, in sourceInfoFromResourceItem).

import (
	"os"
	"path/filepath"

	"github.com/Pi-in-Go/PiG/coding/extension/host/subprocess"
	extsource "github.com/Pi-in-Go/PiG/coding/extension/source"
	"github.com/Pi-in-Go/PiG/internal/codingagent"
	"github.com/Pi-in-Go/PiG/internal/packagemanager"
	"github.com/Pi-in-Go/PiG/internal/pigstrip"
	"github.com/Pi-in-Go/PiG/tui"
)

func resourceSourceInfoProvider(cwd, agentDir string, sm *codingagent.SettingsManager, flags Args, resolvers ...extsource.ResolveFunc) func() map[string]codingagent.ResourceSourceInfo {
	return func() map[string]codingagent.ResourceSourceInfo {
		return resourceSourceInfos(cwd, agentDir, sm, flags, collectExtensionConfigs(cwd, agentDir, sm, flags, nil, resolvers...), resolvers...)
	}
}

// resourceSourceInfos is the source metadata of every resource flags and the settings select. extConfigs are the extension configs collectExtensionConfigs returns for flags with no ambient scope limit; the reload passes the ones it already collected, so each -e source resolves once.
func resourceSourceInfos(cwd, agentDir string, sm *codingagent.SettingsManager, flags Args, extConfigs []subprocess.ExtConfig, resolvers ...extsource.ResolveFunc) map[string]codingagent.ResourceSourceInfo {
	return resourceSourceInfosIn(codingagent.NewAgentsSkillScan(cwd), cwd, agentDir, sm, flags, extConfigs, resolvers...)
}

// resourceSourceInfosIn is resourceSourceInfos with the ancestor .agents/skills directories of scan, which must be of cwd: the
// startup and the reload pass the scan their skill inputs were collected with, so one resolve walks the ancestors once, as Pi's
// resolve() does.
func resourceSourceInfosIn(scan *codingagent.AgentsSkillScan, cwd, agentDir string, sm *codingagent.SettingsManager, flags Args, extConfigs []subprocess.ExtConfig, resolvers ...extsource.ResolveFunc) map[string]codingagent.ResourceSourceInfo {
	items, err := collectConfigResourceItemsIn(scan, cwd, agentDir, sm, resolvers...)
	if err == nil && !anyResourceTypeStripped() {
		// items already contains every ambient and configured-package prompt, skill, and theme;
		// only explicit CLI flags and -e package resources can contribute additional entries.
		promptPaths, skillInputs, themePaths := collectCLIResourceFlagPaths(cwd, flags)
		return buildResourceSourceInfos(cwd, agentDir, sm, flags, promptPaths, skillInputs, themePaths, items, nil, extConfigs)
	}
	promptPaths := collectPromptPaths(cwd, agentDir, sm, flags, sm.IsProjectTrusted(), resolvers...)
	skillInputs := collectSkillInputsIn(scan, cwd, agentDir, sm, flags, nil, resolvers...)
	themePaths := collectThemePaths(cwd, agentDir, sm, flags, sm.IsProjectTrusted(), resolvers...)
	return buildResourceSourceInfos(cwd, agentDir, sm, flags, promptPaths, skillInputs, themePaths, items, err, extConfigs)
}

// resourceSourceInfosValidatedIn reuses already-validated settings and already-collected prompt/theme paths on startup.
func resourceSourceInfosValidatedIn(scan *codingagent.AgentsSkillScan, cwd, agentDir string, sm *codingagent.SettingsManager, flags Args, promptPaths, themePaths []string, extConfigs []subprocess.ExtConfig, resolvers ...extsource.ResolveFunc) map[string]codingagent.ResourceSourceInfo {
	items, err := collectConfigResourceItemsValidatedIn(scan, cwd, agentDir, sm, resolvers...)
	if err == nil && !anyResourceTypeStripped() {
		cliPrompts, cliSkills, cliThemes := collectCLIResourceFlagPaths(cwd, flags)
		return buildResourceSourceInfos(cwd, agentDir, sm, flags, cliPrompts, cliSkills, cliThemes, items, nil, extConfigs)
	}
	skillInputs := collectSkillInputsIn(scan, cwd, agentDir, sm, flags, nil, resolvers...)
	return buildResourceSourceInfos(cwd, agentDir, sm, flags, promptPaths, skillInputs, themePaths, items, err, extConfigs)
}

func anyResourceTypeStripped() bool {
	return pigstrip.Has(pigstrip.ListFeatures, pigstrip.Skills) ||
		pigstrip.Has(pigstrip.ListFeatures, pigstrip.PromptTemplates) ||
		pigstrip.Has(pigstrip.ListFeatures, pigstrip.Themes)
}

func collectCLIResourceFlagPaths(cwd string, flags Args) (prompts, skills, themes []string) {
	for _, p := range flags.PromptTemplates {
		prompts = append(prompts, collectResourceFilesFromPaths([]string{resolveSettingsPath(cwd, p)}, "prompts")...)
	}
	for _, p := range flags.Skills {
		skills = append(skills, collectResourceFilesFromPaths([]string{resolveSettingsPath(cwd, p)}, "skills")...)
	}
	for _, p := range flags.Themes {
		themes = append(themes, resolveSettingsPath(cwd, p))
	}
	return prompts, skills, themes
}

func buildResourceSourceInfos(cwd, agentDir string, sm *codingagent.SettingsManager, flags Args, promptPaths, skillInputs, themePaths []string, items []tui.ResourceItem, itemsErr error, extConfigs []subprocess.ExtConfig) map[string]codingagent.ResourceSourceInfo {
	infos := make(map[string]codingagent.ResourceSourceInfo, len(items))
	if itemsErr == nil {
		for _, item := range items {
			info := sourceInfoFromResourceItem(item)
			if _, exists := infos[info.Path]; !exists {
				infos[info.Path] = info
			}
		}
	}
	if len(flags.Extensions) > 0 {
		cliPkg := collectCLIPackageResources(cwd, agentDir, sm, flags)
		for path, info := range cliPkg.Infos {
			if _, exists := infos[path]; !exists {
				infos[path] = info
			}
		}
		if len(cliPkg.Prompts) > 0 {
			promptPaths = append(cliPkg.Prompts, promptPaths...)
		}
		if len(cliPkg.Skills) > 0 {
			skillInputs = append(cliPkg.Skills, skillInputs...)
		}
		if len(cliPkg.Themes) > 0 {
			themePaths = append(cliPkg.Themes, themePaths...)
		}
	}
	needPrompts := len(promptPaths) > 0
	needSkills := len(skillInputs) > 0
	needThemes := len(themePaths) > 0
	needExtensions := len(extConfigs) > 0
	if !needPrompts && !needSkills && !needThemes && !needExtensions {
		return infos
	}
	seen := make(map[string]bool)
	for _, info := range infos {
		switch info.ResourceType {
		case "prompts":
			if !needPrompts {
				continue
			}
		case "skills":
			if !needSkills {
				continue
			}
		case "themes":
			if !needThemes {
				continue
			}
		case "extensions":
			if !needExtensions {
				continue
			}
		}
		seen[info.ResourceType+":"+canonicalStatusPath(info.Path)] = true
	}
	add := func(path, kind string) {
		path = resourceMetadataPath(path, kind)
		key := kind + ":" + canonicalStatusPath(path)
		if !seen[key] {
			seen[key] = true
			addInferredSourceInfo(infos, path, cwd, agentDir, kind)
		}
	}
	for _, p := range promptPaths {
		add(p, "prompts")
	}
	for _, p := range skillInputs {
		add(p, "skills")
	}
	for _, p := range themePaths {
		add(p, "themes")
	}
	for _, cfg := range extConfigs {
		path := cfg.Source
		if path == "" {
			path = cfg.Path
		}
		add(path, "extensions")
	}
	return infos
}

// sourceInfoFromResourceItem returns Pi's PathMetadata. Skill bundles expose their SKILL.md entry, and a settings entry omits baseDir.
func sourceInfoFromResourceItem(item tui.ResourceItem) codingagent.ResourceSourceInfo {
	baseDir := item.BaseDir
	if item.Origin == "top-level" && item.Source == "local" {
		baseDir = ""
	}
	return codingagent.ResourceSourceInfo{
		Path:         resourceMetadataPath(item.Path, string(item.ResourceType)),
		ResourceType: string(item.ResourceType),
		Enabled:      item.Enabled,
		Scope:        item.Scope,
		Origin:       item.Origin,
		Source:       item.Source,
		BaseDir:      baseDir,
	}
}

func resourceMetadataPath(path, kind string) string {
	if kind == "skills" && path != "" {
		file := filepath.Join(path, "SKILL.md")
		if info, err := os.Stat(file); err == nil && !info.IsDir() {
			return file
		}
	}
	return path
}

func addInferredSourceInfo(infos map[string]codingagent.ResourceSourceInfo, path, cwd, agentDir, kind string) {
	path = resourceMetadataPath(path, kind)
	if path == "" {
		return
	}
	if _, ok := infos[path]; ok {
		return
	}
	info := codingagent.ResourceSourceInfo{
		Path:         path,
		ResourceType: kind,
		Enabled:      true,
		Origin:       "top-level",
		Source:       "local",
	}
	// Upstream getDefaultSourceInfoForPath.
	switch {
	case agentDir != "" && packagemanager.IsWithin(path, filepath.Join(agentDir, kind)):
		info.Scope, info.BaseDir = "user", filepath.Join(agentDir, kind)
	case cwd != "" && packagemanager.IsWithin(path, filepath.Join(codingagent.ProjectConfigDir(cwd), kind)):
		info.Scope, info.BaseDir = "project", filepath.Join(codingagent.ProjectConfigDir(cwd), kind)
	default:
		// A path named on the command line (--prompt-template, --skill,
		// --theme) is temporary, as upstream resolves CLI resources with
		// {temporary: true} (resource-loader.ts).
		info.Scope = "temporary"
		info.BaseDir = filepath.Dir(path)
		if stat, err := os.Stat(path); err == nil && stat.IsDir() {
			info.BaseDir = path
		}
	}
	infos[path] = info
}
