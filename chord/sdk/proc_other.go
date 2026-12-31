// SPDX-License-Identifier: MIT
//go:build !windows

package sdk

import "os/exec"

func configureSubprocess(_ *exec.Cmd) {}
