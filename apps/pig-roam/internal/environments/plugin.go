// Package environments ports upstream apps/p4/plugins/environments (`pi.environments`):
// the plugin namespace and English message catalog, the machine interface and This device
// declarations, the server machine rule and keeper (`MachineHosts`, `MachineConnections`,
// `MachineKeeper`), kept terminals binding (`KeptTerminals`), This device's local execution
// modes (`LocalMode`, `ThisDeviceEnvs`, `ThisDeviceConnector`), POSIX process-group + watchdog
// runner (`NodeProcesses`), and the web data contract (`SortMachinesByName`, `MachineSettingsParts`).
package environments

import "github.com/Pi-in-Go/PiG/apps/pig-roam/internal/base"

// PluginName is the environments plugin's declared name (`pi.environments`).
// Every name declared by this plugin is `pi.environments.<short>`.
// Upstream: apps/p4/plugins/environments/plugin.ts.
const PluginName = "pi.environments"

// PluginNamespace is the validated base.PluginNamespace for pi.environments.
// Upstream: apps/p4/plugins/environments/plugin.ts (`environmentsPlugin`).
var PluginNamespace = mustPluginNamespace(PluginName)

// PluginID builds a `pi.environments.<short>` identifier.
// Upstream: apps/p4/plugins/environments/plugin.ts (`environmentsPlugin.id`).
func PluginID(short string) string {
	return PluginName + "." + short
}

func mustPluginNamespace(name string) base.PluginNamespace {
	ns, err := base.NewPluginNamespace(name)
	if err != nil {
		panic(err)
	}
	return ns
}
