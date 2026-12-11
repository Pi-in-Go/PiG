//go:build windows

package mcp

import (
	"context"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/Pi-in-Go/PiG/internal/nodespawn"
)

// Ports packages/mcp/src/transports/stdio.ts (killProcessTree: taskkill /T /F; no process groups on win32)

//portlint:allow ctxbackground the server runs until the transport's Close ends it (stdio.go Start sets cmd.Cancel = nil), so no caller context bounds it
func bgContext() context.Context { return context.Background() }

// setStdioProcAttr keeps the attributes crossspawn set: they hold the cmd.exe
// command line that runs a .cmd shim or a command PATH does not resolve.
func setStdioProcAttr(*exec.Cmd) {}

var (
	liveMu      sync.Mutex
	liveServers = map[int]struct{}{}
)

func trackProcessGroup(pid int) {
	liveMu.Lock()
	liveServers[pid] = struct{}{}
	liveMu.Unlock()
}

func untrackProcessGroup(pid int) {
	liveMu.Lock()
	delete(liveServers, pid)
	liveMu.Unlock()
}

// KillLiveProcessGroups synchronously kills the process trees of every stdio
// server still running on Windows when the host exits without closing them
// (upstream's process "exit" hook, #12980).
func KillLiveProcessGroups() {
	liveMu.Lock()
	pids := make([]int, 0, len(liveServers))
	for pid := range liveServers {
		pids = append(pids, pid)
	}
	liveMu.Unlock()
	if len(pids) == 0 {
		return
	}
	args := make([]string, 0, 2+2*len(pids))
	args = append(args, "/F", "/T")
	for _, pid := range pids {
		args = append(args, "/PID", strconv.Itoa(pid))
	}
	ctx, cancel := context.WithTimeout(bgContext(), 2*time.Second)
	defer cancel()
	//nolint:gosec // G204 (class a): program is the literal taskkill; args are fixed /F /T plus /PID entries for MCP server processes PiG started.
	kill := exec.CommandContext(ctx, "taskkill", args...)
	nodespawn.HideWindow(kill, nodespawn.Ignore, nodespawn.Ignore, nodespawn.Ignore)
	_ = kill.Run()
}

// killProcessGroupOnExit does nothing on Windows: servers are not started in
// process groups there.
func killProcessGroupOnExit(*exec.Cmd, <-chan struct{}) {}

// killProcessTree ends the server and its children. Windows has no graceful
// signals, and cross-spawn runs `.cmd` shims through cmd.exe; killing only
// that would leave the server running. A server that exited is left alone
// (upstream: `if (child.exitCode !== null) return`); exited closes after
// cmd.Wait, whose ProcessState another goroutine must not read meanwhile.
func killProcessTree(cmd *exec.Cmd, exited <-chan struct{}, _ bool) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	select {
	case <-exited:
		return
	default:
	}
	//nolint:gosec // G204 (class a): program is the literal taskkill; args are fixed /T /F plus the pid of the MCP server process PiG started.
	kill := exec.Command("taskkill", "/pid", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
	nodespawn.HideWindow(kill, nodespawn.Ignore, nodespawn.Ignore, nodespawn.Ignore)
	_ = kill.Start()
	//portlint:allow golifetime reaps taskkill; it returns when taskkill exits
	go func() { _ = kill.Wait() }()
}
