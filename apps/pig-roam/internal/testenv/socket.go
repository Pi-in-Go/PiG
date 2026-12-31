// SPDX-License-Identifier: MIT

// Package testenv isolates the local channels used by Roam integration tests.
package testenv

import (
	"os"
	"runtime"
	"testing"
)

// RunWithSocketDir keeps links to the tests' long instance directories in a private runtime directory, even on a host without a login session.
func RunWithSocketDir(m *testing.M) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		dir, err := os.MkdirTemp("", "roam-xdg-")
		if err != nil {
			panic(err)
		}
		defer os.RemoveAll(dir)
		if err := os.Setenv("XDG_RUNTIME_DIR", dir); err != nil {
			panic(err)
		}
	}
	m.Run()
}
