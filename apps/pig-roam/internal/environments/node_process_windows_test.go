//go:build windows

package environments

import (
	"context"
	"strings"
	"testing"
)

func TestNodeProcessesWindowsRefused(t *testing.T) {
	programs := NewNodeProcesses()
	defer programs.Close()
	_, err := programs.Start(context.Background(), t.TempDir(), MachineProcessOptions{
		Argv: []string{"cmd.exe", "/c", "echo", "hi"},
	})
	if err == nil || !strings.Contains(err.Error(), "pi-env's daemon on Windows") {
		t.Fatalf("Start on Windows err = %v, want daemon-required error", err)
	}
}
