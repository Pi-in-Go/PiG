// SPDX-License-Identifier: MIT
//go:build windows

package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"golang.org/x/sys/windows"
)

const (
	winWorkerHelperFlag    = "--pig-roam-win-worker-helper"
	winWorkerModeNormal    = "normal"
	winWorkerModeForced    = "forced"
	winWorkerModeFailClose = "fail-close"
)

func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == winWorkerHelperFlag {
		os.Exit(runWinWorkerHelper(os.Args[2:]))
	}
	os.Exit(m.Run())
}

func runWinWorkerHelper(args []string) int {
	if len(args) < 1 {
		return 2
	}
	switch args[0] {
	case "exit1":
		if _, err := fmt.Fprintln(os.Stdout, "ready"); err != nil {
			return 24
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		return 1
	case "worker":
		if len(args) < 3 {
			return 2
		}
		return runWinWorkerParentHelper(args[1], args[2])
	case "child":
		if len(args) < 2 {
			return 2
		}
		return runWinWorkerChildHelper(args[1])
	default:
		return 2
	}
}

func runWinWorkerParentHelper(mode, addr string) int {
	dec := json.NewDecoder(os.Stdin)
	var startMsg ToWorker
	if err := dec.Decode(&startMsg); err != nil {
		return 10
	}
	if startMsg.Kind != ToWorkerStart {
		return 11
	}

	exePath, err := os.Executable()
	if err != nil {
		return 12
	}
	childCmd := exec.Command(exePath, winWorkerHelperFlag, "child", addr)
	childCmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	childStdin, err := childCmd.StdinPipe()
	if err != nil {
		return 13
	}
	childStdout, err := childCmd.StdoutPipe()
	if err != nil {
		_ = childStdin.Close()
		return 14
	}
	if err := childCmd.Start(); err != nil {
		_ = childStdin.Close()
		return 15
	}

	line, err := bufio.NewReader(childStdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "ready" {
		_ = childStdin.Close()
		_ = childCmd.Process.Kill()
		_ = childCmd.Wait()
		return 16
	}

	if _, err := fmt.Fprintln(os.Stdout, `{"kind":"ready"}`); err != nil {
		_ = childStdin.Close()
		_ = childCmd.Process.Kill()
		_ = childCmd.Wait()
		return 17
	}

	for {
		var msg ToWorker
		if err := dec.Decode(&msg); err != nil {
			_ = childStdin.Close()
			_ = childCmd.Wait()
			return 0
		}
		if msg.Kind == ToWorkerShutdown {
			switch mode {
			case winWorkerModeNormal:
				_ = childStdin.Close()
				if err := childCmd.Wait(); err != nil {
					return 18
				}
				return 0
			case winWorkerModeFailClose:
				_ = childStdin.Close()
				_ = childCmd.Wait()
				return 1
			}
		}
	}
}

func runWinWorkerChildHelper(addr string) int {
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return 20
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := fmt.Fprintf(conn, "%d\n", os.Getpid()); err != nil {
		return 21
	}
	ack, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || strings.TrimSpace(ack) != "ack" {
		return 22
	}
	_ = conn.Close()

	if _, err := fmt.Fprintln(os.Stdout, "ready"); err != nil {
		return 23
	}

	_, _ = io.Copy(io.Discard, os.Stdin)
	return 0
}

func openTestProcessHandle(pid int) (windows.Handle, error) {
	const access = windows.SYNCHRONIZE | windows.PROCESS_TERMINATE | windows.PROCESS_QUERY_LIMITED_INFORMATION
	return windows.OpenProcess(access, false, uint32(pid))
}

func cleanupTestProcessHandle(handle windows.Handle) {
	if handle == 0 || handle == windows.InvalidHandle {
		return
	}
	defer func() { _ = windows.CloseHandle(handle) }()
	event, err := windows.WaitForSingleObject(handle, 0)
	if err == nil && event == uint32(windows.WAIT_TIMEOUT) {
		_ = windows.TerminateProcess(handle, 1)
		_, _ = windows.WaitForSingleObject(handle, 2000)
	}
}

func assertProcessHandleAlive(t *testing.T, handle windows.Handle, label string) {
	t.Helper()
	event, err := windows.WaitForSingleObject(handle, 0)
	if err != nil {
		t.Fatalf("WaitForSingleObject(%s, 0) failed: %v", label, err)
	}
	if event != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("expected %s to be alive, wait event=%d", label, event)
	}
}

func waitProcessHandleGone(t *testing.T, handle windows.Handle, label string, timeout time.Duration) uint32 {
	t.Helper()
	ms := uint32(timeout.Milliseconds())
	if ms == 0 {
		ms = 1
	}
	event, err := windows.WaitForSingleObject(handle, ms)
	if err != nil {
		t.Fatalf("WaitForSingleObject(%s) failed: %v", label, err)
	}
	if event != windows.WAIT_OBJECT_0 {
		t.Fatalf("%s handle still alive after %v (wait event=%d)", label, timeout, event)
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil {
		t.Fatalf("GetExitCodeProcess(%s) failed: %v", label, err)
	}
	return exitCode
}

func TestWorkerProcessStopKillsParentAndStuckChildSubprocess(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() failed: %v", err)
	}

	for _, tc := range []struct {
		name               string
		mode               string
		graceMs            time.Duration
		wantExitKind       ExitKind
		wantExitReason     string
		wantParentExitCode uint32
		wantChildExitCode  uint32
	}{
		{
			name:         "normal_stop",
			mode:         winWorkerModeNormal,
			graceMs:      2 * time.Second,
			wantExitKind: ExitClean,
		},
		{
			name:               "forced_parent_and_child_stop",
			mode:               winWorkerModeForced,
			graceMs:            50 * time.Millisecond,
			wantExitKind:       ExitClean,
			wantParentExitCode: windowsManagedKillExitCode,
			wantChildExitCode:  windowsManagedKillExitCode,
		},
		{
			name:               "graceful_shutdown_failure_exit_1",
			mode:               winWorkerModeFailClose,
			graceMs:            2 * time.Second,
			wantExitKind:       ExitCrash,
			wantExitReason:     "exited (code 1)",
			wantParentExitCode: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()

			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatalf("net.Listen failed: %v", err)
			}
			t.Cleanup(func() { _ = ln.Close() })

			type childHandshake struct {
				conn net.Conn
				pid  int
				err  error
			}
			childCh := make(chan childHandshake, 1)
			go func() {
				conn, acceptErr := ln.Accept()
				if acceptErr != nil {
					childCh <- childHandshake{err: acceptErr}
					return
				}
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				line, readErr := bufio.NewReader(conn).ReadString('\n')
				if readErr != nil {
					_ = conn.Close()
					childCh <- childHandshake{err: readErr}
					return
				}
				pid, convErr := strconv.Atoi(strings.TrimSpace(line))
				if convErr != nil || pid <= 0 {
					_ = conn.Close()
					childCh <- childHandshake{err: fmt.Errorf("invalid child pid %q: %v", strings.TrimSpace(line), convErr)}
					return
				}
				childCh <- childHandshake{conn: conn, pid: pid}
			}()

			readyCh := make(chan base.WorkerPluginsReport, 1)
			rt := RunnerRuntime{
				DataDir: dir,
				Worker: base.WorkerLaunchConfig{
					Entry:    exePath,
					ExecArgv: []string{winWorkerHelperFlag, "worker", tc.mode, ln.Addr().String()},
				},
				WorkerReported: func(_ base.SessionId, report base.WorkerPluginsReport) {
					if report.Kind == "ready" {
						select {
						case readyCh <- report:
						default:
						}
					}
				},
			}

			wp := NewWorkerProcess(context.Background(), rt, ToWorker{
				Kind:    ToWorkerStart,
				Session: "sess-proc-tree-win",
				Dir:     dir,
			}, 5*time.Second, tc.graceMs)
			t.Cleanup(func() {
				if wp.Alive() {
					_ = wp.Stop()
				}
			})

			parentPID := wp.PID()
			if parentPID <= 0 {
				t.Fatalf("expected positive worker PID, got %d (exit=%+v)", parentPID, wp.Gone())
			}
			parentHandle, err := openTestProcessHandle(parentPID)
			if err != nil {
				t.Fatalf("OpenProcess(parent pid=%d) failed: %v", parentPID, err)
			}
			t.Cleanup(func() {
				cleanupTestProcessHandle(parentHandle)
			})

			var hs childHandshake
			select {
			case hs = <-childCh:
			case <-wp.GoneChan():
				t.Fatalf("worker exited before child handshake: %+v", wp.Gone())
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for child handshake")
			}
			if hs.err != nil {
				t.Fatalf("child handshake failed: %v", hs.err)
			}
			defer func() { _ = hs.conn.Close() }()

			childHandle, err := openTestProcessHandle(hs.pid)
			if err != nil {
				t.Fatalf("OpenProcess(child pid=%d) failed: %v", hs.pid, err)
			}
			t.Cleanup(func() {
				cleanupTestProcessHandle(childHandle)
			})

			if _, err := io.WriteString(hs.conn, "ack\n"); err != nil {
				t.Fatalf("send child ack failed: %v", err)
			}
			_ = hs.conn.Close()

			select {
			case report := <-readyCh:
				if report.Kind != "ready" {
					t.Fatalf("unexpected worker report: %+v", report)
				}
			case <-wp.GoneChan():
				t.Fatalf("worker exited before ready handshake: %+v", wp.Gone())
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for worker ready handshake")
			}

			if status := wp.Status(); status != "running" {
				t.Fatalf("worker status after ready = %q, want %q", status, "running")
			}
			assertProcessHandleAlive(t, parentHandle, "parent worker")
			assertProcessHandleAlive(t, childHandle, "child subprocess")

			startStop := time.Now()
			ex := wp.Stop()
			elapsed := time.Since(startStop)

			parentExitCode := waitProcessHandleGone(t, parentHandle, "parent worker", 2*time.Second)
			childExitCode := waitProcessHandleGone(t, childHandle, "child subprocess", 2*time.Second)

			if ex.Kind != tc.wantExitKind {
				t.Fatalf("Stop() exit = %+v, want %q (parentExitCode=%d, childExitCode=%d)", ex, tc.wantExitKind, parentExitCode, childExitCode)
			}
			if tc.wantExitReason != "" && ex.Reason != tc.wantExitReason {
				t.Fatalf("Stop() exit reason = %q, want %q (exit=%+v, parentExitCode=%d, childExitCode=%d)", ex.Reason, tc.wantExitReason, ex, parentExitCode, childExitCode)
			}
			if elapsed > 2*time.Second {
				t.Fatalf("Stop() took %v, expected prompt termination", elapsed)
			}
			if parentExitCode != tc.wantParentExitCode || childExitCode != tc.wantChildExitCode {
				t.Fatalf("parent and child exit codes = (%d, %d), want (%d, %d)", parentExitCode, childExitCode, tc.wantParentExitCode, tc.wantChildExitCode)
			}
		})
	}
}

