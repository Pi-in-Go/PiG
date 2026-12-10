package env

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// upstream: packages/env/src/ssh.ts (d1e8cced2): runSsh's timer calls child.kill() (SIGTERM) and settles only once ssh
// has exited, with the stderr read up to close.
func TestRunSshTimeoutTerminatesTheChildAndWaitsForExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripted ssh is a POSIX shell script")
	}
	directory := t.TempDir()
	marker := filepath.Join(directory, "terminated")
	exited := filepath.Join(directory, "exited")
	program := filepath.Join(directory, "ssh")
	// On TERM the script waits briefly, writes both markers, cleans up its child sleep, and exits.
	script := "#!/bin/sh\necho partial >&2\ntrap 'sleep 0.25; echo TERM > " + marker + "; touch " + exited + "; kill $! 2>/dev/null; exit 143' TERM\nsleep 30 &\nwait\n"
	writeProgram(t, program, script)
	target := SshTarget{Host: "h", Ssh: &program}
	timeout := 2 * time.Second
	_, err := runSsh(context.Background(), target, "true", sshRun{args: []string{}, timeout: timeout})
	if _, statErr := os.Stat(exited); statErr != nil {
		t.Fatalf("ssh had not exited when runSsh returned at timeout: %v", statErr)
	}
	var sshErr *SshError
	if !errors.As(err, &sshErr) {
		t.Fatalf("err = %v, want *SshError", err)
	}
	if sshErr.Message != "ssh h did not finish within 2 s: partial" || sshErr.ExitCode != nil || sshErr.Stderr != "partial\n" {
		t.Fatalf("SshError = %+v", sshErr)
	}
	content, readErr := os.ReadFile(marker)
	if readErr != nil || strings.TrimSpace(string(content)) != "TERM" {
		t.Fatalf("the child did not receive SIGTERM (marker %q, %v)", content, readErr)
	}
}
