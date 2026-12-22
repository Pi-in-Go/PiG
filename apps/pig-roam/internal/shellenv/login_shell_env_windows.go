//go:build windows

package shellenv

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
)

func accountShell() string {
	return ""
}

// RunShellOS runs file with args in cwd with env, stdin closed, and bounded timeout/output.
// Upstream: apps/p4/plugins/shell-env/login-shell-env.ts:303-345.
func RunShellOS(ctx context.Context, file string, args []string, env map[string]string, cwd string) (ShellOutput, error) {
	cleanFile, cleanArgs, cleanEnv, cleanCwd, err := sanitizeExecInputs(file, args, env, cwd)
	if err != nil {
		return ShellOutput{}, err
	}

	runCtx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()

	cmd := exec.Command(cleanFile, cleanArgs...)
	cmd.Env = cleanEnv
	if cleanCwd != "" {
		cmd.Dir = cleanCwd
	}
	cmd.Stdin = nil
	cmd.WaitDelay = ReadTimeout // Bounds Wait when a process the shell left behind holds its output.
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	var killOnce sync.Once
	killProc := func() {
		killOnce.Do(func() {
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
		})
	}

	stdoutBuf := &boundedBuffer{limit: MaxOutputBytes, onCap: killProc}
	stderrBuf := &boundedBuffer{limit: MaxOutputBytes, onCap: killProc}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		return ShellOutput{}, errors.New("shell-env: the login shell could not start")
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var waitErr error
	var timedOut bool
	select {
	case waitErr = <-done:
	case <-runCtx.Done():
		timedOut = errors.Is(runCtx.Err(), context.DeadlineExceeded)
		killProc()
		// A daemon outside the shell's process group survives the kill and may keep the pipes open: do not wait for it.
		select {
		case waitErr = <-done:
		case <-time.After(250 * time.Millisecond):
		}
	}

	if stdoutBuf.overflowed() || stderrBuf.overflowed() {
		return ShellOutput{}, errors.New("shell-env: the login shell printed too much")
	}
	if timedOut {
		return ShellOutput{}, errors.New("shell-env: the login shell took too long")
	}
	if ctx.Err() != nil {
		return ShellOutput{}, ctx.Err()
	}

	var codePtr *int
	if waitErr == nil {
		c := 0
		codePtr = &c
	} else {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			c := exitErr.ExitCode()
			codePtr = &c
		} else {
			c := 1
			codePtr = &c
		}
	}

	return ShellOutput{
		Code:   codePtr,
		Stdout: stdoutBuf.Bytes(),
		Stderr: stderrBuf.Bytes(),
	}, nil
}

func errnoCodeFromError(err error) string {
	if err == nil {
		return "EUNKNOWN"
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return "ENOENT"
	}
	if errors.Is(err, os.ErrPermission) {
		return "EACCES"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return "ERRNO_" + strconv.Itoa(int(errno))
	}
	return "EUNKNOWN"
}
