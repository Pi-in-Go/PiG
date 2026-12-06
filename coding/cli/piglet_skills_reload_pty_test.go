//go:build linux

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/MichaelKinsy/PiG/internal/codingagent/tools"
	"github.com/MichaelKinsy/PiG/internal/testbudget"
)

// Regression test for #628: interactive /reload must preserve Piglet-declared
// file-origin and inline skills in the loaded-resources [Skills] listing and
// in the rebuilt system prompt even when no ambient workspace skills exist.
func TestInteractiveReloadPreservesPigletSkills(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the pig binary and an extension process")
	}
	t.Parallel()
	binary := buildPigBinaryForSignalTest(t)
	root := shortTempDir(t)
	home := filepath.Join(root, "home")
	pigHome := filepath.Join(root, "pighome")
	agentDir := filepath.Join(pigHome, "agent")
	cwd := filepath.Join(root, "project")
	extDir := filepath.Join(root, "ext")
	skillDir := filepath.Join(root, "skillpkg", "skills", "piglet-skill")
	for _, dir := range []string{home, agentDir, cwd, extDir, skillDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	seedFirstRunDone(t, agentDir)
	if err := os.WriteFile(filepath.Join(cwd, "AGENTS.md"), []byte("# Project context\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skillFile := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(skillFile, []byte("---\nname: piglet-skill\ndescription: initial piglet skill\n---\nbody v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(root, "skills-report.json")
	extSource := `import { writeFileSync } from "node:fs";
export default function(pi) {
  pi.registerCommand("dump-skills", {
    description: "Write loaded system-prompt skills to REPORT_PATH",
    handler: async (_args, ctx) => {
      const opts = ctx.getSystemPromptOptions();
      writeFileSync(process.env.REPORT_PATH, JSON.stringify({
        skills: (opts.skills ?? []).map((s) => ({ name: s.name, description: s.description })),
      }));
    },
  });
}
`
	if err := os.WriteFile(filepath.Join(extDir, "probe.mjs"), []byte(extSource), 0o644); err != nil {
		t.Fatal(err)
	}
	pigletPath := filepath.Join(root, "demo.piglet.yaml")
	pigletYAML := `name: demo
description: demo piglet
extensions:
  - name: probe
    origins: [local:./ext/probe.mjs]
skills:
  - name: piglet-skill
    origins: [local:./skillpkg/skills/piglet-skill]
  - name: inline-skill
    description: inline piglet skill
    content: "# Inline body"
discovery:
  extensions: []
  skills: [workspace]
`
	if err := os.WriteFile(pigletPath, []byte(pigletYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	env := slices.DeleteFunc(os.Environ(), func(value string) bool {
		name, _, _ := strings.Cut(value, "=")
		return slices.Contains([]string{
			"HOME", "PIG_HOME", "XDG_CONFIG_HOME", "PI_HOME",
			"PIG_CODING_AGENT_DIR", "PI_CODING_AGENT_DIR", "PI_PACKAGE_DIR",
			"PIG_USE_PI_DIRS", "PI_EXPERIMENTAL", "PIG_TEST_FAUX",
			"PIG_TEST_FAUX_SCENARIO", "PIG_STARTUP_TRACE", "PIG_OFFLINE", "PI_OFFLINE",
		}, name)
	})
	env = append(env,
		"HOME="+home,
		"PIG_HOME="+pigHome,
		"PIG_CODING_AGENT_DIR="+agentDir,
		"PI_CODING_AGENT_DIR="+agentDir,
		"PIG_TEST_FAUX=1",
		"PIG_TEST_FAUX_SCENARIO=parity-basic",
		"TERM=xterm-256color",
		"REPORT_PATH="+reportPath,
	)

	master, slave := openPTY(t, 45, 140)
	defer func() { _ = master.Close() }()
	defer func() { _ = slave.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), testbudget.Wait(t))
	defer cancel()

	cmd := exec.CommandContext(ctx, binary,
		"--offline", "--no-session", "--piglet", pigletPath,
		"--model", "test-faux/faux-1", "--tui-mode", "regular",
	)
	cmd.Dir, cmd.Env = cwd, env
	output, diagnostics := &ptyOutput{}, &ptyOutput{}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, diagnostics
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}

	captureCtx, cancelCapture := context.WithCancel(ctx)
	captured := make(chan struct{})
	fd := int(master.Fd())
	go func() {
		defer close(captured)
		buffer := make([]byte, 4096)
		for captureCtx.Err() == nil {
			ready, err := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 20)
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if err != nil {
				return
			}
			if ready == 0 {
				continue
			}
			n, err := unix.Read(fd, buffer)
			if n > 0 {
				_, _ = output.Write(buffer[:n])
			}
			if err != nil || n == 0 {
				return
			}
		}
	}()
	defer func() { cancelCapture(); <-captured }()

	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = slave.Close()
	done := make(chan error, 1)
	go func() { defer close(done); done <- cmd.Wait() }()
	defer func() { cancel(); <-done }()

	waitIn := func(from int, needle, what string) string {
		t.Helper()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			text := string(tools.StripANSI(output.since(from)))
			if strings.Contains(text, needle) {
				return text
			}
			select {
			case err := <-done:
				t.Fatalf("PiG exited before %s: %v\nstdout:\n%s\nstderr:\n%s", what, err, text, string(diagnostics.since(0)))
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s: %v\nstdout:\n%s\nstderr:\n%s", what, ctx.Err(), text, string(diagnostics.since(0)))
			case <-tick.C:
			}
		}
	}

	startup := waitIn(0, "inline-skill, piglet-skill", "startup [Skills] listing")
	for _, want := range []string{"[Context]", "[Skills]", "[Extensions]"} {
		if !strings.Contains(startup, want) {
			t.Fatalf("startup output missing %q:\n%s", want, startup)
		}
	}

	// Edit the file-origin Piglet skill on disk before /reload to prove it reloads fresh.
	if err := os.WriteFile(skillFile, []byte("---\nname: piglet-skill\ndescription: updated piglet skill\n---\nbody v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reloadMark := output.mark()
	if _, err := master.WriteString("/reload\r"); err != nil {
		t.Fatal(err)
	}
	waitIn(reloadMark, "Reloaded keybindings, extensions, skills, prompts, themes, and context files", "reload completion")

	// Toggle Ctrl+O twice so loadedResourcesContainer unconditionally re-renders
	// its expanded and compact forms into the PTY stream after reload.
	expandMark := output.mark()
	if _, err := master.WriteString("\x0f"); err != nil {
		t.Fatal(err)
	}
	expanded := waitIn(expandMark, "AGENTS.md", "expanded loaded resources after reload")
	if !strings.Contains(expanded, "[Skills]") {
		t.Fatalf("expanded loaded resources after /reload missing [Skills]:\n%s", expanded)
	}

	compactMark := output.mark()
	if _, err := master.WriteString("\x0f"); err != nil {
		t.Fatal(err)
	}
	compact := waitIn(compactMark, "[Extensions]", "compact loaded resources after reload")
	if !strings.Contains(compact, "[Skills]") || !strings.Contains(compact, "inline-skill, piglet-skill") {
		t.Fatalf("compact loaded resources after /reload missing Piglet skills:\n%s", compact)
	}

	// Verify the rebuilt system prompt options also kept both Piglet skills and picked up the disk edit.
	if _, err := master.WriteString("/dump-skills\r"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(testbudget.Wait(t))
	var report struct {
		Skills []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"skills"`
	}
	for {
		data, err := os.ReadFile(reportPath)
		if err == nil && len(data) > 0 {
			if err := json.Unmarshal(data, &report); err != nil {
				t.Fatalf("unmarshal report: %v (%s)", err, string(data))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for /dump-skills report\nstdout:\n%s", string(tools.StripANSI(output.since(compactMark))))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(report.Skills) != 2 {
		t.Fatalf("post-reload system prompt skills = %+v, want 2 Piglet skills", report.Skills)
	}
	byName := map[string]string{}
	for _, s := range report.Skills {
		byName[s.Name] = s.Description
	}
	if byName["piglet-skill"] != "updated piglet skill" {
		t.Fatalf("piglet-skill description after /reload = %q, want %q", byName["piglet-skill"], "updated piglet skill")
	}
	if byName["inline-skill"] != "inline piglet skill" {
		t.Fatalf("inline-skill description after /reload = %q, want %q", byName["inline-skill"], "inline piglet skill")
	}

	_, _ = master.WriteString("/quit\r")
}
