package main

import (
	"debug/pe"
	"flag"
	"fmt"
	"os"
)

const (
	subsystemWindowsGUI = 2
	subsystemWindowsCUI = 3
)

func main() {
	want := flag.String("subsystem", "gui", "expected PE subsystem: gui or cui")
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: check-pe -subsystem=gui|cui <file.exe> [file.exe ...]")
		os.Exit(2)
	}
	var wantSub uint16
	switch *want {
	case "gui":
		wantSub = subsystemWindowsGUI
	case "cui":
		wantSub = subsystemWindowsCUI
	default:
		fmt.Fprintf(os.Stderr, "check-pe: invalid -subsystem %q (want gui or cui)\n", *want)
		os.Exit(2)
	}
	for _, path := range flag.Args() {
		f, err := pe.Open(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "check-pe: %s: %v\n", path, err)
			os.Exit(1)
		}
		oh, ok := f.OptionalHeader.(*pe.OptionalHeader64)
		_ = f.Close()
		if !ok {
			fmt.Fprintf(os.Stderr, "check-pe: %s: expected PE32+ OptionalHeader64\n", path)
			os.Exit(1)
		}
		if oh.Subsystem != wantSub {
			fmt.Fprintf(os.Stderr, "check-pe: %s: subsystem=%d, want %s (%d)\n", path, oh.Subsystem, *want, wantSub)
			os.Exit(1)
		}
		fmt.Printf("OK: %s PE32+ subsystem=%s (%d)\n", path, *want, oh.Subsystem)
	}
}
