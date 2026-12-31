//go:build darwin

package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func rssMB() (current, peak float64) {
	// Collect current RSS before reading ru_maxrss so the kernel peak reflects
	// at least the process state observed when current RSS was sampled.
	current = currentRSSMB()
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) == nil && usage.Maxrss > 0 {
		// Darwin reports ru_maxrss in bytes.
		peak = float64(usage.Maxrss) / (1024 * 1024)
	}
	return current, peak
}

func currentRSSMB() float64 {
	out, err := exec.Command("/bin/ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || kb <= 0 {
		return 0
	}
	return float64(kb) / 1024
}

func cpuSeconds() float64 {
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) != nil {
		return 0
	}
	return float64(usage.Utime.Sec+usage.Stime.Sec) + float64(usage.Utime.Usec+usage.Stime.Usec)/1e6
}

// switches are the process's context switches: voluntary ones are blocking waits.
func switches() (voluntary, involuntary int64) {
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) != nil {
		return 0, 0
	}
	return usage.Nvcsw, usage.Nivcsw
}
