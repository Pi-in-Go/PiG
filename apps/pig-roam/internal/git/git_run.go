// SPDX-License-Identifier: MIT

package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Git as reviews run it: the program itself (no shell), in a repository whose configuration is untrusted. No optional
// locks (the agent's own git never waits on a review), no prompts, no pager, no system configuration, no fsmonitor,
// literal pathspecs, and every clean, smudge and process filter the configuration names turned off, so reading a diff
// runs no program of the repository's choosing. Stdout is kept to a bound: past it the command is stopped and its
// output answered cut. Ports apps/p4/plugins/git/git-run.ts.

const (
	gitTimeout = 15 * time.Second
	stderrMax  = 4 * 1024
)

// gitEnv is what every command runs with: nothing waits on a person, nothing reads the system's configuration.
var gitEnv = []string{
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_NO_LAZY_FETCH=1",
	"GIT_TERMINAL_PROMPT=0",
	"GIT_CONFIG_NOSYSTEM=1",
	"GIT_PAGER=cat",
	"LC_ALL=C",
}

// hardened are the options every command runs with.
var hardened = []string{
	"--no-optional-locks",
	"--literal-pathspecs",
	"-c", "safe.bareRepository=explicit",
	"-c", "core.fsmonitor=false",
	"-c", "core.quotepath=off",
	"-c", "core.pager=cat",
	"-c", "diff.external=",
	"-c", "diff.noprefix=false",
	"-c", "diff.mnemonicprefix=false",
	"-c", "color.ui=false",
	"-c", "log.showSignature=false", // it runs the repository's gpg.program
}

// output is what a git command answered: its exit code, its stdout (cut at the bound), its stderr's start.
type output struct {
	exitCode int
	stdout   string
	stderr   string
	cut      bool
}

// Error is a refusal in words for the reader.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

func failed(words string) error { return &Error{Message: "Git failed: " + words} }

// repository runs git in one folder, each command with the filter overrides read once for it.
type repository struct {
	dir     string
	filters []string
}

// open reads the overrides that turn off every filter driver the configuration names: a clean or process filter runs on
// a stat-dirty file during status and diff.
func open(ctx context.Context, dir string) (*repository, error) {
	r := &repository{dir: dir}
	out, err := r.run(ctx, 64*1024, "config", "--name-only", "--get-regexp", `^filter\.`)
	if err != nil {
		return nil, err
	}
	var drivers []string
	for line := range strings.Lines(out.stdout) {
		name, ok := strings.CutPrefix(strings.TrimSpace(line), "filter.")
		if at := strings.LastIndexByte(name, '.'); ok && at > 0 && !slices.Contains(drivers, name[:at]) {
			drivers = append(drivers, name[:at])
		}
	}
	for _, name := range drivers {
		filter := "filter." + name
		r.filters = append(r.filters, "-c", filter+".clean=", "-c", filter+".smudge=", "-c", filter+".process=", "-c", filter+".required=false")
	}
	return r, nil
}

// run runs `git <args>` hardened, its stdout kept to limit bytes.
func (r *repository) run(ctx context.Context, limit int, args ...string) (output, error) {
	runCtx, stop := context.WithTimeout(ctx, gitTimeout)
	defer stop()
	cmd := exec.CommandContext(runCtx, "git", slices.Concat(hardened, r.filters, args)...)
	hideWindow(cmd)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), gitEnv...)
	cmd.WaitDelay = 500 * time.Millisecond
	stdout := &bounded{limit: limit, full: stop}
	stderr := &bounded{limit: stderrMax}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	if stdout.cut {
		return output{stdout: stdout.kept.String(), cut: true}, nil
	}
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return output{}, ctx.Err()
	case runCtx.Err() != nil:
		return output{}, failed("it took too long")
	case errors.Is(err, exec.ErrNotFound):
		return output{}, failed("git is not installed on this machine")
	case err != nil && !errors.As(err, &exit):
		return output{}, failed(err.Error())
	}
	return output{exitCode: cmd.ProcessState.ExitCode(), stdout: stdout.kept.String(), stderr: stderr.kept.String()}, nil
}

// must is run, refused in the command's words unless it exits 0.
func (r *repository) must(ctx context.Context, limit int, args ...string) (output, error) {
	out, err := r.run(ctx, limit, args...)
	if err == nil && out.exitCode != 0 {
		words, _, _ := strings.Cut(strings.TrimSpace(out.stderr), "\n")
		err = failed(words)
	}
	return out, err
}

// bounded keeps the first limit bytes written to it, and calls full at the first past them.
type bounded struct {
	kept  bytes.Buffer
	limit int
	cut   bool
	full  func()
}

func (b *bounded) Write(p []byte) (int, error) {
	if room := b.limit - b.kept.Len(); len(p) > room {
		b.kept.Write(p[:max(room, 0)])
		if !b.cut && b.full != nil {
			b.full()
		}
		b.cut = true
	} else {
		b.kept.Write(p)
	}
	return len(p), nil
}
