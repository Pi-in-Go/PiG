package main

import (
	"syscall"
	"testing"
)

func TestDarwinUsageMatchesProcessCounters(t *testing.T) {
	var beforeRSS, afterRSS syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &beforeRSS); err != nil {
		t.Fatalf("getrusage before rssMB: %v", err)
	}
	current, peak := rssMB()
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &afterRSS); err != nil {
		t.Fatalf("getrusage after rssMB: %v", err)
	}
	if beforeRSS.Maxrss <= 0 || afterRSS.Maxrss < beforeRSS.Maxrss {
		t.Fatalf("unexpected kernel ru_maxrss: before=%d after=%d", beforeRSS.Maxrss, afterRSS.Maxrss)
	}
	// Darwin reports ru_maxrss in bytes; rssMB converts bytes to MiB.
	minPeak := float64(beforeRSS.Maxrss) / (1024 * 1024)
	maxPeak := float64(afterRSS.Maxrss) / (1024 * 1024)
	if peak < minPeak || peak > maxPeak {
		t.Errorf("peak RSS = %v MiB, want within [%v, %v] MiB (ru_maxrss bytes: [%d, %d])", peak, minPeak, maxPeak, beforeRSS.Maxrss, afterRSS.Maxrss)
	}
	if current <= 0 || current > peak {
		t.Errorf("current RSS = %v MiB, want (0, %v]", current, peak)
	}

	var beforeCPU, afterCPU syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &beforeCPU); err != nil {
		t.Fatalf("getrusage before cpuSeconds: %v", err)
	}
	gotCPU := cpuSeconds()
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &afterCPU); err != nil {
		t.Fatalf("getrusage after cpuSeconds: %v", err)
	}
	minCPU := rusageCPUSeconds(&beforeCPU)
	maxCPU := rusageCPUSeconds(&afterCPU)
	if gotCPU <= 0 || gotCPU < minCPU || gotCPU > maxCPU {
		t.Errorf("cpuSeconds = %v, want within [%v, %v] and > 0", gotCPU, minCPU, maxCPU)
	}

	var beforeSw, afterSw syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &beforeSw); err != nil {
		t.Fatalf("getrusage before switches: %v", err)
	}
	vol, invol := switches()
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &afterSw); err != nil {
		t.Fatalf("getrusage after switches: %v", err)
	}
	if vol < beforeSw.Nvcsw || vol > afterSw.Nvcsw {
		t.Errorf("voluntary switches = %d, want within [%d, %d]", vol, beforeSw.Nvcsw, afterSw.Nvcsw)
	}
	if invol < beforeSw.Nivcsw || invol > afterSw.Nivcsw {
		t.Errorf("involuntary switches = %d, want within [%d, %d]", invol, beforeSw.Nivcsw, afterSw.Nivcsw)
	}
}

func rusageCPUSeconds(u *syscall.Rusage) float64 {
	return float64(u.Utime.Sec+u.Stime.Sec) + float64(u.Utime.Usec+u.Stime.Usec)/1e6
}