func TestWindowsProcessTreeKillRaceWithOwnExitCode1(t *testing.T) {
	exePath, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exePath, winWorkerHelperFlag, "exit1")
	detachCmd(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("StdinPipe() failed: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		t.Fatalf("StdoutPipe() failed: %v", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		t.Fatalf("cmd.Start() failed: %v", err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = stdin.Close()
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != "ready" {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("exit1 helper ready handshake failed: line=%q err=%v", line, err)
	}

	tree, err := captureProcessTree(cmd)
	if err != nil {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("captureProcessTree() failed: %v", err)
	}
	t.Cleanup(func() { tree.close() })

	handle, err := openTestProcessHandle(cmd.Process.Pid)
	if err != nil {
		_ = stdin.Close()
		t.Fatalf("OpenProcess(pid=%d) failed: %v", cmd.Process.Pid, err)
	}
	t.Cleanup(func() { cleanupTestProcessHandle(handle) })

	// Let the child exit on its own with code 1 while the job handle is still open.
	_ = stdin.Close()
	if exitCode := waitProcessHandleGone(t, handle, "exit1 helper", 5*time.Second); exitCode != 1 {
		t.Fatalf("exit1 helper exit code = %d, want 1", exitCode)
	}

	// Simulate grace timer racing with the already-exited code-1 process before cmd.Wait/close.
	tree.kill()

	waitErr := cmd.Wait()
	code, sig := tree.exitStatus(cmd.ProcessState, waitErr)
	tree.close()

	// Closing the job must serialize safely against any subsequent kill call.
	tree.kill()

	if code != 1 || sig != "" {
		t.Fatalf("exitStatus() after racing kill on own code-1 exit = (%d, %q), want (1, \"\")", code, sig)
	}
}
