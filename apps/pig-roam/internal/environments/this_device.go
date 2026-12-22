package environments

import (
	"context"
	"runtime"

	"github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"
)

// DevicePaths supplies the server's paths needed for This device's host:
// Pi's data and state directories (hidden) and the account's home folder.
// Upstream: apps/p4/plugins/environments/this-device.ts (`DevicePaths`).
type DevicePaths struct {
	DataDir  string
	StateDir string
	Home     base.FolderPath
}

// ThisDeviceRoot is where This device's host starts: the whole machine.
// Upstream: apps/p4/plugins/environments/this-device.ts (`ROOT`).
const ThisDeviceRoot = "/"

// ThisDevicePlatform returns This device's operating system family ("windows" on Windows, else "posix").
// Upstream: apps/p4/plugins/environments/this-device.ts (`PLATFORM`).
func ThisDevicePlatform() MachinePlatform {
	if runtime.GOOS == "windows" {
		return PlatformWindows
	}
	return PlatformPOSIX
}

// ThisDeviceConnector builds This device's MachineConnector in mode.
// paths() is read at each connect to obtain the current dataDir, stateDir, and home folder.
// On a failed Ready check (e.g. pi-env daemon failed to answer hello), the opened environments
// are closed before returning the error. Kept terminals are attached whenever the mode has a daemon connection.
// Upstream: apps/p4/plugins/environments/this-device.ts (`thisDeviceConnector`, `connectThisDevice`).
func ThisDeviceConnector(mode LocalMode, paths func() DevicePaths, classes EnvClasses) *MachineConnector {
	return &MachineConnector{
		Kind: base.KindName(ThisDevice.Name),
		Connect: func(ctx context.Context, _ MachineId) (*MachineConnection, error) {
			var p DevicePaths
			if paths != nil {
				p = paths()
			}
			return connectThisDevice(ctx, mode, p, classes)
		},
	}
}

func connectThisDevice(
	ctx context.Context,
	mode LocalMode,
	paths DevicePaths,
	classes EnvClasses,
) (*MachineConnection, error) {
	envs := NewThisDeviceEnvs(mode, classes)
	if err := envs.Ready(ctx); err != nil {
		envs.Close()
		return nil, err
	}
	conn := envs.Connection()
	var terminals KeptTerminals
	if conn != nil {
		terminals = NewKeptTerminals(conn)
	}
	h := &MachineHost{
		Env:       envs.At(ThisDeviceRoot),
		Home:      paths.Home,
		Hidden:    []string{paths.DataDir, paths.StateDir},
		Platform:  ThisDevicePlatform(),
		Terminals: terminals,
	}
	return &MachineConnection{
		Host:  h,
		Close: envs.Close,
	}, nil
}
