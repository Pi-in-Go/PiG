package ssh

import "context"

// MachineHost describes a connected remote machine for the server environments keeper.
// Upstream: @earendil-works/p4/v1/server/environments (`MachineHost`).
type MachineHost struct {
	Env      ExecutionEnv
	Hidden   []string
	Platform string // "posix" | "windows"
	Home     string
}

// MachineConnection is a live connection returned by MachineConnector.Connect.
// Upstream: @earendil-works/p4/v1/server/environments (`MachineConnection`).
type MachineConnection struct {
	Host  MachineHost
	Close func() error
}

// MachineConnector connects a machine kind on demand for the server's keeper.
// Upstream: apps/p4/plugins/ssh/connector.ts (`sshConnector`).
type MachineConnector struct {
	Kind    string
	Connect func(ctx context.Context, machine SSHHostID) (MachineConnection, error)
}

// ConnectorDeps injects the server-side pi-env connection factories into SSHConnector.
type ConnectorDeps struct {
	SSHConnection      func(options SSHConnectOptions) SSHConnectionResult
	PiEnvDaemons       func() PiEnvDaemons
	RemoteExecutionEnv func(conn Connection, id string, cwd string) ExecutionEnv
}

const sshRemoteRoot = "/"

// SSHConnector creates the `pi.ssh.host` MachineConnector backed by access.
// Prepares the host via access, connects via ConnectTo, awaits daemon hello (`Info`),
// records any failure via access.Report(machine, ProblemOf(err)) (or clears it on success).
// Upstream: apps/p4/plugins/ssh/connector.ts:22-57 (`sshConnector`, `connectHost`).
func SSHConnector(access *Access, deps ConnectorDeps) MachineConnector {
	return MachineConnector{
		Kind: HostKindName,
		Connect: func(ctx context.Context, machine SSHHostID) (MachineConnection, error) {
			return connectHost(ctx, access, machine, deps)
		},
	}
}

func connectHost(ctx context.Context, access *Access, machine SSHHostID, deps ConnectorDeps) (MachineConnection, error) {
	target, err := access.Prepare(ctx, machine)
	if err != nil {
		prob := ProblemOf(err)
		access.Report(machine, &prob)
		return MachineConnection{}, err
	}

	opened := ConnectTo(target, SSHConnecting{
		SSHConnection: deps.SSHConnection,
		PiEnvDaemons:  deps.PiEnvDaemons,
	})
	info, err := opened.Connection.Info(ctx)
	if err != nil {
		if opened.Connection != nil {
			_ = opened.Connection.Close()
		}
		prob := ProblemOf(err)
		access.Report(machine, &prob)
		return MachineConnection{}, err
	}

	access.Report(machine, nil)

	platform := "posix"
	if opened.Remote != nil {
		if r := opened.Remote(); r != nil && r.Platform == "windows" {
			platform = "windows"
		}
	}
	var env ExecutionEnv
	if deps.RemoteExecutionEnv != nil {
		env = deps.RemoteExecutionEnv(opened.Connection, FilesOf(machine), sshRemoteRoot)
	}
	return MachineConnection{
		Host: MachineHost{
			Env:      env,
			Hidden:   []string{},
			Platform: platform,
			Home:     info.Home,
		},
		Close: func() error {
			if opened.Connection == nil {
				return nil
			}
			return opened.Connection.Close()
		},
	}, nil
}
