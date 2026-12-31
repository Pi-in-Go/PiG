//go:build !linux && !darwin

package main

// rssMB, cpuSeconds, and switches report nothing where Linux /proc and Darwin/Linux getrusage support are unavailable.
func rssMB() (current, peak float64) { return 0, 0 }

func cpuSeconds() float64 { return 0 }

func switches() (voluntary, involuntary int64) { return 0, 0 }
