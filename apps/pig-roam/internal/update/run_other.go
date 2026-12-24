// SPDX-License-Identifier: MIT

//go:build !unix

package update

import "os/exec"

// No copy on these systems replaces itself: see at.

func alone(string) (func(), error) { return func() {}, nil }

func asGroup(*exec.Cmd) {}
