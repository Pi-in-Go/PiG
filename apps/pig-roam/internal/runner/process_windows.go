//go:build windows

package runner

import (
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// windowsManagedKillExitCode is a customer-defined NTSTATUS error code passed to
// TerminateJobObject so processExitStatus can distinguish an owned KillGroup
// termination from a worker's own non-zero exit code (such as code 1).
const windowsManagedKillExitCode uint32 = 0xE0000101

type osProcessTree struct {
	mu     sync.Mutex
	pid    int
	job    windows.Handle
	killed bool
	closed bool
}

func detachCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
}

func captureProcessTree(cmd *exec.Cmd) (*osProcessTree, error) {
	if cmd == nil || cmd.Process == nil {
		return nil, nil
	}
	pid := cmd.Process.Pid
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return &osProcessTree{pid: pid}, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return &osProcessTree{pid: pid}, err
	}
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		_ = windows.CloseHandle(job)
		return &osProcessTree{pid: pid}, err
	}
	defer func() { _ = windows.CloseHandle(proc) }()
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return &osProcessTree{pid: pid}, err
	}
	return &osProcessTree{pid: pid, job: job}, nil
}

func (t *osProcessTree) kill() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	if t.job != 0 {
		if err := windows.TerminateJobObject(t.job, windowsManagedKillExitCode); err == nil {
			t.killed = true
		}
		t.mu.Unlock()
		return
	}
	pid := t.pid
	t.mu.Unlock()
	if pid > 0 {
		kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
		kill.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: windows.CREATE_NO_WINDOW,
		}
		_ = kill.Run()
	}
}

func (t *osProcessTree) confirmedKill(exitCode uint32) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.killed && exitCode == windowsManagedKillExitCode
}

func (t *osProcessTree) close() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	if t.job != 0 {
		_ = windows.CloseHandle(t.job)
		t.job = 0
	}
}

func (t *osProcessTree) exitStatus(state *os.ProcessState, _ error) (int, string) {
	if state == nil {
		return -1, ""
	}
	code := state.ExitCode()
	var rawCode uint32
	if ws, ok := state.Sys().(syscall.WaitStatus); ok {
		rawCode = ws.ExitCode
	} else {
		rawCode = uint32(code)
	}
	if t != nil && t.confirmedKill(rawCode) {
		return -1, "SIGKILL"
	}
	return code, ""
}
