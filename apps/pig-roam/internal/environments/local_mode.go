package environments

import (
	"context"
	"errors"
	"os"

	"github.com/Pi-in-Go/PiG/durable/env"
	envnode "github.com/Pi-in-Go/PiG/durable/env/node"
)

// LocalModeKind identifies how This device runs on the server and session workers.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`LocalMode`).
type LocalModeKind string

const (
	// LocalModeNode runs wholly on the local host without a pi-env daemon.
	LocalModeNode LocalModeKind = "node"
	// LocalModeListing runs on the local host with listFiles and kept terminals through the pi-env daemon.
	LocalModeListing LocalModeKind = "listing"
	// LocalModePiEnv runs wholly through the pi-env daemon (`P4_LOCAL_PI_ENV=1`).
	LocalModePiEnv LocalModeKind = "pi-env"
)

// LocalMode is the resolved execution mode for This device.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`LocalMode`).
type LocalMode struct {
	Kind   LocalModeKind
	Daemon string
}

// NoDaemonErrorText explains why P4_LOCAL_PI_ENV=1 without a daemon refuses startup and how to obtain one.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`NO_DAEMON`).
const NoDaemonErrorText = "environments: P4_LOCAL_PI_ENV=1 needs a pi-env daemon for this machine: set P4_PI_ENV_DAEMONS to a directory laid out as pi-env's bin/, or run `npm run build:daemon` in packages/env"

// ThisDeviceFilesID is the file namespace This device's daemon environments share with Node's (`FileSystem.id`).
// Upstream: apps/p4/plugins/environments/local-mode.ts (`THIS_DEVICE_FILES`).
const ThisDeviceFilesID = "node:local"

// LocalModeOf resolves This device's mode from the process environment (`P4_LOCAL_PI_ENV`) and daemon path.
// Returns an error when P4_LOCAL_PI_ENV is "1" and daemon is empty.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`localMode`).
func LocalModeOf(daemon string) (LocalMode, error) {
	return ResolveLocalMode(daemon, os.Getenv("P4_LOCAL_PI_ENV"))
}

// ResolveLocalMode resolves This device's mode from an explicit flag value and daemon path.
// Only flagValue == "1" enables pi-env mode; any other value falls back to listing (if daemon != "") or node.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`localMode`).
func ResolveLocalMode(daemon, flagValue string) (LocalMode, error) {
	if flagValue == "1" {
		if daemon == "" {
			return LocalMode{}, errors.New(NoDaemonErrorText)
		}
		return LocalMode{Kind: LocalModePiEnv, Daemon: daemon}, nil
	}
	if daemon == "" {
		return LocalMode{Kind: LocalModeNode}, nil
	}
	return LocalMode{Kind: LocalModeListing, Daemon: daemon}, nil
}

// DaemonInfo holds metadata returned by a pi-env daemon's hello (`connection.info`).
type DaemonInfo struct {
	Home     string
	Platform string
}

// EnvConnection abstracts a pi-env daemon connection used by local-mode and this-device.
type EnvConnection interface {
	TerminalConnection
	Info(ctx context.Context) (DaemonInfo, error)
	Close()
}

// EnvClasses supplies the environment and daemon factories for NewThisDeviceEnvs.
// When NewNodeExecutionEnv is nil, envnode.NewNodeExecutionEnv is used by default.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`EnvClasses`).
type EnvClasses struct {
	NewConnection         func(command []string) EnvConnection
	NewNodeExecutionEnv   func(cwd string) env.ExecutionEnv
	NewLocalExecutionEnv  func(cwd string, conn EnvConnection) env.ExecutionEnv
	NewRemoteExecutionEnv func(conn EnvConnection, id string, cwd string) env.ExecutionEnv
	OpenProcess           func(ctx context.Context, conn EnvConnection, cwd string, options MachineProcessOptions) (MachineProcess, error)
}

