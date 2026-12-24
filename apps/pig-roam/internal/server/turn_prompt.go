// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	envnode "github.com/Pi-in-Go/PiG/durable/env/node"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/prompt"
)

// turnPrompt gives the agent of one turn the saved instructions, and the AGENTS.md files, skills and templates that are
// switched on. The agent finds its own files and those of the folder. What is in ~/.pig-roam it does not know, so that is
// added; when a source is switched off, the agent's own search is too, and it gets what is left by name.
// more is what else this turn's agent must know. Call done when the turn ends.
func (s *Server) turnPrompt(ctx context.Context, harnessID, binary, cwd string, more ...string) (args []string, done func(), err error) {
	done = func() {}
	if !harness.SupportsFileArgs(harnessID, binary) {
		return nil, done, nil
	}
	scope := "global"
	if cwd != "" {
		scope = promptSettingsScopeKey(cwd)
		if saved, _, ok := s.resolvePromptSettingsScope(cwd); ok {
			scope = saved // the settings page names the folder without links
		}
	}
	settings := s.loadRoamPromptSettings(scope)
	home, agentDir := s.promptHome(), s.agentDir()
	roam := filepath.Join(home, ".pig-roam")
	if home == "" {
		roam = ""
	}

	var text []string
	files, err := s.turnAgentsFiles(ctx, settings.AgentsFiles, agentDir, roam, cwd)
	if err != nil {
		return nil, done, err
	}
	if len(files) > 0 {
		text = append(text, prompt.ProjectContextHeading+"\n\n"+strings.Join(files, "\n\n"))
	}
	if !settings.AgentsFiles.ServerGlobal || !settings.AgentsFiles.WorkingFolder {
		args = append(args, "--no-context-files")
	}
	if told := s.turnInstructions(scope, cwd, settings); told != "" {
		text = append(text, told)
	}
	text = append(text, more...)

	add := func(flag string, paths ...string) {
		for _, p := range paths {
			if _, err := os.Stat(p); err == nil {
				args = append(args, flag, p)
			}
		}
	}
	under := func(dir string, parts ...string) string {
		if dir == "" {
			return ""
		}
		return filepath.Join(append([]string{dir}, parts...)...)
	}
	// A folder that is not trusted keeps its skills and templates to itself, as when the agent looks for them.
	trusted := projectTrusted(agentDir, cwd)
	if !settings.Skills.User || !settings.Skills.Project {
		args = append(args, "--no-skills")
		if settings.Skills.User {
			add("--skill", under(agentDir, "skills"), under(home, ".agents", "skills"))
		}
		if settings.Skills.Project && trusted {
			add("--skill", under(cwd, ".pig", "skills"), under(cwd, ".pi", "skills"))
			for dir := cwd; ; dir = filepath.Dir(dir) {
				if dir != home {
					add("--skill", filepath.Join(dir, ".agents", "skills"))
				}
				if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || filepath.Dir(dir) == dir {
					break
				}
			}
		}
	}
	if settings.Skills.User && settings.Skills.Project && trusted {
		add("--skill", under(cwd, ".pi", "skills")) // the screens offer it, and the agent looks in .pig only
	}
	if settings.Skills.User {
		add("--skill", under(roam, "skills"))
	}
	if !settings.Templates.User || !settings.Templates.Project {
		args = append(args, "--no-prompt-templates")
		if settings.Templates.User {
			add("--prompt-template", under(agentDir, "prompts"))
		}
		if settings.Templates.Project && trusted {
			add("--prompt-template", under(cwd, ".pig", "prompts"), under(cwd, ".pi", "prompts"))
		}
	}
	if settings.Templates.User && settings.Templates.Project && trusted {
		add("--prompt-template", under(cwd, ".pi", "prompts"))
	}
	if settings.Templates.User {
		add("--prompt-template", under(roam, "prompts"))
	}

	if len(text) == 0 {
		return args, done, nil
	}
	// In a file: it may be longer than a command line, which other programs can read too.
	f, err := os.CreateTemp("", "pig-roam-prompt-*.md")
	if err != nil {
		return nil, done, fmt.Errorf("write the agent's instructions: %w", err)
	}
	done = func() { _ = os.Remove(f.Name()) }
	_, err = f.WriteString(strings.Join(text, "\n\n"))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		done()
		return nil, func() {}, fmt.Errorf("write the agent's instructions: %w", err)
	}
	// Given a text to append, the agent no longer looks for the person's own.
	own := under(agentDir, "APPEND_SYSTEM.md")
	if project := under(cwd, ".pig", "APPEND_SYSTEM.md"); trusted && project != "" {
		if _, err := os.Stat(project); err == nil {
			own = project
		}
	}
	add("--append-system-prompt", own)
	return append(args, "--append-system-prompt", f.Name()), done, nil
}

