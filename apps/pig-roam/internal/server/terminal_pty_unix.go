//go:build !windows

package server

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const ptySupported = true

type ptyHandle struct {
	master *os.File
	cmd    *exec.Cmd
	shell  string
}

func startPTY(cwd string, env []string, cols, rows int) (*ptyHandle, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}

	master, slave, err := openPTY()
	if err != nil {
		return nil, fmt.Errorf("open pty: %w", err)
	}

	_ = setPTYSize(master, cols, rows)

	shell := defaultShell()
	cmd := exec.Command(shell)
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
	}

	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, fmt.Errorf("start shell: %w", err)
	}
	_ = slave.Close()

	return &ptyHandle{master: master, cmd: cmd, shell: shell}, nil
}

func defaultShell() string {
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" && filepath.IsAbs(sh) {
		if info, err := os.Stat(sh); err == nil && !info.IsDir() {
			return sh
		}
	}
	if _, err := os.Stat("/bin/sh"); err == nil {
		return "/bin/sh"
	}
	return "sh"
}

func (p *ptyHandle) Read(b []byte) (int, error) {
	return p.master.Read(b)
}

func (p *ptyHandle) Write(b []byte) (int, error) {
	return p.master.Write(b)
}

func (p *ptyHandle) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 || cols > 1000 || rows > 500 {
		return errors.New("invalid terminal dimensions")
	}
	return setPTYSize(p.master, cols, rows)
}

// A foreground process group other than the shell is a running job.
// Ask rather than silently kill when the tty cannot be queried.
func (p *ptyHandle) busy() bool {
	raw, err := p.master.SyscallConn()
	if err != nil {
		return true
	}
	busy := true
	err = raw.Control(func(fd uintptr) {
		var group int
		var ioctlErr error
		for {
			group, ioctlErr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP)
			if errors.Is(ioctlErr, unix.EINTR) {
				continue
			}
			break
		}
		busy = ioctlErr != nil || group != p.cmd.Process.Pid
	})
	return err != nil || busy
}

func (p *ptyHandle) Close() error {
	if p.cmd != nil && p.cmd.Process != nil {
		pid := p.cmd.Process.Pid
		if pid > 0 {
			// Send SIGTERM to the process group created by Setsid first, then escalate to SIGKILL.
			if err := syscall.Kill(-pid, syscall.SIGTERM); err != syscall.ESRCH {
				deadline := time.Now().Add(150 * time.Millisecond)
				for time.Now().Before(deadline) {
					if syscall.Kill(-pid, 0) == syscall.ESRCH {
						break
					}
					time.Sleep(15 * time.Millisecond)
				}
				_ = syscall.Kill(-pid, syscall.SIGKILL)
			}
		}
		_ = p.cmd.Process.Kill()
	}
	var err error
	if p.master != nil {
		err = p.master.Close()
	}
	if p.cmd != nil {
		_ = p.cmd.Wait()
	}
	return err
}

func setPTYSize(master *os.File, cols, rows int) error {
	ws := &unix.Winsize{
		Row: uint16(rows),
		Col: uint16(cols),
	}
	raw, err := master.SyscallConn()
	if err != nil {
		return err
	}
	var resizeErr error
	if err := raw.Control(func(fd uintptr) {
		for {
			resizeErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, ws)
			if errors.Is(resizeErr, unix.EINTR) {
				continue
			}
			break
		}
	}); err != nil {
		return err
	}
	return resizeErr
}

func openPTY() (*os.File, *os.File, error) {
	// Let os.NewFile register the master with the poller so closing it
	// interrupts both pumps even when a child retains the slave.
	masterFD, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	master := os.NewFile(uintptr(masterFD), "/dev/ptmx")

	slaveName, err := ptsname(masterFD)
	if err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	if err := grantAndUnlockPT(masterFD); err != nil {
		_ = master.Close()
		return nil, nil, err
	}

	slaveFD, err := unix.Open(slaveName, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = master.Close()
		return nil, nil, err
	}
	slave := os.NewFile(uintptr(slaveFD), slaveName)
	return master, slave, nil
}
