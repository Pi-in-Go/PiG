// SPDX-License-Identifier: MIT

// Package pigstart applies the GOMAXPROCS policy before any other package's initialization allocates.
//
// cmd/pig imports it. Package initialization runs at the runtime's default width (every logical CPU and cgroup limit); a many-core
// host's per-P allocations plus the first package allocations can trigger the runtime's first collection there, before
// coding/cli.Main applies procpolicy. The policy keeps the runtime's own setting when the environment sets GOMAXPROCS.
package pigstart

import "github.com/Pi-in-Go/PiG/internal/procpolicy"

func init() { procpolicy.Apply() }
