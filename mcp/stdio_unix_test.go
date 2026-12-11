//go:build unix

package mcp_test

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/mcp"
)

// Ports packages/mcp/test/stdio.test.ts (skipIf win32: process groups and signals).

func TestStdioTransportKillsAServerThatIgnoresShutdownIncludingItsChildren(t *testing.T) {
	command, args, env := fixtureStdioOptions("stubborn-server")
	transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{Command: command, Args: args, Env: env, CloseTimeoutMs: 100})
	client := mcp.NewClient(mcp.ClientOptions{Name: "stdio-test", Version: "1.0.0"})
	if _, err := client.Connect(t.Context(), transport); err != nil {
		t.Fatal(err)
	}
	killGroupOnCleanup(t, transport.PID())
	pattern := regexp.MustCompile(`grandchild (\d+)`)
	grandchild := 0
	for i := 0; i < 100 && grandchild == 0; i++ {
		if match := pattern.FindStringSubmatch(transport.Stderr()); match != nil {
			grandchild, _ = strconv.Atoi(match[1])
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if grandchild == 0 {
		t.Fatal("no grandchild pid in stderr")
	}

	startedAt := time.Now()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(startedAt); elapsed >= 5*time.Second {
		t.Fatalf("close took %s", elapsed)
	}
	alive := true
	for i := 0; i < 100 && alive; i++ {
		if err := syscall.Kill(grandchild, 0); err != nil {
			alive = false
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if alive {
		t.Fatalf("grandchild %d is still running", grandchild)
	}
}

// Ports packages/mcp/test/stdio.test.ts "kills children still holding the pipes after the server process exited" (fixtures/exiting-parent-server.mjs; #11724).
func TestStdioTransportKillsChildrenStillHoldingThePipesAfterTheServerProcessExited(t *testing.T) {
	command, args, env := fixtureStdioOptions("exiting-parent-server")
	transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{Command: command, Args: args, Env: env, CloseTimeoutMs: 100})
	var closeEvents atomic.Int32
	transport.OnClose(func() { closeEvents.Add(1) })
	if err := transport.Start(); err != nil {
		t.Fatal(err)
	}
	killGroupOnCleanup(t, transport.PID())
	pattern := regexp.MustCompile(`helper (\d+)`)
	helper := 0
	for i := 0; i < 200 && helper == 0; i++ {
		if match := pattern.FindStringSubmatch(transport.Stderr()); match != nil {
			helper, _ = strconv.Atoi(match[1])
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if helper == 0 {
		t.Fatal("no helper pid in stderr")
	}
	t.Cleanup(func() { _ = syscall.Kill(helper, syscall.SIGKILL) })
	if !processAlive(helper) {
		t.Fatal("helper is not running before close")
	}

	if err := transport.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return !processAlive(helper) })
	if got := closeEvents.Load(); got != 1 {
		t.Fatalf("close events = %d, want 1", got)
	}
}

// Ports packages/mcp/test/stdio.test.ts "kills the children of a server that exited on its own, before any close" (fixtures/exiting-wrapper-server.mjs; 99b4e678e).
func TestStdioTransportKillsTheChildrenOfAServerThatExitedOnItsOwnBeforeAnyClose(t *testing.T) {
	command, args, env := fixtureStdioOptions("exiting-wrapper-server")
	transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{Command: command, Args: args, Env: env})
	var closed atomic.Bool
	transport.OnClose(func() { closed.Store(true) })
	if err := transport.Start(); err != nil {
		t.Fatal(err)
	}
	killGroupOnCleanup(t, transport.PID())
	pattern := regexp.MustCompile(`helper (\d+)`)
	helper := 0
	for i := 0; i < 200 && helper == 0; i++ {
		if match := pattern.FindStringSubmatch(transport.Stderr()); match != nil {
			helper, _ = strconv.Atoi(match[1])
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if helper == 0 {
		t.Fatal("no helper pid in stderr")
	}
	t.Cleanup(func() { _ = syscall.Kill(helper, syscall.SIGKILL) })

	waitFor(t, closed.Load)
	waitFor(t, func() bool { return !processAlive(helper) })
}

func connectFixture(t *testing.T, name string, closeTimeoutMs int) (*mcp.Client, *mcp.StdioTransport) {
	t.Helper()
	command, args, env := fixtureStdioOptions(name)
	transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{Command: command, Args: args, Env: env, CloseTimeoutMs: closeTimeoutMs})
	client := mcp.NewClient(mcp.ClientOptions{Name: "stdio-test", Version: "1.0.0"})
	if _, err := client.Connect(t.Context(), transport); err != nil {
		t.Fatal(err)
	}
	killGroupOnCleanup(t, transport.PID())
	return client, transport
}

// killGroupOnCleanup kills the server's process group when the test ends. The fixtures ignore stdin EOF or SIGTERM, or leave a child that sleeps forever, so a test that fails before the transport's close stages run would otherwise leave them running after go test exits. The assertions still rest on the transport alone: the cleanup runs after them.
func killGroupOnCleanup(t *testing.T, pid int) {
	t.Helper()
	if pid <= 0 {
		t.Fatalf("server pid = %d", pid)
	}
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
}

func processAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitProcessGone(t *testing.T, pid int) {
	t.Helper()
	for range 100 {
		if !processAlive(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("process %d is still running", pid)
}

// Regression: a server that exits when stdin closes must not leave its
// children behind. Stdio shutdown sends SIGTERM to the group once the server
// has exited (stdio.ts close(): the `close` handler), which is the only stage
// that reaches a child that obeys SIGTERM here.
func TestStdioTransportTerminatesTheChildrenOfAServerThatExitsOnStdinClose(t *testing.T) {
	client, transport := connectFixture(t, "leaky-server", 5_000)
	pattern := regexp.MustCompile(`child (\d+)`)
	child := 0
	for range 100 {
		if match := pattern.FindStringSubmatch(transport.Stderr()); match != nil {
			child, _ = strconv.Atoi(match[1])
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if child == 0 {
		t.Fatal("no child pid in stderr")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	waitProcessGone(t, child)
}

// Regression: SIGTERM follows the grace period, so a server that ignores
// stdin EOF but obeys SIGTERM exits long before the SIGKILL stage.
func TestStdioTransportSendsSIGTERMAfterTheStdinGracePeriod(t *testing.T) {
	client, transport := connectFixture(t, "term-server", 10_000)
	pid := transport.PID()
	startedAt := time.Now()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(startedAt); elapsed >= 5*time.Second {
		t.Fatalf("close took %s; SIGTERM did not follow the 500ms grace period", elapsed)
	}
	waitProcessGone(t, pid)
}

func detachHelperCmd(cmd *exec.Cmd, windowsOnly bool) {
	if windowsOnly {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// Ports packages/mcp/test/stdio.test.ts "finishes closing at the deadline when an unreachable helper keeps the pipes open" (#12979).
func TestStdioTransportFinishesClosingAtTheDeadlineWhenAnUnreachableHelperKeepsThePipesOpen(t *testing.T) {
	command, args, env := fixtureStdioOptions("escaping-launcher-server")
	transport := mcp.NewStdioTransport(mcp.StdioTransportOptions{Command: command, Args: args, Env: env, CloseTimeoutMs: 100})
	var closeEvents atomic.Int32
	transport.OnClose(func() { closeEvents.Add(1) })
	if err := transport.Start(); err != nil {
		t.Fatal(err)
	}
	killGroupOnCleanup(t, transport.PID())
	pattern := regexp.MustCompile(`helper (\d+)`)
	helper := 0
	for i := 0; i < 200 && helper == 0; i++ {
		if match := pattern.FindStringSubmatch(transport.Stderr()); match != nil {
			helper, _ = strconv.Atoi(match[1])
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if helper == 0 {
		t.Fatal("no helper pid in stderr")
	}
	t.Cleanup(func() { _ = syscall.Kill(helper, syscall.SIGKILL) })

	startedAt := time.Now()
	done := make(chan error, 1)
	go func() { done <- transport.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Close() did not finish within 3s")
	}
	// The deadline: the stdin grace (capped at CloseTimeoutMs) plus CloseTimeoutMs.
	if elapsed := time.Since(startedAt); elapsed < 200*time.Millisecond || elapsed >= time.Second {
		t.Fatalf("close took %s, want ~200ms (<1s)", elapsed)
	}
	if got := closeEvents.Load(); got != 1 {
		t.Fatalf("close events = %d, want 1", got)
	}
	if !processAlive(helper) {
		t.Fatalf("helper %d exited, want unreachable helper still alive", helper)
	}
}

// Ports packages/mcp/test/stdio.test.ts "kills the server's tree when the host exits without closing it" (#12980).
func TestStdioTransportKillsTheServersTreeWhenTheHostExitsWithoutClosingIt(t *testing.T) {
	command, args, env := fixtureStdioOptions("exiting-host")
	cmd := exec.Command(command, args...)
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("exiting-host failed: %v", err)
	}
	match := regexp.MustCompile(`helper (\d+)`).FindSubmatch(output)
	if match == nil {
		t.Fatalf("no helper pid in output %q", output)
	}
	helper, _ := strconv.Atoi(string(match[1]))
	if helper <= 0 {
		t.Fatalf("invalid helper pid %d", helper)
	}
	t.Cleanup(func() { _ = syscall.Kill(helper, syscall.SIGKILL) })
	waitProcessGone(t, helper)
}
