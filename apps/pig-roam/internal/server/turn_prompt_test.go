// SPDX-License-Identifier: MIT

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What a person sets up for the agents reaches them, and what is switched off does not.
func TestTurnPrompt(t *testing.T) {
	iso, work := t.TempDir(), t.TempDir()
	work, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(iso, "home")
	agent := filepath.Join(home, ".pig", "agent")
	write := func(path, text string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(filepath.Join(agent, "AGENTS.md"), "AGENT-HOME")
	own := write(filepath.Join(agent, "APPEND_SYSTEM.md"), "OWN")
	// Kept elsewhere, as people do who keep their settings in a repository.
	if err := os.MkdirAll(filepath.Join(home, ".pig-roam"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(write(filepath.Join(home, "dotfiles", "roam.md"), "ROAM-HOME"), filepath.Join(home, ".pig-roam", "AGENTS.md")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	write(filepath.Join(work, "AGENTS.md"), "FOLDER")
	dirs := map[string]string{}
	for name, dir := range map[string]string{"agent": filepath.Join(agent, "skills"), "roam": filepath.Join(home, ".pig-roam", "skills"), "project": filepath.Join(work, ".pi", "skills")} {
		dirs[name] = dir
		write(filepath.Join(dir, "x", "SKILL.md"), "---\nname: x\ndescription: d\n---\n")
	}
	prompts := filepath.Join(home, ".pig-roam", "prompts")
	write(filepath.Join(prompts, "p.md"), "P")

	srv, err := New(Config{Host: "127.0.0.1", CWD: work, IsolatedRoot: iso})
	if err != nil {
		t.Fatal(err)
	}
	put := func(body map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newLoopbackMutationRequest(http.MethodPut, "/api/roam/prompt/settings", strings.NewReader(string(raw))))
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	ask := func() (flags, text string) {
		t.Helper()
		args, done, err := srv.turnPrompt(context.Background(), "pig", "/bin/pig", work)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(args); n > 1 && args[n-2] == "--append-system-prompt" && args[n-1] != own {
			raw, err := os.ReadFile(args[n-1])
			if err != nil {
				t.Fatal(err)
			}
			text = string(raw)
			done()
			if _, err := os.Stat(args[n-1]); err == nil {
				t.Fatal("the instructions stay on disk")
			}
			args = args[:n-2]
		}
		return strings.Join(args, " "), text
	}
	check := func(what, flags, wantFlags, text string, want ...string) {
		t.Helper()
		if flags != wantFlags {
			t.Fatalf("%s: flags\n%s\nwant\n%s", what, flags, wantFlags)
		}
		at := 0
		for _, w := range want {
			i := strings.Index(text[at:], w)
			if i < 0 {
				t.Fatalf("%s: no %q in order in\n%s", what, w, text)
			}
			at += i
		}
	}

	// The agent finds its own files and the folder's. Only Roam's are added.
	flags, text := ask()
	roamToo := "--skill " + dirs["roam"] + " --prompt-template " + prompts + " --append-system-prompt " + own
	check("as it comes", flags, roamToo, text, "Project-specific instructions and guidelines:", "ROAM-HOME")
	if strings.Contains(text, "FOLDER") || strings.Contains(text, "AGENT-HOME") {
		t.Fatalf("told twice:\n%s", text)
	}

	put(map[string]any{"instructions": "FOR ALL"})
	put(map[string]any{"cwd": work, "instructions": "FOR THIS"})
	flags, text = ask()
	check("instructions", flags, roamToo, text, "ROAM-HOME", `<instructions id="global" name="Global">`, "FOR ALL", "FOR THIS")

	// Off for all is off in a folder that has only its own instructions.
	put(map[string]any{"agentsFiles": map[string]bool{"serverGlobal": true}, "skills": map[string]bool{"user": true}, "templates": map[string]bool{}})
	flags, text = ask()
	check("the project's off", flags, "--no-context-files --no-skills --skill "+dirs["agent"]+" --skill "+dirs["roam"]+" --no-prompt-templates --append-system-prompt "+own, text, "AGENT-HOME", "ROAM-HOME", "FOR THIS")
	if strings.Contains(text, "FOLDER") {
		t.Fatalf("the folder's file is off:\n%s", text)
	}

	// Its own switches come before those for all.
	put(map[string]any{"cwd": work, "agentsFiles": map[string]bool{"workingFolder": true}, "skills": map[string]bool{"project": true}, "templates": map[string]bool{}})
	flags, text = ask()
	check("a person's off, not trusted", flags, "--no-context-files --no-skills --no-prompt-templates --append-system-prompt "+own, text, "FOLDER", "FOR ALL")
	if strings.Contains(text, "-HOME") {
		t.Fatalf("the home files are off:\n%s", text)
	}
	for _, c := range []struct {
		trust string
		loads bool
	}{{work, true}, {filepath.Dir(work), true}, {work + "x", false}} {
		raw, _ := json.Marshal(map[string]bool{c.trust: true})
		write(filepath.Join(agent, "trust.json"), string(raw))
		if flags, _ := ask(); strings.Contains(flags, dirs["project"]) != c.loads {
			t.Fatalf("trust in %s: %s", c.trust, flags)
		}
	}

	// Nobody decided: the agent's own setting does. A decision comes before it.
	write(filepath.Join(agent, "settings.json"), `{"defaultProjectTrust":"always"}`)
	if flags, _ := ask(); !strings.Contains(flags, dirs["project"]) {
		t.Fatalf("a folder trusted by the agent's setting: %s", flags)
	}
	// With everything on the agent looks for its own, which are not in .pi: those are given to it, as they are offered.
	on := map[string]bool{"user": true, "project": true}
	put(map[string]any{"cwd": work, "agentsFiles": map[string]bool{"serverGlobal": true, "workingFolder": true}, "skills": on, "templates": on})
	if flags, _ := ask(); strings.Contains(flags, "--no-skills") || !strings.Contains(flags, "--skill "+dirs["project"]) {
		t.Fatalf("a trusted folder's .pi skills: %s", flags)
	}
	raw, _ := json.Marshal(map[string]bool{work: false})
	write(filepath.Join(agent, "trust.json"), string(raw))
	if flags, _ := ask(); strings.Contains(flags, dirs["project"]) {
		t.Fatalf("a folder decided against: %s", flags)
	}

	if args, _, err := srv.turnPrompt(context.Background(), "claude", "/bin/claude", work); err != nil || args != nil {
		t.Fatalf("another agent got PiG's flags: %v (%v)", args, err)
	}
}

// trustFolder records the decision a person makes with /trust in the terminal.
func trustFolder(t *testing.T, srv *Server, dir string) {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]bool{real: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(srv.agentDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv.agentDir(), "trust.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A folder nobody decided on is trusted only when the agent's settings say so for every folder: nobody is there to ask.
func TestAFolderNobodyDecidedOnIsTrustedOnlyByAlways(t *testing.T) {
	agent, work := t.TempDir(), t.TempDir()
	for settings, want := range map[string]bool{
		``: false, `{}`: false, `{"defaultProjectTrust":"ask"}`: false, `{"defaultProjectTrust":"never"}`: false,
		`{"defaultProjectTrust":"always"}`: true, `{"defaultProjectTrust":"always"`: false,
	} {
		if err := os.WriteFile(filepath.Join(agent, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := projectTrusted(agent, work); got != want {
			t.Errorf("%s: %v", settings, got)
		}
	}
}
