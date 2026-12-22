package environments

import (
	"context"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/harness"
	"github.com/Pi-in-Go/PiG/durable/env"
)

// MachineProcessOptions configures a program started with plain pipes (stdin/stdout/stderr),
// run directly without a shell, with additional environment variables and ordered raw byte callbacks.
// Upstream: apps/p4/plugins/environments/contract.worker.ts (`MachineProcessOptions`).
type MachineProcessOptions struct {
	Argv     []string
	Env      map[string]string
	OnStdout func(bytes []byte)
	OnStderr func(bytes []byte)
}

// MachineProcess is a program running on a machine (pi-mcp's pipe or pi-env's remote process).
// When it exits, whatever it started in its process group is killed with it.
// Upstream: apps/p4/plugins/environments/contract.worker.ts (`MachineProcess`).
type MachineProcess interface {
	// Write sends raw bytes to stdin in order; dropped once stdin is closed or the program ended.
	Write(data []byte)
	// WriteString sends a string to stdin in order; dropped once stdin is closed or the program ended.
	WriteString(data string)
	// CloseStdin closes stdin after what was written before.
	CloseStdin()
	// Close kills the program and its process group.
	Close()
	// Exited waits until the program settles and returns its exit code (128+signal on signal termination),
	// or an error when closed or lost. Safe to call repeatedly; returns the same settled outcome.
	Exited() (int, error)
}

// MachineEnvironment is a machine kind's worker-side execution environment and process factory.
// Upstream: apps/p4/plugins/environments/contract.worker.ts (`MachineEnvironment`).
type MachineEnvironment struct {
	Kind base.KindName
	Env  func(ctx context.Context, machine MachineId, workspace base.WorkspaceId, location harness.Location) (env.ExecutionEnv, error)
	Proc func(ctx context.Context, machine MachineId, workspace base.WorkspaceId, location harness.Location, options MachineProcessOptions) (MachineProcess, error)
}

// MachineEnvs is the worker registry `pi.environments.envs` v2 mapping machine kinds to environments.
// Version 2: an entry's `Proc` (`process`).
// Upstream: apps/p4/plugins/environments/contract.worker.ts (`MachineEnvs`).
var MachineEnvs = mustRegistry[[]MachineEnvironment, map[base.KindName]MachineEnvironment](PluginID("envs"), 2)

// MachineProcessStarter starts programs in the folder of an execution environment given by the machine part.
// Upstream: apps/p4/plugins/environments/contract.worker.ts (`MachineProcessStarter`).
type MachineProcessStarter interface {
	Start(ctx context.Context, execEnv env.ExecutionEnv, options MachineProcessOptions) (MachineProcess, error)
}

// MachineProcesses is the worker registry `pi.environments.processes` v1 holding the machine part's starter.
// Upstream: apps/p4/plugins/environments/contract.worker.ts (`MachineProcesses`).
var MachineProcesses = mustRegistry[MachineProcessStarter, MachineProcessStarter](PluginID("processes"), 1)