// turnAgentsFiles gives the AGENTS.md files the agent does not read itself.
func (s *Server) turnAgentsFiles(ctx context.Context, on RoamAgentsFilesSwitches, agentDir, roam, cwd string) ([]string, error) {
	var out []string
	// The person's own folders, whose file may be a link to where they keep it.
	global := func(dir string) {
		for _, name := range prompt.AgentsFileNames {
			p := filepath.Join(dir, name)
			if raw, err := os.ReadFile(p); err == nil {
				if body := strings.TrimPrefix(string(raw), "\uFEFF"); body != "" {
					out = append(out, fmt.Sprintf("<project_instructions path=\"%s\">\n%s\n</project_instructions>", p, body))
				}
				return
			}
		}
	}
	if on.ServerGlobal && !on.WorkingFolder && agentDir != "" {
		global(agentDir)
	}
	if on.ServerGlobal && roam != "" {
		global(roam)
	}
	if on.WorkingFolder && !on.ServerGlobal && cwd != "" {
		env := envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: cwd})
		files, err := prompt.ProjectContextFiles(ctx, prompt.AgentsFilesSwitches{WorkingFolder: true}, nil, env, "")
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			out = append(out, f.Tagged)
		}
	}
	return out, nil
}

// turnInstructions adds up the instructions, those for every folder first.
func (s *Server) turnInstructions(scope, cwd string, settings RoamPromptSettingsDoc) string {
	var parts []string
	add := func(id, name, text string) {
		if text != "" {
			parts = append(parts, fmt.Sprintf("<instructions id=\"%s\" name=\"%s\">\n%s\n</instructions>", id, html.EscapeString(name), text))
		}
	}
	if scope != "global" {
		add("global", "Global", s.loadRoamPromptSettings("global").Instructions)
		add(scope, filepath.Base(cwd), settings.Instructions)
	} else {
		add("global", "Global", settings.Instructions)
	}
	if len(parts) == 0 {
		return ""
	}
	return prompt.InstructionsPreface + "\n\n" + strings.Join(parts, "\n\n")
}

func (s *Server) promptHome() string {
	if home := strings.TrimSpace(s.cfg.HomeDir); home != "" {
		return home
	}
	home, _ := os.UserHomeDir()
	return home
}

// projectTrusted gives the agent's own answer: the nearest folder that was decided on, else its defaultProjectTrust
// setting, which must say "always" as nobody is there to ask. Not knowing is no.
func projectTrusted(agentDir, cwd string) bool {
	if agentDir == "" || cwd == "" {
		return false
	}
	var decided map[string]*bool
	raw, err := os.ReadFile(filepath.Join(agentDir, "trust.json"))
	if err == nil {
		err = json.Unmarshal(raw, &decided)
	}
	if err != nil && !os.IsNotExist(err) {
		return false
	}
	undecided := func() bool {
		var settings struct {
			Trust string `json:"defaultProjectTrust"`
		}
		raw, err := os.ReadFile(filepath.Join(agentDir, "settings.json"))
		return err == nil && json.Unmarshal(raw, &settings) == nil && settings.Trust == "always"
	}
	dir := cwd
	if real, err := filepath.EvalSymlinks(cwd); err == nil {
		dir = real
	}
	for {
		if yes := decided[dir]; yes != nil {
			return *yes
		}
		if filepath.Dir(dir) == dir {
			return undecided()
		}
		dir = filepath.Dir(dir)
	}
}
