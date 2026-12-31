// SPDX-License-Identifier: MIT
//go:build windows

package fleet

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const (
	fleetProbeHelperRoleEnv = "PIG_ROAM_FLEET_PROBE_HELPER_ROLE"
	fleetProbeHelperAddrEnv = "PIG_ROAM_FLEET_PROBE_HELPER_ADDR"
)

func TestMain(m *testing.M) {
	if role := os.Getenv(fleetProbeHelperRoleEnv); role != "" {
		os.Exit(runFleetProbeHelper(role))
	}
	os.Exit(m.Run())
}

func runFleetProbeHelper(role string) int {
	addr := os.Getenv(fleetProbeHelperAddrEnv)
	if addr == "" {
		return 2
	}

	switch role {
	case "parent":
		if !slices.Contains(os.Args[1:], "--list-models") {
			return 3
		}
		exe, err := os.Executable()
		if err != nil {
			return 4
		}
		child := exec.Command(exe)
		child.Env = withEnvOverride(os.Environ(), fleetProbeHelperRoleEnv, "child")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			return 5
		}
	case "child":
	default:
		return 6
	}

	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return 7
	}
	defer conn.Close()

	if _, err := fmt.Fprintf(conn, "%s %d\n", role, os.Getpid()); err != nil {
		return 8
	}

	// Block on the socket until terminated by cancellation or closed during test cleanup.
	buf := make([]byte, 1)
	_, _ = conn.Read(buf)
	return 0
}

func withEnvOverride(base []string, key, value string) []string {
	prefix := strings.ToUpper(key) + "="
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		if strings.HasPrefix(strings.ToUpper(kv), prefix) {
			continue
		}
		out = append(out, kv)
	}
	return append(out, key+"="+value)
}

func TestModelProbeCancelKillsParentAndChildProcessGroup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer ln.Close()

	type handshake struct {
		role string
		pid  int
		conn net.Conn
		err  error
	}
	readyCh := make(chan handshake, 2)
	go func() {
		for range 2 {
			conn, err := ln.Accept()
			if err != nil {
				readyCh <- handshake{err: err}
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			line, err := bufio.NewReader(conn).ReadString('\n')
			if err != nil {
				_ = conn.Close()
				readyCh <- handshake{err: err}
				return
			}
			_ = conn.SetReadDeadline(time.Time{})
			fields := strings.Fields(line)
			if len(fields) != 2 {
				_ = conn.Close()
				readyCh <- handshake{err: fmt.Errorf("unexpected handshake %q", line)}
				return
			}
			pid, err := strconv.Atoi(fields[1])
			if err != nil || pid <= 0 {
				_ = conn.Close()
				readyCh <- handshake{err: fmt.Errorf("invalid pid in handshake %q", line)}
				return
			}
			readyCh <- handshake{role: fields[0], pid: pid, conn: conn}
		}
	}()

	ctx, cancel := context.WithCancel(context.Background())
	env := []string{
		fleetProbeHelperRoleEnv + "=parent",
		fleetProbeHelperAddrEnv + "=" + ln.Addr().String(),
	}

	done := make(chan error, 1)
	go func() {
		_, err := defaultRunModelProbe(ctx, exe, env)
		done <- err
	}()

	probeDone := false
	t.Cleanup(func() {
		cancel()
		if !probeDone {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
		}
	})

	var parentPID, childPID int
	readyTimer := time.NewTimer(5 * time.Second)
	defer readyTimer.Stop()
	for parentPID == 0 || childPID == 0 {
		select {
		case h := <-readyCh:
			if h.err != nil {
				t.Fatalf("helper handshake failed: %v", h.err)
			}
			conn := h.conn
			t.Cleanup(func() { _ = conn.Close() })
			switch h.role {
			case "parent":
				if parentPID != 0 {
					t.Fatalf("duplicate parent handshake: %d", h.pid)
				}
				parentPID = h.pid
			case "child":
				if childPID != 0 {
					t.Fatalf("duplicate child handshake: %d", h.pid)
				}
				childPID = h.pid
			default:
				t.Fatalf("unexpected helper role %q", h.role)
			}
		case err := <-done:
			probeDone = true
			t.Fatalf("defaultRunModelProbe exited before helpers were ready: %v", err)
		case <-readyTimer.C:
			t.Fatalf("timed out waiting for helper readiness (parentPID=%d childPID=%d)", parentPID, childPID)
		}
	}

	openOwnedProcess := func(pid int, label string) windows.Handle {
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
		if err != nil {
			t.Fatalf("OpenProcess(%s pid=%d): %v", label, pid, err)
		}
		t.Cleanup(func() {
			if st, err := windows.WaitForSingleObject(h, 0); err == nil && st == uint32(windows.WAIT_TIMEOUT) {
				_ = windows.TerminateProcess(h, 1)
				_, _ = windows.WaitForSingleObject(h, 2000)
			}
			_ = windows.CloseHandle(h)
		})
		if st, err := windows.WaitForSingleObject(h, 0); err != nil || st != uint32(windows.WAIT_TIMEOUT) {
			t.Fatalf("%s pid %d not running before cancel (state=%d err=%v)", label, pid, st, err)
		}
		return h
	}

	parentHandle := openOwnedProcess(parentPID, "parent")
	childHandle := openOwnedProcess(childPID, "child")

	startCancel := time.Now()
	cancel()

	cancelTimer := time.NewTimer(5 * time.Second)
	defer cancelTimer.Stop()
	select {
	case err := <-done:
		probeDone = true
		if err == nil {
			t.Fatal("expected error on cancelled model probe")
		}
	case <-cancelTimer.C:
		t.Fatal("defaultRunModelProbe did not return promptly after cancel")
	}
	if elapsed := time.Since(startCancel); elapsed > 5*time.Second {
		t.Fatalf("cancel took %v, expected bounded process tree termination", elapsed)
	}

	waitSignalled := func(h windows.Handle, pid int, label string) {
		st, err := windows.WaitForSingleObject(h, 3000)
		if err != nil {
			t.Fatalf("WaitForSingleObject(%s pid=%d): %v", label, pid, err)
		}
		if st != windows.WAIT_OBJECT_0 {
			t.Fatalf("%s pid %d handle not signalled after cancel (state=%d)", label, pid, st)
		}
	}
	waitSignalled(parentHandle, parentPID, "parent")
	waitSignalled(childHandle, childPID, "child")
}
