package ssh

import "context"

// MachineEnvEntry is the worker's MachineEnvs contribution for the `pi.ssh.host` kind.
// Upstream: apps/p4/plugins/ssh/worker.ts:26-34.
type MachineEnvEntry struct {
	Kind    string
	Env     func(ctx context.Context, machine SSHHostID, workspace WorkspaceID, location HarnessLocation) (ExecutionEnv, error)
	Process func(ctx context.Context, machine SSHHostID, workspace WorkspaceID, location HarnessLocation, options MachineProcessOptions) (MachineProcess, error)
}

// WorkerFacet owns a session worker's SSH HostConnections and MachineEnvEntry.
// Upstream: apps/p4/plugins/ssh/worker.ts.
type WorkerFacet struct {
	Connections *HostConnections
	Entry       MachineEnvEntry
}

// NewWorkerFacet constructs the worker-side SSH plugin facet.
func NewWorkerFacet(connecting HostConnecting) *WorkerFacet {
	conns := NewHostConnections(connecting)
	return &WorkerFacet{
		Connections: conns,
		Entry: MachineEnvEntry{
			Kind:    HostKindName,
			Env:     conns.Env,
			Process: conns.Process,
		},
	}
}

// Close closes every SSH connection owned by the worker facet.
func (w *WorkerFacet) Close() {
	if w != nil && w.Connections != nil {
		w.Connections.Close()
	}
}
