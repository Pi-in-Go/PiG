//go:build windows

package harness

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRunnerCancelKillsGrandchildProcessTreeWindows(t *testing.T) {
	dir := t.TempDir()
	// Batch script starts a child powershell sleeping 300s, prints its PID, and waits.
	script := filepath.Join(dir, "fake-win.cmd")
	body := "@echo off\r\npowershell -NoProfile -Command \"$p = Start-Process -PassThru -WindowStyle Hidden powershell -ArgumentList '-NoProfile','-Command','Start-Sleep 300'; Write-Output $p.Id; Start-Sleep 300\"\r\n"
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
