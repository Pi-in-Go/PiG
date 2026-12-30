//go:build windows

package harness

import (
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type harnessProcGuard struct {
	grace time.Duration
	mu    sync.Mutex
	job   windows.Handle
	done  bool
}

func configureHarnessProcessTree(cmd *exec.Cmd, grace time.Duration) *harnessProcGuard {
	g := &harnessProcGuard{grace: grace}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	cmd.WaitDelay = grace + 250*time.Millisecond
	cmd.Cancel = func() error {
		g.mu.Lock()
		job := g.job
		g.mu.Unlock()
		if job != 0 {
			return windows.TerminateJobObject(job, 1)
		}
		if cmd.Process != nil {
			kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
			kill.SysProcAttr = &syscall.SysProcAttr{
				HideWindow:    true,
				CreationFlags: windows.CREATE_NO_WINDOW,
			}
			_ = kill.Run()
			return cmd.Process.Kill()
		}
		return nil
	}
	return g
}

func (g *harnessProcGuard) onStart(cmd *exec.Cmd) func() {
	if cmd != nil && cmd.Process != nil && cmd.Process.Pid > 0 {
		if job, err := createKillOnCloseJob(uint32(cmd.Process.Pid)); err == nil {
			g.mu.Lock()
			g.job = job
			g.mu.Unlock()
		}
	}
	return func() {
		g.mu.Lock()
		if !g.done {
			g.done = true
			if g.job != 0 {
				_ = windows.CloseHandle(g.job)
				g.job = 0
			}
		}
		g.mu.Unlock()
	}
}

func (g *harnessProcGuard) forceKillTree() {
	g.mu.Lock()
	job := g.job
	g.mu.Unlock()
	if job != 0 {
		_ = windows.TerminateJobObject(job, 1)
	}
}

func createKillOnCloseJob(pid uint32) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	defer func() { _ = windows.CloseHandle(proc) }()
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}
