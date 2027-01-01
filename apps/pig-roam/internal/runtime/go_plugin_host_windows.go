// SPDX-License-Identifier: MIT
//go:build windows

package runtime

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const goPluginDefaultBinaryName = "pig-roam-plugin.exe"

var goPluginNtResumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

type goPluginProcessTree struct {
	mu      sync.Mutex
	process *os.Process
	job     windows.Handle
	closed  bool
}

func configureGoPluginBuildCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 250 * time.Millisecond
	}
}

func startGoPluginProcess(cmd *exec.Cmd, waitDelay time.Duration) (*goPluginProcessTree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	info := new(windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION)
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	var pinner runtime.Pinner
	pinner.Pin(info)
	_, err = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(info)),
		uint32(unsafe.Sizeof(*info)),
	)
	pinner.Unpin()
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}

	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED
	if waitDelay > 0 {
		cmd.WaitDelay = waitDelay
	}

	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}

	processHandle, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_SUSPEND_RESUME,
		false,
		uint32(cmd.Process.Pid),
	)
	if err == nil {
		err = windows.AssignProcessToJobObject(job, processHandle)
	}
	if err == nil {
		status, _, _ := goPluginNtResumeProcess.Call(uintptr(processHandle))
		if status != 0 {
			err = windows.NTStatus(status)
		}
	}
	if processHandle != 0 {
		_ = windows.CloseHandle(processHandle)
	}
	if err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = windows.CloseHandle(job)
		return nil, err
	}

	return &goPluginProcessTree{
		process: cmd.Process,
		job:     job,
	}, nil
}

func (t *goPluginProcessTree) Kill() error {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job != 0 {
		err := windows.TerminateJobObject(t.job, 1)
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) && t.process != nil {
			err = t.process.Kill()
		}
		_ = windows.CloseHandle(t.job)
		t.job = 0
		t.closed = true
		t.process = nil
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return err
	}
	if !t.closed && t.process != nil {
		proc := t.process
		t.closed = true
		t.process = nil
		err := proc.Kill()
		if errors.Is(err, os.ErrProcessDone) {
			return nil
		}
		return err
	}
	return nil
}

func (t *goPluginProcessTree) WaitAndCleanup(cmd *exec.Cmd) error {
	waitErr := cmd.Wait()
	if t == nil {
		return waitErr
	}
	t.mu.Lock()
	if t.job != 0 {
		_ = windows.TerminateJobObject(t.job, 1)
		_ = windows.CloseHandle(t.job)
		t.job = 0
	}
	t.closed = true
	t.process = nil
	t.mu.Unlock()
	return waitErr
}

func (t *goPluginProcessTree) Release() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job != 0 {
		_ = windows.TerminateJobObject(t.job, 1)
		_ = windows.CloseHandle(t.job)
		t.job = 0
	}
	t.closed = true
	t.process = nil
}
