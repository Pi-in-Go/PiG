// SPDX-License-Identifier: MIT
//go:build !windows

package runtime

import "os/exec"

const goPluginDefaultBinaryName = "pig-roam-plugin"

func configureGoPluginBuildCmd(_ *exec.Cmd) {}
