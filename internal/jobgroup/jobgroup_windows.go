//go:build windows

// Package jobgroup holds a child process and every descendant it starts in a Windows job object, so a caller can ask whether any of them is still
// alive, and so may still hold the child's output pipe. The bash tool and extension.ExecCommand share it.
package jobgroup

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ntGetNextThread = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtGetNextThread")

const (
	statusSuccess      = 0
	maxSnapshotRetries = 5
)

// Jobs maps a child's *os.Process handle to the job object that holds its descendants.
var Jobs = new(sync.Map)

// Suspend makes cmd start suspended, so Attach can put the child in a job object before it runs and before it can start any descendant (Git for
// Windows' bin/bash.exe starts usr/bin/bash.exe at once).
func Suspend(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
}

// Attach puts the child, started by Suspend, in a job object so all its descendants join the job, then resumes it. A failure leaves the child
// without a job: MayHoldOutput then reports true. It reports whether it killed the child because resuming it failed.
func Attach(p *os.Process) (killed bool) {
	var procHandle windows.Handle
	defer func() {
		// A child left suspended would hang forever; kill it so the run fails instead.
		if !resume(procHandle, p.Pid) {
			_ = p.Kill()
			killed = true
		}
		if procHandle != 0 {
			_ = windows.CloseHandle(procHandle)
		}
	}()
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_INFORMATION, false, uint32(p.Pid))
	if err == nil {
		procHandle = h
	} else {
		h, err = windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.Pid))
		if err == nil {
			defer func() { _ = windows.CloseHandle(h) }()
		}
	}
	job, jobErr := windows.CreateJobObject(nil, nil)
	if jobErr != nil {
		return false
	}
	if err == nil {
		err = windows.AssignProcessToJobObject(job, h)
	}
	if err != nil {
		_ = windows.CloseHandle(job)
		return false
	}
	Jobs.Store(p, job)
	return false
}

// resume resumes the main thread of the suspended process (the only one a CREATE_SUSPENDED start creates) via O(1) NtGetNextThread, falling back to an
// OS-wide TH32CS_SNAPTHREAD snapshot only if NtGetNextThread fails. It reports whether it resumed a thread.
func resume(procHandle windows.Handle, pid int) bool {
	if resumeNextThread(procHandle) {
		return true
	}
	return resumeViaSnapshot(pid)
}

func resumeNextThread(procHandle windows.Handle) bool {
	if procHandle == 0 {
		return false
	}
	// Pin the output handle on the heap because LazyProc.Call takes uintptr arguments and does not prevent goroutine stack growth.
	threadHandle := new(windows.Handle)
	var pinner runtime.Pinner
	pinner.Pin(threadHandle)
	defer pinner.Unpin()
	r1, _, _ := ntGetNextThread.Call(
		uintptr(procHandle),
		0,
		uintptr(windows.THREAD_SUSPEND_RESUME),
		0,
		0,
		uintptr(unsafe.Pointer(threadHandle)), //nolint:gosec // G103: NtGetNextThread writes the new thread handle into the pinned threadHandle.
	)
	if uint32(r1) != statusSuccess || *threadHandle == 0 {
		return false
	}
	defer func() { _ = windows.CloseHandle(*threadHandle) }()
	_, err := windows.ResumeThread(*threadHandle)
	return err == nil
}

func resumeViaSnapshot(pid int) bool {
	var (
		snapshot windows.Handle
		err      error
	)
	for range maxSnapshotRetries {
		snapshot, err = windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_BAD_LENGTH) {
			return false
		}
	}
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(snapshot) }()
	resumed := false
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != uint32(pid) {
			continue
		}
		h, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if openErr != nil {
			continue
		}
		if _, resumeErr := windows.ResumeThread(h); resumeErr == nil {
			resumed = true
		}
		_ = windows.CloseHandle(h)
	}
	return resumed
}

// Release closes the job handle. Closing it does not kill the job.
func Release(p *os.Process) {
	if v, ok := Jobs.LoadAndDelete(p); ok {
		_ = windows.CloseHandle(v.(windows.Handle))
	}
}

// MayHoldOutput reports whether a process of the child's job is still alive, and so may still hold the output pipe. Every descendant joins the job
// and cannot break away (the job does not allow it), so an empty job means every write end is closed. Without a job it reports true.
func MayHoldOutput(p *os.Process) bool {
	v, ok := Jobs.Load(p)
	if !ok {
		return true
	}
	// The goroutine stack can move while the x/sys wrapper runs, before the system call, and the wrapper takes the buffer as a uintptr, so the buffer is pinned, which places it on the heap.
	info := new(basicAccounting)
	var pinner runtime.Pinner
	pinner.Pin(info)
	defer pinner.Unpin()
	if err := windows.QueryInformationJobObject(v.(windows.Handle), windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(info)), uint32(unsafe.Sizeof(*info)), nil); err != nil { //nolint:gosec // G103: QueryInformationJobObject fills the pinned JOBOBJECT_BASIC_ACCOUNTING_INFORMATION basicAccounting mirrors, and x/sys takes it as uintptr.
		return true
	}
	return info.ActiveProcesses != 0
}

// basicAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type basicAccounting struct {
	TotalUserTime, TotalKernelTime                     int64
	ThisPeriodTotalUserTime, ThisPeriodTotalKernelTime int64
	TotalPageFaultCount, TotalProcesses                uint32
	ActiveProcesses, TotalTerminatedProcesses          uint32
}
