package ssh

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const staleStopTimeout = 5 * time.Second

// StopStale stops the process recorded in pidFile if it still runs program, then removes pidFile.
// A PID reused by another program is left untouched.
// Upstream: apps/p4/plugins/ssh/stale.ts:13-25 (`stopStale`).
func StopStale(pidFile, program string) error {
	pid, ok := ReadPID(pidFile)
	if !ok {
		return nil
	}
	if cmd, err := processCommand(pid); err == nil && matchesProgramName(cmd, program) {
		if err := terminateProcess(pid); err == nil {
			deadline := time.Now().Add(staleStopTimeout)
			for processAlive(pid) {
				if time.Now().After(deadline) {
					return fmt.Errorf("ssh: the %s %d a server left doesn't stop", program, pid)
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
	_ = os.Remove(pidFile)
	return nil
}

// ReadPID reads a positive integer PID from pidFile; returns (0, false) if missing or invalid.
// Upstream: apps/p4/plugins/ssh/stale.ts:28-32 (`readPid`).
func ReadPID(pidFile string) (int, bool) {
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func matchesProgramName(cmd, program string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" || program == "" {
		return false
	}
	if strings.HasSuffix(cmd, program) {
		return true
	}
	lowerCmd := strings.ToLower(cmd)
	lowerProg := strings.ToLower(program)
	return strings.HasSuffix(lowerCmd, lowerProg) || strings.HasSuffix(lowerCmd, lowerProg+".exe")
}
