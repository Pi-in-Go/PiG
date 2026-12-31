// SPDX-License-Identifier: MIT
// Command closure checks the host API and the upstream plugin surface offline.
package main

import (
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func routes(root string, list bool) error {
	r, err := readServer(filepath.Join(root, "internal/server"))
	if err != nil {
		return err
	}
	calls, err := uiRequests(filepath.Join(root, "internal/runtime"))
	problems := []error{err}
	if list {
		for _, p := range slices.Sorted(maps.Keys(r)) {
			entry := r[p]
			for _, path := range slices.Sorted(maps.Keys(entry.paths)) {
				fmt.Printf("server %s %s %s %s %s%s\n", p, path, strings.Join(slices.Sorted(maps.Keys(entry.paths[path])), ","), entry.audience, entry.guard, entry.handler)
			}
		}
	}
	for _, c := range calls {
		if list {
			fmt.Printf("ui %s %s %s\n", c.method, c.path, c.file)
		}
		if e := r.check(c); e != nil {
			problems = append(problems, e)
		}
	}
	if len(calls) == 0 {
		return errors.New("no UI requests found")
	}
	if err := errors.Join(problems...); err != nil {
		return err
	}
	fmt.Printf("route closure: %d UI requests, %d registrations\n", len(calls), len(r))
	return nil
}
func run() error {
	http := flag.Bool("routes", false, "check UI calls against server registrations")
	interfaces := flag.Bool("interfaces", false, "check all pinned upstream interfaces")
	upstream := flag.String("upstream", "", "compare against a local upstream checkout")
	dump := flag.Bool("extract", false, "print the inventory from -upstream without modifying coverage")
	list := flag.Bool("list", false, "print server audience/guards, methods and UI calls")
	flag.Parse()
	if *dump {
		if *upstream == "" {
			return errors.New("-extract requires -upstream")
		}
		rev, err := pinnedRevision(".")
		if err != nil {
			return err
		}
		if err := verifyUpstreamSource(*upstream, rev); err != nil {
			return err
		}
		s, err := extract(*upstream)
		if err != nil {
			return err
		}
		fmt.Printf("# earendil-works/pi %s\n%s", rev, s.lines())
		return nil
	}
	if *http || !*interfaces {
		if err := routes(".", *list); err != nil {
			return err
		}
	}
	if *interfaces || !*http {
		return checkInterfaces(".", *upstream)
	}
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
