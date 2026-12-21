//go:build !windows

package environments

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestNodeProcessHelper acts as the self-reexec helper subprocess for detached-descendant
// and hard-killed worker (programs-host) tests, mirroring test/programs-host.ts.
func TestNodeProcessHelper(t *testing.T) {
	mode := os.Getenv("P4_NODE_PROC_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "detached-descendant":
		cmd := exec.Command("sleep", "1000")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "helper start failed: %v\n", err)
			os.Exit(2)
		}
		fmt.Printf("%d\n", cmd.Process.Pid)
		os.Exit(0)

	case "programs-host":
		dir := os.Getenv("P4_NODE_PROC_HELPER_DIR")
		programs := NewNodeProcesses()
		proc, err := programs.Start(context.Background(), dir, MachineProcessOptions{
			Argv: []string{"sh", "-c", "trap '' TERM HUP; sleep 1000 & echo $$ $!; while :; do sleep 1; done"},
			OnStdout: func(b []byte) {
				_, _ = os.Stdout.Write(b)
			},
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "helper Start failed: %v\n", err)
			os.Exit(2)
		}
		_, _ = proc.Exited()
		os.Exit(0)
	}
}

func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

func startShell(t *testing.T, programs *NodeProcesses, dir, script string) (MachineProcess, *syncLines) {
	t.Helper()
	lines := &syncLines{}
	proc, err := programs.Start(context.Background(), dir, MachineProcessOptions{
		Argv:     []string{"sh", "-c", script},
		OnStdout: lines.appendBytes,
	})
	if err != nil {
		t.Fatalf("Start(sh -c %q): %v", script, err)
	}
	return proc, lines
}

type syncLines struct {
	mu  sync.Mutex
	buf string
}

func (s *syncLines) appendBytes(b []byte) {
	s.mu.Lock()
	s.buf += string(b)
	s.mu.Unlock()
}

func (s *syncLines) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf
}

