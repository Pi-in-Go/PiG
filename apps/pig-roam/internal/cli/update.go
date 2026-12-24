// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/server"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/update"
)

// RunUpdate puts the newest release in the place of this copy, or with --check only says which it is.
func RunUpdate(args []string) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	check := fs.Bool("check", false, "say whether there is a newer version, and change nothing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "pig-roam update: unexpected arguments: %v\n", fs.Args())
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runUpdate(ctx, server.Version, server.Build, *check)
}

func runUpdate(ctx context.Context, current, build string, check bool) int {
	refuse := func(err error) int {
		fmt.Fprintf(os.Stderr, "pig-roam update: %v\n", err)
		return 1
	}
	newest, err := update.Newest(ctx, current)
	if err != nil {
		return refuse(err)
	}
	if !update.Newer(newest, current) {
		fmt.Printf("pig-roam: %s is the newest version\n", current)
		return 0
	}
	fmt.Printf("pig-roam: version %s is out, this is %s. What is new: %s\n", newest, current, update.Page(newest))
	if check {
		return 0
	}
	here, err := update.This(build)
	if err != nil {
		return refuse(err)
	}
	if err := here.Install(ctx, newest, os.Stdout); err != nil {
		return refuse(err)
	}
	fmt.Println("pig-roam: quit PiG Roam and open it again, or run `pig-roam restart`, to use it")
	return 0
}
