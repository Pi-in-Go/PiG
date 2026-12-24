//go:build !windows

package shellenv

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func accountShell() string {
	u, err := user.Current()
	if err != nil || u.Uid == "" {
		return ""
	}
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return ""
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) >= 7 && (fields[2] == u.Uid || fields[0] == u.Username) {
			return strings.TrimSpace(fields[6])
		}
	}
	return ""
}

// RunShellOS runs file with args in cwd with env, stdin closed, in its own POSIX
// process group so timeout/cancellation kills any grandchildren started by shell startup files.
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
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	var killOnce sync.Once
	killGroup := func() {
		killOnce.Do(func() {
			if cmd.Process != nil {
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		})
	}

	stdoutBuf := &boundedBuffer{limit: MaxOutputBytes, onCap: killGroup}
	stderrBuf := &boundedBuffer{limit: MaxOutputBytes, onCap: killGroup}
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
		killGroup()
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
			status, ok := exitErr.Sys().(syscall.WaitStatus)
			if !ok || !status.Signaled() {
				c := exitErr.ExitCode()
				codePtr = &c
			}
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
		switch errno {
		case syscall.ENOENT:
			return "ENOENT"
		case syscall.ENOTDIR:
			return "ENOTDIR"
		case syscall.EACCES:
			return "EACCES"
		case syscall.EPERM:
			return "EPERM"
		case syscall.EMFILE:
			return "EMFILE"
		case syscall.ENFILE:
			return "ENFILE"
		case syscall.ENOSPC:
			return "ENOSPC"
		default:
			return "ERRNO_" + strconv.Itoa(int(errno))
		}
	}
	return "EUNKNOWN"
}
