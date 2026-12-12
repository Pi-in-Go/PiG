// SPDX-License-Identifier: MIT

//go:build windows

package env

import "io"

func runMockKeptPtyDaemon(_ io.Reader, _ io.Writer, _ string) int { return 1 }
