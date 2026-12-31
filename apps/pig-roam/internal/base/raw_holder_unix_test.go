//go:build !windows

// SPDX-License-Identifier: MIT

package base

import "net"

func listenRawHolder(path string) (net.Listener, error) { return net.Listen("unix", path) }
