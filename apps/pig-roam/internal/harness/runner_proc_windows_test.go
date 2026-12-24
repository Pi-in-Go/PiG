//go:build windows

package harness

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// treeRole tells TestProcessTreeHelper which program of the tree it is.
const treeRole = "PIG_ROAM_TEST_PROCESS_TREE"

// TestProcessTreeHelper is the parent and the grandchild of the test below, not a test of its own.
func TestProcessTreeHelper(t *testing.T) {
	switch os.Getenv(treeRole) {
	case "parent":
		child := exec.Command(os.Args[0], "-test.run=^TestProcessTreeHelper$")
		child.Env = append(os.Environ(), treeRole+"=child")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		fmt.Println(child.Process.Pid)
	case "child":
	default:
		t.Skip("run by TestRunnerCancelKillsGrandchildProcessTreeWindows")
	}
	time.Sleep(time.Minute)
}

func TestRunnerCancelKillsGrandchildProcessTreeWindows(t *testing.T) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The batch script runs this test program, which starts itself again as the grandchild, prints its PID, and waits.
	script := filepath.Join(dir, "fake-win.cmd")
	body := "@echo off\r\nset " + treeRole + "=parent\r\n\"" + exe + "\" \"-test.run=^TestProcessTreeHelper$\"\r\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	runner := NewRunner()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pidCh := make(chan int, 1)
	done := make(chan error, 1)
	go func() {
		done <- runner.Run(ctx, RunRequest{
			HarnessID:  "fake-win",
			BinaryPath: script,
			Prompt:     "test",
		}, func(ev StreamEvent) {
			if ev.Type == "text_delta" {
				if p, err := strconv.Atoi(strings.TrimSpace(ev.Text)); err == nil && p > 0 {
					select {
					case pidCh <- p:
					default:
					}
				}
			}
		})
	}()

	var grandchildPID int
	select {
	case grandchildPID = <-pidCh:
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for grandchild PID")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(defaultStopGrace + 3*time.Second):
		t.Fatalf("Run did not return after cancel")
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(grandchildPID))
		if err != nil {
			return
		}
		_ = windows.CloseHandle(h)
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d still alive after cancel", grandchildPID)
}
