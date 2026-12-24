// SPDX-License-Identifier: MIT

// Package pigroam holds the installer, which PiG Roam also updates itself with.
package pigroam

import _ "embed"

// Installer is install.ps1.
//
//go:embed install.ps1
var Installer string
