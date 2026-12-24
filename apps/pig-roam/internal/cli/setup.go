// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/setup"
)

// RunSetup fetches what PiG Roam needs and this computer lacks. What is there already stays as it is.
func RunSetup(args []string) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam setup: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	say := func(line string) { fmt.Println("pig-roam: " + line) }
	node, err := setup.Node(ctx, say)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pig-roam setup: %v\n", err)
		return 1
	}
	say("Node.js: " + node)
	if !setup.HasAgent() {
		if err := setup.Agent(ctx, say, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "pig-roam setup: %v\n", err)
			return 1
		}
	}
	say("Ready. If PiG Roam is running, `pig-roam restart` has it use what is new")
	return 0
}
