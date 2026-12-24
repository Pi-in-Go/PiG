package ssh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// ForegroundOptions keep a ControlMaster process in the foreground under the PID the server owns.
// Upstream: apps/p4/plugins/ssh/master.ts:18-31 (`FOREGROUND_OPTIONS`).
var ForegroundOptions = []string{
	"-o", "IgnoreUnknown=ForkAfterAuthentication,StdinNull,SessionType",
	"-o", "ControlPersist=no",
	"-o", "ForkAfterAuthentication=no",
	"-o", "ExitOnForwardFailure=yes",
	"-o", "StdinNull=no",
	"-o", "SessionType=none",
}

// PasswordOptions let a master sign in via askpass, before the route file's NO_SIGN_IN options.
// Upstream: apps/p4/plugins/ssh/master.ts:37-50 (`PASSWORD_OPTIONS`).
var PasswordOptions = []string{
	"-o", "BatchMode=no",
	"-o", "PreferredAuthentications=keyboard-interactive,password",
	"-o", "KbdInteractiveAuthentication=yes",
	"-o", "PasswordAuthentication=yes",
	"-o", "PubkeyAuthentication=no",
	"-o", "NumberOfPasswordPrompts=1",
}

// PasswordAsks is the askpass grant budget for a master sign-in: once per auth method.
// Upstream: apps/p4/plugins/ssh/master.ts:56 (`PASSWORD_ASKS`).
const PasswordAsks = 2

const masterStartTimeout = 30 * time.Second

// MasterError indicates a master connection failed to come up, carrying ssh's diagnostics.
// Upstream: apps/p4/plugins/ssh/master.ts:159 (`MasterError`).
type MasterError struct {
	Msg string
}

func (e *MasterError) Error() string { return e.Msg }

// MasterBackgroundedError indicates ssh exited 0 before creating its control socket.
// Upstream: apps/p4/plugins/ssh/master.ts:162 (`MasterBackgrounded`).
type MasterBackgroundedError struct {
	MasterError
}

// Master represents a running foreground SSH ControlMaster connection.
// Upstream: apps/p4/plugins/ssh/master.ts:62-68 (`Master`).
type Master struct {
	ControlPath string
	PID         int
	cmd         *exec.Cmd
	exited      chan struct{}
	closeOnce   sync.Once
}

// Exited returns a channel closed once the master process has exited.
func (m *Master) Exited() <-chan struct{} {
	return m.exited
}

// Alive reports whether the master process has not exited yet.
func (m *Master) Alive() bool {
	select {
	case <-m.exited:
		return false
	default:
		return true
	}
}

// Close terminates the master process and waits until it exits.
func (m *Master) Close() error {
	m.closeOnce.Do(func() {
		if m.cmd != nil && m.cmd.Process != nil {
			_ = terminateProcess(m.PID)
			select {
			case <-m.exited:
			case <-time.After(2 * time.Second):
				_ = m.cmd.Process.Kill()
				<-m.exited
			}
		}
	})
	<-m.exited
	return nil
}

// MasterArguments returns the argv for a foreground password ControlMaster connection.
// Upstream: apps/p4/plugins/ssh/master.ts:154-156 (`masterArguments`).
func MasterArguments(target PiEnvTarget, controlPath string) ([]string, error) {
	t := target
	t.ControlPath = controlPath
	base, err := SSHArguments(t, true, t.KnownHostsFile)
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, 2+len(ForegroundOptions)+len(PasswordOptions)+len(base))
	args = append(args, "-M", "-N")
	args = append(args, ForegroundOptions...)
	args = append(args, PasswordOptions...)
	args = append(args, base...)
	return args, nil
}

// StartMaster spawns a foreground ControlMaster connection to target at controlPath using askpass.
// own(pid) is called immediately after spawn (e.g. to write a pid file); if own returns an error,
// the master is killed immediately. Resolves only after `ssh -O check` confirms the live master.
// Upstream: apps/p4/plugins/ssh/master.ts:81-133 (`startMaster`).
func StartMaster(
	ctx context.Context,
	target PiEnvTarget,
	controlPath string,
	askpass AskpassEnv,
	own func(pid int) error,
) (*Master, error) {
	args, err := MasterArguments(target, controlPath)
	if err != nil {
		return nil, &MasterError{Msg: err.Error()}
	}
	sshBin := target.SSH
	if sshBin == "" {
		sshBin = "ssh"
	}

	cmd := exec.Command(sshBin, args...)
	cmd.Env = mergeEnv(nil, askpass)
	var stderrBuf lockedBuffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, &MasterError{Msg: err.Error()}
	}

	pid := cmd.Process.Pid
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		close(exited)
	}()

	m := &Master{
		ControlPath: controlPath,
		PID:         pid,
		cmd:         cmd,
		exited:      exited,
	}

	fail := func(err error) (*Master, error) {
		_ = m.Close()
		return nil, err
	}

	if own != nil {
		if err := own(pid); err != nil {
			return fail(err)
		}
	}

	deadline := time.Now().Add(masterStartTimeout)
	for {
		select {
		case <-ctx.Done():
			return fail(&MasterError{Msg: ctx.Err().Error()})
		case <-exited:
			diag := strings.TrimSpace(stderrBuf.String())
			if waitErr == nil {
				return fail(&MasterBackgroundedError{MasterError: MasterError{Msg: diag}})
			}
			if diag == "" {
				var ee *exec.ExitError
				if errors.As(waitErr, &ee) {
					diag = fmt.Sprintf("ssh exited %d", ee.ExitCode())
				} else {
					diag = waitErr.Error()
				}
			}
			return fail(&MasterError{Msg: diag})
		default:
		}
		if _, err := os.Stat(controlPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fail(&MasterError{Msg: fmt.Sprintf("no sign-in within 30 s: %s", strings.TrimSpace(stderrBuf.String()))})
		}
		time.Sleep(20 * time.Millisecond)
	}

	if err := checkMaster(ctx, target, controlPath); err != nil {
		return fail(err)
	}
	return m, nil
}

func checkMaster(ctx context.Context, target PiEnvTarget, controlPath string) error {
	t := target
	t.ControlPath = controlPath
	base, err := SSHArguments(t, true, t.KnownHostsFile)
	if err != nil {
		return &MasterError{Msg: err.Error()}
	}
	sshBin := target.SSH
	if sshBin == "" {
		sshBin = "ssh"
	}
	args := append([]string{"-O", "check"}, base...)
	cmd := exec.CommandContext(ctx, sshBin, args...)
	cmd.WaitDelay = pipeGrace
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		diag := strings.TrimSpace(stderr.String())
		if diag == "" {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				diag = fmt.Sprintf("ssh -O check exited %d", ee.ExitCode())
			} else {
				diag = err.Error()
			}
		}
		return &MasterError{Msg: diag}
	}
	return nil
}