// ThisDeviceEnvs provides This device's execution environments, processes, readiness check,
// optional daemon connection, and lifecycle close in one LocalMode.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`ThisDeviceEnvs`).
type ThisDeviceEnvs interface {
	At(cwd string) env.ExecutionEnv
	Process(ctx context.Context, cwd string, options MachineProcessOptions) (MachineProcess, error)
	Ready(ctx context.Context) error
	Close()
	Connection() EnvConnection
}

type nodeDeviceEnvs struct {
	newNodeEnv func(cwd string) env.ExecutionEnv
	programs   *NodeProcesses
}

func (e *nodeDeviceEnvs) At(cwd string) env.ExecutionEnv {
	return e.newNodeEnv(cwd)
}

func (e *nodeDeviceEnvs) Process(ctx context.Context, cwd string, options MachineProcessOptions) (MachineProcess, error) {
	return e.programs.Start(ctx, cwd, options)
}

func (e *nodeDeviceEnvs) Ready(_ context.Context) error {
	return nil
}

func (e *nodeDeviceEnvs) Close() {
	e.programs.Close()
}

func (e *nodeDeviceEnvs) Connection() EnvConnection {
	return nil
}

type daemonDeviceEnvs struct {
	conn        EnvConnection
	atFn        func(cwd string) env.ExecutionEnv
	openProcess func(ctx context.Context, conn EnvConnection, cwd string, options MachineProcessOptions) (MachineProcess, error)
	awaitHello  bool
}

func (e *daemonDeviceEnvs) At(cwd string) env.ExecutionEnv {
	return e.atFn(cwd)
}

func (e *daemonDeviceEnvs) Process(ctx context.Context, cwd string, options MachineProcessOptions) (MachineProcess, error) {
	if e.openProcess == nil {
		return nil, errors.New("environments: daemon OpenProcess factory not configured")
	}
	return e.openProcess(ctx, e.conn, cwd, options)
}

func (e *daemonDeviceEnvs) Ready(ctx context.Context) error {
	if !e.awaitHello {
		return nil
	}
	if e.conn == nil {
		return errors.New("environments: daemon connection not configured")
	}
	_, err := e.conn.Info(ctx)
	return err
}

func (e *daemonDeviceEnvs) Close() {
	if e.conn != nil {
		e.conn.Close()
	}
}

func (e *daemonDeviceEnvs) Connection() EnvConnection {
	return e.conn
}

// NewThisDeviceEnvs constructs This device's environments in mode using classes.
// Upstream: apps/p4/plugins/environments/local-mode.ts (`thisDeviceEnvs`).
func NewThisDeviceEnvs(mode LocalMode, classes EnvClasses) ThisDeviceEnvs {
	newNodeEnv := classes.NewNodeExecutionEnv
	if newNodeEnv == nil {
		newNodeEnv = func(cwd string) env.ExecutionEnv {
			return envnode.NewNodeExecutionEnv(envnode.NodeExecutionEnvOptions{Cwd: cwd})
		}
	}

	switch mode.Kind {
	case LocalModeListing:
		var conn EnvConnection
		if classes.NewConnection != nil {
			conn = classes.NewConnection([]string{mode.Daemon})
		}
		return &daemonDeviceEnvs{
			conn: conn,
			atFn: func(cwd string) env.ExecutionEnv {
				if classes.NewLocalExecutionEnv != nil {
					return classes.NewLocalExecutionEnv(cwd, conn)
				}
				return newNodeEnv(cwd)
			},
			openProcess: classes.OpenProcess,
			awaitHello:  false,
		}
	case LocalModePiEnv:
		var conn EnvConnection
		if classes.NewConnection != nil {
			conn = classes.NewConnection([]string{mode.Daemon})
		}
		return &daemonDeviceEnvs{
			conn: conn,
			atFn: func(cwd string) env.ExecutionEnv {
				if classes.NewRemoteExecutionEnv != nil {
					return classes.NewRemoteExecutionEnv(conn, ThisDeviceFilesID, cwd)
				}
				return newNodeEnv(cwd)
			},
			openProcess: classes.OpenProcess,
			awaitHello:  true,
		}
	default:
		return &nodeDeviceEnvs{
			newNodeEnv: newNodeEnv,
			programs:   NewNodeProcesses(),
		}
	}
}