func (s *syncLines) lines() []string {
	s.mu.Lock()
	raw := s.buf
	s.mu.Unlock()
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func TestNodeProcesses(t *testing.T) {
	realDir := func(t *testing.T) string {
		t.Helper()
		d, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatalf("EvalSymlinks: %v", err)
		}
		return d
	}

	t.Run("runs in its folder with its variables, piped both ways, exit code after output", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()
		defer programs.Close()

		out := &syncLines{}
		proc, err := programs.Start(context.Background(), dir, MachineProcessOptions{
			Argv:     []string{"sh", "-c", `pwd; read line; echo "$GREETING $line"`},
			Env:      map[string]string{"GREETING": "hi"},
			OnStdout: out.appendBytes,
		})
		if err != nil {
			t.Fatalf("Start: %v", err)
		}
		proc.WriteString("there\n")
		proc.CloseStdin()

		code, err := proc.Exited()
		if err != nil {
			t.Fatalf("Exited error: %v", err)
		}
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		want := dir + "\nhi there\n"
		if got := out.text(); got != want {
			t.Fatalf("output = %q, want %q", got, want)
		}
	})

	t.Run("takes what it left running in its process group when it exits", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()
		defer programs.Close()

		proc, lines := startShell(t, programs, dir, "sleep 1000 & echo $!")
		code, err := proc.Exited()
		if err != nil || code != 0 {
			t.Fatalf("Exited = (%d, %v), want (0, nil)", code, err)
		}
		ls := lines.lines()
		if len(ls) == 0 {
			t.Fatal("expected child pid on stdout")
		}
		left, err := strconv.Atoi(strings.TrimSpace(ls[0]))
		if err != nil {
			t.Fatalf("parse pid %q: %v", ls[0], err)
		}
		defer func() { _ = syscall.Kill(left, syscall.SIGKILL) }()
		waitUntil(t, "leftover child killed on exit", func() bool { return !isProcessAlive(left) })
	})

	t.Run("is killed with its group by Close and Exited rejects", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()
		defer programs.Close()

		proc, lines := startShell(t, programs, dir, "sleep 1000 & echo $!; wait")
		waitUntil(t, "child pid printed", func() bool { return len(lines.lines()) > 0 })
		child, err := strconv.Atoi(strings.TrimSpace(lines.lines()[0]))
		if err != nil {
			t.Fatalf("parse pid: %v", err)
		}
		defer func() { _ = syscall.Kill(child, syscall.SIGKILL) }()

		proc.Close()
		_, err = proc.Exited()
		if err == nil || !strings.Contains(err.Error(), "closed") {
			t.Fatalf("Exited err = %v, want closed error", err)
		}
		waitUntil(t, "child killed on Close", func() bool { return !isProcessAlive(child) })
	})

	t.Run("fails to start when program or folder is missing or argv is empty", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()
		defer programs.Close()

		if _, err := programs.Start(context.Background(), dir, MachineProcessOptions{}); err == nil {
			t.Fatal("expected error for empty argv")
		}
		if _, err := programs.Start(context.Background(), dir, MachineProcessOptions{
			Argv: []string{"p4-no-such-program-xyz"},
		}); err == nil {
			t.Fatal("expected error for missing program")
		}
		if _, err := programs.Start(context.Background(), filepath.Join(dir, "gone"), MachineProcessOptions{
			Argv: []string{"true"},
		}); err == nil {
			t.Fatal("expected error for missing folder")
		}
	})

	t.Run("goes when NodeProcesses closes and none starts after", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()

		proc, _ := startShell(t, programs, dir, "sleep 1000")
		programs.Close()
		_, err := proc.Exited()
		if err == nil || !strings.Contains(err.Error(), "lost") {
			t.Fatalf("Exited err = %v, want lost error", err)
		}
		_, err = programs.Start(context.Background(), dir, MachineProcessOptions{Argv: []string{"true"}})
		if err == nil || !strings.Contains(err.Error(), "closed") {
			t.Fatalf("Start after close err = %v, want closed error", err)
		}
	})

	t.Run("answers 128 + signal number when ended by a signal", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()
		defer programs.Close()

		proc, _ := startShell(t, programs, dir, "kill -TERM $$")
		code, err := proc.Exited()
		if err != nil {
			t.Fatalf("Exited err: %v", err)
		}
		want := 128 + int(syscall.SIGTERM)
		if code != want {
			t.Fatalf("exit code = %d, want %d (128+SIGTERM)", code, want)
		}
	})

	t.Run("never signals its group once it exited, however often Close is called", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()
		defer programs.Close()

		proc, _ := startShell(t, programs, dir, "true")
		code, err := proc.Exited()
		if err != nil || code != 0 {
			t.Fatalf("Exited = (%d, %v), want (0, nil)", code, err)
		}

		var signalled []int
		programs.mu.Lock()
		origKill := programs.killGroupFn
		programs.killGroupFn = func(pgid int) {
			signalled = append(signalled, pgid)
			origKill(pgid)
		}
		programs.mu.Unlock()

		proc.Close()
		proc.Close()

		if len(signalled) != 0 {
			t.Fatalf("signalled groups after exit = %v, want none", signalled)
		}
	})

	t.Run("tells its end although a descendant of another group keeps stdout open", func(t *testing.T) {
		dir := realDir(t)
		programs := NewNodeProcesses()
		defer programs.Close()

		lines := &syncLines{}
		proc, err := programs.Start(context.Background(), dir, MachineProcessOptions{
			Argv:     []string{os.Args[0], "-test.run=^TestNodeProcessHelper$"},
			Env:      map[string]string{"P4_NODE_PROC_HELPER": "detached-descendant"},
			OnStdout: lines.appendBytes,
		})
		if err != nil {
			t.Fatalf("Start helper: %v", err)
		}

		doneCh := make(chan struct{})
		var code int
		var exitErr error
		go func() {
			code, exitErr = proc.Exited()
			close(doneCh)
		}()

		select {
		case <-doneCh:
		case <-time.After(3 * time.Second):
			t.Fatal("Exited hung because detached descendant held stdout open")
		}

		defer func() {
			for _, line := range lines.lines() {
				if pid, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && pid > 0 {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}()

		if exitErr != nil || code != 0 {
			t.Fatalf("Exited = (%d, %v), want (0, nil)", code, exitErr)
		}
	})

	t.Run("a worker killed hard takes its program and child along via watchdog", func(t *testing.T) {
		dir := realDir(t)
		hostCmd := exec.Command(os.Args[0], "-test.run=^TestNodeProcessHelper$")
		hostCmd.Dir = dir
		hostCmd.Env = append(os.Environ(),
			"P4_NODE_PROC_HELPER=programs-host",
			"P4_NODE_PROC_HELPER_DIR="+dir,
		)
		stdout, err := hostCmd.StdoutPipe()
		if err != nil {
			t.Fatalf("StdoutPipe: %v", err)
		}
		if err := hostCmd.Start(); err != nil {
			t.Fatalf("hostCmd.Start: %v", err)
		}
		var started []int
		defer func() {
			if hostCmd.Process != nil {
				_ = hostCmd.Process.Kill()
			}
			for _, pid := range started {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}()

		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) == 2 {
				p1, e1 := strconv.Atoi(fields[0])
				p2, e2 := strconv.Atoi(fields[1])
				if e1 == nil && e2 == nil {
					started = []int{p1, p2}
					break
				}
			}
		}
		if len(started) != 2 {
			t.Fatalf("expected 2 started pids (program + child), got %v", started)
		}

		// Hard-kill the worker host with SIGKILL: the watchdog must kill the program and its child.
		if err := hostCmd.Process.Signal(syscall.SIGKILL); err != nil {
			t.Fatalf("SIGKILL host: %v", err)
		}
		_ = hostCmd.Wait()

		waitUntil(t, "watchdog killed program and child after worker SIGKILL", func() bool {
			for _, pid := range started {
				if isProcessAlive(pid) {
					return false
				}
			}
			return true
		})
	})
}
