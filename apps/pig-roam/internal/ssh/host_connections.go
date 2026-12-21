package ssh

import (
	"context"
	"errors"
	"sync"
)

// ErrConnectionsClosed is returned when a worker's HostConnections was closed before
// or while a target lookup was in flight.
var ErrConnectionsClosed = errors.New("ssh: the worker's SSH connections closed")

// HostConnecting supplies target lookup, connection creation, remote environments, and processes.
// Upstream: apps/p4/plugins/ssh/host-connections.ts (`HostConnecting`).
type HostConnecting struct {
	SSHConnecting
	Lookup             func(ctx context.Context, machine SSHHostID, workspace WorkspaceID) (SSHTarget, error)
	RemoteExecutionEnv func(conn Connection, id string, cwd string) ExecutionEnv
	OpenProcess        func(ctx context.Context, conn Connection, options MachineProcessOptions) (MachineProcess, error)
}

type keptConnection struct {
	target     SSHTarget
	connection Connection
}

// HostConnections keeps one pi-env connection per SSH host for a worker's lifetime,
// replacing it whenever the server-prepared target (address, route, master, or revision) changes.
// Closing latches first so in-flight lookups never open a connection after Close.
// Upstream: apps/p4/plugins/ssh/host-connections.ts (`HostConnections`).
type HostConnections struct {
	connecting HostConnecting
	mu         sync.Mutex
	kept       map[SSHHostID]keptConnection
	closed     bool
}

// NewHostConnections creates a HostConnections manager.
func NewHostConnections(connecting HostConnecting) *HostConnections {
	return &HostConnections{
		connecting: connecting,
		kept:       make(map[SSHHostID]keptConnection),
	}
}

// Env opens an ExecutionEnv at location on SSH host machine in workspace.
// Upstream: apps/p4/plugins/ssh/host-connections.ts:36-44 (`env`).
func (hc *HostConnections) Env(ctx context.Context, machine SSHHostID, workspace WorkspaceID, location HarnessLocation) (ExecutionEnv, error) {
	conn, err := hc.connected(ctx, machine, workspace)
	if err != nil {
		return nil, err
	}
	return hc.connecting.RemoteExecutionEnv(conn, FilesOf(machine), location.Folder), nil
}

// Process starts a program at location on SSH host machine in workspace.
// Upstream: apps/p4/plugins/ssh/host-connections.ts:47-56 (`process`).
func (hc *HostConnections) Process(
	ctx context.Context,
	machine SSHHostID,
	workspace WorkspaceID,
	location HarnessLocation,
	options MachineProcessOptions,
) (MachineProcess, error) {
	conn, err := hc.connected(ctx, machine, workspace)
	if err != nil {
		return nil, err
	}
	opts := options
	opts.Cwd = location.Folder
	return hc.connecting.OpenProcess(ctx, conn, opts)
}

// Close latches closed first, then closes every kept connection.
// Upstream: apps/p4/plugins/ssh/host-connections.ts:59-63 (`close`).
func (hc *HostConnections) Close() {
	hc.mu.Lock()
	hc.closed = true
	toClose := make([]Connection, 0, len(hc.kept))
	for _, entry := range hc.kept {
		toClose = append(toClose, entry.connection)
	}
	clear(hc.kept)
	hc.mu.Unlock()

	for _, conn := range toClose {
		_ = conn.Close()
	}
}

func (hc *HostConnections) connected(ctx context.Context, machine SSHHostID, workspace WorkspaceID) (Connection, error) {
	target, err := hc.connecting.Lookup(ctx, machine, workspace)
	if err != nil {
		return nil, err
	}
	hc.mu.Lock()
	if hc.closed {
		hc.mu.Unlock()
		return nil, ErrConnectionsClosed
	}
	if kept, ok := hc.kept[machine]; ok && sameTarget(kept.target, target) {
		hc.mu.Unlock()
		return kept.connection, nil
	}
	var old Connection
	if kept, ok := hc.kept[machine]; ok {
		old = kept.connection
	}
	opened := ConnectTo(target, hc.connecting.SSHConnecting)
	hc.kept[machine] = keptConnection{target: target, connection: opened.Connection}
	hc.mu.Unlock()

	if old != nil {
		_ = old.Close()
	}
	return opened.Connection, nil
}

func sameTarget(a, b SSHTarget) bool {
	return a.Host == b.Host &&
		a.User == b.User &&
		a.Port == b.Port &&
		a.IdentityFile == b.IdentityFile &&
		a.IdentityAgent == b.IdentityAgent &&
		a.ConfigFile == b.ConfigFile &&
		a.ControlPath == b.ControlPath &&
		a.KnownHostsFile == b.KnownHostsFile &&
		a.HostKeyAlias == b.HostKeyAlias &&
		a.Revision == b.Revision
}
