// SPDX-License-Identifier: MIT

//go:build !windows

// Package pigroam holds the installer, which PiG Roam also updates itself with.
package pigroam

import _ "embed"

// Installer is install.sh.
//
//go:embed install.sh
var Installer string
