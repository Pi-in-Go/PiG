package plugins

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Ports packages/chord/src/node/plugins/command.ts. The commands installs run (git, npm, tar): each in a process group
// of its own (its process tree on Windows), killed whole when the context aborts and awaited, its killer included,
// before the call settles, so a caller removes a folder only once nothing writes into it any more. What a command prints
// is kept only as the end of its output (at most OutputTail bytes), for a failure's message.

// OutputTail is the most bytes of a command's output a failure's message holds: its end, where a tool says what went
// wrong.
const OutputTail = 64 * 1024

// tailBuffer retains the last max bytes written across concurrent writers (stdout and stderr).
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= b.max {
		b.buf = append(b.buf[:0], p[len(p)-b.max:]...)
		return len(p), nil
	}
	if excess := len(b.buf) + len(p) - b.max; excess > 0 {
		copy(b.buf, b.buf[excess:])
		b.buf = b.buf[:len(b.buf)-excess]
	}
	b.buf = append(b.buf, p...)
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// runCommand runs command with args in cwd, in a process group of its own, never prompting for credentials. Returns an
// error naming what with the end of its output when it fails, and the context's cause when it aborts: then the group is
// killed, and its end and the killer's awaited first.
func runCommand(command string, args []string, cwd, what string, ctx context.Context) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	//nolint:gosec // G204 (class c): the command is the app's npmCommand option (default npm), git or tar, run by Pi's install the same way; every argument after the app's own follows `--` where git or npm take a source's value.
	//portlint:allow ctxmapping explicit process-group cancel via configureCommandProcess and killCommandGroup
	child := exec.Command(command, args...)
	child.Dir = cwd
	// Never a prompt for credentials: an install runs unattended. GIT_TERMINAL_PROMPT stops only git's own prompt; ssh,
	// which git runs for ssh URLs, asks for a passphrase on the terminal itself unless in batch mode. A GIT_SSH_COMMAND
	// of the user's is kept: it may be needed to reach the host at all.
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if _, ok := os.LookupEnv("GIT_SSH_COMMAND"); !ok {
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	child.Env = env
	configureCommandProcess(child)

	// pig divergence (D267): Pi's `spawn` settles on the child's `close`, which waits for the end of its output, so a
	// process the install started that inherited the pipes (a daemon npm left behind) holds the install for as long as
	// it lives. Use an explicit pipe instead of passing output directly as an io.Writer to exec.Cmd: when Stdout/Stderr
	// are *os.File, exec.Cmd.Wait waits only for the command process itself and does not block indefinitely on internal
	// io.Copy goroutines if a detached grandchild inherited the pipe write end.
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	output := &tailBuffer{max: OutputTail}
	child.Stdout = pw
	child.Stderr = pw

	if err := child.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return err
	}
	_ = pw.Close()

	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(output, pr)
	}()

	killed := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(killed)
		killCommandTree(child)
	})

	err = child.Wait()
	if !stop() {
		<-killed
	}

	drainTimer := time.NewTimer(200 * time.Millisecond)
	select {
	case <-copied:
		drainTimer.Stop()
		_ = pr.Close()
	case <-drainTimer.C:
		_ = pr.Close()
		<-copied
	}

	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return err
	}
	code := "null"
	if exit.ExitCode() >= 0 {
		code = strconv.Itoa(exit.ExitCode())
	}
	trimmed := strings.TrimFunc(output.String(), func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
	return fmt.Errorf("%s failed (exit %s): %s", what, code, trimmed)
}
