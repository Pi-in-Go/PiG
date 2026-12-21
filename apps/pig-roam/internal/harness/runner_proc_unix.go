//go:build !windows

package harness

import (
	"os/exec"
	"sync"
	"syscall"
	"time"
)

type harnessProcGuard struct {
	grace  time.Duration
	mu     sync.Mutex
	pid    int
	done   bool
	timer  *time.Timer
	exited chan struct{}
}

func configureHarnessProcessTree(cmd *exec.Cmd, grace time.Duration) *harnessProcGuard {
	g := &harnessProcGuard{
		grace:  grace,
		exited: make(chan struct{}),
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = grace + 250*time.Millisecond
	cmd.Cancel = func() error {
		g.mu.Lock()
		pid := g.pid
		if pid <= 0 && cmd.Process != nil {
			pid = cmd.Process.Pid
		}
		alreadyDone := g.done
		if pid > 0 && !alreadyDone && g.timer == nil {
			g.timer = time.AfterFunc(g.grace, func() {
				g.mu.Lock()
				stopped := g.done
				g.mu.Unlock()
				if !stopped {
					_ = syscall.Kill(-pid, syscall.SIGKILL)
				}
			})
		}
		g.mu.Unlock()
		if pid <= 0 {
			return nil
		}
		// Send SIGTERM to the entire process group first so harnesses like PiG
		// (print_mode.go) can run disposeRuntime() and save their session.
		err := syscall.Kill(-pid, syscall.SIGTERM)
		if err == syscall.ESRCH {
			return nil
		}
		return err
	}
	return g
}

func (g *harnessProcGuard) onStart(cmd *exec.Cmd) func() {
	if cmd != nil && cmd.Process != nil {
		g.mu.Lock()
		g.pid = cmd.Process.Pid
		g.mu.Unlock()
	}
	return func() {
		g.mu.Lock()
		if !g.done {
			g.done = true
			if g.timer != nil {
				g.timer.Stop()
				g.timer = nil
			}
			close(g.exited)
		}
		g.mu.Unlock()
	}
}

func (g *harnessProcGuard) forceKillTree() {
	g.mu.Lock()
	pid := g.pid
	g.mu.Unlock()
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}
