//go:build windows

package environments

import (
	"context"
	"sync"
)

// NodeProcesses manages programs started directly on This device without a pi-env daemon.
// On Windows, running programs without pi-env's daemon is unsupported (no POSIX process groups).
// Upstream: apps/p4/plugins/environments/node-process.ts (`NodeProcesses`).
type NodeProcesses struct {
	mu     sync.Mutex
	closed bool
}

// NewNodeProcesses creates a NodeProcesses manager.
func NewNodeProcesses() *NodeProcesses {
	return &NodeProcesses{}
}

// Start always fails on Windows because a program on This device requires pi-env's daemon.
// Upstream: apps/p4/plugins/environments/node-process.ts (`NodeProcesses.start`).
func (p *NodeProcesses) Start(_ context.Context, _ string, _ MachineProcessOptions) (MachineProcess, error) {
	return nil, errWindowsProcessNeedsDaemon
}

// Close marks the manager closed.
func (p *NodeProcesses) Close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
}
